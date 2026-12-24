package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"codexproxy/shared"
)

// Report contains display values only. Raw doctor output and log text never enter the summary.
type Report struct {
	Version, Proxy, HTTP, WebSocket, Advice, Recent, Time, SystemProxy string
}

func (r Report) Summary() string {
	lines := []string{
		"Codex " + r.Version + "  ·  " + r.Time,
		"macOS 代理  " + r.SystemProxy,
		"跟随系统代理  " + r.Proxy,
		"HTTP 访问  " + r.HTTP,
		"WebSocket  " + r.WebSocket,
	}
	if r.Recent != "" {
		lines = append(lines, "近 15 分钟（所有会话）  "+r.Recent)
	}
	return strings.Join(append(lines, r.Advice), "\n")
}

func diagnose(ctx context.Context, home, cli string, endpoint Endpoint, history bool) Report {
	r := Report{Version: "未知", Proxy: "未知", HTTP: "未知", WebSocket: "未知"}
	r.SystemProxy = endpoint.Describe()
	var fallback bool
	if history && ctx.Err() == nil {
		r.Recent, fallback = recentCounts(ctx, home)
	}
	probe, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	out, err := runCLI(probe, home, cli, "doctor", "--network-only", "--json")
	// A failed check may set a nonzero exit code and still provide a valid report.
	switch {
	case ctx.Err() != nil:
		r.Advice = "检查已取消。"
	case probe.Err() == context.DeadlineExceeded:
		r.Advice = "网络检查未在 50 秒内完成。请检查网络和代理后重试。"
	case r.parseDoctor(out):
		r.Advice = shared.Recommend(r.SystemProxy, r.Proxy, r.HTTP, r.WebSocket)
	case err != nil || len(out) == 0:
		r.Advice = "Codex 未返回诊断结果。请确认版本支持网络检查。"
	default:
		r.Advice = "无法读取网络诊断结果。请确认 Codex 可以正常启动并支持网络检查。"
	}
	if fallback {
		r.Advice = "近 15 分钟内有会话改用 HTTP。" + r.Advice
	}
	r.Time = time.Now().Format("15:04:05")
	return r
}

var (
	doctorVersion = regexp.MustCompile(`^(?:codex-cli )?v?([0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,6}(?:-(?:alpha|beta|rc)(?:\.[0-9]{1,5}){0,3})?)$`)
	doctorFlag    = regexp.MustCompile(`(?m)^[ \t]*respect[ _]?system[ _]?proxy[ \t]*[:=][ \t]*(enabled|disabled|true|false)[ \t]*\r?$`)
	doctorOmit    = regexp.MustCompile(`(?m)^(?:endpoint|model provider|provider name|connect timeout|[a-z_]+proxy):[^\n]*`)
	doctorStatus  = regexp.MustCompile(`(?:\bhttp(?:/[12](?:\.\d)?)?|handshake (?:api )?error:|(?:http|handshake)[ _]?status:)[ \t]+([45][0-9]{2})\b`)
	doctorTimeout = regexp.MustCompile(`(?m)timed out|(?:error|handshake|websocket)[: ]+timeout\b|^timeout$`)
	doctorUpgrade = regexp.MustCompile(`(?m)^handshake[ _]?(?:result|status): (?:http )?101\b`)
)

func doctorString(row map[string]any, keys ...string) string {
	for _, key := range keys {
		if s, ok := row[key].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func (r *Report) parseDoctor(data []byte) bool {
	var root map[string]any
	data = bytes.TrimPrefix(bytes.TrimSpace(data), []byte("\xef\xbb\xbf"))
	if len(data) > 2<<20 || json.Unmarshal(data, &root) != nil {
		return false
	}
	switch checks := root["checks"].(type) {
	case []any:
		for _, raw := range checks {
			r.readCheck("", raw)
		}
	case map[string]any:
		for key, raw := range checks {
			r.readCheck(key, raw)
		}
	default:
		return false
	}
	if m := doctorVersion.FindStringSubmatch(doctorString(root, "codexVersion", "codex_version", "version")); m != nil {
		r.Version = m[1]
	}
	return true
}

func doctorDetails(raw any) string {
	var lines []string
	switch v := raw.(type) {
	case string:
		return v
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				lines = append(lines, s)
			}
		}
	case map[string]any:
		for key, item := range v {
			switch item.(type) {
			case string, bool, float64:
				lines = append(lines, fmt.Sprint(key, ": ", item))
			}
		}
	}
	return strings.Join(lines, "\n")
}

func doctorContains(s string, terms ...string) bool {
	for _, term := range terms {
		if strings.Contains(s, term) {
			return true
		}
	}
	return false
}

func (r *Report) readCheck(key string, raw any) {
	row, ok := raw.(map[string]any)
	if !ok {
		return
	}
	if id := doctorString(row, "id", "name"); id != "" {
		key = id
	}
	key = strings.TrimPrefix(strings.ToLower(key), "network.")
	key = strings.NewReplacer("_", "", "-", "", ".", "").Replace(key)
	category := strings.ToLower(doctorString(row, "category"))
	status := strings.ToLower(doctorString(row, "status"))
	success := status == "ok" || status == "success" || status == "pass"
	failed := status == "fail" || status == "failed" || status == "error"
	summary := strings.ToLower(doctorString(row, "summary", "message"))
	info := summary + "\n" + strings.ToLower(doctorDetails(row["details"])+"\n"+doctorDetails(row["detail"]))
	switch {
	case key == "websocketreachability" || key == "websocket" || category == "websocket":
		r.WebSocket = doctorSocket(summary, info, success, failed)
	case key == "providerreachability" || key == "reachability" || key == "http" || category == "reachability":
		switch {
		case doctorContains(summary, "no http endpoint", "not configured", "skipped"):
			r.HTTP = "未检测"
		case success:
			r.HTTP = "可达"
		case doctorContains(info, "proxy authentication required", "http 407"):
			r.HTTP = "代理需认证"
		case doctorContains(info, "tls handshake", "certificate validation"):
			r.HTTP = "证书或 TLS 异常"
		case strings.Contains(info, "timed out"):
			r.HTTP = "连接超时"
		case failed:
			r.HTTP = "检查失败"
		case status == "warn" || status == "warning":
			r.HTTP = "部分异常"
		}
	case key == "env" || key == "environment" || key == "network" || key == "config" || category == "network":
		for _, name := range []string{"respectSystemProxy", "respect_system_proxy"} {
			if flag, ok := row[name].(bool); ok {
				info += "\nrespect system proxy: " + strconv.FormatBool(flag)
			}
		}
		if m := doctorFlag.FindStringSubmatch(info); m != nil {
			r.Proxy = "已关闭"
			if m[1] == "enabled" || m[1] == "true" {
				r.Proxy = "已开启"
			}
		}
	}
}

func doctorSocket(summary, info string, success, failed bool) string {
	// A disabled provider can also return OK. Require independent handshake evidence.
	info = doctorOmit.ReplaceAllString(info, "")
	code := doctorStatus.FindStringSubmatch(info)
	switch {
	case doctorContains(info, "closed immediately", "immediate close code:", "immediately closed"):
		return "握手后立即断开"
	case doctorContains(summary, "not enabled", "not supported", "disabled") ||
		doctorContains(info, "supports websockets: false", "supports_websockets: false", "supportswebsockets: false"):
		return "未启用"
	case strings.Contains(info, "proxy authentication required") || code != nil && code[1] == "407":
		return "代理需认证 (407)"
	case doctorContains(info, "not logged in", "not signed in", "login required", "sign in to", "authentication required"):
		return "需登录"
	case code != nil:
		return "HTTP " + code[1]
	case doctorTimeout.MatchString(info):
		return "握手超时"
	case success && doctorUpgrade.MatchString(info):
		return "握手成功 (101)"
	case success && (doctorContains(summary, "handshake succeeded", "websocket connected") || summary == "connected"):
		return "握手成功"
	case failed || doctorContains(info, "websocket failed", "connection failed", "setup failed", "handshake error", "handshake transport error"):
		return "连接失败"
	}
	return "未知"
}

func recentCounts(ctx context.Context, home string) (string, bool) {
	const unavailable = "日志不可用"
	if !filepath.IsAbs(home) {
		return unavailable, false
	}
	path := filepath.Join(home, "logs_2.sqlite")
	const failed = "读取失败"
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return unavailable, false
	}
	if err != nil || !info.Mode().IsRegular() {
		return failed, false
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/sqlite3", "-readonly", "-batch", "-init", "/dev/null",
		"-noheader", "-list", "-separator", "|", path, shared.RecentSQL)
	out, err := cmd.Output()
	if err != nil {
		return failed, false
	}
	first, last, ok := strings.Cut(strings.TrimSpace(string(out)), "|")
	retries, e1 := strconv.ParseUint(first, 10, 63)
	fallback, e2 := strconv.ParseUint(last, 10, 63)
	if !ok || e1 != nil || e2 != nil {
		return failed, false
	}
	if retries == 0 && fallback == 0 {
		return "未发现重试或回退", false
	}
	return fmt.Sprintf("重试 %d 次 · 回退 HTTP %d 次", retries, fallback), fallback > 0
}
