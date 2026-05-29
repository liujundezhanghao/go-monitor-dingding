package watcher

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"go-monitor/internal/config"
	"go-monitor/internal/notifier"
	"go-monitor/internal/types"
)

// RedisWatcher Redis 慢日志监控器
type RedisWatcher struct {
	cfg      config.Config
	rdb      *redis.Client
	notifier *notifier.DingTalkNotifier
	lastID   int64
	lastIDMu sync.RWMutex
}

// NewRedisWatcher 创建 Redis 慢日志监控器
func NewRedisWatcher(cfg config.Config, rdb *redis.Client, n *notifier.DingTalkNotifier) *RedisWatcher {
	return &RedisWatcher{
		cfg:      cfg,
		rdb:      rdb,
		notifier: n,
	}
}

// Start 开始轮询 Redis 慢日志，阻塞直到 ctx 取消
func (w *RedisWatcher) Start(ctx context.Context) {
	if w.cfg.RedisAddr == "" {
		slog.Warn("Redis 地址为空，跳过 Redis 慢日志监控")
		return
	}

	slog.Info("开始监控 Redis 慢日志", "addr", w.cfg.RedisAddr, "interval", w.cfg.RedisPollInterval)

	ticker := time.NewTicker(w.cfg.RedisPollInterval)
	defer ticker.Stop()

	// 首轮初始化 lastID，不告警
	w.initLastID(ctx)

	for {
		select {
		case <-ctx.Done():
			slog.Info("Redis 慢日志监控已停止")
			return
		case <-ticker.C:
			w.poll(ctx)
		}
	}
}

// initLastID 初始化 lastID，取当前最新慢日志 ID，避免重启后重复告警
func (w *RedisWatcher) initLastID(ctx context.Context) {
	entries, err := w.fetchSlowlog(ctx)
	if err != nil {
		slog.Error("初始化 Redis slowlog 失败", "error", err)
		return
	}

	if len(entries) > 0 {
		w.lastIDMu.Lock()
		w.lastID = entries[0].id
		w.lastIDMu.Unlock()
		slog.Info("Redis slowlog 初始化完成", "last_id", entries[0].id)
	}
}

// slowlogEntry Redis 慢日志记录
type slowlogEntry struct {
	id        int64
	timestamp int64 // Unix 时间戳（秒）
	duration  int64 // 执行耗时（微秒）
	command   string
}

// fetchSlowlog 获取 Redis 慢日志
func (w *RedisWatcher) fetchSlowlog(ctx context.Context) ([]slowlogEntry, error) {
	count := w.cfg.RedisSlowlogCount
	if count <= 0 {
		count = 10
	}

	result, err := w.rdb.Do(ctx, "SLOWLOG", "GET", count).Result()
	if err != nil {
		return nil, fmt.Errorf("SLOWLOG GET %d: %w", count, err)
	}

	// SLOWLOG GET 返回 [][id, timestamp, duration, command_args]
	entries, ok := result.([]any)
	if !ok {
		return nil, nil
	}

	var list []slowlogEntry
	for _, e := range entries {
		entrySlice, ok := e.([]any)
		if !ok || len(entrySlice) < 4 {
			continue
		}

		id := mustInt64(entrySlice[0])
		timestamp := mustInt64(entrySlice[1])
		duration := mustInt64(entrySlice[2])

		// 解析命令参数
		var cmdStr string
		if cmdArgs, ok := entrySlice[3].([]any); ok {
			var parts []string
			for _, arg := range cmdArgs {
				parts = append(parts, fmt.Sprintf("%v", arg))
			}
			cmdStr = strings.Join(parts, " ")
		}

		list = append(list, slowlogEntry{
			id:        id,
			timestamp: timestamp,
			duration:  duration,
			command:   cmdStr,
		})
	}

	return list, nil
}

// poll 执行一次轮询，发现新慢日志则告警
func (w *RedisWatcher) poll(ctx context.Context) {
	entries, err := w.fetchSlowlog(ctx)
	if err != nil {
		slog.Error("获取 Redis slowlog 失败", "error", err)
		return
	}

	if len(entries) == 0 {
		return
	}

	// 过滤出新记录（ID > lastID）
	w.lastIDMu.RLock()
	currentLastID := w.lastID
	w.lastIDMu.RUnlock()

	var newEntries []slowlogEntry
	maxID := currentLastID
	for _, e := range entries {
		if e.id > currentLastID {
			newEntries = append(newEntries, e)
		}
		if e.id > maxID {
			maxID = e.id
		}
	}

	if maxID > currentLastID {
		w.lastIDMu.Lock()
		w.lastID = maxID
		w.lastIDMu.Unlock()
	}

	for _, e := range newEntries {
		slowTime := time.Unix(e.timestamp, 0).Format("2006-01-02 15:04:05")
		msg := fmt.Sprintf("时间: %s, 耗时: %.2fms\n命令: %s", slowTime, float64(e.duration)/1000, e.command)

		alert := types.Alert{
			Source:    "redis",
			FilePath:  fmt.Sprintf("SLOWLOG (id=%d)", e.id),
			Message:   msg,
			Timestamp: time.Now(),
		}

		if err := w.notifier.Send(ctx, alert); err != nil {
			slog.Error("发送 Redis 告警失败", "slowlog_id", e.id, "error", err)
		} else {
			slog.Info("Redis 慢日志告警已发送", "slowlog_id", e.id, "duration_us", e.duration)
		}
	}
}

func mustInt64(v any) int64 {
	switch val := v.(type) {
	case int64:
		return val
	case int:
		return int64(val)
	case string:
		n, _ := strconv.ParseInt(val, 10, 64)
		return n
	default:
		return 0
	}
}
