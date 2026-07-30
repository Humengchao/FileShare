package storage

import (
	"io"
	"time"
)

// Served 描述如何把文件送达浏览器:
// FilePath 非空时由服务器直接读盘发送(支持 Range);
// RedirectURL 非空时 302 跳转(OSS 签名地址, 不占服务器带宽)。
type Served struct {
	FilePath    string
	RedirectURL string
}

type Backend interface {
	Put(key string, r io.Reader, size int64) error
	// Get 返回文件内容流, 用于打包 ZIP 等服务端读取场景。
	Get(key string) (io.ReadCloser, error)
	Serve(key, filename string, inline bool) (Served, error)
	Delete(key string) error
}

// RangeGetter 是支持按字节范围读取的可选能力，服务器中转 OSS 视频/PDF 时用于保留 Range 拖动。
type RangeGetter interface {
	GetRange(key string, start, end int64) (io.ReadCloser, error)
}

// DirectUploader 是后端可选的浏览器直传能力。
// 签名只能写入服务端生成的单个 key；Stat 用于完成时验证实际对象大小。
type DirectUploader interface {
	SignPut(key, contentType string, ttl time.Duration) (string, error)
	Stat(key string) (ObjectInfo, error)
}

type ObjectInfo struct {
	Size int64
}
