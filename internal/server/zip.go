package server

import (
	"archive/zip"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"fileshare/internal/models"
)

// writeZip 把文件夹子树流式打包为 ZIP 发送。
// allow 对每个文件做权限/限额检查(返回 false 则跳过), 被跳过的文件会记录在压缩包内的说明文件里。
func (s *Server) writeZip(c *gin.Context, root *models.Node, allow func(*models.Node) bool) {
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition",
		fmt.Sprintf(`attachment; filename*=UTF-8''%s.zip`, url.PathEscape(root.Name)))
	zw := zip.NewWriter(c.Writer)
	defer zw.Close()

	var skipped []string
	var walk func(dir *models.Node, prefix string)
	walk = func(dir *models.Node, prefix string) {
		var children []models.Node
		s.db.Where("deleted = ? AND parent_id = ?", false, dir.ID).
			Order("is_dir DESC, name ASC").Find(&children)
		for i := range children {
			ch := &children[i]
			path := prefix + ch.Name
			if ch.IsDir {
				zw.Create(path + "/") // 保留空文件夹
				walk(ch, path+"/")
				continue
			}
			if allow != nil && !allow(ch) {
				skipped = append(skipped, path)
				continue
			}
			backend, ok := s.backends[ch.StorageType]
			if !ok {
				skipped = append(skipped, path)
				continue
			}
			rc, err := backend.Get(ch.StorageKey)
			if err != nil {
				skipped = append(skipped, path)
				continue
			}
			w, err := zw.CreateHeader(&zip.FileHeader{
				Name: path, Method: zip.Deflate, Modified: ch.UpdatedAt,
			})
			if err == nil {
				io.Copy(w, rc)
			}
			rc.Close()
		}
	}
	walk(root, "")

	if len(skipped) > 0 {
		w, err := zw.Create("_未包含的文件.txt")
		if err == nil {
			io.WriteString(w, "以下文件因权限不足或超出每日下载限额未被打包:\n\n"+
				strings.Join(skipped, "\n")+"\n")
		}
	}
}
