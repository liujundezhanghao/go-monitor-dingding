---
name: go-monitor-system
overview: 用 Go 构建一个守护进程形式的日志监控系统，持续 tail 监控 PHP-FPM 慢日志、MySQL 慢日志、Nginx 错误日志文件，并通过 Redis SLOWLOG GET 命令轮询 Redis 慢查询，发现新日志时通过钉钉 Webhook（带加签）实时告警。所有配置通过 .env 文件管理。
todos:
  - id: init-project
    content: 初始化 Go 项目结构：go.mod、.gitignore、.env.example、目录骨架
    status: completed
  - id: config-module
    content: 实现配置模块 internal/config/config.go，从 .env 加载所有配置字段并设置默认值
    status: completed
    dependencies:
      - init-project
  - id: dingtalk-notifier
    content: 实现钉钉告警模块 internal/notifier/dingtalk.go，含 HMAC-SHA256 签名和消息发送
    status: completed
    dependencies:
      - init-project
  - id: file-watcher
    content: 实现文件 tail 监控器 internal/watcher/file.go，支持 PHP-FPM/MySQL/Nginx 日志实时监控
    status: completed
    dependencies:
      - dingtalk-notifier
      - config-module
  - id: redis-watcher
    content: 实现 Redis 慢日志监控器 internal/watcher/redis.go，基于 SLOWLOG GET 轮询并去重
    status: completed
    dependencies:
      - dingtalk-notifier
      - config-module
  - id: main-entry
    content: 实现入口 cmd/monitor/main.go：加载配置、启动全部 watcher、信号监听优雅退出
    status: completed
    dependencies:
      - file-watcher
      - redis-watcher
---

## 产品概述

一个 Go 语言编写的轻量级服务监控系统，以守护进程方式持续监控 PHP-FPM 慢日志、MySQL 慢日志、Nginx 错误日志（502/异常）和 Redis 慢日志，发现异常时通过钉钉机器人实时推送告警消息。

## 核心功能

- **文件日志实时监控**：使用 tail -f 方式持续读取 PHP-FPM 慢日志、MySQL 慢日志、Nginx 错误日志的新增行，一旦有新日志立即触发告警
- **Redis 慢日志轮询**：定期通过 SLOWLOG GET 命令拉取 Redis 慢查询记录，有新记录时触发告警
- **钉钉机器人告警**：支持 Webhook + HMAC-SHA256 加签方式发送钉钉群消息
- **.env 配置驱动**：所有日志路径、Redis 连接、钉钉配置统一通过 .env 文件管理，格式清晰易维护
- **并发监控**：四种日志源独立 goroutine 并发监控，互不阻塞
- **优雅退出**：支持 SIGINT/SIGTERM 信号，收到信号后释放资源并退出

## 技术选型

| 组件 | 选型 | 说明 |
| --- | --- | --- |
| 语言 | Go 1.21+ | 并发性能好，适合守护进程 |
| 配置管理 | `github.com/joho/godotenv` | 轻量 .env 解析，无额外依赖 |
| 文件 tail | `github.com/nxadm/tail` | 成熟的 Go tail 库，支持文件轮转 |
| Redis 客户端 | `github.com/redis/go-redis/v9` | 官方推荐客户端，支持 SLOWLOG 命令 |
| 钉钉签名 | `crypto/hmac` + `crypto/sha256` + `encoding/base64` | 标准库实现，零外部依赖 |
| 进程管理 | `os/signal` + `context` | 标准库优雅退出 |


## 实现方案

### 整体架构

```mermaid
graph TB
    subgraph 入口
        A[main.go] --> B[加载 .env 配置]
        B --> C[初始化 Context + 信号监听]
    end

    subgraph 监控层
        C --> D[fileWatcher: PHP-FPM slow log]
        C --> E[fileWatcher: MySQL slow log]
        C --> F[fileWatcher: Nginx error log]
        C --> G[redisWatcher: Redis SLOWLOG]
    end

    subgraph 告警层
        D --> H[notifier 通道]
        E --> H
        F --> H
        G --> H
        H --> I[钉钉机器人]
    end

    subgraph 退出
        J[SIGINT/SIGTERM] --> K[ctx.Cancel]
        K --> L[各 goroutine 退出]
    end
```

### 核心设计决策

1. **统一告警通道**：所有 watcher 通过同一个 `chan Alert` 发送告警，单 goroutine 消费并调用钉钉接口，避免并发发送时的签名竞争和不必要的外部调用压力。

2. **文件 watch 模式**：使用 `tail` 库而不是自己实现 `tail -f`，该库已处理文件轮转（logrotate）场景，whence 和 seek 逻辑成熟。

3. **Redis 慢日志幂等去重**：SLOWLOG GET 返回的每条记录有唯一 ID，内存中维护 `lastSeenID`，只推送比它大的新记录，重启后从当前最新 ID 开始（丢失的中间记录不回溯，符合"一旦出现新日志就告警"的语义）。

4. **告警内容精简**：截取日志前 500 字符发送，避免超长日志导致钉钉消息超限，尾部追加 `...` 标识截断。

### 执行细节

- **性能**：文件 tail 为每行回调，回调中仅做字符串简单匹配后扔进 channel，不做阻塞操作；钉钉发送在独立 goroutine 中，网络超时 5 秒。
- **日志**：使用标准库 `log/slog`，输出到 stdout，由 systemd/journald 收集，生产环境可重定向。
- **向后兼容**：.env 配置只增不减字段，新增配置项提供默认值。告警消息格式固定，扩展字段追加到末尾。
- **Redis 慢日志轮询间隔**：默认 10 秒，可通过 .env 配置，避免对 Redis 压力过大。

### 目录结构

```
go-monitor/
├── .env.example                 # [NEW] 配置模板，含所有字段及注释
├── .env                         # [NEW] 用户实际配置（gitignore）
├── .gitignore                   # [NEW] 忽略 .env 和二进制文件
├── go.mod                       # [NEW] Go module 定义
├── go.sum                       # [NEW] 依赖锁定
├── cmd/
│   └── monitor/
│       └── main.go              # [NEW] 入口：加载配置 → 创建 notifier → 启动 watchers → 等待退出
└── internal/
    ├── config/
    │   └── config.go            # [NEW] 配置结构体 + Load() 函数，从 .env 读取所有配置项
    ├── notifier/
    │   └── dingtalk.go          # [NEW] 钉钉告警通知：HMAC-SHA256 签名 + POST 消息
    ├── watcher/
    │   ├── file.go              # [NEW] 文件 tail 监控器：tail 文件新行并发送告警
    │   └── redis.go             # [NEW] Redis 慢日志监控器：轮询 SLOWLOG GET，去重后告警
    └── types/
        └── alert.go             # [NEW] 告警消息结构体定义
```

### 关键数据结构

```
// internal/types/alert.go
type Alert struct {
    Source    string    // "php-fpm" | "mysql" | "nginx" | "redis"
    Message   string    // 日志/慢查询原文（截断后）
    Timestamp time.Time
}

// internal/config/config.go
type Config struct {
    // 钉钉
    DingTalkEnabled  bool
    DingTalkWebhook  string
    DingTalkSecret   string

    // 日志路径
    PHPFPMSlowLog  string
    MySQLSlowLog   string
    NginxErrorLog  string

    // Redis
    RedisAddr          string
    RedisPassword      string
    RedisDB            int
    RedisSlowlogCount  int64     // SLOWLOG GET N，默认 10
    RedisPollInterval  time.Duration // 轮询间隔，默认 10s
}
```

```
// internal/notifier/dingtalk.go
// Notifier 接口
type Notifier interface {
    Send(ctx context.Context, alert types.Alert) error
}
// DingTalkNotifier 实现 Notifier，含 webhook + secret
func NewDingTalkNotifier(cfg config.Config) *DingTalkNotifier

// internal/watcher/file.go
// 创建文件 tail watcher
func NewFileWatcher(logPath, source string, notifier notifier.Notifier) *FileWatcher
// 开始监控，阻塞直到 ctx 取消
func (w *FileWatcher) Start(ctx context.Context)

// internal/watcher/redis.go
// 创建 Redis slowlog watcher
func NewRedisWatcher(rdb *redis.Client, cfg config.Config, notifier notifier.Notifier) *RedisWatcher
// 开始轮询，阻塞直到 ctx 取消
func (w *RedisWatcher) Start(ctx context.Context)
```