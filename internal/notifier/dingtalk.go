package notifier

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"time"

	"go-monitor/internal/config"
	"go-monitor/internal/types"
)

// dingtalkMessage 钉钉消息体
type dingtalkMessage struct {
	MsgType  string       `json:"msgtype"`
	Markdown *markdownMsg `json:"markdown"`
}

type markdownMsg struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// DingTalkNotifier 钉钉告警通知器
type DingTalkNotifier struct {
	cfg           config.Config
	client        *http.Client
	baseURL       string
	publicIP      string    // 外网 IP，缓存 1 小时
	lastIPRefresh time.Time // 上次刷新 IP 的时间
	ipMu          sync.Mutex
	sendTimes     []time.Time // 最近一分钟内的发送时间，用于限流
	rateMu        sync.Mutex
}

// NewDingTalkNotifier 创建钉钉告警通知器
func NewDingTalkNotifier(cfg config.Config) *DingTalkNotifier {
	return &DingTalkNotifier{
		cfg:     cfg,
		client:  &http.Client{Timeout: 5 * time.Second},
		baseURL: cfg.DingTalkWebhook,
	}
}

// getCachedPublicIP 获取外网 IP，缓存 1 小时
func (n *DingTalkNotifier) getCachedPublicIP() string {
	n.ipMu.Lock()
	defer n.ipMu.Unlock()

	// 缓存未过期，直接返回
	if time.Since(n.lastIPRefresh) < 1*time.Hour && n.publicIP != "" {
		return n.publicIP
	}

	ip := n.fetchPublicIP()
	if ip != "" {
		n.publicIP = ip
		n.lastIPRefresh = time.Now()
	}
	if n.publicIP == "" {
		return "unknown"
	}
	return n.publicIP
}

// fetchPublicIP 通过外部服务获取外网 IP，多端点逐一尝试
func (n *DingTalkNotifier) fetchPublicIP() string {
	endpoints := []string{
		"https://checkip.amazonaws.com",
		"https://myip.ipip.net",
		"https://icanhazip.com",
	}

	for _, endpoint := range endpoints {
		ip := n.tryFetchIP(endpoint)
		if ip != "" {
			return ip
		}
	}
	return ""
}

// tryFetchIP 尝试从单个端点获取并提取 IP
func (n *DingTalkNotifier) tryFetchIP(endpoint string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ""
	}

	resp, err := n.client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	if err != nil {
		return ""
	}

	ip := extractIPv4(string(body))
	if ip != "" {
		slog.Info("获取外网 IP 成功", "endpoint", endpoint, "ip", ip)
	}
	return ip
}

var ipv4RE = regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`)

// extractIPv4 从文本中提取第一个 IPv4 地址
func extractIPv4(text string) string {
	return ipv4RE.FindString(text)
}

// Send 发送告警消息到钉钉，每分钟最多 10 条，超出的直接丢弃
func (n *DingTalkNotifier) Send(ctx context.Context, alert types.Alert) error {
	if !n.cfg.DingTalkEnabled || n.cfg.DingTalkWebhook == "" {
		slog.Debug("钉钉告警未启用")
		return nil
	}

	// 限流：一分钟内最多 10 条
	if !n.allow() {
		slog.Warn("钉钉告警限流，丢弃消息", "source", alert.Source)
		return nil
	}

	timestamp := time.Now().UnixMilli()
	sign := n.sign(strconv.FormatInt(timestamp, 10))

	// 拼接带签名参数的 URL
	targetURL := fmt.Sprintf("%s&timestamp=%d&sign=%s", n.baseURL, timestamp, sign)

	// 截断过长消息（按 rune 截断，避免破坏多字节 UTF-8 字符）
	msg := alert.Message
	maxChars := n.cfg.MessageMaxChars
	if maxChars <= 0 {
		maxChars = 1000
	}
	runes := []rune(msg)
	if len(runes) > maxChars {
		msg = string(runes[:maxChars]) + "..."
	}

	text := fmt.Sprintf("## 🚨 日志监控告警\n\n"+
		"- **服务器**: %s\n"+
		"- **来源**: %s\n"+
		"- **路径**: %s\n"+
		"- **时间**: %s\n\n"+
		"### 日志内容\n```\n%s\n```",
		n.getCachedPublicIP(),
		alert.Source,
		alert.FilePath,
		alert.Timestamp.Format("2006-01-02 15:04:05"),
		msg,
	)

	dm := dingtalkMessage{
		MsgType: "markdown",
		Markdown: &markdownMsg{
			Title: fmt.Sprintf("[%s] 监控告警", alert.Source),
			Text:  text,
		},
	}

	body, err := json.Marshal(dm)
	if err != nil {
		return fmt.Errorf("marshal dingtalk message: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create dingtalk request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := n.client.Do(req)
	if err != nil {
		return fmt.Errorf("send dingtalk request: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("dingtalk returned status %d: %s", resp.StatusCode, string(respBody))
	}

	slog.Info("钉钉告警已发送", "source", alert.Source, "response", string(respBody))
	return nil
}

// allow 限流检查，一分钟内最多 10 条，返回 true 表示允许发送
func (n *DingTalkNotifier) allow() bool {
	n.rateMu.Lock()
	defer n.rateMu.Unlock()

	cutoff := time.Now().Add(-time.Minute)

	// 清理过期的时间戳
	i := 0
	for _, t := range n.sendTimes {
		if t.After(cutoff) {
			break
		}
		i++
	}
	n.sendTimes = n.sendTimes[i:]

	if len(n.sendTimes) >= 10 {
		return false
	}

	n.sendTimes = append(n.sendTimes, time.Now())
	return true
}

// sign 生成钉钉 HMAC-SHA256 签名
func (n *DingTalkNotifier) sign(timestamp string) string {
	if n.cfg.DingTalkSecret == "" {
		return ""
	}
	stringToSign := timestamp + "\n" + n.cfg.DingTalkSecret
	h := hmac.New(sha256.New, []byte(n.cfg.DingTalkSecret))
	h.Write([]byte(stringToSign))
	signData := h.Sum(nil)
	return url.QueryEscape(base64.StdEncoding.EncodeToString(signData))
}
