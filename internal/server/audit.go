package server

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fileshare/internal/models"
)

// audit 记录一条操作审计(登录/上传/删除/分享/设置等关键动作)。
func (s *Server) audit(c *gin.Context, action, detail string) {
	var uid uint
	var uname string
	if u := currentUser(c); u != nil {
		uid, uname = u.ID, u.Username
	}
	if len(detail) > 500 {
		detail = detail[:500]
	}
	s.db.Create(&models.AuditLog{
		UserID: uid, Username: uname, Action: action,
		Detail: detail, IP: c.ClientIP(),
	})
}

func (s *Server) handleAuditList(c *gin.Context) {
	page := int(parseUint(c.DefaultQuery("page", "1")))
	if page < 1 {
		page = 1
	}
	const pageSize = 50
	q := s.db.Model(&models.AuditLog{})
	if act := strings.TrimSpace(c.Query("action")); act != "" {
		q = q.Where("action = ?", act)
	}
	if kw := strings.TrimSpace(c.Query("q")); kw != "" {
		like := "%" + strings.ToLower(kw) + "%"
		q = q.Where("LOWER(detail) LIKE ? OR LOWER(username) LIKE ?", like, like)
	}
	var total int64
	q.Count(&total)
	var logs []models.AuditLog
	q.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&logs)
	c.JSON(200, gin.H{"logs": logs, "total": total, "page": page, "page_size": pageSize})
}

// trendData 汇总最近 days 天的下载/上传次数(按天分桶, 在 Go 里聚合以兼容双数据库)。
func (s *Server) trendData(days int) gin.H {
	since := time.Now().AddDate(0, 0, -days+1)
	dayKey := func(t time.Time) string { return t.Format("01-02") }

	labels := make([]string, 0, days)
	idx := map[string]int{}
	for i := 0; i < days; i++ {
		d := since.AddDate(0, 0, i)
		idx[dayKey(d)] = i
		labels = append(labels, dayKey(d))
	}
	downloads := make([]int, days)
	uploads := make([]int, days)

	var rows []models.AuditLog
	s.db.Select("action", "created_at").
		Where("created_at >= ? AND action IN ?", since.Truncate(24*time.Hour), []string{"download", "upload"}).
		Find(&rows)
	for _, r := range rows {
		if i, ok := idx[dayKey(r.CreatedAt)]; ok {
			if r.Action == "download" {
				downloads[i]++
			} else {
				uploads[i]++
			}
		}
	}
	return gin.H{"labels": labels, "downloads": downloads, "uploads": uploads}
}
