package types

import "time"

// Alert 告警消息结构体
type Alert struct {
	Source    string    `json:"source"`    // "php-fpm" | "mysql" | "nginx" | "redis"
	FilePath  string    `json:"file_path"` // 日志文件路径（Redis 则为 "SLOWLOG"）
	Message   string    `json:"message"`   // 日志原文（最多 500 字符）
	Timestamp time.Time `json:"timestamp"` // 告警时间
}
