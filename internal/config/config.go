package config

import (
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

// Config 应用配置结构体
type Config struct {
	// 钉钉
	DingTalkEnabled    bool
	DingTalkWebhook    string
	DingTalkSecret     string
	MessageMaxChars    int // 钉钉消息最大字符数（按 rune 计）

	// 日志路径
	PHPFPMSlowLog string
	PHPErrorLog   string
	MySQLSlowLog  string
	NginxErrorLog string

	// Redis
	RedisAddr         string
	RedisPassword     string
	RedisDB           int
	RedisSlowlogCount int64
	RedisPollInterval time.Duration
}

// Load 从 .env 文件加载配置，缺失字段使用默认值
func Load() (*Config, error) {
	// 先加载 .env 文件，找不到也不报错（允许纯环境变量方式运行）
	_ = godotenv.Load()

	cfg := &Config{
		DingTalkEnabled:   getEnvBool("DINGTALK_ENABLED", true),
		DingTalkWebhook:   getEnv("DINGTALK_WEBHOOK", ""),
		DingTalkSecret:    getEnv("DINGTALK_SECRET", ""),
		MessageMaxChars:   getEnvInt("MESSAGE_MAX_CHARS", 1000),
		PHPFPMSlowLog:     getEnv("PHP_FPM_SLOW_LOG", "/var/log/php-fpm/slow.log"),
		PHPErrorLog:       getEnv("PHP_ERROR_LOG", ""),
		MySQLSlowLog:      getEnv("MYSQL_SLOW_LOG", "/var/log/mysql/slow.log"),
		NginxErrorLog:     getEnv("NGINX_ERROR_LOG", "/var/log/nginx/error.log"),
		RedisAddr:         getEnv("REDIS_ADDR", "127.0.0.1:6379"),
		RedisPassword:     getEnv("REDIS_PASSWORD", ""),
		RedisDB:           getEnvInt("REDIS_DB", 0),
		RedisSlowlogCount: int64(getEnvInt("REDIS_SLOWLOG_COUNT", 10)),
		RedisPollInterval: time.Duration(getEnvInt("REDIS_POLL_INTERVAL", 10)) * time.Second,
	}

	return cfg, nil
}

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func getEnvBool(key string, defaultVal bool) bool {
	val := os.Getenv(key)
	if val == "" {
		return defaultVal
	}
	b, err := strconv.ParseBool(val)
	if err != nil {
		return defaultVal
	}
	return b
}

func getEnvInt(key string, defaultVal int) int {
	val := os.Getenv(key)
	if val == "" {
		return defaultVal
	}
	i, err := strconv.Atoi(val)
	if err != nil {
		return defaultVal
	}
	return i
}
