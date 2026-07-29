package server

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"

	"fileshare/internal/models"
	"fileshare/internal/storage"
)

// 站点设置键(存 settings 表, 管理页可改)。
const (
	SetSiteName      = "site_name"
	SetAnnouncement  = "announcement"
	SetTrashDays     = "trash_auto_days" // 回收站自动清理天数, 0=不自动
	SetDefaultAccess = "default_access"  // 覆盖配置文件的根目录默认权限, 空=跟随配置
	SetLocalMaxGB    = "local_max_storage_gb"
	SetDefaultStore  = "default_storage"
	SetOSSEnabled    = "oss_enabled"
	SetOSSEndpoint   = "oss_endpoint"
	SetOSSBucket     = "oss_bucket"
	SetOSSKeyID      = "oss_access_key_id"
	SetOSSKeySecret  = "oss_access_key_secret"
	SetOSSPrefix     = "oss_prefix"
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

func (s *Server) settingValue(key string) (string, bool) {
	s.settings.mu.RLock()
	defer s.settings.mu.RUnlock()
	v, ok := s.settings.m[key]
	return v, ok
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

func (s *Server) maxLocalStorageGB() float64 {
	if raw, ok := s.settingValue(SetLocalMaxGB); ok {
		if v, err := strconv.ParseFloat(raw, 64); err == nil && v >= 0 {
			return v
		}
	}
	return s.cfg.MaxStorageGB
}

func (s *Server) maxLocalStorageBytes() int64 {
	return int64(s.maxLocalStorageGB() * 1024 * 1024 * 1024)
}

func (s *Server) defaultStorage() string {
	v := s.setting(SetDefaultStore, s.cfg.DefaultStorage)
	if v == "oss" && s.ossEnabled() {
		return "oss"
	}
	return "local"
}

type effectiveOSSSettings struct {
	Enabled   bool
	Endpoint  string
	Bucket    string
	KeyID     string
	KeySecret string
	Prefix    string
}

func (s *Server) currentOSSSettings() effectiveOSSSettings {
	o := effectiveOSSSettings{
		Enabled: s.cfg.OSS.Enabled, Endpoint: s.cfg.OSS.Endpoint, Bucket: s.cfg.OSS.Bucket,
		KeyID: s.cfg.OSS.AccessKeyID, KeySecret: s.cfg.OSS.AccessKeySecret, Prefix: s.cfg.OSS.Prefix,
	}
	if v, ok := s.settingValue(SetOSSEnabled); ok {
		o.Enabled = v == "true"
	}
	if v, ok := s.settingValue(SetOSSEndpoint); ok {
		o.Endpoint = v
	}
	if v, ok := s.settingValue(SetOSSBucket); ok {
		o.Bucket = v
	}
	if v, ok := s.settingValue(SetOSSKeyID); ok {
		o.KeyID = v
	}
	if v, ok := s.settingValue(SetOSSKeySecret); ok {
		o.KeySecret = v
	}
	if v, ok := s.settingValue(SetOSSPrefix); ok {
		o.Prefix = v
	}
	return o
}

func (s *Server) ossEnabled() bool {
	_, ok := s.backend("oss")
	return ok
}

func buildOSSBackend(o effectiveOSSSettings) (storage.Backend, error) {
	if !o.Enabled {
		return nil, nil
	}
	if strings.TrimSpace(o.Endpoint) == "" || strings.TrimSpace(o.Bucket) == "" ||
		strings.TrimSpace(o.KeyID) == "" || strings.TrimSpace(o.KeySecret) == "" {
		return nil, fmt.Errorf("启用 OSS 时 endpoint、bucket、AccessKey ID 和 Secret 不能为空")
	}
	return storage.NewOSS(o.Endpoint, o.KeyID, o.KeySecret, o.Bucket, o.Prefix)
}

func (s *Server) applyStoredStorageSettings() error {
	o := s.currentOSSSettings()
	b, err := buildOSSBackend(o)
	if err != nil {
		return err
	}
	if o.Enabled {
		s.setBackend("oss", b)
	} else {
		s.setBackend("oss", nil)
	}
	return nil
}

// handleSiteInfo 公开的站点信息, 前端渲染站名与公告。
func (s *Server) handleSiteInfo(c *gin.Context) {
	c.JSON(200, gin.H{
		"site_name":    s.setting(SetSiteName, "FileShare"),
		"announcement": s.setting(SetAnnouncement, ""),
	})
}

func (s *Server) handleSettingsGet(c *gin.Context) {
	o := s.currentOSSSettings()
	c.JSON(200, gin.H{
		"site_name":         s.setting(SetSiteName, "FileShare"),
		"announcement":      s.setting(SetAnnouncement, ""),
		"trash_auto_days":   s.settingInt(SetTrashDays, 0),
		"default_access":    s.setting(SetDefaultAccess, ""),
		"local_max_gb":      s.maxLocalStorageGB(),
		"default_storage":   s.defaultStorage(),
		"oss_enabled":       s.ossEnabled(),
		"oss_endpoint":      o.Endpoint,
		"oss_bucket":        o.Bucket,
		"oss_access_key_id": o.KeyID,
		"oss_secret_set":    o.KeySecret != "",
		"oss_prefix":        o.Prefix,
	})
}

func (s *Server) handleSettingsSet(c *gin.Context) {
	var req struct {
		SiteName      *string  `json:"site_name"`
		Announcement  *string  `json:"announcement"`
		TrashAutoDays *int     `json:"trash_auto_days"`
		DefaultAccess *string  `json:"default_access"`
		LocalMaxGB    *float64 `json:"local_max_gb"`
		DefaultStore  *string  `json:"default_storage"`
		OSSEnabled    *bool    `json:"oss_enabled"`
		OSSEndpoint   *string  `json:"oss_endpoint"`
		OSSBucket     *string  `json:"oss_bucket"`
		OSSKeyID      *string  `json:"oss_access_key_id"`
		OSSKeySecret  *string  `json:"oss_access_key_secret"`
		OSSPrefix     *string  `json:"oss_prefix"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, 400, "参数错误")
		return
	}

	// 先组装并验证新存储配置，验证失败时不改动已有设置。
	o := s.currentOSSSettings()
	if req.OSSEnabled != nil {
		o.Enabled = *req.OSSEnabled
	}
	if req.OSSEndpoint != nil {
		o.Endpoint = strings.TrimSpace(*req.OSSEndpoint)
	}
	if req.OSSBucket != nil {
		o.Bucket = strings.TrimSpace(*req.OSSBucket)
	}
	if req.OSSKeyID != nil {
		o.KeyID = strings.TrimSpace(*req.OSSKeyID)
	}
	if req.OSSKeySecret != nil && strings.TrimSpace(*req.OSSKeySecret) != "" {
		o.KeySecret = strings.TrimSpace(*req.OSSKeySecret)
	}
	if req.OSSPrefix != nil {
		o.Prefix = strings.TrimLeft(strings.TrimSpace(*req.OSSPrefix), "/")
	}
	newOSSBackend, err := buildOSSBackend(o)
	if err != nil {
		errJSON(c, 400, err.Error())
		return
	}
	if req.LocalMaxGB != nil && (*req.LocalMaxGB < 0 || *req.LocalMaxGB > 1024*1024) {
		errJSON(c, 400, "本地存储上限必须在 0 到 1048576 GB 之间")
		return
	}
	if req.DefaultStore != nil {
		if *req.DefaultStore != "local" && *req.DefaultStore != "oss" {
			errJSON(c, 400, "默认存储类型无效")
			return
		}
		if *req.DefaultStore == "oss" && !o.Enabled {
			errJSON(c, 400, "启用 OSS 后才能设为默认存储")
			return
		}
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
	if req.LocalMaxGB != nil {
		s.setSetting(SetLocalMaxGB, strconv.FormatFloat(*req.LocalMaxGB, 'f', -1, 64))
	}
	if req.DefaultStore != nil {
		s.setSetting(SetDefaultStore, *req.DefaultStore)
	}
	if req.OSSEnabled != nil {
		s.setSetting(SetOSSEnabled, strconv.FormatBool(*req.OSSEnabled))
	}
	if req.OSSEndpoint != nil {
		s.setSetting(SetOSSEndpoint, o.Endpoint)
	}
	if req.OSSBucket != nil {
		s.setSetting(SetOSSBucket, o.Bucket)
	}
	if req.OSSKeyID != nil {
		s.setSetting(SetOSSKeyID, o.KeyID)
	}
	if req.OSSKeySecret != nil && strings.TrimSpace(*req.OSSKeySecret) != "" {
		s.setSetting(SetOSSKeySecret, o.KeySecret)
	}
	if req.OSSPrefix != nil {
		s.setSetting(SetOSSPrefix, o.Prefix)
	}
	if o.Enabled {
		s.setBackend("oss", newOSSBackend)
	} else {
		s.setBackend("oss", nil)
		if s.defaultStorage() == "oss" {
			s.setSetting(SetDefaultStore, "local")
		}
	}
	s.audit(c, "settings", "修改站点设置")
	c.JSON(200, gin.H{"ok": true})
}
