package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

type OSSConfig struct {
	Enabled         bool   `yaml:"enabled"`
	Endpoint        string `yaml:"endpoint"`
	Bucket          string `yaml:"bucket"`
	AccessKeyID     string `yaml:"access_key_id"`
	AccessKeySecret string `yaml:"access_key_secret"`
	Prefix          string `yaml:"prefix"`
}

type Config struct {
	Listen         string    `yaml:"listen"`
	DataDir        string    `yaml:"data_dir"`
	DBURL          string    `yaml:"db_url"`          // 留空=SQLite; postgres://user:pass@host:port/dbname 用 PG
	DefaultAccess  string    `yaml:"default_access"`  // 根目录默认权限: public / login / private
	DefaultStorage string    `yaml:"default_storage"` // 新上传文件默认存储: local / oss
	MaxStorageGB   float64   `yaml:"max_storage_gb"`  // 本地磁盘容量上限, 0=不限
	MaxUploadMB    float64   `yaml:"max_upload_mb"`   // 单文件上传上限, 0=不限
	OSS            OSSConfig `yaml:"oss"`
}

const defaultYAML = `# FileShare 配置文件
listen: ":8080"
data_dir: "./data"          # 本地文件/缩略图/分片临时目录; 未配 db_url 时 SQLite 也放这里
# db_url: ""                # 留空用 SQLite; 填 postgres://user:pass@host:5432/fileshare 用 PostgreSQL
                            # (库不存在会自动创建; 推荐通过环境变量 FS_DB_URL 传入以免密码落盘)
default_access: "public"    # 根目录默认权限: public(公开) / login(登录可下载) / private(仅管理员)
default_storage: "local"    # 新上传文件默认存储位置: local / oss
max_storage_gb: 50          # 本地磁盘容量上限(GB), 0 表示不限制; 管理页可动态覆盖
max_upload_mb: 4096         # 单文件上传大小上限(MB), 0 表示不限制

# 阿里云对象存储(OSS), enabled 设为 true 并填好凭证后即可使用
oss:
  enabled: false
  endpoint: "oss-cn-hangzhou.aliyuncs.com"
  bucket: ""
  access_key_id: ""
  access_key_secret: ""
  prefix: "fileshare/"      # 存放在 bucket 内的路径前缀
`

// applyEnvOverrides 用环境变量覆盖配置文件, 密钥类配置推荐只走环境变量,
// 这样 config.yaml 里可以不出现任何敏感信息。
func applyEnvOverrides(cfg *Config) {
	set := func(key string, dst *string) {
		if v := os.Getenv(key); v != "" {
			*dst = v
		}
	}
	set("FS_LISTEN", &cfg.Listen)
	set("FS_DATA_DIR", &cfg.DataDir)
	set("FS_DB_URL", &cfg.DBURL)
	set("FS_OSS_ENDPOINT", &cfg.OSS.Endpoint)
	set("FS_OSS_BUCKET", &cfg.OSS.Bucket)
	set("FS_OSS_PREFIX", &cfg.OSS.Prefix)
	set("FS_OSS_ACCESS_KEY_ID", &cfg.OSS.AccessKeyID)
	set("FS_OSS_ACCESS_KEY_SECRET", &cfg.OSS.AccessKeySecret)
	if v := os.Getenv("FS_OSS_ENABLED"); v != "" {
		cfg.OSS.Enabled = v == "1" || v == "true"
	}
}

// Load 读取配置文件；文件不存在时写出默认配置再读取。
// 环境变量优先级高于配置文件(见 applyEnvOverrides)。
func Load(path string) (*Config, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.WriteFile(path, []byte(defaultYAML), 0o644); err != nil {
			return nil, fmt.Errorf("写入默认配置失败: %w", err)
		}
		fmt.Printf("已生成默认配置文件 %s\n", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg := &Config{}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("解析配置失败: %w", err)
	}
	applyEnvOverrides(cfg)
	if cfg.Listen == "" {
		cfg.Listen = ":8080"
	}
	if cfg.DataDir == "" {
		cfg.DataDir = "./data"
	}
	switch cfg.DefaultAccess {
	case "public", "login", "private":
	default:
		cfg.DefaultAccess = "public"
	}
	if cfg.DefaultStorage != "oss" {
		cfg.DefaultStorage = "local"
	}
	if cfg.DefaultStorage == "oss" && !cfg.OSS.Enabled {
		return nil, fmt.Errorf("default_storage 为 oss 但 oss.enabled 未开启")
	}
	return cfg, nil
}

func (c *Config) MaxStorageBytes() int64 {
	return int64(c.MaxStorageGB * 1024 * 1024 * 1024)
}

func (c *Config) MaxUploadBytes() int64 {
	return int64(c.MaxUploadMB * 1024 * 1024)
}
