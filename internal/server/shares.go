package server

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"fileshare/internal/models"
)

func (s *Server) handleShareCreate(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		NodeID       uint   `json:"node_id"`
		Password     string `json:"password"`
		ExpiresHours int    `json:"expires_hours"` // 0=永久
		MaxDownloads int    `json:"max_downloads"` // 0=不限
		AllowUpload  bool   `json:"allow_upload"`  // 收集箱: 访客可上传(仅文件夹)
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, 400, "参数错误")
		return
	}
	n, err := s.getNode(req.NodeID)
	if err != nil {
		errJSON(c, 404, "文件不存在")
		return
	}
	if !s.canWrite(u, n) {
		errJSON(c, 403, "只能分享自己的文件")
		return
	}
	if req.AllowUpload && !n.IsDir {
		errJSON(c, 400, "只有文件夹分享才能开启访客上传")
		return
	}
	share := models.Share{
		Token: randToken(8), NodeID: n.ID, Password: req.Password,
		MaxDownloads: req.MaxDownloads, AllowUpload: req.AllowUpload, CreatedBy: u.ID,
	}
	if req.ExpiresHours > 0 {
		t := time.Now().Add(time.Duration(req.ExpiresHours) * time.Hour)
		share.ExpiresAt = &t
	}
	s.db.Create(&share)
	s.audit(c, "share", "创建分享 "+n.Name)
	c.JSON(200, gin.H{"share": share, "url": "/s/" + share.Token})
}

func (s *Server) handleShareList(c *gin.Context) {
	u := currentUser(c)
	var shares []models.Share
	q := s.db.Order("created_at DESC")
	if !u.IsAdmin {
		q = q.Where("created_by = ?", u.ID)
	}
	q.Find(&shares)
	type shareView struct {
		models.Share
		NodeName string `json:"node_name"`
		IsDir    bool   `json:"is_dir"`
	}
	views := []shareView{}
	for _, sh := range shares {
		v := shareView{Share: sh}
		if n, err := s.getNode(sh.NodeID); err == nil {
			v.NodeName = n.Name
			v.IsDir = n.IsDir
		} else {
			v.NodeName = "(已删除)"
		}
		views = append(views, v)
	}
	c.JSON(200, gin.H{"shares": views})
}

func (s *Server) handleShareDelete(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		ID uint `json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, 400, "参数错误")
		return
	}
	var share models.Share
	if err := s.db.First(&share, req.ID).Error; err != nil {
		errJSON(c, 404, "分享不存在")
		return
	}
	if !u.IsAdmin && share.CreatedBy != u.ID {
		errJSON(c, 403, "无权取消该分享")
		return
	}
	s.db.Delete(&share)
	c.JSON(200, gin.H{"ok": true})
}

// loadShare 校验 token / 有效期 / 提取码, 返回分享和对应节点。
func (s *Server) loadShare(c *gin.Context) (*models.Share, *models.Node, bool) {
	var share models.Share
	if err := s.db.First(&share, "token = ?", c.Param("token")).Error; err != nil {
		errJSON(c, 404, "分享链接不存在或已被取消")
		return nil, nil, false
	}
	if share.ExpiresAt != nil && time.Now().After(*share.ExpiresAt) {
		errJSON(c, 410, "分享链接已过期")
		return nil, nil, false
	}
	n, err := s.getNode(share.NodeID)
	if err != nil {
		errJSON(c, 404, "分享的文件已被删除")
		return nil, nil, false
	}
	if share.Password != "" && c.Query("password") != share.Password {
		c.AbortWithStatusJSON(403, gin.H{"error": "提取码错误", "need_password": true})
		return nil, nil, false
	}
	return &share, n, true
}

func (s *Server) handleShareInfo(c *gin.Context) {
	share, n, ok := s.loadShare(c)
	if !ok {
		return
	}
	c.JSON(200, gin.H{
		"name": n.Name, "is_dir": n.IsDir, "size": n.Size,
		"mime_type": n.MimeType, "node_id": n.ID,
		"downloads": share.Downloads, "max_downloads": share.MaxDownloads,
		"expires_at": share.ExpiresAt, "allow_upload": share.AllowUpload,
	})
}

// handleShareUpload 收集箱: 访客往开启了 allow_upload 的文件夹分享里上传文件。
func (s *Server) handleShareUpload(c *gin.Context) {
	share, root, ok := s.loadShare(c)
	if !ok {
		return
	}
	if !share.AllowUpload || !root.IsDir {
		errJSON(c, 403, "该分享未开启访客上传")
		return
	}
	form, err := c.MultipartForm()
	if err != nil {
		errJSON(c, 400, "上传数据无效")
		return
	}
	files := form.File["files"]
	if len(files) == 0 {
		errJSON(c, 400, "没有文件")
		return
	}
	if len(files) > 50 {
		errJSON(c, 400, "一次最多上传 50 个文件")
		return
	}
	backend, storageType := s.backends["local"], "local"
	if b, ok := s.backends[s.cfg.DefaultStorage]; ok {
		backend, storageType = b, s.cfg.DefaultStorage
	}
	maxUpload := s.cfg.MaxUploadBytes()
	maxStorage := s.cfg.MaxStorageBytes()
	names := []string{}
	for _, fh := range files {
		if maxUpload > 0 && fh.Size > maxUpload {
			errJSON(c, 413, "文件超过单文件大小上限")
			return
		}
		if maxStorage > 0 && s.usedBytes()+fh.Size > maxStorage {
			errJSON(c, 507, "存储空间已满")
			return
		}
		src, err := fh.Open()
		if err != nil {
			errJSON(c, 500, "读取上传文件失败")
			return
		}
		key := randToken(16)
		err = backend.Put(key, src, fh.Size)
		src.Close()
		if err != nil {
			errJSON(c, 500, "保存失败: "+err.Error())
			return
		}
		name := sanitizeName(filepath.Base(fh.Filename))
		node := models.Node{
			ParentID: &root.ID, Name: s.uniqueName(&root.ID, name),
			IsDir: false, Size: fh.Size, MimeType: mimeByName(name),
			StorageType: storageType, StorageKey: key, OwnerID: share.CreatedBy,
			// 收集来的文件设为私有: 仅所有者可见, 其他访客无法在分享里浏览/下载
			Access: "private",
		}
		s.db.Create(&node)
		names = append(names, node.Name)
	}
	s.audit(c, "share_upload", fmt.Sprintf("收集箱[%s]收到 %d 个文件", root.Name, len(names)))
	c.JSON(200, gin.H{"ok": true, "count": len(names)})
}

// handleShareBrowse 浏览分享的文件夹, dir 必须在分享子树内。
func (s *Server) handleShareBrowse(c *gin.Context) {
	_, root, ok := s.loadShare(c)
	if !ok {
		return
	}
	dirID := root.ID
	if q := parseUint(c.Query("dir")); q != 0 {
		if !s.isDescendant(q, root.ID) {
			errJSON(c, 403, "越权访问")
			return
		}
		dirID = q
	}
	var nodes []models.Node
	s.db.Where("deleted = ? AND parent_id = ?", false, dirID).
		Order("is_dir DESC, name ASC").Find(&nodes)
	type item struct {
		ID    uint   `json:"id"`
		Name  string `json:"name"`
		IsDir bool   `json:"is_dir"`
		Size  int64  `json:"size"`
		Mime  string `json:"mime_type"`
	}
	cache := effCache{}
	items := []item{}
	for i := range nodes {
		n := nodes[i]
		// 私有节点(如收集箱里别人上传的文件)不对匿名分享访客展示
		if s.effAccess(cache, &n) == "private" {
			continue
		}
		items = append(items, item{n.ID, n.Name, n.IsDir, n.Size, n.MimeType})
	}
	c.JSON(200, gin.H{"nodes": items})
}

// shareAccessible: 分享访客能否访问该节点(私有节点即便在分享子树内也不开放)。
func (s *Server) shareAccessible(cache effCache, n *models.Node) bool {
	return s.effAccess(cache, n) != "private"
}

// handleShareZip 把分享的文件夹打包下载, 计 1 次分享下载, 每个文件仍受每日限额约束。
func (s *Server) handleShareZip(c *gin.Context) {
	share, root, ok := s.loadShare(c)
	if !ok {
		return
	}
	if !root.IsDir {
		errJSON(c, 400, "该分享不是文件夹")
		return
	}
	if share.MaxDownloads > 0 && share.Downloads >= int64(share.MaxDownloads) {
		errJSON(c, 410, "该分享的下载次数已用完")
		return
	}
	s.db.Model(share).UpdateColumn("downloads", gorm.Expr("downloads + 1"))
	cache := effCache{}
	s.writeZip(c, root, func(f *models.Node) bool {
		if !s.shareAccessible(cache, f) { // 私有节点(收集箱他人上传)不打包
			return false
		}
		if !s.checkDailyLimit(f) {
			return false
		}
		s.db.Model(f).UpdateColumn("downloads", gorm.Expr("downloads + 1"))
		return true
	})
}

func (s *Server) handleShareDownload(c *gin.Context) {
	share, root, ok := s.loadShare(c)
	if !ok {
		return
	}
	if share.MaxDownloads > 0 && share.Downloads >= int64(share.MaxDownloads) {
		errJSON(c, 410, "该分享的下载次数已用完")
		return
	}
	target := root
	if q := parseUint(c.Query("child")); q != 0 && q != root.ID {
		if !s.isDescendant(q, root.ID) {
			errJSON(c, 403, "越权访问")
			return
		}
		n, err := s.getNode(q)
		if err != nil {
			errJSON(c, 404, "文件不存在")
			return
		}
		target = n
	}
	if !s.shareAccessible(effCache{}, target) { // 私有节点不对分享访客开放
		errJSON(c, 403, "无权下载该文件")
		return
	}
	if target.IsDir {
		errJSON(c, 400, "不能直接下载文件夹")
		return
	}
	if !s.checkDailyLimit(target) {
		errJSON(c, 429, "该文件今日下载次数已达上限, 请明天再试")
		return
	}
	s.db.Model(share).UpdateColumn("downloads", gorm.Expr("downloads + 1"))
	s.db.Model(target).UpdateColumn("downloads", gorm.Expr("downloads + 1"))
	s.serveNode(c, target, c.Query("inline") == "1")
}
