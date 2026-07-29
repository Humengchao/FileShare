package server

import (
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"

	"fileshare/internal/models"
)

// 收藏与最近访问。

func (s *Server) handleFavToggle(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		NodeID uint `json:"node_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, 400, "参数错误")
		return
	}
	n, err := s.getNode(req.NodeID)
	if err != nil {
		errJSON(c, 404, "文件不存在")
		return
	}
	if !s.canRead(u, n) {
		errJSON(c, 403, "无权收藏")
		return
	}
	var fav models.Favorite
	if err := s.db.First(&fav, "user_id = ? AND node_id = ?", u.ID, n.ID).Error; err == nil {
		s.db.Delete(&fav)
		c.JSON(200, gin.H{"fav": false})
		return
	}
	s.db.Create(&models.Favorite{UserID: u.ID, NodeID: n.ID})
	c.JSON(200, gin.H{"fav": true})
}

// handleFavList 返回收藏的节点(已删除的自动跳过)与收藏 ID 集。
func (s *Server) handleFavList(c *gin.Context) {
	u := currentUser(c)
	var favs []models.Favorite
	s.db.Where("user_id = ?", u.ID).Order("id DESC").Find(&favs)
	ids := make([]uint, 0, len(favs))
	for _, f := range favs {
		ids = append(ids, f.NodeID)
	}
	views := []nodeView{}
	if len(ids) > 0 {
		var nodes []models.Node
		s.db.Where("id IN ? AND deleted = ?", ids, false).Find(&nodes)
		byID := map[uint]models.Node{}
		for _, n := range nodes {
			byID[n.ID] = n
		}
		cache := effCache{}
		for _, id := range ids { // 保持收藏顺序
			if n, ok := byID[id]; ok && s.canReadCached(cache, u, &n) {
				views = append(views, s.toView(cache, u, n))
			}
		}
	}
	c.JSON(200, gin.H{"nodes": views, "fav_ids": ids})
}

// touchRecent 记录一次访问(登录用户)。
func (s *Server) touchRecent(u *models.User, nodeID uint) {
	if u == nil {
		return
	}
	s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "node_id"}},
		DoUpdates: clause.Assignments(map[string]any{"updated_at": time.Now()}),
	}).Create(&models.Recent{UserID: u.ID, NodeID: nodeID, UpdatedAt: time.Now()})
	// 只保留每人最近 100 条
	var extra []models.Recent
	s.db.Where("user_id = ?", u.ID).Order("updated_at DESC").Offset(100).Find(&extra)
	for _, r := range extra {
		s.db.Delete(&r)
	}
}

func (s *Server) handleRecents(c *gin.Context) {
	u := currentUser(c)
	var recents []models.Recent
	s.db.Where("user_id = ?", u.ID).Order("updated_at DESC").Limit(50).Find(&recents)
	ids := make([]uint, 0, len(recents))
	at := map[uint]time.Time{}
	for _, r := range recents {
		ids = append(ids, r.NodeID)
		at[r.NodeID] = r.UpdatedAt
	}
	views := []nodeView{}
	if len(ids) > 0 {
		var nodes []models.Node
		s.db.Where("id IN ? AND deleted = ? AND is_dir = ?", ids, false, false).Find(&nodes)
		byID := map[uint]models.Node{}
		for _, n := range nodes {
			byID[n.ID] = n
		}
		cache := effCache{}
		for _, id := range ids {
			if n, ok := byID[id]; ok && s.canReadCached(cache, u, &n) {
				v := s.toView(cache, u, n)
				views = append(views, v)
			}
		}
	}
	c.JSON(200, gin.H{"nodes": views})
}
