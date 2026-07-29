package main

import (
	"embed"
	"flag"
	"log"
	"os"

	"golang.org/x/crypto/bcrypt"

	"fileshare/internal/config"
	"fileshare/internal/db"
	"fileshare/internal/models"
	"fileshare/internal/server"
	"fileshare/internal/storage"
)

//go:embed web
var webFS embed.FS

func main() {
	configPath := flag.String("config", "config.yaml", "配置文件路径")
	migrateDB := flag.Bool("migrate-db", false, "把 data_dir 下的 SQLite 数据迁移到 db_url 指向的 PostgreSQL 后退出")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		log.Fatalf("创建数据目录失败: %v", err)
	}

	// 一次性数据搬迁: SQLite → PostgreSQL
	if *migrateDB {
		if !db.IsPostgres(cfg.DBURL) {
			log.Fatal("迁移需要先配置 db_url / FS_DB_URL 为 postgres:// 连接串")
		}
		src, err := db.OpenSQLite(cfg.DataDir)
		if err != nil {
			log.Fatalf("打开源 SQLite 失败: %v", err)
		}
		dst, err := db.Open(cfg.DBURL, cfg.DataDir)
		if err != nil {
			log.Fatalf("连接目标 PostgreSQL 失败: %v", err)
		}
		if err := db.MigrateData(src, dst); err != nil {
			log.Fatalf("数据迁移失败: %v", err)
		}
		log.Println("迁移完成, 现在可以直接以 db_url 配置启动服务")
		return
	}

	gdb, err := db.Open(cfg.DBURL, cfg.DataDir)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	if err := db.Migrate(gdb); err != nil {
		log.Fatalf("数据库迁移失败: %v", err)
	}
	if cfg.DBURL != "" {
		log.Println("数据库: PostgreSQL")
	} else {
		log.Println("数据库: SQLite (data_dir/fileshare.db)")
	}

	// 首次启动创建管理员; 初始密码可用环境变量 FS_ADMIN_PASSWORD 指定
	var userCount int64
	gdb.Model(&models.User{}).Count(&userCount)
	if userCount == 0 {
		pw := os.Getenv("FS_ADMIN_PASSWORD")
		if pw == "" {
			pw = "admin123"
			log.Println("已创建默认管理员账号 admin / admin123, 请登录后尽快修改密码!")
		} else {
			log.Println("已按 FS_ADMIN_PASSWORD 创建管理员账号 admin")
		}
		hash, _ := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
		gdb.Create(&models.User{Username: "admin", Password: string(hash), IsAdmin: true})
	}

	backends := map[string]storage.Backend{}
	local, err := storage.NewLocal(cfg.DataDir + "/blobs")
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

	srv, err := server.New(cfg, gdb, backends, webFS)
	if err != nil {
		log.Fatalf("加载存储设置失败: %v", err)
	}
	if err := srv.Run(); err != nil {
		log.Fatalf("启动服务失败: %v", err)
	}
}
