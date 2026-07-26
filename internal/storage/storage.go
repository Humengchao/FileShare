package storage

import "io"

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
