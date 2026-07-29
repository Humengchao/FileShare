package server

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"fileshare/internal/config"
	"fileshare/internal/models"
)

func TestLocalCapacityIgnoresOSSBytes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Node{}); err != nil {
		t.Fatal(err)
	}
	db.Create(&models.Node{Name: "local.bin", Size: 800, StorageType: "local"})
	db.Create(&models.Node{Name: "remote.bin", Size: 10_000, StorageType: "oss"})

	s := &Server{
		cfg:      &config.Config{},
		db:       db,
		settings: settingsCache{m: map[string]string{SetLocalMaxGB: "0.000001"}},
	}
	if got := s.localUsedBytes(); got != 800 {
		t.Fatalf("localUsedBytes() = %d, want 800", got)
	}
	if s.localCapacityExceeded("oss", 100_000) {
		t.Fatal("OSS objects must not consume the local disk quota")
	}
	if s.localCapacityExceeded("local", 200) {
		t.Fatal("1000 bytes should fit below the configured local quota")
	}
	if !s.localCapacityExceeded("local", 300) {
		t.Fatal("1100 bytes should exceed the configured local quota")
	}
}
