package server

import (
	"crypto/rand"
	"encoding/hex"
	"io/fs"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"fileshare/internal/config"
	"fileshare/internal/models"
	"fileshare/internal/storage"
)

type Server struct {
	cfg      *config.Config
	db       *gorm.DB
	backends map[string]storage.Backend
	web      fs.FS

	loginMu    sync.Mutex
	loginFails map[string][]time.Time
}

func New(cfg *config.Config, db *gorm.DB, backends map[string]storage.Backend, web fs.FS) *Server {
	return &Server{
		cfg: cfg, db: db, backends: backends, web: web,
		loginFails: map[string][]time.Time{},
	}
}

func (s *Server) Run() error {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.MaxMultipartMemory = 16 << 20

	staticFS, _ := fs.Sub(s.web, "web")
	r.StaticFS("/static", http.FS(staticFS))
	index := func(c *gin.Context) { s.serveHTML(c, "index.html") }
	r.GET("/", index)
	r.HEAD("/", index) // 拨测/爬虫常用 HEAD, body 由 net/http 自动丢弃
	r.GET("/s/:token", func(c *gin.Context) { s.serveHTML(c, "share.html") })

	api := r.Group("/api", s.authMiddleware())
	{
		api.POST("/login", s.handleLogin)
		api.POST("/logout", s.handleLogout)
		api.GET("/me", s.handleMe)
		api.POST("/change_password", s.requireLogin, s.handleChangePassword)

		api.GET("/list", s.handleList)
		api.GET("/search", s.handleSearch)
		api.GET("/dl/:id", s.handleDownload)
		api.GET("/zip/:id", s.handleZip)
		api.POST("/mkdir", s.requireLogin, s.handleMkdir)
		api.POST("/upload", s.requireLogin, s.handleUpload)
		api.POST("/rename", s.requireLogin, s.handleRename)
		api.POST("/move", s.requireLogin, s.handleMove)
		api.POST("/delete", s.requireLogin, s.handleDelete)
		api.POST("/perm", s.requireLogin, s.handlePerm)

		api.GET("/trash", s.requireLogin, s.handleTrashList)
		api.POST("/trash/restore", s.requireLogin, s.handleTrashRestore)
		api.POST("/trash/purge", s.requireLogin, s.handleTrashPurge)

		api.POST("/share", s.requireLogin, s.handleShareCreate)
		api.GET("/shares", s.requireLogin, s.handleShareList)
		api.POST("/share/delete", s.requireLogin, s.handleShareDelete)
		api.GET("/s/:token", s.handleShareInfo)
		api.GET("/s/:token/list", s.handleShareBrowse)
		api.GET("/s/:token/dl", s.handleShareDownload)
		api.GET("/s/:token/zip", s.handleShareZip)

		admin := api.Group("/admin", s.requireAdmin)
		admin.GET("/stats", s.handleStats)
		admin.GET("/users", s.handleUserList)
		admin.POST("/users", s.handleUserCreate)
		admin.POST("/users/delete", s.handleUserDelete)
		admin.POST("/users/reset_password", s.handleUserResetPassword)
	}

	go s.cleanupLoop()

	log.Printf("FileShare 已启动: http://localhost%s (监听 %s)", portSuffix(s.cfg.Listen), s.cfg.Listen)
	return r.Run(s.cfg.Listen)
}

// cleanupLoop 定期清理过期会话和过期的每日下载计数。
func (s *Server) cleanupLoop() {
	for {
		s.db.Delete(&models.Session{}, "expires_at < ?", time.Now())
		s.db.Delete(&models.DailyDownload{}, "date < ?", time.Now().Format("2006-01-02"))
		time.Sleep(time.Hour)
	}
}

func portSuffix(listen string) string {
	if listen == "" || listen[0] != ':' {
		return ""
	}
	return listen
}

func (s *Server) serveHTML(c *gin.Context, name string) {
	data, err := fs.ReadFile(s.web, "web/"+name)
	if err != nil {
		c.String(500, "page not found")
		return
	}
	c.Data(200, "text/html; charset=utf-8", data)
}

// ---- 通用工具 ----

func randToken(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func errJSON(c *gin.Context, code int, msg string) {
	c.AbortWithStatusJSON(code, gin.H{"error": msg})
}

// currentUser 从上下文取当前登录用户, 未登录返回 nil。
func currentUser(c *gin.Context) *models.User {
	if v, ok := c.Get("user"); ok {
		return v.(*models.User)
	}
	return nil
}

// ---- 权限计算 ----

// effCache 在单个请求内记忆各节点的有效权限, 避免列表时对每个子项重复回溯父链。
type effCache map[uint]string

// effAccess 计算节点有效权限: 自身未设置时继承父级, 结果按父节点 ID 缓存。
func (s *Server) effAccess(cache effCache, n *models.Node) string {
	if n.Access != "" {
		return n.Access
	}
	if n.ParentID == nil {
		return s.cfg.DefaultAccess
	}
	pid := *n.ParentID
	if v, ok := cache[pid]; ok {
		return v
	}
	var p models.Node
	if err := s.db.Select("id", "parent_id", "access").First(&p, pid).Error; err != nil {
		return s.cfg.DefaultAccess
	}
	v := s.effAccess(cache, &p)
	cache[pid] = v
	return v
}

func (s *Server) effectiveAccess(n *models.Node) string {
	return s.effAccess(effCache{}, n)
}

// canReadCached: 是否可以查看/下载该节点(对文件夹表示可以进入)。
func (s *Server) canReadCached(cache effCache, u *models.User, n *models.Node) bool {
	switch s.effAccess(cache, n) {
	case "public":
		return true
	case "login":
		return u != nil
	default: // private
		return u != nil && (u.IsAdmin || u.ID == n.OwnerID)
	}
}

func (s *Server) canRead(u *models.User, n *models.Node) bool {
	return s.canReadCached(effCache{}, u, n)
}

// canWrite: 是否可以修改/删除该节点。
func (s *Server) canWrite(u *models.User, n *models.Node) bool {
	return u != nil && (u.IsAdmin || u.ID == n.OwnerID)
}

// usedBytes 统计所有文件(含回收站, 因为仍占空间)的总大小。
func (s *Server) usedBytes() int64 {
	var total int64
	s.db.Model(&models.Node{}).Where("is_dir = ?", false).
		Select("COALESCE(SUM(size),0)").Scan(&total)
	return total
}

// isDescendant 判断 node 是否在 ancestor 的子树内(含自身)。
func (s *Server) isDescendant(nodeID, ancestorID uint) bool {
	cur := nodeID
	for depth := 0; depth < 64; depth++ {
		if cur == ancestorID {
			return true
		}
		var n models.Node
		if err := s.db.Select("id", "parent_id").First(&n, cur).Error; err != nil {
			return false
		}
		if n.ParentID == nil {
			return false
		}
		cur = *n.ParentID
	}
	return false
}

// subtreeIDs 收集节点子树内所有节点 ID(含自身)。
func (s *Server) subtreeIDs(rootID uint) []uint {
	ids := []uint{rootID}
	frontier := []uint{rootID}
	for len(frontier) > 0 {
		var children []models.Node
		s.db.Select("id").Where("parent_id IN ?", frontier).Find(&children)
		frontier = frontier[:0]
		for _, ch := range children {
			ids = append(ids, ch.ID)
			frontier = append(frontier, ch.ID)
		}
	}
	return ids
}

// checkDailyLimit 原子地检查并累加当日下载次数, 超限返回 false。
func (s *Server) checkDailyLimit(n *models.Node) bool {
	if n.DailyLimit <= 0 {
		return true
	}
	today := time.Now().Format("2006-01-02")
	res := s.db.Exec(`INSERT INTO daily_downloads (node_id, date, count) VALUES (?, ?, 1)
		ON CONFLICT(node_id, date) DO UPDATE SET count = count + 1 WHERE count < ?`,
		n.ID, today, n.DailyLimit)
	return res.Error == nil && res.RowsAffected > 0
}

// todayDownloads 返回节点当日已下载次数。
func (s *Server) todayDownloads(nodeID uint) int {
	today := time.Now().Format("2006-01-02")
	var rec models.DailyDownload
	if err := s.db.Where("node_id = ? AND date = ?", nodeID, today).First(&rec).Error; err != nil {
		return 0
	}
	return rec.Count
}
