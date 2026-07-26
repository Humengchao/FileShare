package main

import (
	"embed"
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/glebarez/sqlite"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"fileshare/internal/config"
	"fileshare/internal/models"
	"fileshare/internal/server"
	"fileshare/internal/storage"
)

//go:embed web
var webFS embed.FS

func main() {
	configPath := flag.String("config", "config.yaml", "配置文件路径")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		log.Fatalf("创建数据目录失败: %v", err)
	}

	db, err := gorm.Open(sqlite.Open(filepath.Join(cfg.DataDir, "fileshare.db")),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Session{}, &models.Node{},
		&models.DailyDownload{}, &models.Share{}); err != nil {
		log.Fatalf("数据库迁移失败: %v", err)
	}

	// 首次启动创建管理员; 初始密码可用环境变量 FS_ADMIN_PASSWORD 指定
	var userCount int64
	db.Model(&models.User{}).Count(&userCount)
	if userCount == 0 {
		pw := os.Getenv("FS_ADMIN_PASSWORD")
		if pw == "" {
			pw = "admin123"
			log.Println("已创建默认管理员账号 admin / admin123, 请登录后尽快修改密码!")
		} else {
			log.Println("已按 FS_ADMIN_PASSWORD 创建管理员账号 admin")
		}
		hash, _ := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
		db.Create(&models.User{Username: "admin", Password: string(hash), IsAdmin: true})
	}

	backends := map[string]storage.Backend{}
	local, err := storage.NewLocal(filepath.Join(cfg.DataDir, "blobs"))
	if err != nil {
		log.Fatalf("初始化本地存储失败: %v", err)
	}
	backends["local"] = local
	if cfg.OSS.Enabled {
		oss, err := storage.NewOSS(cfg.OSS.Endpoint, cfg.OSS.AccessKeyID,
			cfg.OSS.AccessKeySecret, cfg.OSS.Bucket, cfg.OSS.Prefix)
		if err != nil {
			log.Fatalf("初始化 OSS 失败: %v", err)
		}
		backends["oss"] = oss
		log.Printf("阿里云 OSS 已启用: %s/%s", cfg.OSS.Bucket, cfg.OSS.Prefix)
	}

	if err := server.New(cfg, db, backends, webFS).Run(); err != nil {
		log.Fatalf("启动服务失败: %v", err)
	}
}
