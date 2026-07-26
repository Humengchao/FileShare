package storage

import (
	"io"
	"os"
	"path/filepath"
)

type Local struct {
	root string
}

func NewLocal(root string) (*Local, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	return &Local{root: root}, nil
}

func (l *Local) path(key string) string {
	// 按 key 前两位分桶, 避免单目录文件过多
	return filepath.Join(l.root, key[:2], key)
}

func (l *Local) Put(key string, r io.Reader, size int64) error {
	p := l.path(key)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.Create(p)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.Copy(f, r); err != nil {
		os.Remove(p)
		return err
	}
	return nil
}

func (l *Local) Get(key string) (io.ReadCloser, error) {
	return os.Open(l.path(key))
}

func (l *Local) Serve(key, filename string, inline bool) (Served, error) {
	p := l.path(key)
	if _, err := os.Stat(p); err != nil {
		return Served{}, err
	}
	return Served{FilePath: p}, nil
}

func (l *Local) Delete(key string) error {
	err := os.Remove(l.path(key))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
