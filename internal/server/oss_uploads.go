package server

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fileshare/internal/models"
	"fileshare/internal/storage"
)

const (
	directUploadURLTTL     = 5 * time.Minute
	directUploadSessionTTL = 2 * time.Hour
	directUploadPending    = "pending"
	directUploadFinishing  = "finishing"
)

// handleOSSDirectUploadInit 为管理员签发一次性、单对象 OSS PUT 地址。
// AccessKey 不会离开服务端；签名同时绑定 Content-Type，前端必须按响应 headers 上传。
func (s *Server) handleOSSDirectUploadInit(c *gin.Context) {
	u := currentUser(c)
	if u == nil || !u.IsAdmin {
		errJSON(c, http.StatusForbidden, "需要管理员权限")
		return
	}
	var req struct {
		Parent uint   `json:"parent"`
		Name   string `json:"name"`
		Size   int64  `json:"size"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Size < 0 || strings.TrimSpace(req.Name) == "" {
		errJSON(c, http.StatusBadRequest, "参数错误")
		return
	}

	var parentID *uint
	if req.Parent != 0 {
		p, err := s.getNode(req.Parent)
		if err != nil || !p.IsDir {
			errJSON(c, http.StatusNotFound, "目标文件夹不存在")
			return
		}
		if !s.canWrite(u, p) {
			errJSON(c, http.StatusForbidden, "无权上传到此文件夹")
			return
		}
		parentID = &p.ID
	}
	if maxUp := s.cfg.MaxUploadBytes(); maxUp > 0 && req.Size > maxUp {
		errJSON(c, http.StatusRequestEntityTooLarge, "文件超过单文件大小上限")
		return
	}

	backend, ok := s.backend("oss")
	if !ok {
		errJSON(c, http.StatusBadRequest, "OSS 存储后端不可用")
		return
	}
	direct, ok := backend.(storage.DirectUploader)
	if !ok {
		errJSON(c, http.StatusBadRequest, "当前 OSS 后端不支持浏览器直传")
		return
	}

	name := sanitizeName(filepath.Base(req.Name))
	contentType := mimeByName(name)
	sess := models.DirectUploadSession{
		ID: randToken(16), UserID: u.ID, ParentID: parentID,
		Name: name, Size: req.Size, MimeType: contentType,
		StorageKey: randToken(16), Status: directUploadPending,
		ExpiresAt: time.Now().Add(directUploadSessionTTL),
	}
	if err := s.db.Create(&sess).Error; err != nil {
		errJSON(c, http.StatusInternalServerError, "创建直传会话失败")
		return
	}
	signedURL, err := direct.SignPut(sess.StorageKey, contentType, directUploadURLTTL)
	if err != nil {
		s.db.Delete(&sess)
		errJSON(c, http.StatusInternalServerError, "创建 OSS 上传地址失败: "+err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"upload_id":  sess.ID,
		"upload_url": signedURL,
		"headers": gin.H{
			"Content-Type": contentType,
		},
		"expires_in": int(directUploadURLTTL / time.Second),
	})
}

// handleOSSDirectUploadFinish 原子认领会话，HEAD 校验 OSS 实际大小后才写入文件树。
func (s *Server) handleOSSDirectUploadFinish(c *gin.Context) {
	u := currentUser(c)
	if u == nil || !u.IsAdmin {
		errJSON(c, http.StatusForbidden, "需要管理员权限")
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.ID == "" {
		errJSON(c, http.StatusBadRequest, "参数错误")
		return
	}

	var sess models.DirectUploadSession
	if err := s.db.First(&sess, "id = ? AND user_id = ?", req.ID, u.ID).Error; err != nil {
		errJSON(c, http.StatusNotFound, "直传会话不存在或已完成")
		return
	}
	if time.Now().After(sess.ExpiresAt) {
		s.discardDirectUpload(&sess)
		errJSON(c, http.StatusGone, "直传会话已过期")
		return
	}
	claimed := s.db.Model(&models.DirectUploadSession{}).
		Where("id = ? AND user_id = ? AND status = ? AND expires_at > ?",
			sess.ID, u.ID, directUploadPending, time.Now()).
		Update("status", directUploadFinishing)
	if claimed.Error != nil {
		errJSON(c, http.StatusInternalServerError, "认领直传会话失败")
		return
	}
	if claimed.RowsAffected != 1 {
		errJSON(c, http.StatusConflict, "直传会话正在完成或已完成")
		return
	}

	backend, ok := s.backend("oss")
	if !ok {
		s.resetDirectUpload(&sess)
		errJSON(c, http.StatusBadRequest, "OSS 存储后端不可用")
		return
	}
	direct, ok := backend.(storage.DirectUploader)
	if !ok {
		s.resetDirectUpload(&sess)
		errJSON(c, http.StatusBadRequest, "当前 OSS 后端不支持浏览器直传")
		return
	}
	info, err := direct.Stat(sess.StorageKey)
	if err != nil {
		s.resetDirectUpload(&sess)
		errJSON(c, http.StatusBadGateway, "无法确认 OSS 上传结果，请重试: "+err.Error())
		return
	}
	if info.Size != sess.Size {
		s.discardDirectUpload(&sess)
		errJSON(c, http.StatusBadRequest,
			fmt.Sprintf("OSS 对象大小不符: 期望 %d，实际 %d", sess.Size, info.Size))
		return
	}

	node := models.Node{
		ParentID: sess.ParentID, Name: s.uniqueName(sess.ParentID, sess.Name),
		IsDir: false, Size: sess.Size, MimeType: sess.MimeType,
		StorageType: "oss", StorageKey: sess.StorageKey, OwnerID: u.ID,
	}
	tx := s.db.Begin()
	if err := tx.Create(&node).Error; err == nil {
		err = tx.Delete(&models.DirectUploadSession{}, "id = ?", sess.ID).Error
	}
	if err == nil {
		err = tx.Commit().Error
	} else {
		tx.Rollback()
	}
	if err != nil {
		s.discardDirectUpload(&sess)
		errJSON(c, http.StatusInternalServerError, "保存文件记录失败")
		return
	}

	s.audit(c, "upload", fmt.Sprintf("管理员 OSS 直传 %s (%s)", node.Name, fmtBytes(node.Size)))
	c.JSON(http.StatusOK, gin.H{"node": s.toView(effCache{}, u, node)})
}

func (s *Server) resetDirectUpload(sess *models.DirectUploadSession) {
	s.db.Model(&models.DirectUploadSession{}).
		Where("id = ? AND status = ?", sess.ID, directUploadFinishing).
		Update("status", directUploadPending)
}

func (s *Server) discardDirectUpload(sess *models.DirectUploadSession) {
	if backend, ok := s.backend("oss"); ok {
		_ = backend.Delete(sess.StorageKey)
	}
	s.db.Delete(&models.DirectUploadSession{}, "id = ?", sess.ID)
}

func (s *Server) cleanupDirectUploadSessions() {
	var stale []models.DirectUploadSession
	s.db.Where("expires_at < ?", time.Now()).Find(&stale)
	for i := range stale {
		s.discardDirectUpload(&stale[i])
	}
}
