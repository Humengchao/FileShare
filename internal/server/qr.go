package server

import (
	"github.com/gin-gonic/gin"
	qrcode "github.com/skip2/go-qrcode"
)

// handleQR 生成分享链接二维码 PNG: /api/qr?text=https://...
func (s *Server) handleQR(c *gin.Context) {
	text := c.Query("text")
	if text == "" || len(text) > 1024 {
		c.Status(400)
		return
	}
	png, err := qrcode.Encode(text, qrcode.Medium, 320)
	if err != nil {
		c.Status(500)
		return
	}
	c.Header("Cache-Control", "private, max-age=3600")
	c.Data(200, "image/png", png)
}
