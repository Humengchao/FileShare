package server

import (
	"fmt"
	"io"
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
	"fileshare/internal/storage"
)

// nodeView 是返回给前端的节点信息, 附带计算出的有效权限等。
type nodeView struct {
	models.Node
	EffAccess          string `json:"eff_access"`
	TodayDL            int    `json:"today_dl"`
	CanWrite           bool   `json:"can_write"`
	OSSDirectLimit     *int   `json:"oss_direct_limit,omitempty"`
	OSSDirectDownloads *int64 `json:"oss_direct_downloads,omitempty"`
}

func (s *Server) toView(cache effCache, u *models.User, n models.Node) nodeView {
	today := 0
	if !n.IsDir && n.DailyLimit > 0 {
		today = s.todayDownloads(n.ID)
	}
	v := nodeView{
		Node:      n,
		EffAccess: s.effAccess(cache, &n),
		TodayDL:   today,
		CanWrite:  s.canWrite(u, &n),
	}
	if u != nil && u.IsAdmin && !n.IsDir && n.StorageType == "oss" {
		v.OSSDirectLimit = &n.OSSDirectLimit
		v.OSSDirectDownloads = &n.OSSDirectDownloads
	}
	return v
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
	dirEff := s.defaultAccess()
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
	// lower() 两侧转小写, 保证 SQLite 与 PostgreSQL 行为一致(不区分大小写)
	s.db.Where("deleted = ? AND LOWER(name) LIKE ?", false, "%"+strings.ToLower(kw)+"%").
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
		if !s.canWrite(u, p) {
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
		if !s.canWrite(u, p) {
			errJSON(c, 403, "无权上传到此文件夹")
			return
		}
		parentID = &p.ID
	}

	storageType := c.PostForm("storage")
	if storageType == "" {
		storageType = s.defaultStorage()
	}
	backend, ok := s.backend(storageType)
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
	cache := effCache{}
	created := []nodeView{}
	for _, fh := range files {
		if maxUpload > 0 && fh.Size > maxUpload {
			errJSON(c, 413, fmt.Sprintf("文件 %s 超过单文件大小上限", fh.Filename))
			return
		}
		if s.localCapacityExceeded(storageType, fh.Size) {
			errJSON(c, 507, "本地磁盘空间已满, 无法继续上传")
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
		node := models.Node{
			ParentID: parentID, Name: s.uniqueName(parentID, name),
			IsDir: false, Size: fh.Size, MimeType: mimeByName(name),
			StorageType: storageType, StorageKey: key, OwnerID: u.ID,
		}
		s.db.Create(&node)
		created = append(created, s.toView(cache, u, node))
	}
	if len(created) > 0 {
		s.audit(c, "upload", fmt.Sprintf("上传 %d 个文件到 %s", len(created), uploadDirLabel(c, s, parentID)))
	}
	c.JSON(200, gin.H{"nodes": created})
}

// mimeByName 按扩展名推断 MIME。
func mimeByName(name string) string {
	m := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	if m == "" {
		return "application/octet-stream"
	}
	return m
}

func uploadDirLabel(_ *gin.Context, s *Server, parentID *uint) string {
	if parentID == nil {
		return "根目录"
	}
	if n, err := s.getNode(*parentID); err == nil {
		return n.Name
	}
	return "?"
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
	s.touchRecent(u, n.ID)
	if c.Query("inline") != "1" {
		s.audit(c, "download", "下载 "+n.Name)
	}
	s.serveNode(c, n, c.Query("inline") == "1")
}

// serveNode 把文件送达浏览器:
//   - 本地文件由 net/http 直接发送;
//   - OSS 默认由 FileShare 中转;
//   - 管理员可直连 OSS;
//   - 匿名用户仅在该文件还有 OSS 直连额度时获得短时签名地址。
func (s *Server) serveNode(c *gin.Context, n *models.Node, inline bool) {
	backend, ok := s.backend(n.StorageType)
	if !ok {
		errJSON(c, 500, "该文件的存储后端未启用: "+n.StorageType)
		return
	}
	if n.StorageType == "oss" {
		u := currentUser(c)
		mayDirect := (u != nil && u.IsAdmin) || (u == nil && n.OSSDirectLimit > 0)
		if mayDirect {
			served, err := backend.Serve(n.StorageKey, n.Name, inline)
			if err == nil && served.RedirectURL != "" && s.reserveOSSDirect(u, n) {
				c.Header("Cache-Control", "private, no-store")
				c.Redirect(http.StatusFound, served.RedirectURL)
				return
			}
		}
		s.proxyStoredFile(c, backend, n, inline)
		return
	}

	served, err := backend.Serve(n.StorageKey, n.Name, inline)
	if err != nil {
		errJSON(c, 500, "读取文件失败: "+err.Error())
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

// reserveOSSDirect 原子地预留一次 OSS 直连额度。登录管理员不消耗匿名额度。
func (s *Server) reserveOSSDirect(u *models.User, n *models.Node) bool {
	if u != nil {
		return u.IsAdmin
	}
	if n.OSSDirectLimit <= 0 {
		return false
	}
	res := s.db.Model(&models.Node{}).
		Where("id = ? AND oss_direct_limit > 0 AND oss_direct_downloads < oss_direct_limit", n.ID).
		UpdateColumn("oss_direct_downloads", gorm.Expr("oss_direct_downloads + 1"))
	if res.Error == nil && res.RowsAffected == 1 {
		n.OSSDirectDownloads++
		return true
	}
	return false
}

// proxyStoredFile 从存储后端读取内容并由 FileShare 转发，支持单段 bytes Range。
func (s *Server) proxyStoredFile(c *gin.Context, backend storage.Backend, n *models.Node, inline bool) {
	start, end, partial, err := parseByteRange(c.GetHeader("Range"), n.Size)
	if err != nil {
		c.Header("Content-Range", fmt.Sprintf("bytes */%d", n.Size))
		c.Status(http.StatusRequestedRangeNotSatisfiable)
		return
	}

	var rc io.ReadCloser
	if partial {
		ranged, ok := backend.(storage.RangeGetter)
		if !ok {
			errJSON(c, 500, "存储后端不支持 Range 中转")
			return
		}
		rc, err = ranged.GetRange(n.StorageKey, start, end)
	} else {
		rc, err = backend.Get(n.StorageKey)
	}
	if err != nil {
		errJSON(c, 502, "从存储后端读取文件失败: "+err.Error())
		return
	}
	defer rc.Close()

	disposition := "attachment"
	if inline {
		disposition = "inline"
	}
	c.Header("Content-Disposition", fmt.Sprintf(`%s; filename*=UTF-8''%s`, disposition, url.PathEscape(n.Name)))
	c.Header("Content-Type", n.MimeType)
	c.Header("Accept-Ranges", "bytes")
	c.Header("X-Content-Type-Options", "nosniff")
	length := n.Size
	status := http.StatusOK
	if partial {
		length = end - start + 1
		status = http.StatusPartialContent
		c.Header("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, n.Size))
	}
	c.Header("Content-Length", strconv.FormatInt(length, 10))
	c.Status(status)
	_, _ = io.CopyN(c.Writer, rc, length)
}

func parseByteRange(header string, size int64) (start, end int64, partial bool, err error) {
	if header == "" {
		return 0, size - 1, false, nil
	}
	if size <= 0 || !strings.HasPrefix(header, "bytes=") || strings.Contains(header, ",") {
		return 0, 0, false, fmt.Errorf("无效 Range")
	}
	parts := strings.SplitN(strings.TrimPrefix(header, "bytes="), "-", 2)
	if len(parts) != 2 || (parts[0] == "" && parts[1] == "") {
		return 0, 0, false, fmt.Errorf("无效 Range")
	}
	if parts[0] == "" {
		suffix, e := strconv.ParseInt(parts[1], 10, 64)
		if e != nil || suffix <= 0 {
			return 0, 0, false, fmt.Errorf("无效 Range")
		}
		if suffix > size {
			suffix = size
		}
		return size - suffix, size - 1, true, nil
	}
	start, err = strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false, fmt.Errorf("无效 Range")
	}
	end = size - 1
	if parts[1] != "" {
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil || end < start {
			return 0, 0, false, fmt.Errorf("无效 Range")
		}
		if end >= size {
			end = size - 1
		}
	}
	return start, end, true, nil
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
		if !s.canWrite(u, t) {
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
		s.audit(c, "delete", "删除 "+n.Name)
	}
	c.JSON(200, gin.H{"ok": true})
}

// handleCopy 复制文件/文件夹到目标目录(内容也复制一份, 与原文件互不影响)。
func (s *Server) handleCopy(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		IDs    []uint `json:"ids"`
		Target uint   `json:"target"`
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
		if !s.canWrite(u, t) {
			errJSON(c, 403, "无权复制到该文件夹")
			return
		}
		targetID = &t.ID
	}
	// 预计算体积做容量检查
	var localSize int64
	for _, id := range req.IDs {
		n, err := s.getNode(id)
		if err != nil {
			continue
		}
		if !s.canRead(u, n) {
			errJSON(c, 403, "无权复制 "+n.Name)
			return
		}
		if n.IsDir && targetID != nil && s.isDescendant(*targetID, n.ID) {
			errJSON(c, 400, "不能把文件夹复制到它自己内部")
			return
		}
		ids := s.subtreeIDs(n.ID)
		var sz int64
		s.db.Model(&models.Node{}).Where("id IN ? AND is_dir = ? AND storage_type = ?", ids, false, "local").
			Select("COALESCE(SUM(size),0)").Scan(&sz)
		localSize += sz
	}
	if s.localCapacityExceeded("local", localSize) {
		errJSON(c, 507, "本地磁盘空间不足, 无法复制")
		return
	}

	// 逐节点校验读权限: 防止通过复制可读的父文件夹, 把其中他人设为私有的子文件顺带复制出来(IDOR)。
	cache := effCache{}
	var copyNode func(src *models.Node, destParent *uint) error
	copyNode = func(src *models.Node, destParent *uint) error {
		dup := models.Node{
			ParentID: destParent, Name: s.uniqueName(destParent, src.Name),
			IsDir: src.IsDir, Size: src.Size, MimeType: src.MimeType,
			StorageType: src.StorageType, OwnerID: u.ID,
			Access: src.Access, DailyLimit: src.DailyLimit, OSSDirectLimit: src.OSSDirectLimit,
		}
		if !src.IsDir {
			backend, ok := s.backend(src.StorageType)
			if !ok {
				return fmt.Errorf("存储后端未启用")
			}
			rc, err := backend.Get(src.StorageKey)
			if err != nil {
				return err
			}
			newKey := randToken(16)
			err = backend.Put(newKey, rc, src.Size)
			rc.Close()
			if err != nil {
				return err
			}
			dup.StorageKey = newKey
		}
		if err := s.db.Create(&dup).Error; err != nil {
			return err
		}
		if src.IsDir {
			var children []models.Node
			s.db.Where("deleted = ? AND parent_id = ?", false, src.ID).Find(&children)
			for i := range children {
				if !s.canReadCached(cache, u, &children[i]) {
					continue // 跳过无权读取的子节点, 不予复制
				}
				if err := copyNode(&children[i], &dup.ID); err != nil {
					return err
				}
			}
		}
		return nil
	}
	copied := 0
	for _, id := range req.IDs {
		n, err := s.getNode(id)
		if err != nil {
			continue
		}
		if err := copyNode(n, targetID); err != nil {
			errJSON(c, 500, "复制失败: "+err.Error())
			return
		}
		copied++
	}
	s.audit(c, "copy", fmt.Sprintf("复制 %d 项", copied))
	c.JSON(200, gin.H{"ok": true, "copied": copied})
}

func (s *Server) handlePerm(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		ID             uint   `json:"id"`
		Access         string `json:"access"`
		DailyLimit     int    `json:"daily_limit"`
		OSSDirectLimit *int   `json:"oss_direct_limit"`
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
	updates := map[string]any{
		"access":      req.Access,
		"daily_limit": req.DailyLimit,
	}
	if req.OSSDirectLimit != nil {
		if !u.IsAdmin {
			errJSON(c, 403, "只有管理员可修改 OSS 匿名直连额度")
			return
		}
		if n.IsDir || n.StorageType != "oss" {
			errJSON(c, 400, "只能为 OSS 文件设置匿名直连额度")
			return
		}
		if *req.OSSDirectLimit < 0 {
			*req.OSSDirectLimit = 0
		}
		updates["oss_direct_limit"] = *req.OSSDirectLimit
	}
	s.db.Model(n).Updates(updates)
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
		// 原父目录已不存在(被彻底删除)则恢复到根目录; 重名检测须用恢复后的真实父级
		effParent := n.ParentID
		if n.ParentID != nil {
			if _, err := s.getNode(*n.ParentID); err != nil {
				s.db.Model(&models.Node{}).Where("id = ?", n.ID).Update("parent_id", nil)
				effParent = nil
			}
		}
		s.db.Model(&models.Node{}).Where("id = ?", n.ID).
			Update("name", s.uniqueName(effParent, n.Name))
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
		s.purgeSubtree(&root)
	}
	s.audit(c, "purge", fmt.Sprintf("彻底删除 %d 项", len(roots)))
	c.JSON(200, gin.H{"ok": true})
}

// purgeSubtree 彻底删除一棵回收站子树: 清空 blob、缩略图与全部关联记录。
func (s *Server) purgeSubtree(root *models.Node) {
	ids := s.subtreeIDs(root.ID)
	var files []models.Node
	s.db.Where("id IN ? AND is_dir = ?", ids, false).Find(&files)
	for _, f := range files {
		if backend, ok := s.backend(f.StorageType); ok {
			backend.Delete(f.StorageKey)
		}
		s.removeThumb(f.ID)
	}
	s.db.Delete(&models.Node{}, "id IN ?", ids)
	s.db.Delete(&models.DailyDownload{}, "node_id IN ?", ids)
	s.db.Delete(&models.Favorite{}, "node_id IN ?", ids)
	s.db.Delete(&models.Recent{}, "node_id IN ?", ids)
}
