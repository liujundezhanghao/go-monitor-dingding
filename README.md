<p align="center">
  <h1 align="center">🔍 Go-Monitor</h1>
  <p align="center">
    <strong>轻量级服务器日志监控告警系统</strong>
    <br/>
    <em>Tail logs. Detect issues. Alert instantly.</em>
  </p>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.25+-00ADD8?logo=go&logoColor=white" alt="Go Version"/>
  <img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="License"/>
  <img src="https://img.shields.io/badge/platform-Linux%20%7C%20macOS-lightgrey" alt="Platform"/>
</p>

---

[English](#english) | [中文](#chinese)

---

<h2 id="chinese">🇨🇳 中文</h2>

### 这是什么？

Go-Monitor 是一个为 **LAMP / LEMP 运维场景** 设计的轻量级日志监控告警工具。它会实时 tail 服务器日志文件（PHP-FPM 慢日志、PHP 错误日志、MySQL 慢查询日志、Nginx 错误日志），并轮询 Redis 慢日志，发现异常后通过**钉钉机器人**推送告警。

不需要 ELK、不需要 Prometheus、不需要 Loki——一个二进制文件 + 一个 `.env` 文件即可运行。

### 特性

- 🎯 **5 种日志源开箱即用**——PHP-FPM / PHP Error / MySQL Slow / Nginx Error / Redis Slowlog
- ⏱️ **3 秒固定窗口聚合**——连续的日志行合并为一条告警，避免消息碎片化
- 🌐 **外网 IP 自动检测**——多台服务器时一眼知道是哪台出了问题
- 🔁 **Redis 慢日志去重**——基于自增 ID，重启不重复告警历史日志
- ⚡ **高并发安全**——每个日志源独立 goroutine + 独立锁，互不干扰
- 🛡️ **多重保护**——钉钉限流（每分钟 10 条）、消息截断（按 rune）、缓冲区 30 秒超时强制发送
- 🔐 **HMAC-SHA256 签名**——支持钉钉加签安全模式
- 🚀 **单二进制部署**——编译出来丢服务器上配好 `.env` 就跑

### 架构

```
┌─────────────────────────────────────────────────────┐
│                     Go-Monitor                       │
│                                                      │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐           │
│  │FileWatcher│  │FileWatcher│  │FileWatcher│  ...     │
│  │ php-fpm  │  │  mysql   │  │  nginx   │           │
│  └────┬─────┘  └────┬─────┘  └────┬─────┘           │
│       │             │             │                  │
│       ▼             ▼             ▼                  │
│  ┌──────────────────────────────────────┐           │
│  │         DingTalkNotifier              │           │
│  │  · 限流 (10/min)  · 消息截断         │           │
│  │  · 外网IP       · HMAC 签名         │           │
│  └────────────────┬─────────────────────┘           │
│                   │                                  │
└───────────────────┼──────────────────────────────────┘
                    ▼
             ┌─────────────┐
             │  钉钉机器人   │
             └─────────────┘
                    │
    ┌───────────────┼───────────────┐
    │               │               │
    ▼               ▼               ▼
 ┌─────┐       ┌─────┐       ┌─────┐
 │Redis│       │MySQL│       │Nginx│
 │Slow │       │Slow │       │Error│
 │ Log │       │ Log │       │ Log │
 └─────┘       └─────┘       └─────┘
```

### 快速开始

#### 1. 编译

```bash
git clone https://github.com/yourname/go-monitor.git
cd go-monitor
go build -o monitor ./cmd/monitor/
```

#### 2. 配置

复制 `.env.example` 为 `.env`，按需修改：

```bash
cp .env.example .env
vim .env
```

`.env` 示例：

```env
# 钉钉机器人
DINGTALK_ENABLED=true
DINGTALK_WEBHOOK=https://oapi.dingtalk.com/robot/send?access_token=xxx
DINGTALK_SECRET=SECxxx

# 日志文件路径（不需要的留空即可）
PHP_FPM_SLOW_LOG=/var/log/php-fpm/slow.log
PHP_ERROR_LOG=/var/log/php-fpm/error.log
MYSQL_SLOW_LOG=/var/log/mysql/slow.log
NGINX_ERROR_LOG=/var/log/nginx/error.log

# Redis 慢日志（留空则不启用）
REDIS_ADDR=127.0.0.1:6379
REDIS_PASSWORD=
REDIS_DB=0
REDIS_SLOWLOG_COUNT=10
REDIS_POLL_INTERVAL=10
```

#### 3. 运行

```bash
./monitor
```

推荐使用 systemd 管理：

```ini
[Unit]
Description=Go-Monitor Log Monitoring Service
After=network.target

[Service]
Type=simple
User=nobody
WorkingDirectory=/opt/go-monitor
ExecStart=/opt/go-monitor/monitor
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
```

### 配置项

| 环境变量 | 说明 | 默认值 |
|----------|------|--------|
| `DINGTALK_ENABLED` | 是否启用钉钉 | `true` |
| `DINGTALK_WEBHOOK` | 钉钉 Webhook 地址 | - |
| `DINGTALK_SECRET` | 钉钉加签密钥 | - |
| `MESSAGE_MAX_CHARS` | 消息最大字符数 | `1000` |
| `PHP_FPM_SLOW_LOG` | PHP-FPM 慢日志路径 | `/var/log/php-fpm/slow.log` |
| `PHP_ERROR_LOG` | PHP 错误日志路径 | 空（不启用） |
| `MYSQL_SLOW_LOG` | MySQL 慢日志路径 | `/var/log/mysql/slow.log` |
| `NGINX_ERROR_LOG` | Nginx 错误日志路径 | `/var/log/nginx/error.log` |
| `REDIS_ADDR` | Redis 地址 | `127.0.0.1:6379` |
| `REDIS_PASSWORD` | Redis 密码 | 空 |
| `REDIS_DB` | Redis 数据库编号 | `0` |
| `REDIS_SLOWLOG_COUNT` | 每次获取慢日志条数 | `10` |
| `REDIS_POLL_INTERVAL` | Redis 轮询间隔（秒） | `10` |

### 告警消息示例

```
日志监控告警
• 服务器: 1.2.3.4
• 来源: redis
• 路径: SLOWLOG (id=61680)
• 时间: 2026-05-29 16:41:08

日志内容
时间: 2026-05-29 16:40:46, 耗时: 44.09ms
命令: KEYS watch:*
```

### 日志聚合机制

文件监控采用 **3 秒固定窗口**：

```
时间轴:  0s     1s     2s     3s
          │      │      │      │
        行1 ──→ 行2 ──→ 行3 ──→ [合并发送]
       (启动定时器, 不重置)
                                │
                              4s
                               行4 ──→ 新窗口开始
```

- 首行到达 → 启动 3 秒定时器
- 定时器不随新行重置
- buffer 超过 **5000 字符** 或累积超过 **30 秒** → 强制发送

### 对比

| | Go-Monitor | ELK | Grafana Loki | Prometheus |
|---|---|---|---|---|
| 部署复杂度 | ⭐ 单二进制 | ⭐⭐⭐⭐⭐ | ⭐⭐⭐⭐ | ⭐⭐⭐ |
| 内存占用 | ~10 MB | ~2 GB+ | ~500 MB | ~500 MB |
| PHP-FPM 慢日志 | ✅ 原生 | 需配置 | 需配置 | ❌ |
| Redis 慢日志 | ✅ 原生 | 需配置 | 需配置 | 需 exporter |
| 钉钉通知 | ✅ 原生 | 需插件 | 需 Alertmanager | 需 Alertmanager |
| 适用场景 | 小团队/单机 | 大型集群 | 中型集群 | 指标监控 |

### 许可证

MIT License

---

<h2 id="english">🇺🇸 English</h2>

### What is Go-Monitor?

Go-Monitor is a lightweight log monitoring and alerting tool designed for **LAMP / LEMP operations**. It tails server log files in real time (PHP-FPM slow log, PHP error log, MySQL slow query log, Nginx error log) and polls Redis slow logs, pushing alerts via **DingTalk (DingTalk)** webhook when anomalies are detected.

No ELK, no Prometheus, no Loki required—just a single binary and a `.env` file.

### Features

- 🎯 **5 log sources out of the box**—PHP-FPM / PHP Error / MySQL Slow / Nginx Error / Redis Slowlog
- ⏱️ **3-second fixed-window aggregation**—consecutive log lines are merged into one alert, avoiding message fragmentation
- 🌐 **Auto-detect public IP**—identify which server has the issue at a glance
- 🔁 **Redis slowlog dedup**—incremental ID-based, no duplicate alerts on restart
- ⚡ **Concurrency-safe**—each log source runs in its own goroutine with independent locking
- 🛡️ **Built-in protections**—rate limiting (10/min), rune-aware truncation, 30-second buffer timeout
- 🔐 **HMAC-SHA256 signing**—supports DingTalk's secure mode
- 🚀 **Single binary deployment**—compile, drop it on a server, configure `.env`, done

### Quick Start

#### 1. Build

```bash
git clone https://github.com/yourname/go-monitor.git
cd go-monitor
go build -o monitor ./cmd/monitor/
```

#### 2. Configure

Copy `.env.example` to `.env` and edit:

```bash
cp .env.example .env
vim .env
```

#### 3. Run

```bash
./monitor
```

### Configuration

| Env Variable | Description | Default |
|---|---|---|
| `DINGTALK_ENABLED` | Enable DingTalk alerts | `true` |
| `DINGTALK_WEBHOOK` | DingTalk webhook URL | - |
| `DINGTALK_SECRET` | DingTalk signing secret | - |
| `MESSAGE_MAX_CHARS` | Max message length (runes) | `1000` |
| `PHP_FPM_SLOW_LOG` | PHP-FPM slow log path | `/var/log/php-fpm/slow.log` |
| `PHP_ERROR_LOG` | PHP error log path | (disabled) |
| `MYSQL_SLOW_LOG` | MySQL slow log path | `/var/log/mysql/slow.log` |
| `NGINX_ERROR_LOG` | Nginx error log path | `/var/log/nginx/error.log` |
| `REDIS_ADDR` | Redis address | `127.0.0.1:6379` |
| `REDIS_PASSWORD` | Redis password | (none) |
| `REDIS_DB` | Redis DB number | `0` |
| `REDIS_SLOWLOG_COUNT` | Slowlog entries per poll | `10` |
| `REDIS_POLL_INTERVAL` | Redis poll interval (seconds) | `10` |

### License

MIT License
# go-monitor-dingding
