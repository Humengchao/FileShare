package server

import (
	"strconv"
	"sync"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"

	"fileshare/internal/models"
)

// 站点设置键(存 settings 表, 管理页可改)。
const (
	SetSiteName      = "site_name"
	SetAnnouncement  = "announcement"
	SetTrashDays     = "trash_auto_days" // 回收站自动清理天数, 0=不自动
	SetDefaultAccess = "default_access"  // 覆盖配置文件的根目录默认权限, 空=跟随配置
)

type settingsCache struct {
	mu sync.RWMutex
	m  map[string]string
}

func (s *Server) loadSettings() {
	var rows []models.Setting
	s.db.Find(&rows)
	s.settings.mu.Lock()
	defer s.settings.mu.Unlock()
	s.settings.m = map[string]string{}
	for _, r := range rows {
		s.settings.m[r.Key] = r.Value
	}
}

func (s *Server) setting(key, def string) string {
	s.settings.mu.RLock()
	defer s.settings.mu.RUnlock()
	if v, ok := s.settings.m[key]; ok && v != "" {
		return v
	}
	return def
}

func (s *Server) settingInt(key string, def int) int {
	if v, err := strconv.Atoi(s.setting(key, "")); err == nil {
		return v
	}
	return def
}

func (s *Server) setSetting(key, value string) {
	s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&models.Setting{Key: key, Value: value})
	s.settings.mu.Lock()
	s.settings.m[key] = value
	s.settings.mu.Unlock()
}

// defaultAccess 取生效的根目录默认权限: 设置里配了用设置, 否则用配置文件。
func (s *Server) defaultAccess() string {
	v := s.setting(SetDefaultAccess, "")
	switch v {
	case "public", "login", "private":
		return v
	}
	return s.cfg.DefaultAccess
}

// handleSiteInfo 公开的站点信息, 前端渲染站名与公告。
func (s *Server) handleSiteInfo(c *gin.Context) {
	c.JSON(200, gin.H{
		"site_name":    s.setting(SetSiteName, "FileShare"),
		"announcement": s.setting(SetAnnouncement, ""),
	})
}

func (s *Server) handleSettingsGet(c *gin.Context) {
	c.JSON(200, gin.H{
		"site_name":       s.setting(SetSiteName, "FileShare"),
		"announcement":    s.setting(SetAnnouncement, ""),
		"trash_auto_days": s.settingInt(SetTrashDays, 0),
		"default_access":  s.setting(SetDefaultAccess, ""),
	})
}

func (s *Server) handleSettingsSet(c *gin.Context) {
	var req struct {
		SiteName      *string `json:"site_name"`
		Announcement  *string `json:"announcement"`
		TrashAutoDays *int    `json:"trash_auto_days"`
		DefaultAccess *string `json:"default_access"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, 400, "参数错误")
		return
	}
	if req.SiteName != nil {
		name := *req.SiteName
		if len(name) > 64 {
			name = name[:64]
		}
		s.setSetting(SetSiteName, name)
	}
	if req.Announcement != nil {
		v := *req.Announcement
		if len(v) > 1024 {
			v = v[:1024]
		}
		s.setSetting(SetAnnouncement, v)
	}
	if req.TrashAutoDays != nil {
		d := *req.TrashAutoDays
		if d < 0 {
			d = 0
		}
		s.setSetting(SetTrashDays, strconv.Itoa(d))
	}
	if req.DefaultAccess != nil {
		switch *req.DefaultAccess {
		case "", "public", "login", "private":
			s.setSetting(SetDefaultAccess, *req.DefaultAccess)
		}
	}
	s.audit(c, "settings", "修改站点设置")
	c.JSON(200, gin.H{"ok": true})
}
