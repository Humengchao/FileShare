package models

import "time"

type User struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	Username  string    `gorm:"uniqueIndex;size:64" json:"username"`
	Password  string    `json:"-"`
	IsAdmin   bool      `json:"is_admin"`
	CreatedAt time.Time `json:"created_at"`
}

type Session struct {
	Token     string `gorm:"primarykey;size:64"`
	UserID    uint
	ExpiresAt time.Time
}

// ApiToken 是给脚本/curl 用的长期访问令牌, 只保存哈希, 明文仅创建时返回一次。
type ApiToken struct {
	ID         uint       `gorm:"primarykey" json:"id"`
	UserID     uint       `gorm:"index" json:"-"`
	Name       string     `gorm:"size:64" json:"name"`
	TokenHash  string     `gorm:"uniqueIndex;size:64" json:"-"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

// Node 是虚拟文件树中的一个节点(文件或文件夹)。
// 文件内容保存在存储后端(本地磁盘或 OSS), StorageKey 指向实际数据。
type Node struct {
	ID                 uint       `gorm:"primarykey" json:"id"`
	ParentID           *uint      `gorm:"index" json:"parent_id"`
	Name               string     `gorm:"size:255;index" json:"name"`
	IsDir              bool       `json:"is_dir"`
	Size               int64      `json:"size"`
	MimeType           string     `gorm:"size:128" json:"mime_type"`
	StorageType        string     `gorm:"size:16" json:"storage_type"` // local / oss
	StorageKey         string     `gorm:"size:256" json:"-"`
	OwnerID            uint       `json:"owner_id"`
	Access             string     `gorm:"size:16;default:''" json:"access"` // "" 继承父级 / public / login / private
	DailyLimit         int        `json:"daily_limit"`                      // 每日下载次数上限, 0=不限
	Downloads          int64      `json:"downloads"`                        // 累计下载次数
	OSSDirectLimit     int        `json:"-"`                                // 匿名用户可获取 OSS 签名直链的总次数, 0=禁止
	OSSDirectDownloads int64      `json:"-"`                                // 已签发的匿名 OSS 直链数
	Deleted            bool       `gorm:"index" json:"-"`
	TrashRoot          bool       `json:"-"`
	DeletedAt          *time.Time `json:"deleted_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// DailyDownload 记录某文件某天的下载次数, 用于每日限额。
type DailyDownload struct {
	ID     uint   `gorm:"primarykey"`
	NodeID uint   `gorm:"index:idx_node_date,unique"`
	Date   string `gorm:"size:10;index:idx_node_date,unique"` // YYYY-MM-DD
	Count  int
}

// Share 是分享外链, 可带提取码、有效期、下载次数上限;
// AllowUpload 打开后成为"收集箱": 访客可以往分享的文件夹里上传。
type Share struct {
	ID           uint       `gorm:"primarykey" json:"id"`
	Token        string     `gorm:"uniqueIndex;size:32" json:"token"`
	NodeID       uint       `json:"node_id"`
	Password     string     `json:"password"` // 提取码, 明文保存以便创建者查看
	ExpiresAt    *time.Time `json:"expires_at"`
	MaxDownloads int        `json:"max_downloads"` // 0=不限
	Downloads    int64      `json:"downloads"`
	AllowUpload  bool       `json:"allow_upload"`
	CreatedBy    uint       `json:"created_by"`
	CreatedAt    time.Time  `json:"created_at"`
}

// Favorite 收藏(置顶)节点。
type Favorite struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	UserID    uint      `gorm:"index:idx_fav,unique" json:"-"`
	NodeID    uint      `gorm:"index:idx_fav,unique" json:"node_id"`
	CreatedAt time.Time `json:"created_at"`
}

// Recent 最近访问(打开/预览/下载)记录, 每用户每节点一条, 更新时间戳。
type Recent struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	UserID    uint      `gorm:"index:idx_recent,unique" json:"-"`
	NodeID    uint      `gorm:"index:idx_recent,unique" json:"node_id"`
	UpdatedAt time.Time `json:"updated_at"`
}

// UploadSession 分片上传会话, 分片临时落在本地磁盘, finish 时合并写入目标存储。
type UploadSession struct {
	ID        string `gorm:"primarykey;size:32" json:"id"`
	UserID    uint   `gorm:"index" json:"-"`
	ParentID  *uint  `json:"parent_id"`
	Name      string `gorm:"size:255" json:"name"`
	Size      int64  `json:"size"`
	Storage   string `gorm:"size:16" json:"storage"`
	ChunkSize int64  `json:"chunk_size"`
	Chunks    int    `json:"chunks"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

// DirectUploadSession 是管理员浏览器直传 OSS 的一次性会话。
// 服务端只把短时、单对象 PUT 签名交给前端，完成后再校验对象大小并创建 Node。
type DirectUploadSession struct {
	ID         string `gorm:"primarykey;size:32"`
	UserID     uint   `gorm:"index"`
	ParentID   *uint
	Name       string `gorm:"size:255"`
	Size       int64
	MimeType   string `gorm:"size:128"`
	StorageKey string `gorm:"size:256;uniqueIndex"`
	Status     string `gorm:"size:16;index"`
	ExpiresAt  time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// AuditLog 操作审计。
type AuditLog struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	UserID    uint      `json:"user_id"`
	Username  string    `gorm:"size:64" json:"username"`
	Action    string    `gorm:"size:32;index" json:"action"`
	Detail    string    `gorm:"size:512" json:"detail"`
	IP        string    `gorm:"size:64" json:"ip"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
}

// Setting 站点级键值设置(站名/公告/回收站保留天数等), 管理页可改。
type Setting struct {
	Key   string `gorm:"primarykey;size:64" json:"key"`
	Value string `gorm:"size:4096" json:"value"`
}

// All 返回全部模型, 供 AutoMigrate 与数据迁移使用(注意保持外键依赖顺序)。
func All() []any {
	return []any{
		&User{}, &Session{}, &ApiToken{}, &Node{}, &DailyDownload{},
		&Share{}, &Favorite{}, &Recent{}, &UploadSession{}, &DirectUploadSession{},
		&AuditLog{}, &Setting{},
	}
}
