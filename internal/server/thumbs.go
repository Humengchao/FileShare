package server

import (
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // 注册 webp 解码

	"fileshare/internal/models"
)

// 缩略图: 首次请求时生成并缓存到 dataDir/thumbs/<id>.jpg, 之后直接命中缓存。
// 权限与下载一致, 但不消耗每日限额、不计下载次数。

const thumbMaxEdge = 480
const thumbSourceLimit = 64 << 20 // 超过 64MB 的原图不做缩略图

var _ = gif.Decode // 保证 gif 解码注册(stdlib import 即注册, 此行仅表意)
var _ = png.Decode

func (s *Server) thumbPath(id uint) string {
	return filepath.Join(s.cfg.DataDir, "thumbs", strconv.FormatUint(uint64(id), 10)+".jpg")
}

func (s *Server) handleThumb(c *gin.Context) {
	u := currentUser(c)
	n, err := s.getNode(parseUint(c.Param("id")))
	if err != nil || n.IsDir {
		c.Status(404)
		return
	}
	if !s.canRead(u, n) {
		c.Status(403)
		return
	}
	if !strings.HasPrefix(n.MimeType, "image/") || n.Size > thumbSourceLimit {
		c.Status(415)
		return
	}
	p := s.thumbPath(n.ID)
	if st, err := os.Stat(p); err == nil && st.ModTime().After(n.UpdatedAt) {
		c.Header("Cache-Control", "private, max-age=86400")
		c.File(p)
		return
	}
	if err := s.generateThumb(n, p); err != nil {
		c.Status(415)
		return
	}
	c.Header("Cache-Control", "private, max-age=86400")
	c.File(p)
}

const thumbMaxPixels = 40_000_000 // 4000万像素: 防"像素炸弹"(小体积高像素图解码耗尽内存)

func (s *Server) generateThumb(n *models.Node, dst string) error {
	backend, ok := s.backends[n.StorageType]
	if !ok {
		return os.ErrNotExist
	}
	// 先只读文件头拿到尺寸, 超限直接拒绝, 不做全图解码
	head, err := backend.Get(n.StorageKey)
	if err != nil {
		return err
	}
	cfg, _, err := image.DecodeConfig(head)
	head.Close()
	if err != nil {
		return err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > thumbMaxPixels {
		return image.ErrFormat
	}
	rc, err := backend.Get(n.StorageKey)
	if err != nil {
		return err
	}
	defer rc.Close()
	src, _, err := image.Decode(rc)
	if err != nil {
		return err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return image.ErrFormat
	}
	scale := 1.0
	if w > h {
		scale = float64(thumbMaxEdge) / float64(w)
	} else {
		scale = float64(thumbMaxEdge) / float64(h)
	}
	if scale > 1 {
		scale = 1
	}
	nw, nh := int(float64(w)*scale), int(float64(h)*scale)
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(out, out.Bounds(), src, b, draw.Over, nil)

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.Create(dst + ".tmp")
	if err != nil {
		return err
	}
	if err := jpeg.Encode(f, out, &jpeg.Options{Quality: 82}); err != nil {
		f.Close()
		os.Remove(dst + ".tmp")
		return err
	}
	f.Close()
	return os.Rename(dst+".tmp", dst)
}

// removeThumb 在文件被彻底删除时清掉缩略图缓存。
func (s *Server) removeThumb(id uint) {
	os.Remove(s.thumbPath(id))
}
