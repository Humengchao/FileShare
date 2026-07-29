package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"mime"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fileshare/internal/models"
)

// API 令牌: 形如 fst_<40hex>, 服务端只存 SHA-256。
// 用法: curl -H "Authorization: Bearer fst_xxx" -T 本地文件 "https://站点/api/put?path=备份/db.tar.gz"

func hashToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

// tokenUser 用 Bearer 令牌找用户, 找不到返回 nil。
func (s *Server) tokenUser(c *gin.Context) *models.User {
	h := c.GetHeader("Authorization")
	if !strings.HasPrefix(h, "Bearer fst_") {
		return nil
	}
	raw := strings.TrimPrefix(h, "Bearer ")
	var t models.ApiToken
	if err := s.db.First(&t, "token_hash = ?", hashToken(raw)).Error; err != nil {
		return nil
	}
	var u models.User
	if err := s.db.First(&u, t.UserID).Error; err != nil {
		return nil
	}
	now := time.Now()
	s.db.Model(&t).UpdateColumn("last_used_at", &now)
	return &u
}

func (s *Server) handleTokenList(c *gin.Context) {
	u := currentUser(c)
	var tokens []models.ApiToken
	s.db.Where("user_id = ?", u.ID).Order("id DESC").Find(&tokens)
	c.JSON(200, gin.H{"tokens": tokens})
}

func (s *Server) handleTokenCreate(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, 400, "参数错误")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "未命名令牌"
	}
	if len(name) > 60 {
		name = name[:60]
	}
	var count int64
	s.db.Model(&models.ApiToken{}).Where("user_id = ?", u.ID).Count(&count)
	if count >= 20 {
		errJSON(c, 400, "令牌数量已达上限(20)")
		return
	}
	raw := "fst_" + randToken(20)
	t := models.ApiToken{UserID: u.ID, Name: name, TokenHash: hashToken(raw)}
	s.db.Create(&t)
	s.audit(c, "token", "创建 API 令牌 "+name)
	// 明文只在此返回一次
	c.JSON(200, gin.H{"token": raw, "info": t})
}

func (s *Server) handleTokenDelete(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		ID uint `json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, 400, "参数错误")
		return
	}
	s.db.Delete(&models.ApiToken{}, "id = ? AND user_id = ?", req.ID, u.ID)
	s.audit(c, "token", "删除 API 令牌")
	c.JSON(200, gin.H{"ok": true})
}

// handlePut 脚本直传: PUT /api/put?path=a/b/c.txt[&storage=local]
// 逐级自动建目录; 同名文件存在且有权限则覆盖内容, 否则新建。
func (s *Server) handlePut(c *gin.Context) {
	u := currentUser(c)
	rawPath := strings.Trim(c.Query("path"), "/ ")
	if rawPath == "" {
		errJSON(c, 400, "缺少 path 参数, 例: /api/put?path=备份/db.tar.gz")
		return
	}
	segs := strings.Split(rawPath, "/")
	if len(segs) > 32 {
		errJSON(c, 400, "路径层级过深")
		return
	}
	fileName := sanitizeName(segs[len(segs)-1])
	dirSegs := segs[:len(segs)-1]

	storageType := c.Query("storage")
	if storageType == "" {
		storageType = s.defaultStorage()
	}
	backend, ok := s.backend(storageType)
	if !ok {
		errJSON(c, 400, "存储后端不可用: "+storageType)
		return
	}

	size := c.Request.ContentLength
	if size < 0 {
		errJSON(c, 411, "需要 Content-Length")
		return
	}
	if maxUp := s.cfg.MaxUploadBytes(); maxUp > 0 && size > maxUp {
		errJSON(c, 413, "文件超过单文件大小上限")
		return
	}
	// 逐级找/建目录
	var parentID *uint
	for _, seg := range dirSegs {
		name := sanitizeName(seg)
		var dir models.Node
		q := s.db.Where("deleted = ? AND is_dir = ? AND name = ?", false, true, name)
		if parentID == nil {
			q = q.Where("parent_id IS NULL")
		} else {
			q = q.Where("parent_id = ?", *parentID)
		}
		if err := q.First(&dir).Error; err != nil {
			dir = models.Node{ParentID: parentID, Name: name, IsDir: true, OwnerID: u.ID}
			s.db.Create(&dir)
		} else if !s.canWrite(u, &dir) {
			errJSON(c, 403, "无权写入目录 "+name)
			return
		}
		parentID = &dir.ID
	}

	// 同名文件且可写 → 覆盖(换 blob); 否则新建(自动改名)。
	// 覆盖本地文件时只计算体积增量，避免配额已满时无法原大小更新。
	var existing models.Node
	q := s.db.Where("deleted = ? AND is_dir = ? AND name = ?", false, false, fileName)
	if parentID == nil {
		q = q.Where("parent_id IS NULL")
	} else {
		q = q.Where("parent_id = ?", *parentID)
	}
	replace := q.First(&existing).Error == nil && s.canWrite(u, &existing)
	additional := size
	if storageType != "local" {
		additional = 0
	} else if replace && existing.StorageType == "local" {
		additional = size - existing.Size
	}
	if s.localCapacityExceeded(storageType, additional) {
		errJSON(c, 507, "本地磁盘空间已满")
		return
	}

	key := randToken(16)
	if err := backend.Put(key, c.Request.Body, size); err != nil {
		errJSON(c, 500, "保存失败: "+err.Error())
		return
	}
	mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(fileName)))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	if replace {
		oldBackend, oldKey := existing.StorageType, existing.StorageKey
		s.db.Model(&existing).Updates(map[string]any{
			"storage_key": key, "storage_type": storageType,
			"size": size, "mime_type": mimeType,
		})
		if b, ok := s.backend(oldBackend); ok {
			b.Delete(oldKey)
		}
		s.removeThumb(existing.ID)
		s.audit(c, "upload", fmt.Sprintf("API 覆盖上传 %s (%s)", rawPath, fmtBytes(size)))
		c.JSON(200, gin.H{"node": s.toView(effCache{}, u, existing), "replaced": true})
		return
	}
	node := models.Node{
		ParentID: parentID, Name: s.uniqueName(parentID, fileName),
		IsDir: false, Size: size, MimeType: mimeType,
		StorageType: storageType, StorageKey: key, OwnerID: u.ID,
	}
	s.db.Create(&node)
	s.audit(c, "upload", fmt.Sprintf("API 上传 %s (%s)", rawPath, fmtBytes(size)))
	c.JSON(200, gin.H{"node": s.toView(effCache{}, u, node)})
}
