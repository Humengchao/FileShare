// Package db 负责打开数据库(SQLite 或 PostgreSQL)、自动建库、结构迁移与数据搬迁。
package db

import (
	"fmt"
	"log"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"fileshare/internal/models"
)

var gormCfg = &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}

// IsPostgres 判断 DSN 是否为 PostgreSQL 连接串。
func IsPostgres(dsn string) bool {
	return strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://")
}

// Open 打开数据库: dbURL 为空用 dataDir 下的 SQLite;
// 为 postgres:// 时连接 PostgreSQL, 目标库不存在则自动创建。
func Open(dbURL, dataDir string) (*gorm.DB, error) {
	if dbURL == "" {
		return gorm.Open(sqlite.Open(filepath.Join(dataDir, "fileshare.db")), gormCfg)
	}
	if !IsPostgres(dbURL) {
		return nil, fmt.Errorf("不支持的 db_url(目前支持 postgres:// 或留空使用 SQLite): %s", redact(dbURL))
	}
	if err := ensureDatabase(dbURL); err != nil {
		return nil, err
	}
	gdb, err := gorm.Open(postgres.Open(withUTF8(dbURL)), gormCfg)
	if err != nil {
		return nil, fmt.Errorf("连接 PostgreSQL 失败: %w", err)
	}
	return gdb, nil
}

// withUTF8 确保连接串带 client_encoding=UTF8。
// gorm 的 pgx 驱动对无参数 DDL 走 simple protocol, 要求 client_encoding 为 UTF8,
// 否则中文表名/注释会触发 "simple protocol queries must be run with client_encoding=UTF8"。
func withUTF8(dbURL string) string {
	u, err := url.Parse(dbURL)
	if err != nil {
		return dbURL
	}
	q := u.Query()
	if q.Get("client_encoding") == "" {
		q.Set("client_encoding", "UTF8")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// OpenSQLite 直接打开 dataDir 下的 SQLite 库(数据搬迁时的来源端)。
func OpenSQLite(dataDir string) (*gorm.DB, error) {
	return gorm.Open(sqlite.Open(filepath.Join(dataDir, "fileshare.db")), gormCfg)
}

// Migrate 执行全部模型的结构迁移。
func Migrate(gdb *gorm.DB) error {
	return gdb.AutoMigrate(models.All()...)
}

var dbNameRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,62}$`)

// ensureDatabase 目标库不存在时, 连到维护库 postgres 创建它。
func ensureDatabase(dbURL string) error {
	u, err := url.Parse(dbURL)
	if err != nil {
		return fmt.Errorf("解析 db_url 失败: %w", err)
	}
	dbName := strings.TrimPrefix(u.Path, "/")
	if dbName == "" {
		return fmt.Errorf("db_url 缺少数据库名, 例如 …:5432/fileshare")
	}
	if !dbNameRe.MatchString(dbName) {
		return fmt.Errorf("数据库名只允许字母数字下划线: %s", dbName)
	}
	admin := *u
	admin.Path = "/postgres"
	adminDB, err := gorm.Open(postgres.Open(admin.String()), gormCfg)
	if err != nil {
		return fmt.Errorf("连接 PostgreSQL 服务失败(检查地址/账号): %w", err)
	}
	sqlDB, _ := adminDB.DB()
	defer sqlDB.Close()

	var count int64
	if err := adminDB.Raw("SELECT COUNT(*) FROM pg_database WHERE datname = ?", dbName).
		Scan(&count).Error; err != nil {
		return fmt.Errorf("查询数据库列表失败: %w", err)
	}
	if count == 0 {
		// dbName 已过白名单校验, 可安全拼接
		if err := adminDB.Exec(`CREATE DATABASE "` + dbName + `"`).Error; err != nil {
			return fmt.Errorf("自动创建数据库 %s 失败: %w", dbName, err)
		}
		log.Printf("已自动创建 PostgreSQL 数据库: %s", dbName)
	}
	return nil
}

// redact 打印 DSN 时抹掉密码部分。
func redact(dsn string) string {
	if u, err := url.Parse(dsn); err == nil && u.User != nil {
		u.User = url.User(u.User.Username())
		return u.String()
	}
	return "(无法解析)"
}

// MigrateData 把 src(SQLite) 的全部数据搬进 dst(PostgreSQL)。
// dst 必须是空库(nodes 无数据), 迁移完成后修正各表自增序列。
func MigrateData(src, dst *gorm.DB) error {
	if err := Migrate(dst); err != nil {
		return fmt.Errorf("目标库结构迁移失败: %w", err)
	}
	var existing int64
	dst.Model(&models.Node{}).Count(&existing)
	if existing > 0 {
		return fmt.Errorf("目标库已有 %d 条文件记录, 拒绝重复迁移(如需重迁请先清空目标库)", existing)
	}

	copyTable := func(name string, rows any) error {
		if err := src.Find(rows).Error; err != nil {
			return fmt.Errorf("读取 %s 失败: %w", name, err)
		}
		if err := dst.CreateInBatches(rows, 500).Error; err != nil {
			return fmt.Errorf("写入 %s 失败: %w", name, err)
		}
		return nil
	}
	// 依赖顺序: 用户 → 节点 → 其余引用表
	steps := []struct {
		name string
		rows any
	}{
		{"users", &[]models.User{}},
		{"nodes", &[]models.Node{}},
		{"api_tokens", &[]models.ApiToken{}},
		{"daily_downloads", &[]models.DailyDownload{}},
		{"shares", &[]models.Share{}},
		{"favorites", &[]models.Favorite{}},
		{"recents", &[]models.Recent{}},
		{"audit_logs", &[]models.AuditLog{}},
		{"settings", &[]models.Setting{}},
	}
	total := 0
	for _, st := range steps {
		if err := copyTable(st.name, st.rows); err != nil {
			return err
		}
		if v, ok := st.rows.(interface{ Len() int }); ok {
			total += v.Len()
		}
	}
	// 显式插入了自增 ID, 需要把 PostgreSQL 序列拨到 max(id) 之后
	for _, table := range []string{"users", "nodes", "api_tokens", "daily_downloads",
		"shares", "favorites", "recents", "audit_logs"} {
		dst.Exec(fmt.Sprintf(
			`SELECT setval(pg_get_serial_sequence('%s','id'), COALESCE((SELECT MAX(id) FROM %s), 0) + 1, false)`,
			table, table))
	}
	log.Printf("数据迁移完成(会话与分片上传等临时数据不迁移)")
	_ = total
	return nil
}
