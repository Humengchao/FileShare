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

// Node 是虚拟文件树中的一个节点(文件或文件夹)。
// 文件内容保存在存储后端(本地磁盘或 OSS), StorageKey 指向实际数据。
type Node struct {
	ID          uint       `gorm:"primarykey" json:"id"`
	ParentID    *uint      `gorm:"index" json:"parent_id"`
	Name        string     `gorm:"size:255;index" json:"name"`
	IsDir       bool       `json:"is_dir"`
	Size        int64      `json:"size"`
	MimeType    string     `gorm:"size:128" json:"mime_type"`
	StorageType string     `gorm:"size:16" json:"storage_type"` // local / oss
	StorageKey  string     `gorm:"size:256" json:"-"`
	OwnerID     uint       `json:"owner_id"`
	Access      string     `gorm:"size:16;default:''" json:"access"` // "" 继承父级 / public / login / private
	DailyLimit  int        `json:"daily_limit"`                      // 每日下载次数上限, 0=不限
	Downloads   int64      `json:"downloads"`                        // 累计下载次数
	Deleted     bool       `gorm:"index" json:"-"`
	TrashRoot   bool       `json:"-"`
	DeletedAt   *time.Time `json:"deleted_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// DailyDownload 记录某文件某天的下载次数, 用于每日限额。
type DailyDownload struct {
	ID     uint   `gorm:"primarykey"`
	NodeID uint   `gorm:"index:idx_node_date,unique"`
	Date   string `gorm:"size:10;index:idx_node_date,unique"` // YYYY-MM-DD
	Count  int
}

// Share 是分享外链, 可带提取码、有效期和下载次数上限。
type Share struct {
	ID           uint       `gorm:"primarykey" json:"id"`
	Token        string     `gorm:"uniqueIndex;size:32" json:"token"`
	NodeID       uint       `json:"node_id"`
	Password     string     `json:"password"` // 提取码, 明文保存以便创建者查看
	ExpiresAt    *time.Time `json:"expires_at"`
	MaxDownloads int        `json:"max_downloads"` // 0=不限
	Downloads    int64      `json:"downloads"`
	CreatedBy    uint       `json:"created_by"`
	CreatedAt    time.Time  `json:"created_at"`
}
