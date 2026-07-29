package server

import (
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fileshare/internal/models"
)

// 分片上传: 大文件切成固定分片逐个 PUT, 全部到齐后 finish 合并写入目标存储。
// 分片临时保存在 dataDir/uploads/<sessionID>/<index>, 支持断点续传(status 查询已收分片)。

const chunkDefaultSize = 8 << 20 // 8MB
const uploadSessionTTL = 24 * time.Hour

func (s *Server) uploadTmpDir(id string) string {
	return filepath.Join(s.cfg.DataDir, "uploads", id)
}

func (s *Server) handleUploadInit(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		Parent  uint   `json:"parent"`
		Name    string `json:"name"`
		Size    int64  `json:"size"`
		Storage string `json:"storage"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Size < 0 || strings.TrimSpace(req.Name) == "" {
		errJSON(c, 400, "参数错误")
		return
	}
	var parentID *uint
	if req.Parent != 0 {
		p, err := s.getNode(req.Parent)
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
	if req.Storage == "" {
		req.Storage = s.cfg.DefaultStorage
	}
	if _, ok := s.backends[req.Storage]; !ok {
		errJSON(c, 400, "存储后端不可用: "+req.Storage)
		return
	}
	if maxUp := s.cfg.MaxUploadBytes(); maxUp > 0 && req.Size > maxUp {
		errJSON(c, 413, "文件超过单文件大小上限")
		return
	}
	if maxSt := s.cfg.MaxStorageBytes(); maxSt > 0 && s.usedBytes()+req.Size > maxSt {
		errJSON(c, 507, "存储空间已满, 无法继续上传")
		return
	}
	chunks := int((req.Size + chunkDefaultSize - 1) / chunkDefaultSize)
	if chunks == 0 {
		chunks = 1
	}
	sess := models.UploadSession{
		ID: randToken(16), UserID: u.ID, ParentID: parentID,
		Name: sanitizeName(filepath.Base(req.Name)), Size: req.Size,
		Storage: req.Storage, ChunkSize: chunkDefaultSize, Chunks: chunks,
	}
	if err := os.MkdirAll(s.uploadTmpDir(sess.ID), 0o755); err != nil {
		errJSON(c, 500, "创建临时目录失败")
		return
	}
	s.db.Create(&sess)
	c.JSON(200, gin.H{"upload_id": sess.ID, "chunk_size": sess.ChunkSize, "chunks": sess.Chunks})
}

func (s *Server) loadUploadSession(c *gin.Context, id string) *models.UploadSession {
	u := currentUser(c)
	var sess models.UploadSession
	if err := s.db.First(&sess, "id = ?", id).Error; err != nil {
		errJSON(c, 404, "上传会话不存在或已过期")
		return nil
	}
	if sess.UserID != u.ID {
		errJSON(c, 403, "不是你的上传会话")
		return nil
	}
	return &sess
}

// handleUploadChunk 接收单个分片: PUT /api/upload/chunk?id=xx&index=0, body 为分片内容。
func (s *Server) handleUploadChunk(c *gin.Context) {
	sess := s.loadUploadSession(c, c.Query("id"))
	if sess == nil {
		return
	}
	index := int(parseUint(c.Query("index")))
	if index < 0 || index >= sess.Chunks {
		errJSON(c, 400, "分片序号越界")
		return
	}
	// 校验分片大小: 末片可以短, 其余必须等于 chunk_size
	want := sess.ChunkSize
	if index == sess.Chunks-1 {
		want = sess.Size - int64(sess.Chunks-1)*sess.ChunkSize
	}
	if c.Request.ContentLength >= 0 && c.Request.ContentLength != want {
		errJSON(c, 400, fmt.Sprintf("分片大小不符: 期望 %d", want))
		return
	}
	dst := filepath.Join(s.uploadTmpDir(sess.ID), fmt.Sprintf("%06d", index))
	f, err := os.Create(dst + ".part")
	if err != nil {
		errJSON(c, 500, "写入分片失败")
		return
	}
	n, err := io.Copy(f, io.LimitReader(c.Request.Body, want+1))
	f.Close()
	if err != nil || n != want {
		os.Remove(dst + ".part")
		errJSON(c, 400, "分片内容不完整")
		return
	}
	os.Rename(dst+".part", dst)
	s.db.Model(sess).UpdateColumn("updated_at", time.Now())
	c.JSON(200, gin.H{"ok": true})
}

// handleUploadStatus 返回已收到的分片序号, 前端据此断点续传。
func (s *Server) handleUploadStatus(c *gin.Context) {
	sess := s.loadUploadSession(c, c.Query("id"))
	if sess == nil {
		return
	}
	have := []int{}
	entries, _ := os.ReadDir(s.uploadTmpDir(sess.ID))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") {
			continue
		}
		var idx int
		if _, err := fmt.Sscanf(e.Name(), "%d", &idx); err == nil {
			have = append(have, idx)
		}
	}
	c.JSON(200, gin.H{"received": have, "chunks": sess.Chunks, "chunk_size": sess.ChunkSize})
}

func (s *Server) handleUploadFinish(c *gin.Context) {
	var req struct {
		ID string `json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, 400, "参数错误")
		return
	}
	u := currentUser(c)
	sess := s.loadUploadSession(c, req.ID)
	if sess == nil {
		return
	}
	dir := s.uploadTmpDir(sess.ID)
	// 逐片校验并汇总大小
	var total int64
	paths := make([]string, sess.Chunks)
	for i := 0; i < sess.Chunks; i++ {
		p := filepath.Join(dir, fmt.Sprintf("%06d", i))
		st, err := os.Stat(p)
		if err != nil {
			errJSON(c, 400, fmt.Sprintf("缺少分片 %d, 无法合并", i))
			return
		}
		total += st.Size()
		paths[i] = p
	}
	if total != sess.Size {
		errJSON(c, 400, "分片总大小与声明不符")
		return
	}
	// 再查一次容量(其他上传可能已占用空间)
	if maxSt := s.cfg.MaxStorageBytes(); maxSt > 0 && s.usedBytes()+sess.Size > maxSt {
		errJSON(c, 507, "存储空间已满")
		return
	}
	backend := s.backends[sess.Storage]
	if backend == nil {
		errJSON(c, 400, "存储后端不可用")
		return
	}
	readers := make([]io.Reader, 0, len(paths))
	files := make([]*os.File, 0, len(paths))
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			errJSON(c, 500, "读取分片失败")
			return
		}
		files = append(files, f)
		readers = append(readers, f)
	}
	key := randToken(16)
	if err := backend.Put(key, io.MultiReader(readers...), sess.Size); err != nil {
		errJSON(c, 500, "保存文件失败: "+err.Error())
		return
	}
	mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(sess.Name)))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	node := models.Node{
		ParentID: sess.ParentID, Name: s.uniqueName(sess.ParentID, sess.Name),
		IsDir: false, Size: sess.Size, MimeType: mimeType,
		StorageType: sess.Storage, StorageKey: key, OwnerID: u.ID,
	}
	if err := s.db.Create(&node).Error; err != nil {
		backend.Delete(key) // 入库失败, 回收已写入的 blob, 避免孤儿数据
		errJSON(c, 500, "保存文件记录失败")
		return
	}
	os.RemoveAll(dir)
	s.db.Delete(sess)
	s.audit(c, "upload", fmt.Sprintf("分片上传 %s (%s)", node.Name, fmtBytes(node.Size)))
	c.JSON(200, gin.H{"node": s.toView(effCache{}, u, node)})
}

// cleanupUploadSessions 清理超时的分片上传会话与临时目录。
func (s *Server) cleanupUploadSessions() {
	var stale []models.UploadSession
	s.db.Where("updated_at < ?", time.Now().Add(-uploadSessionTTL)).Find(&stale)
	for _, sess := range stale {
		os.RemoveAll(s.uploadTmpDir(sess.ID))
		s.db.Delete(&sess)
	}
}

func fmtBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
