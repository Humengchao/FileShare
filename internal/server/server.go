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

	settings   settingsCache
	backendsMu sync.RWMutex
}

func New(cfg *config.Config, db *gorm.DB, backends map[string]storage.Backend, web fs.FS) (*Server, error) {
	s := &Server{
		cfg: cfg, db: db, backends: backends, web: web,
		loginFails: map[string][]time.Time{},
	}
	s.loadSettings()
	if err := s.applyStoredStorageSettings(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Server) Run() error {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.MaxMultipartMemory = 32 << 20

	staticFS, _ := fs.Sub(s.web, "web")
	r.StaticFS("/static", http.FS(staticFS))
	index := func(c *gin.Context) { s.serveHTML(c, "index.html") }
	r.GET("/", index)
	r.HEAD("/", index) // 拨测/爬虫常用 HEAD, body 由 net/http 自动丢弃
	r.GET("/s/:token", func(c *gin.Context) { s.serveHTML(c, "share.html") })

	api := r.Group("/api", s.authMiddleware())
	{
		// 认证与账户
		api.POST("/login", s.handleLogin)
		api.POST("/logout", s.handleLogout)
		api.GET("/me", s.handleMe)
		api.GET("/site", s.handleSiteInfo)
		api.POST("/change_password", s.requireLogin, s.handleChangePassword)

		// 浏览与下载
		api.GET("/list", s.handleList)
		api.GET("/search", s.handleSearch)
		api.GET("/dl/:id", s.handleDownload)
		api.GET("/zip/:id", s.handleZip)
		api.GET("/thumb/:id", s.handleThumb)
		api.GET("/text/:id", s.handleTextGet)
		api.GET("/qr", s.handleQR)

		// 写操作(需登录)
		api.POST("/mkdir", s.requireLogin, s.handleMkdir)
		api.POST("/newtext", s.requireLogin, s.handleNewText)
		api.POST("/text/:id", s.requireLogin, s.handleTextSave)
		api.POST("/upload", s.requireLogin, s.handleUpload)
		api.PUT("/put", s.requireLogin, s.handlePut) // 令牌/脚本直传
		api.POST("/rename", s.requireLogin, s.handleRename)
		api.POST("/move", s.requireLogin, s.handleMove)
		api.POST("/copy", s.requireLogin, s.handleCopy)
		api.POST("/delete", s.requireLogin, s.handleDelete)
		api.POST("/perm", s.requireLogin, s.handlePerm)
		api.POST("/extract", s.requireLogin, s.handleExtract)

		// 分片上传
		api.POST("/upload/init", s.requireLogin, s.handleUploadInit)
		api.PUT("/upload/chunk", s.requireLogin, s.handleUploadChunk)
		api.GET("/upload/status", s.requireLogin, s.handleUploadStatus)
		api.POST("/upload/finish", s.requireLogin, s.handleUploadFinish)

		// 收藏 / 最近
		api.GET("/favorites", s.requireLogin, s.handleFavList)
		api.POST("/favorite", s.requireLogin, s.handleFavToggle)
		api.GET("/recents", s.requireLogin, s.handleRecents)

		// API 令牌
		api.GET("/tokens", s.requireLogin, s.handleTokenList)
		api.POST("/tokens", s.requireLogin, s.handleTokenCreate)
		api.POST("/tokens/delete", s.requireLogin, s.handleTokenDelete)

		// 回收站
		api.GET("/trash", s.requireLogin, s.handleTrashList)
		api.POST("/trash/restore", s.requireLogin, s.handleTrashRestore)
		api.POST("/trash/purge", s.requireLogin, s.handleTrashPurge)

		// 分享
		api.POST("/share", s.requireLogin, s.handleShareCreate)
		api.GET("/shares", s.requireLogin, s.handleShareList)
		api.POST("/share/delete", s.requireLogin, s.handleShareDelete)
		api.GET("/s/:token", s.handleShareInfo)
		api.GET("/s/:token/list", s.handleShareBrowse)
		api.GET("/s/:token/dl", s.handleShareDownload)
		api.GET("/s/:token/zip", s.handleShareZip)
		api.POST("/s/:token/upload", s.handleShareUpload)

		// 管理
		admin := api.Group("/admin", s.requireAdmin)
		admin.GET("/stats", s.handleStats)
		admin.GET("/trend", s.handleTrend)
		admin.GET("/audit", s.handleAuditList)
		admin.GET("/settings", s.handleSettingsGet)
		admin.POST("/settings", s.handleSettingsSet)
		admin.GET("/users", s.handleUserList)
		admin.POST("/users", s.handleUserCreate)
		admin.POST("/users/delete", s.handleUserDelete)
		admin.POST("/users/reset_password", s.handleUserResetPassword)
		admin.POST("/upload/oss/init", s.handleOSSDirectUploadInit)
		admin.POST("/upload/oss/finish", s.handleOSSDirectUploadFinish)
	}

	go s.cleanupLoop()

	log.Printf("FileShare 已启动: http://localhost%s (监听 %s)", portSuffix(s.cfg.Listen), s.cfg.Listen)
	return r.Run(s.cfg.Listen)
}

// handleTrend 返回下载/上传趋势(管理仪表盘用)。
func (s *Server) handleTrend(c *gin.Context) {
	days := int(parseUint(c.DefaultQuery("days", "14")))
	if days < 1 || days > 90 {
		days = 14
	}
	c.JSON(200, s.trendData(days))
}

// cleanupLoop 定期清理过期会话/每日计数/分片上传/回收站自动清理。
func (s *Server) cleanupLoop() {
	for {
		s.db.Delete(&models.Session{}, "expires_at < ?", time.Now())
		s.db.Delete(&models.DailyDownload{}, "date < ?", time.Now().Format("2006-01-02"))
		s.cleanupUploadSessions()
		s.cleanupDirectUploadSessions()
		s.autoPurgeTrash()
		time.Sleep(time.Hour)
	}
}

// autoPurgeTrash 按站点设置(trash_auto_days)彻底清理超期的回收站根节点。
func (s *Server) autoPurgeTrash() {
	days := s.settingInt(SetTrashDays, 0)
	if days <= 0 {
		return
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	var roots []models.Node
	s.db.Where("deleted = ? AND trash_root = ? AND deleted_at < ?", true, true, cutoff).Find(&roots)
	for i := range roots {
		s.purgeSubtree(&roots[i])
	}
	if len(roots) > 0 {
		log.Printf("回收站自动清理: 删除了 %d 项(超过 %d 天)", len(roots), days)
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
		return s.defaultAccess()
	}
	pid := *n.ParentID
	if v, ok := cache[pid]; ok {
		return v
	}
	var p models.Node
	if err := s.db.Select("id", "parent_id", "access").First(&p, pid).Error; err != nil {
		return s.defaultAccess()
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

// canWriteInto: 能否在某文件夹里创建/上传。根目录是公共区, 任何登录用户可用;
// 子文件夹需拥有者或管理员(向他人文件夹投放请走分享收集箱)。parent 为 nil 表示根目录。
func (s *Server) canWriteInto(u *models.User, parent *models.Node) bool {
	if u == nil {
		return false
	}
	if parent == nil {
		return true // 根目录: 登录即可
	}
	return s.canWrite(u, parent)
}

func (s *Server) backend(name string) (storage.Backend, bool) {
	s.backendsMu.RLock()
	defer s.backendsMu.RUnlock()
	b, ok := s.backends[name]
	return b, ok
}

func (s *Server) setBackend(name string, backend storage.Backend) {
	s.backendsMu.Lock()
	defer s.backendsMu.Unlock()
	if backend == nil {
		delete(s.backends, name)
		return
	}
	s.backends[name] = backend
}

// usedBytes 统计所有文件(含回收站, 因为仍占空间)的总大小。
func (s *Server) usedBytes() int64 {
	var total int64
	s.db.Model(&models.Node{}).Where("is_dir = ?", false).
		Select("COALESCE(SUM(size),0)").Scan(&total)
	return total
}

// localUsedBytes 只统计本地磁盘文件；OSS 对象不占用本地存储配额。
func (s *Server) localUsedBytes() int64 {
	var total int64
	s.db.Model(&models.Node{}).Where("is_dir = ? AND storage_type = ?", false, "local").
		Select("COALESCE(SUM(size),0)").Scan(&total)
	return total
}

func (s *Server) localCapacityExceeded(storageType string, additional int64) bool {
	if storageType != "local" || additional <= 0 {
		return false
	}
	max := s.maxLocalStorageBytes()
	return max > 0 && s.localUsedBytes()+additional > max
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
// 两种数据库都支持 ON CONFLICT ... DO UPDATE(SQLite 3.24+/PostgreSQL 9.5+)。
func (s *Server) checkDailyLimit(n *models.Node) bool {
	if n.DailyLimit <= 0 {
		return true
	}
	today := time.Now().Format("2006-01-02")
	res := s.db.Exec(`INSERT INTO daily_downloads (node_id, date, count) VALUES (?, ?, 1)
		ON CONFLICT (node_id, date) DO UPDATE SET count = daily_downloads.count + 1
		WHERE daily_downloads.count < ?`,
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
