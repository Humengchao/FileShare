package storage

import (
	"fmt"
	"io"
	"net/url"

	"github.com/aliyun/aliyun-oss-go-sdk/oss"
)

type OSS struct {
	bucket *oss.Bucket
	prefix string
}

func NewOSS(endpoint, keyID, keySecret, bucketName, prefix string) (*OSS, error) {
	client, err := oss.New(endpoint, keyID, keySecret)
	if err != nil {
		return nil, fmt.Errorf("初始化 OSS 客户端失败: %w", err)
	}
	bucket, err := client.Bucket(bucketName)
	if err != nil {
		return nil, fmt.Errorf("打开 OSS bucket 失败: %w", err)
	}
	return &OSS{bucket: bucket, prefix: prefix}, nil
}

func (o *OSS) key(key string) string {
	return o.prefix + key
}

func (o *OSS) Put(key string, r io.Reader, size int64) error {
	return o.bucket.PutObject(o.key(key), r)
}

func (o *OSS) Get(key string) (io.ReadCloser, error) {
	return o.bucket.GetObject(o.key(key))
}

func (o *OSS) Serve(key, filename string, inline bool) (Served, error) {
	disposition := "attachment"
	if inline {
		disposition = "inline"
	}
	cd := fmt.Sprintf(`%s; filename*=UTF-8''%s`, disposition, url.PathEscape(filename))
	signed, err := o.bucket.SignURL(o.key(key), oss.HTTPGet, 3600,
		oss.ResponseContentDisposition(cd))
	if err != nil {
		return Served{}, err
	}
	return Served{RedirectURL: signed}, nil
}

func (o *OSS) Delete(key string) error {
	return o.bucket.DeleteObject(o.key(key))
}
