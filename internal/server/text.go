package server

import (
	"bytes"
	"io"
	"mime"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"fileshare/internal/models"
)

// 在线文本: 小于 2MB 的文本类文件支持直接读取与在线编辑保存。

const textSizeLimit = 2 << 20

func isTextLike(n *models.Node) bool {
	m := n.MimeType
	if strings.HasPrefix(m, "text/") || strings.Contains(m, "json") ||
		strings.Contains(m, "xml") || strings.Contains(m, "javascript") ||
		strings.Contains(m, "yaml") {
		return true
	}
	ext := strings.ToLower(filepath.Ext(n.Name))
	switch ext {
	case ".md", ".txt", ".go", ".py", ".js", ".ts", ".java", ".c", ".cpp", ".h", ".rs",
		".rb", ".php", ".sh", ".css", ".html", ".vue", ".jsx", ".tsx", ".sql", ".yaml",
		".yml", ".toml", ".ini", ".conf", ".log", ".csv", ".env", ".gitignore", ".dockerfile":
		return true
	}
	return false
}

func (s *Server) handleTextGet(c *gin.Context) {
	u := currentUser(c)
	n, err := s.getNode(parseUint(c.Param("id")))
	if err != nil || n.IsDir {
		errJSON(c, 404, "文件不存在")
		return
	}
	if !s.canRead(u, n) {
		errJSON(c, 403, "无权查看")
		return
	}
	if !isTextLike(n) || n.Size > textSizeLimit {
		errJSON(c, 415, "该文件不支持文本读取")
		return
	}
	backend, ok := s.backends[n.StorageType]
	if !ok {
		errJSON(c, 500, "存储后端未启用")
		return
	}
	rc, err := backend.Get(n.StorageKey)
	if err != nil {
		errJSON(c, 500, "读取失败")
		return
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, textSizeLimit+1))
	if err != nil || int64(len(data)) > textSizeLimit {
		errJSON(c, 500, "读取失败")
		return
	}
	s.touchRecent(u, n.ID)
	c.JSON(200, gin.H{"content": string(data), "name": n.Name, "can_write": s.canWrite(u, n)})
}

func (s *Server) handleTextSave(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Content) > textSizeLimit {
		errJSON(c, 400, "内容过大或参数错误(上限 2MB)")
		return
	}
	n, err := s.getNode(parseUint(c.Param("id")))
	if err != nil || n.IsDir {
		errJSON(c, 404, "文件不存在")
		return
	}
	if !s.canWrite(u, n) {
		errJSON(c, 403, "无权编辑")
		return
	}
	if !isTextLike(n) {
		errJSON(c, 415, "该文件不支持在线编辑")
		return
	}
	backend, ok := s.backends[n.StorageType]
	if !ok {
		errJSON(c, 500, "存储后端未启用")
		return
	}
	data := []byte(req.Content)
	// 容量检查: 只需覆盖增量
	if maxSt := s.cfg.MaxStorageBytes(); maxSt > 0 && s.usedBytes()-n.Size+int64(len(data)) > maxSt {
		errJSON(c, 507, "存储空间已满")
		return
	}
	newKey := randToken(16)
	if err := backend.Put(newKey, bytes.NewReader(data), int64(len(data))); err != nil {
		errJSON(c, 500, "保存失败: "+err.Error())
		return
	}
	oldKey := n.StorageKey
	s.db.Model(n).Updates(map[string]any{"storage_key": newKey, "size": int64(len(data))})
	backend.Delete(oldKey)
	s.audit(c, "edit", "在线编辑 "+n.Name)
	c.JSON(200, gin.H{"ok": true, "size": len(data)})
}

func (s *Server) handleNewText(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		Parent uint   `json:"parent"`
		Name   string `json:"name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		errJSON(c, 400, "参数错误")
		return
	}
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
	name := sanitizeName(req.Name)
	if filepath.Ext(name) == "" {
		name += ".txt"
	}
	mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	if mimeType == "" {
		mimeType = "text/plain; charset=utf-8"
	}
	backend, ok := s.backends[s.cfg.DefaultStorage]
	storageType := s.cfg.DefaultStorage
	if !ok {
		backend, storageType = s.backends["local"], "local"
	}
	key := randToken(16)
	if err := backend.Put(key, bytes.NewReader(nil), 0); err != nil {
		errJSON(c, 500, "创建失败: "+err.Error())
		return
	}
	node := models.Node{
		ParentID: parentID, Name: s.uniqueName(parentID, name),
		IsDir: false, Size: 0, MimeType: mimeType,
		StorageType: storageType, StorageKey: key, OwnerID: u.ID,
	}
	s.db.Create(&node)
	c.JSON(200, gin.H{"node": s.toView(effCache{}, u, node)})
}
