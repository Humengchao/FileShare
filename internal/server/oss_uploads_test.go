package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"fileshare/internal/config"
	"fileshare/internal/models"
	"fileshare/internal/storage"
)

type fakeDirectBackend struct {
	signedKey         string
	signedContentType string
	signedTTL         time.Duration
	statSize          int64
	deletedKey        string
}

func (f *fakeDirectBackend) Put(string, io.Reader, int64) error { return nil }
func (f *fakeDirectBackend) Get(string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(nil)), nil
}
func (f *fakeDirectBackend) Serve(string, string, bool) (storage.Served, error) {
	return storage.Served{}, nil
}
func (f *fakeDirectBackend) Delete(key string) error {
	f.deletedKey = key
	return nil
}
func (f *fakeDirectBackend) SignPut(key, contentType string, ttl time.Duration) (string, error) {
	f.signedKey = key
	f.signedContentType = contentType
	f.signedTTL = ttl
	return "https://oss.example/signed-object", nil
}
func (f *fakeDirectBackend) Stat(string) (storage.ObjectInfo, error) {
	return storage.ObjectInfo{Size: f.statSize}, nil
}

func newDirectUploadTestServer(t *testing.T) (*Server, *fakeDirectBackend) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Node{}, &models.DirectUploadSession{}, &models.AuditLog{}); err != nil {
		t.Fatal(err)
	}
	backend := &fakeDirectBackend{}
	return &Server{
		cfg:      &config.Config{DefaultAccess: "public"},
		db:       db,
		backends: map[string]storage.Backend{"oss": backend},
		settings: settingsCache{m: map[string]string{}},
	}, backend
}

func directUploadContext(method, path string, body any, user *models.User) (*gin.Context, *httptest.ResponseRecorder) {
	raw, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, path, bytes.NewReader(raw))
	c.Request.Header.Set("Content-Type", "application/json")
	if user != nil {
		c.Set("user", user)
	}
	return c, w
}

func TestOSSDirectUploadInitIsAdminOnlyAndScoped(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, backend := newDirectUploadTestServer(t)

	c, w := directUploadContext("POST", "/api/admin/upload/oss/init",
		map[string]any{"name": "photo.jpg", "size": 123}, &models.User{ID: 2})
	s.handleOSSDirectUploadInit(c)
	if w.Code != 403 {
		t.Fatalf("non-admin status = %d, want 403", w.Code)
	}

	admin := &models.User{ID: 1, Username: "admin", IsAdmin: true}
	c, w = directUploadContext("POST", "/api/admin/upload/oss/init",
		map[string]any{"name": "photo.jpg", "size": 123}, admin)
	s.handleOSSDirectUploadInit(c)
	if w.Code != 200 {
		t.Fatalf("admin status = %d, body = %s", w.Code, w.Body.String())
	}
	var resp struct {
		UploadID  string            `json:"upload_id"`
		UploadURL string            `json:"upload_url"`
		Headers   map[string]string `json:"headers"`
		ExpiresIn int               `json:"expires_in"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.UploadID == "" || resp.UploadURL != "https://oss.example/signed-object" {
		t.Fatalf("unexpected init response: %+v", resp)
	}
	if backend.signedKey == "" || backend.signedContentType != "image/jpeg" {
		t.Fatalf("signature scope key=%q content-type=%q", backend.signedKey, backend.signedContentType)
	}
	if resp.Headers["Content-Type"] != backend.signedContentType ||
		backend.signedTTL != directUploadURLTTL ||
		resp.ExpiresIn != int(directUploadURLTTL/time.Second) {
		t.Fatalf("signature headers/ttl mismatch: response=%+v ttl=%v", resp, backend.signedTTL)
	}
}

func TestOSSDirectUploadFinishVerifiesSizeAndConsumesSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, backend := newDirectUploadTestServer(t)
	admin := &models.User{ID: 1, Username: "admin", IsAdmin: true}

	initCtx, initW := directUploadContext("POST", "/api/admin/upload/oss/init",
		map[string]any{"name": "report.pdf", "size": 456}, admin)
	s.handleOSSDirectUploadInit(initCtx)
	if initW.Code != 200 {
		t.Fatalf("init status = %d, body = %s", initW.Code, initW.Body.String())
	}
	var initResp struct {
		UploadID string `json:"upload_id"`
	}
	_ = json.Unmarshal(initW.Body.Bytes(), &initResp)
	backend.statSize = 456

	finishCtx, finishW := directUploadContext("POST", "/api/admin/upload/oss/finish",
		map[string]any{"id": initResp.UploadID}, admin)
	s.handleOSSDirectUploadFinish(finishCtx)
	if finishW.Code != 200 {
		t.Fatalf("finish status = %d, body = %s", finishW.Code, finishW.Body.String())
	}
	var node models.Node
	if err := s.db.First(&node, "storage_key = ?", backend.signedKey).Error; err != nil {
		t.Fatal("completed object was not added to the file tree:", err)
	}
	if node.Size != 456 || node.StorageType != "oss" || node.OwnerID != admin.ID {
		t.Fatalf("unexpected node: %+v", node)
	}
	var sessions int64
	s.db.Model(&models.DirectUploadSession{}).Where("id = ?", initResp.UploadID).Count(&sessions)
	if sessions != 0 {
		t.Fatal("completed direct-upload session was not consumed")
	}

	retryCtx, retryW := directUploadContext("POST", "/api/admin/upload/oss/finish",
		map[string]any{"id": initResp.UploadID}, admin)
	s.handleOSSDirectUploadFinish(retryCtx)
	if retryW.Code != 404 {
		t.Fatalf("reused session status = %d, want 404", retryW.Code)
	}
}

func TestOSSDirectUploadFinishDeletesWrongSizedObject(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, backend := newDirectUploadTestServer(t)
	admin := &models.User{ID: 1, Username: "admin", IsAdmin: true}
	sess := models.DirectUploadSession{
		ID: "bad-size", UserID: admin.ID, Name: "bad.bin", Size: 100,
		MimeType: "application/octet-stream", StorageKey: "random-key",
		Status: directUploadPending, ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := s.db.Create(&sess).Error; err != nil {
		t.Fatal(err)
	}
	backend.statSize = 99

	c, w := directUploadContext("POST", "/api/admin/upload/oss/finish",
		map[string]any{"id": sess.ID}, admin)
	s.handleOSSDirectUploadFinish(c)
	if w.Code != 400 {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if backend.deletedKey != sess.StorageKey {
		t.Fatalf("deleted key = %q, want %q", backend.deletedKey, sess.StorageKey)
	}
	var count int64
	s.db.Model(&models.Node{}).Where("storage_key = ?", sess.StorageKey).Count(&count)
	if count != 0 {
		t.Fatal("wrong-sized object must not create a file record")
	}
	s.db.Model(&models.DirectUploadSession{}).Where("id = ?", sess.ID).Count(&count)
	if count != 0 {
		t.Fatal("wrong-sized direct-upload session must be discarded")
	}
}
