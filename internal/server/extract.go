package server

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/gin-gonic/gin"

	"fileshare/internal/models"
)

// 在线解压: 把 ZIP 解压成同级的新文件夹。防 zip 炸弹与 zip-slip。

const (
	extractMaxEntries = 2000
	extractMaxTotal   = 8 << 30 // 解压后总大小上限 8GB(还会再受全站容量限制)
)

func (s *Server) handleExtract(c *gin.Context) {
	u := currentUser(c)
	var req struct {
		ID uint `json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		errJSON(c, 400, "参数错误")
		return
	}
	n, err := s.getNode(req.ID)
	if err != nil || n.IsDir {
		errJSON(c, 404, "文件不存在")
		return
	}
	if !s.canRead(u, n) {
		errJSON(c, 403, "无权访问该文件")
		return
	}
	// 解压结果落在 zip 所在目录, 需对该目录有写入权限
	var parent *models.Node
	if n.ParentID != nil {
		parent, _ = s.getNode(*n.ParentID)
	}
	if !s.canWriteInto(u, parent) {
		errJSON(c, 403, "无权在该文件夹解压")
		return
	}
	if !strings.HasSuffix(strings.ToLower(n.Name), ".zip") {
		errJSON(c, 415, "目前只支持解压 .zip 文件")
		return
	}
	backend, ok := s.backends[n.StorageType]
	if !ok {
		errJSON(c, 500, "存储后端未启用")
		return
	}

	// zip.Reader 需要 ReaderAt: 先落到临时文件(OSS 的也一样)
	tmp, err := os.CreateTemp(s.cfg.DataDir, "extract-*.zip")
	if err != nil {
		errJSON(c, 500, "创建临时文件失败")
		return
	}
	defer func() { tmp.Close(); os.Remove(tmp.Name()) }()
	rc, err := backend.Get(n.StorageKey)
	if err != nil {
		errJSON(c, 500, "读取文件失败")
		return
	}
	written, err := io.Copy(tmp, rc)
	rc.Close()
	if err != nil {
		errJSON(c, 500, "读取文件失败")
		return
	}
	zr, err := zip.NewReader(tmp, written)
	if err != nil {
		errJSON(c, 400, "不是有效的 ZIP 文件")
		return
	}
	if len(zr.File) > extractMaxEntries {
		errJSON(c, 400, fmt.Sprintf("ZIP 内条目过多(>%d)", extractMaxEntries))
		return
	}
	var total int64
	for _, f := range zr.File {
		total += int64(f.UncompressedSize64)
	}
	if total > extractMaxTotal {
		errJSON(c, 400, "解压后体积过大")
		return
	}
	if maxSt := s.cfg.MaxStorageBytes(); maxSt > 0 && s.usedBytes()+total > maxSt {
		errJSON(c, 507, "存储空间不足, 无法解压")
		return
	}

	// 目标文件夹: 与 zip 同级、同名(去扩展名)
	rootName := strings.TrimSuffix(n.Name, path.Ext(n.Name))
	root := models.Node{
		ParentID: n.ParentID, Name: s.uniqueName(n.ParentID, sanitizeName(rootName)),
		IsDir: true, OwnerID: u.ID,
	}
	s.db.Create(&root)

	// 逐条目建目录/写文件; 目录树在内存里按路径缓存
	dirCache := map[string]uint{"": root.ID}
	ensureDir := func(p string) (uint, bool) {
		if id, ok := dirCache[p]; ok {
			return id, true
		}
		parts := strings.Split(p, "/")
		cur := ""
		curID := root.ID
		for _, part := range parts {
			next := cur + part + "/"
			if id, ok := dirCache[strings.TrimSuffix(next, "/")]; ok {
				cur, curID = next, id
				continue
			}
			name := sanitizeName(part)
			if name == "" {
				return 0, false
			}
			pid := curID
			d := models.Node{ParentID: &pid, Name: name, IsDir: true, OwnerID: u.ID}
			s.db.Create(&d)
			dirCache[strings.TrimSuffix(next, "/")] = d.ID
			cur, curID = next, d.ID
		}
		return curID, true
	}

	extracted, skipped := 0, 0
	for _, f := range zr.File {
		// 统一分隔符并拒绝越界路径(zip-slip)
		name := strings.ReplaceAll(f.Name, "\\", "/")
		name = strings.Trim(name, "/")
		if name == "" || strings.Contains(name, "..") {
			skipped++
			continue
		}
		if f.FileInfo().IsDir() {
			ensureDir(name)
			continue
		}
		dir := path.Dir(name)
		if dir == "." {
			dir = ""
		}
		parentID, ok := ensureDir(dir)
		if !ok {
			skipped++
			continue
		}
		src, err := f.Open()
		if err != nil {
			skipped++
			continue
		}
		key := randToken(16)
		// 逐文件限制解压大小, 防伪造头
		limited := io.LimitReader(src, int64(f.UncompressedSize64)+1)
		err = backend.Put(key, limited, int64(f.UncompressedSize64))
		src.Close()
		if err != nil {
			skipped++
			continue
		}
		base := sanitizeName(path.Base(name))
		pid := parentID
		node := models.Node{
			ParentID: &pid, Name: s.uniqueNameIn(&pid, base, dirCache),
			IsDir: false, Size: int64(f.UncompressedSize64),
			MimeType: mimeByName(base), StorageType: n.StorageType,
			StorageKey: key, OwnerID: u.ID,
		}
		s.db.Create(&node)
		extracted++
	}
	s.audit(c, "extract", fmt.Sprintf("解压 %s: %d 个文件", n.Name, extracted))
	c.JSON(200, gin.H{"folder": root.ID, "extracted": extracted, "skipped": skipped})
}

// uniqueNameIn 与 uniqueName 相同, 但解压场景同目录大量新建, 直接复用一般实现。
func (s *Server) uniqueNameIn(parentID *uint, name string, _ map[string]uint) string {
	return s.uniqueName(parentID, name)
}
