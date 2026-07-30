package storage

import (
	"fmt"
	"io"
	"net/url"
	"strconv"
	"time"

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

func (o *OSS) GetRange(key string, start, end int64) (io.ReadCloser, error) {
	return o.bucket.GetObject(o.key(key), oss.Range(start, end))
}

func (o *OSS) SignPut(key, contentType string, ttl time.Duration) (string, error) {
	return o.bucket.SignURL(o.key(key), oss.HTTPPut, int64(ttl/time.Second),
		oss.ContentType(contentType))
}

func (o *OSS) Stat(key string) (ObjectInfo, error) {
	headers, err := o.bucket.GetObjectMeta(o.key(key))
	if err != nil {
		return ObjectInfo{}, err
	}
	size, err := strconv.ParseInt(headers.Get("Content-Length"), 10, 64)
	if err != nil {
		return ObjectInfo{}, fmt.Errorf("OSS 返回的对象大小无效: %w", err)
	}
	return ObjectInfo{Size: size}, nil
}

func (o *OSS) Serve(key, filename string, inline bool) (Served, error) {
	disposition := "attachment"
	if inline {
		disposition = "inline"
	}
	cd := fmt.Sprintf(`%s; filename*=UTF-8''%s`, disposition, url.PathEscape(filename))
	// 直连额度限制的是签名地址签发次数；缩短有效期可降低地址被转发反复使用的风险。
	signed, err := o.bucket.SignURL(o.key(key), oss.HTTPGet, 300,
		oss.ResponseContentDisposition(cd))
	if err != nil {
		return Served{}, err
	}
	return Served{RedirectURL: signed}, nil
}

func (o *OSS) Delete(key string) error {
	return o.bucket.DeleteObject(o.key(key))
}
