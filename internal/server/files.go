package server

import (
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"fileshare/internal/models"
)

// nodeView 是返回给前端的节点信息, 附带计算出的有效权限等。
type nodeView struct {
	models.Node
	EffAccess string `json:"eff_access"`
	TodayDL   int    `json:"today_dl"`
	CanWrite  bool   `json:"can_write"`
}

func (s *Server) toView(cache effCache, u *models.User, n models.Node) nodeView {
	today := 0
	if !n.IsDir && n.DailyLimit > 0 {
		today = s.todayDownloads(n.ID)
	}
	return nodeView{
		Node:      n,
		EffAccess: s.effAccess(cache, &n),
		TodayDL:   today,
		CanWrite:  s.canWrite(u, &n),
	}
}

// getNode 取未删除的节点。
func (s *Server) getNode(id uint) (*models.Node, error) {
	var n models.Node
	if err := s.db.First(&n, "id = ? AND deleted = ?", id, false).Error; err != nil {
		return nil, err
	}
	return &n, nil
}

func parseUint(str string) uint {
	v, _ := strconv.ParseUint(str, 10, 32)
	return uint(v)
}

// visible 决定列表中是否展示该节点:
// private 只有所有者/管理员可见; public 和 login 均可见(login 未登录不能下载但可以看到)。
func (s *Server) visible(cache effCache, u *models.User, n *models.Node) bool {
	if s.effAccess(cache, n) == "private" {
		return u != nil && (u.IsAdmin || u.ID == n.OwnerID)
	}
	return true
}

func (s *Server) handleList(c *gin.Context) {
	u := currentUser(c)
	parentID := parseUint(c.Query("parent"))
	cache := effCache{}

	var breadcrumb []gin.H
	dirEff := s.cfg.DefaultAccess
	if parentID != 0 {
		parent, err := s.getNode(parentID)
		if err != nil || !parent.IsDir {
			errJSON(c, 404, "文件夹不存在")
			return
		}
		if !s.canReadCached(cache, u, parent) {
			errJSON(c, 403, "无权访问该文件夹")
			return
		}
		dirEff = s.effAccess(cache, parent)
		cache[parent.ID] = dirEff
		// 构造面包屑
		cur := parent
		for cur != nil {
			breadcrumb = append([]gin.H{{"id": cur.ID, "name": cur.Name}}, breadcrumb...)
			if cur.ParentID == nil {
				break
			}
			next, err := s.getNode(*cur.ParentID)
			if err != nil {
				break
			}
			cur = next
		}
	}

	var nodes []models.Node
	q := s.db.Where("deleted = ?", false)
	if parentID == 0 {
		q = q.Where("parent_id IS NULL")
	} else {
		q = q.Where("parent_id = ?", parentID)
	}
	q.Order("is_dir DESC, name ASC").Find(&nodes)

	views := []nodeView{}
	for _, n := range nodes {
		if s.visible(cache, u, &n) {
			views = append(views, s.toView(cache, u, n))
		}
	}
	c.JSON(200, gin.H{"nodes": views, "breadcrumb": breadcrumb, "dir_eff": dirEff})
}

func (s *Server) handleSearch(c *gin.Context) {
	u := currentUser(c)
	kw := strings.TrimSpace(c.Query("q"))
	if kw == "" {
		c.JSON(200, gin.H{"nodes": []nodeView{}})
		return
	}
	cache := effCache{}
	var nodes []models.Node
	s.db.Where("deleted = ? AND name LIKE ?", false, "%"+kw+"%").
		Order("is_dir DESC, name ASC").Limit(200).Find(&nodes)
	views := []nodeView{}
	for _, n := range nodes {
		if s.visible(cache, u, &n) && s.canReadCached(cache, u, &n) {
			views = append(views, s.toView(cache, u, n))
		}
	}
	c.JSON(200, gin.H{"nodes": views})
}

func (s *Server) handleMkdir(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		Parent uint   `json:"parent"`
		Name   string `json:"name"`
		Merge  bool   `json:"merge"` // true: 已存在同名文件夹时直接返回它(用于文件夹上传)
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		errJSON(c, 400, "参数错误")
		return
	}
	name := sanitizeName(req.Name)
	var parentID *uint
	if req.Parent != 0 {
		p, err := s.getNode(req.Parent)
		if err != nil || !p.IsDir {
			errJSON(c, 404, "父文件夹不存在")
			return
		}
		if !s.canRead(u, p) {
			errJSON(c, 403, "无权在此创建")
			return
		}
		parentID = &p.ID
	}
	if req.Merge {
		var existing models.Node
		q := s.db.Where("deleted = ? AND is_dir = ? AND name = ?", false, true, name)
		if parentID == nil {
			q = q.Where("parent_id IS NULL")
		} else {
			q = q.Where("parent_id = ?", *parentID)
		}
		if err := q.First(&existing).Error; err == nil {
			c.JSON(200, gin.H{"node": s.toView(effCache{}, u, existing)})
			return
		}
	}
	node := models.Node{
		ParentID: parentID, Name: s.uniqueName(parentID, name),
		IsDir: true, OwnerID: u.ID,
	}
	s.db.Create(&node)
	c.JSON(200, gin.H{"node": s.toView(effCache{}, u, node)})
}

// sanitizeName 去掉路径分隔符等危险字符。
func sanitizeName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	name = strings.Trim(name, ".")
	if name == "" {
		name = "未命名"
	}
	if len(name) > 200 {
		name = name[:200]
	}
	return name
}

// uniqueName 同目录重名时自动追加 (1) (2)…
func (s *Server) uniqueName(parentID *uint, name string) string {
	try := name
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		var count int64
		q := s.db.Model(&models.Node{}).Where("deleted = ? AND name = ?", false, try)
		if parentID == nil {
			q = q.Where("parent_id IS NULL")
		} else {
			q = q.Where("parent_id = ?", *parentID)
		}
		q.Count(&count)
		if count == 0 {
			return try
		}
		try = fmt.Sprintf("%s (%d)%s", base, i, ext)
	}
}

func (s *Server) handleUpload(c *gin.Context) {
	u := currentUser(c)
	form, err := c.MultipartForm()
	if err != nil {
		errJSON(c, 400, "上传数据无效")
		return
	}
	parentStr := c.PostForm("parent")
	var parentID *uint
	if pid := parseUint(parentStr); pid != 0 {
		p, err := s.getNode(pid)
		if err != nil || !p.IsDir {
			errJSON(c, 404, "目标文件夹不存在")
			return
		}
		if !s.canRead(u, p) {
			errJSON(c, 403, "无权上传到此文件夹")
			return
		}
		parentID = &p.ID
	}

	storageType := c.PostForm("storage")
	if storageType == "" {
		storageType = s.cfg.DefaultStorage
	}
	backend, ok := s.backends[storageType]
	if !ok {
		errJSON(c, 400, "存储后端不可用: "+storageType)
		return
	}

	files := form.File["files"]
	if len(files) == 0 {
		errJSON(c, 400, "没有文件")
		return
	}

	maxUpload := s.cfg.MaxUploadBytes()
	maxStorage := s.cfg.MaxStorageBytes()
	cache := effCache{}
	created := []nodeView{}
	for _, fh := range files {
		if maxUpload > 0 && fh.Size > maxUpload {
			errJSON(c, 413, fmt.Sprintf("文件 %s 超过单文件大小上限", fh.Filename))
			return
		}
		if maxStorage > 0 && s.usedBytes()+fh.Size > maxStorage {
			errJSON(c, 507, "存储空间已满, 无法继续上传")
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
			errJSON(c, 500, "保存文件失败: "+err.Error())
			return
		}
		name := sanitizeName(filepath.Base(fh.Filename))
		mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		node := models.Node{
			ParentID: parentID, Name: s.uniqueName(parentID, name),
			IsDir: false, Size: fh.Size, MimeType: mimeType,
			StorageType: storageType, StorageKey: key, OwnerID: u.ID,
		}
		s.db.Create(&node)
		created = append(created, s.toView(cache, u, node))
	}
	c.JSON(200, gin.H{"nodes": created})
}

func (s *Server) handleDownload(c *gin.Context) {
	u := currentUser(c)
	n, err := s.getNode(parseUint(c.Param("id")))
	if err != nil || n.IsDir {
		errJSON(c, 404, "文件不存在")
		return
	}
	if !s.canRead(u, n) {
		if u == nil && s.effectiveAccess(n) == "login" {
			errJSON(c, 401, "该文件需要登录后才能下载")
		} else {
			errJSON(c, 403, "无权下载该文件")
		}
		return
	}
	if !s.checkDailyLimit(n) {
		errJSON(c, 429, "该文件今日下载次数已达上限, 请明天再试")
		return
	}
	s.db.Model(n).UpdateColumn("downloads", gorm.Expr("downloads + 1"))
	s.serveNode(c, n, c.Query("inline") == "1")
}

// serveNode 把文件送达浏览器: 本地文件直接发送(支持 Range), OSS 302 到签名地址。
func (s *Server) serveNode(c *gin.Context, n *models.Node, inline bool) {
	backend, ok := s.backends[n.StorageType]
	if !ok {
		errJSON(c, 500, "该文件的存储后端未启用: "+n.StorageType)
		return
	}
	served, err := backend.Serve(n.StorageKey, n.Name, inline)
	if err != nil {
		errJSON(c, 500, "读取文件失败: "+err.Error())
		return
	}
	if served.RedirectURL != "" {
		c.Redirect(http.StatusFound, served.RedirectURL)
		return
	}
	disposition := "attachment"
	if inline {
		disposition = "inline"
	}
	c.Header("Content-Disposition",
		fmt.Sprintf(`%s; filename*=UTF-8''%s`, disposition, url.PathEscape(n.Name)))
	c.Header("Content-Type", n.MimeType)
	http.ServeFile(c.Writer, c.Request, served.FilePath)
}

// handleZip 把文件夹打包成 ZIP 下载, 权限与每日限额逐文件生效。
func (s *Server) handleZip(c *gin.Context) {
	u := currentUser(c)
	n, err := s.getNode(parseUint(c.Param("id")))
	if err != nil || !n.IsDir {
		errJSON(c, 404, "文件夹不存在")
		return
	}
	cache := effCache{}
	if !s.canReadCached(cache, u, n) {
		if u == nil {
			errJSON(c, 401, "该文件夹需要登录后才能下载")
		} else {
			errJSON(c, 403, "无权下载该文件夹")
		}
		return
	}
	s.writeZip(c, n, func(f *models.Node) bool {
		if !s.canReadCached(cache, u, f) {
			return false
		}
		if !s.checkDailyLimit(f) {
			return false
		}
		s.db.Model(f).UpdateColumn("downloads", gorm.Expr("downloads + 1"))
		return true
	})
}

func (s *Server) handleRename(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		ID   uint   `json:"id"`
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		errJSON(c, 400, "参数错误")
		return
	}
	n, err := s.getNode(req.ID)
	if err != nil {
		errJSON(c, 404, "文件不存在")
		return
	}
	if !s.canWrite(u, n) {
		errJSON(c, 403, "无权重命名")
		return
	}
	s.db.Model(n).Update("name", s.uniqueName(n.ParentID, sanitizeName(req.Name)))
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) handleMove(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		IDs    []uint `json:"ids"`
		Target uint   `json:"target"` // 0 = 根目录
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 {
		errJSON(c, 400, "参数错误")
		return
	}
	var targetID *uint
	if req.Target != 0 {
		t, err := s.getNode(req.Target)
		if err != nil || !t.IsDir {
			errJSON(c, 404, "目标文件夹不存在")
			return
		}
		if !s.canRead(u, t) {
			errJSON(c, 403, "无权移动到该文件夹")
			return
		}
		targetID = &t.ID
	}
	for _, id := range req.IDs {
		n, err := s.getNode(id)
		if err != nil {
			continue
		}
		if !s.canWrite(u, n) {
			errJSON(c, 403, "无权移动 "+n.Name)
			return
		}
		// 不能把文件夹移进自己的子树
		if n.IsDir && targetID != nil && s.isDescendant(*targetID, n.ID) {
			errJSON(c, 400, "不能把文件夹移动到它自己内部")
			return
		}
		s.db.Model(n).Updates(map[string]any{
			"parent_id": targetID,
			"name":      s.uniqueName(targetID, n.Name),
		})
	}
	c.JSON(200, gin.H{"ok": true})
}

// handleDelete 软删除: 整个子树进回收站。
func (s *Server) handleDelete(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		IDs []uint `json:"ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 {
		errJSON(c, 400, "参数错误")
		return
	}
	now := time.Now()
	for _, id := range req.IDs {
		n, err := s.getNode(id)
		if err != nil {
			continue
		}
		if !s.canWrite(u, n) {
			errJSON(c, 403, "无权删除 "+n.Name)
			return
		}
		ids := s.subtreeIDs(n.ID)
		s.db.Model(&models.Node{}).Where("id IN ?", ids).
			Updates(map[string]any{"deleted": true, "deleted_at": now})
		s.db.Model(&models.Node{}).Where("id = ?", n.ID).Update("trash_root", true)
		// 删除节点上挂的分享链接
		s.db.Delete(&models.Share{}, "node_id IN ?", ids)
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) handlePerm(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		ID         uint   `json:"id"`
		Access     string `json:"access"`
		DailyLimit int    `json:"daily_limit"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, 400, "参数错误")
		return
	}
	switch req.Access {
	case "", "public", "login", "private":
	default:
		errJSON(c, 400, "无效的权限值")
		return
	}
	if req.DailyLimit < 0 {
		req.DailyLimit = 0
	}
	n, err := s.getNode(req.ID)
	if err != nil {
		errJSON(c, 404, "文件不存在")
		return
	}
	if !s.canWrite(u, n) {
		errJSON(c, 403, "无权修改权限")
		return
	}
	s.db.Model(n).Updates(map[string]any{
		"access":      req.Access,
		"daily_limit": req.DailyLimit,
	})
	c.JSON(200, gin.H{"ok": true})
}

// ---- 回收站 ----

func (s *Server) handleTrashList(c *gin.Context) {
	u := currentUser(c)
	cache := effCache{}
	var nodes []models.Node
	q := s.db.Where("deleted = ? AND trash_root = ?", true, true)
	if !u.IsAdmin {
		q = q.Where("owner_id = ?", u.ID)
	}
	q.Order("deleted_at DESC").Find(&nodes)
	views := []nodeView{}
	for _, n := range nodes {
		views = append(views, s.toView(cache, u, n))
	}
	c.JSON(200, gin.H{"nodes": views})
}

func (s *Server) handleTrashRestore(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		IDs []uint `json:"ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, 400, "参数错误")
		return
	}
	for _, id := range req.IDs {
		var n models.Node
		if err := s.db.First(&n, "id = ? AND deleted = ? AND trash_root = ?", id, true, true).Error; err != nil {
			continue
		}
		if !s.canWrite(u, &n) {
			errJSON(c, 403, "无权恢复 "+n.Name)
			return
		}
		ids := s.subtreeIDs(n.ID)
		updates := map[string]any{"deleted": false, "deleted_at": nil, "trash_root": false}
		s.db.Model(&models.Node{}).Where("id IN ?", ids).Updates(updates)
		// 原父目录已不存在(被彻底删除)则恢复到根目录
		if n.ParentID != nil {
			if _, err := s.getNode(*n.ParentID); err != nil {
				s.db.Model(&models.Node{}).Where("id = ?", n.ID).Update("parent_id", nil)
			}
		}
		s.db.Model(&models.Node{}).Where("id = ?", n.ID).
			Update("name", s.uniqueName(n.ParentID, n.Name))
	}
	c.JSON(200, gin.H{"ok": true})
}

// handleTrashPurge 彻底删除(清空存储后端里的数据)。ids 为空表示清空自己可见的整个回收站。
func (s *Server) handleTrashPurge(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		IDs []uint `json:"ids"`
	}
	c.ShouldBindJSON(&req)

	var roots []models.Node
	q := s.db.Where("deleted = ? AND trash_root = ?", true, true)
	if len(req.IDs) > 0 {
		q = q.Where("id IN ?", req.IDs)
	}
	if !u.IsAdmin {
		q = q.Where("owner_id = ?", u.ID)
	}
	q.Find(&roots)

	for _, root := range roots {
		if !s.canWrite(u, &root) {
			continue
		}
		ids := s.subtreeIDs(root.ID)
		var files []models.Node
		s.db.Where("id IN ? AND is_dir = ?", ids, false).Find(&files)
		for _, f := range files {
			if backend, ok := s.backends[f.StorageType]; ok {
				backend.Delete(f.StorageKey)
			}
		}
		s.db.Delete(&models.Node{}, "id IN ?", ids)
		s.db.Delete(&models.DailyDownload{}, "node_id IN ?", ids)
	}
	c.JSON(200, gin.H{"ok": true})
}
