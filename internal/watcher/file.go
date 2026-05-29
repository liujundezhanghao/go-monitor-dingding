package watcher

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/nxadm/tail"

	"go-monitor/internal/notifier"
	"go-monitor/internal/types"
)

// FileWatcher 文件 tail 监控器
type FileWatcher struct {
	logPath       string
	source        string
	notifier      *notifier.DingTalkNotifier
	buffer        strings.Builder
	mu            sync.Mutex
	timer         *time.Timer // 3 秒固定窗口定时器，只在首行写入时创建
	firstLineTime time.Time   // buffer 中首次写入的时间
}

// NewFileWatcher 创建文件 tail 监控器
func NewFileWatcher(logPath, source string, n *notifier.DingTalkNotifier) *FileWatcher {
	return &FileWatcher{
		logPath:  logPath,
		source:   source,
		notifier: n,
	}
}

// Start 开始监控文件，阻塞直到 ctx 取消
func (w *FileWatcher) Start(ctx context.Context) {
	if w.logPath == "" {
		slog.Warn("日志路径为空，跳过监控", "source", w.source)
		return
	}

	config := tail.Config{
		Follow:    true,
		ReOpen:    true,
		Poll:      true,
		MustExist: false,
		Location: &tail.SeekInfo{
			Offset: 0,
			Whence: 2, // 从文件末尾开始
		},
	}

	t, err := tail.TailFile(w.logPath, config)
	if err != nil {
		slog.Error("打开日志文件失败", "source", w.source, "path", w.logPath, "error", err)
		return
	}
	defer t.Cleanup()

	slog.Info("开始监控日志文件", "source", w.source, "path", w.logPath)

	for {
		select {
		case <-ctx.Done():
			w.stopTimerAndFlush(ctx)
			slog.Info("文件监控已停止", "source", w.source)
			return
		case line, ok := <-t.Lines:
			if !ok {
				w.stopTimerAndFlush(ctx)
				slog.Warn("日志文件读取通道已关闭", "source", w.source)
				return
			}
			if line.Err != nil {
				slog.Error("读取日志行出错", "source", w.source, "error", line.Err)
				continue
			}

			w.handleLine(ctx, line.Text)
		}
	}
}

// handleLine 将新行追加到缓冲区
// 固定窗口模式：首行触发 3 秒定时器，期间新行只追加不重置定时器
func (w *FileWatcher) handleLine(ctx context.Context, text string) {
	if text == "" {
		return
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	// buffer 累积超过 30 秒，强制发送
	if !w.firstLineTime.IsZero() && time.Since(w.firstLineTime) > 30*time.Second {
		if w.timer != nil {
			w.timer.Stop()
		}
		w.flushLocked(ctx)
	}

	isFirst := w.buffer.Len() == 0
	if isFirst {
		w.firstLineTime = time.Now()
	} else {
		w.buffer.WriteString("\n")
	}
	w.buffer.WriteString(text)

	// 缓冲超过 5000 rune，立即发送，防止内存膨胀
	if utf8.RuneCountInString(w.buffer.String()) > 5000 {
		if w.timer != nil {
			w.timer.Stop()
		}
		w.flushLocked(ctx)
		return
	}

	// 首行写入时启动 3 秒固定窗口定时器，不随后续行重置
	if isFirst {
		if w.timer != nil {
			w.timer.Stop()
		}
		w.timer = time.AfterFunc(3*time.Second, func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.flushLocked(ctx)
		})
	}
}

// stopTimerAndFlush 停止定时器并立即发送缓冲区内容
func (w *FileWatcher) stopTimerAndFlush(ctx context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.timer != nil {
		w.timer.Stop()
	}
	w.flushLocked(ctx)
}

// flushLocked 发送缓冲区内容（调用方必须持有 mu 锁）
func (w *FileWatcher) flushLocked(ctx context.Context) {
	msg := w.buffer.String()
	w.buffer.Reset()
	w.firstLineTime = time.Time{}
	if msg == "" {
		return
	}

	alert := types.Alert{
		Source:    w.source,
		FilePath:  w.logPath,
		Message:   msg,
		Timestamp: time.Now(),
	}

	if err := w.notifier.Send(ctx, alert); err != nil {
		slog.Error("发送告警失败", "source", w.source, "error", err)
	}
}
