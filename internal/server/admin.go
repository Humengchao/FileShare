package server

import (
	"strings"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"fileshare/internal/models"
)

func (s *Server) handleStats(c *gin.Context) {
	var fileCount, dirCount, trashCount int64
	s.db.Model(&models.Node{}).Where("is_dir = ? AND deleted = ?", false, false).Count(&fileCount)
	s.db.Model(&models.Node{}).Where("is_dir = ? AND deleted = ?", true, false).Count(&dirCount)
	s.db.Model(&models.Node{}).Where("deleted = ? AND trash_root = ?", true, true).Count(&trashCount)

	var top []models.Node
	s.db.Where("is_dir = ? AND deleted = ? AND downloads > 0", false, false).
		Order("downloads DESC").Limit(10).Find(&top)

	var totalDownloads int64
	s.db.Model(&models.Node{}).Where("is_dir = ?", false).
		Select("COALESCE(SUM(downloads),0)").Scan(&totalDownloads)

	var localBytes, ossBytes int64
	s.db.Model(&models.Node{}).Where("is_dir = ? AND storage_type = ?", false, "local").
		Select("COALESCE(SUM(size),0)").Scan(&localBytes)
	s.db.Model(&models.Node{}).Where("is_dir = ? AND storage_type = ?", false, "oss").
		Select("COALESCE(SUM(size),0)").Scan(&ossBytes)

	c.JSON(200, gin.H{
		"file_count":      fileCount,
		"dir_count":       dirCount,
		"trash_count":     trashCount,
		"used_bytes":      s.usedBytes(),
		"max_bytes":       s.cfg.MaxStorageBytes(),
		"local_bytes":     localBytes,
		"oss_bytes":       ossBytes,
		"total_downloads": totalDownloads,
		"top_downloads":   top,
	})
}

func (s *Server) handleUserList(c *gin.Context) {
	var users []models.User
	s.db.Order("id ASC").Find(&users)
	c.JSON(200, gin.H{"users": users})
}

func (s *Server) handleUserCreate(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		IsAdmin  bool   `json:"is_admin"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, 400, "参数错误")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || len(req.Password) < 6 {
		errJSON(c, 400, "用户名不能为空, 密码至少 6 位")
		return
	}
	var count int64
	s.db.Model(&models.User{}).Where("username = ?", req.Username).Count(&count)
	if count > 0 {
		errJSON(c, 400, "用户名已存在")
		return
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	user := models.User{Username: req.Username, Password: string(hash), IsAdmin: req.IsAdmin}
	s.db.Create(&user)
	c.JSON(200, gin.H{"user": user})
}

func (s *Server) handleUserDelete(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		ID uint `json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, 400, "参数错误")
		return
	}
	if req.ID == u.ID {
		errJSON(c, 400, "不能删除自己")
		return
	}
	s.db.Delete(&models.User{}, req.ID)
	s.db.Delete(&models.Session{}, "user_id = ?", req.ID)
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) handleUserResetPassword(c *gin.Context) {
	var req struct {
		ID       uint   `json:"id"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Password) < 6 {
		errJSON(c, 400, "密码至少 6 位")
		return
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	s.db.Model(&models.User{}).Where("id = ?", req.ID).Update("password", string(hash))
	s.db.Delete(&models.Session{}, "user_id = ?", req.ID)
	c.JSON(200, gin.H{"ok": true})
}
