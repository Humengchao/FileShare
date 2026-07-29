package server

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"fileshare/internal/models"
)

const sessionCookie = "fs_session"
const sessionTTL = 7 * 24 * time.Hour

func (s *Server) authMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// API 令牌优先(脚本/curl 场景)
		if u := s.tokenUser(c); u != nil {
			c.Set("user", u)
			c.Next()
			return
		}
		token, err := c.Cookie(sessionCookie)
		if err != nil || token == "" {
			c.Next()
			return
		}
		var sess models.Session
		if err := s.db.First(&sess, "token = ?", token).Error; err != nil {
			c.Next()
			return
		}
		if time.Now().After(sess.ExpiresAt) {
			s.db.Delete(&sess)
			c.Next()
			return
		}
		var user models.User
		if err := s.db.First(&user, sess.UserID).Error; err != nil {
			c.Next()
			return
		}
		c.Set("user", &user)
		c.Next()
	}
}

func (s *Server) requireLogin(c *gin.Context) {
	if currentUser(c) == nil {
		errJSON(c, 401, "请先登录")
	}
}

func (s *Server) requireAdmin(c *gin.Context) {
	u := currentUser(c)
	if u == nil {
		errJSON(c, 401, "请先登录")
		return
	}
	if !u.IsAdmin {
		errJSON(c, 403, "需要管理员权限")
	}
}

// loginAllowed 限制同一 IP 10 分钟内最多失败 10 次, 防止暴力破解。
func (s *Server) loginAllowed(ip string) bool {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	cutoff := time.Now().Add(-10 * time.Minute)
	keep := s.loginFails[ip][:0]
	for _, t := range s.loginFails[ip] {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	s.loginFails[ip] = keep
	return len(keep) < 10
}

func (s *Server) recordLoginFail(ip string) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	s.loginFails[ip] = append(s.loginFails[ip], time.Now())
}

func (s *Server) handleLogin(c *gin.Context) {
	ip := c.ClientIP()
	if !s.loginAllowed(ip) {
		errJSON(c, 429, "尝试次数过多, 请 10 分钟后再试")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, 400, "参数错误")
		return
	}
	var user models.User
	err := s.db.First(&user, "username = ?", req.Username).Error
	if err != nil || bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.Password)) != nil {
		s.recordLoginFail(ip)
		s.audit(c, "login_fail", "登录失败: "+req.Username)
		errJSON(c, 401, "用户名或密码错误")
		return
	}
	token := randToken(32)
	s.db.Create(&models.Session{Token: token, UserID: user.ID, ExpiresAt: time.Now().Add(sessionTTL)})
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(sessionCookie, token, int(sessionTTL.Seconds()), "/", "", false, true)
	c.Set("user", &user)
	s.audit(c, "login", "登录成功")
	c.JSON(200, gin.H{"user": user})
}

func (s *Server) handleLogout(c *gin.Context) {
	if token, err := c.Cookie(sessionCookie); err == nil {
		s.db.Delete(&models.Session{}, "token = ?", token)
	}
	c.SetCookie(sessionCookie, "", -1, "/", "", false, true)
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) handleMe(c *gin.Context) {
	u := currentUser(c)
	resp := gin.H{
		"user":           u,
		"used_bytes":     s.localUsedBytes(),
		"max_bytes":      s.maxLocalStorageBytes(),
		"max_upload":     s.cfg.MaxUploadBytes(),
		"oss_enabled":    s.ossEnabled(),
		"default_access": s.defaultAccess(),
	}
	c.JSON(200, resp)
}

func (s *Server) handleChangePassword(c *gin.Context) {
	var req struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.New) < 6 {
		errJSON(c, 400, "新密码至少 6 位")
		return
	}
	u := currentUser(c)
	if bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(req.Old)) != nil {
		errJSON(c, 400, "原密码错误")
		return
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(req.New), bcrypt.DefaultCost)
	s.db.Model(u).Update("password", string(hash))
	c.JSON(200, gin.H{"ok": true})
}
