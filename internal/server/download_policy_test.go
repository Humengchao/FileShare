package server

import (
	"bytes"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"fileshare/internal/models"
	"fileshare/internal/storage"
)

func TestReserveOSSDirectPolicy(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Node{}); err != nil {
		t.Fatal(err)
	}
	n := models.Node{Name: "object.bin", StorageType: "oss", OSSDirectLimit: 2}
	if err := db.Create(&n).Error; err != nil {
		t.Fatal(err)
	}
	s := &Server{db: db}

	if s.reserveOSSDirect(&models.User{IsAdmin: false}, &n) {
		t.Fatal("non-admin authenticated users must use the server proxy")
	}
	if !s.reserveOSSDirect(&models.User{IsAdmin: true}, &n) {
		t.Fatal("admins should be allowed to download directly from OSS")
	}
	if !s.reserveOSSDirect(nil, &n) || !s.reserveOSSDirect(nil, &n) {
		t.Fatal("anonymous users should receive direct URLs while quota remains")
	}
	if s.reserveOSSDirect(nil, &n) {
		t.Fatal("anonymous users must use the server proxy after quota is exhausted")
	}
	var saved models.Node
	db.First(&saved, n.ID)
	if saved.OSSDirectDownloads != 2 {
		t.Fatalf("OSSDirectDownloads = %d, want 2", saved.OSSDirectDownloads)
	}
}

func TestParseByteRange(t *testing.T) {
	tests := []struct {
		name    string
		header  string
		size    int64
		start   int64
		end     int64
		partial bool
		wantErr bool
	}{
		{name: "full", size: 100, start: 0, end: 99},
		{name: "bounded", header: "bytes=10-19", size: 100, start: 10, end: 19, partial: true},
		{name: "open ended", header: "bytes=90-", size: 100, start: 90, end: 99, partial: true},
		{name: "suffix", header: "bytes=-10", size: 100, start: 90, end: 99, partial: true},
		{name: "clamped", header: "bytes=90-200", size: 100, start: 90, end: 99, partial: true},
		{name: "past end", header: "bytes=100-", size: 100, wantErr: true},
		{name: "multiple", header: "bytes=0-1,4-5", size: 100, wantErr: true},
		{name: "invalid", header: "items=0-1", size: 100, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end, partial, err := parseByteRange(tt.header, tt.size)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && (start != tt.start || end != tt.end || partial != tt.partial) {
				t.Fatalf("got (%d, %d, %v), want (%d, %d, %v)", start, end, partial, tt.start, tt.end, tt.partial)
			}
		})
	}
}

type memoryRangeBackend struct {
	data []byte
}

func (m *memoryRangeBackend) Put(string, io.Reader, int64) error { return nil }
func (m *memoryRangeBackend) Get(string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(m.data)), nil
}
func (m *memoryRangeBackend) GetRange(_ string, start, end int64) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(m.data[start : end+1])), nil
}
func (m *memoryRangeBackend) Serve(string, string, bool) (storage.Served, error) {
	return storage.Served{}, nil
}
func (m *memoryRangeBackend) Delete(string) error { return nil }

func TestProxyStoredFileRange(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/dl/1", nil)
	c.Request.Header.Set("Range", "bytes=2-5")

	data := []byte("0123456789")
	n := &models.Node{Name: "demo.txt", MimeType: "text/plain", Size: int64(len(data)), StorageKey: "key"}
	(&Server{}).proxyStoredFile(c, &memoryRangeBackend{data: data}, n, false)

	if w.Code != 206 {
		t.Fatalf("status = %d, want 206", w.Code)
	}
	if got := w.Body.String(); got != "2345" {
		t.Fatalf("body = %q, want %q", got, "2345")
	}
	if got := w.Header().Get("Content-Range"); got != "bytes 2-5/10" {
		t.Fatalf("Content-Range = %q", got)
	}
	if got := w.Header().Get("Accept-Ranges"); got != "bytes" {
		t.Fatalf("Accept-Ranges = %q", got)
	}
}
