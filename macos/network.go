package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func homeDir() (string, error) {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		base, err := os.UserHomeDir()
		if err != nil {
			return "", errors.New("无法定位用户目录。")
		}
		home = filepath.Join(base, ".codex")
	}
	if !filepath.IsAbs(home) {
		return "", errors.New("CODEX_HOME 需要使用绝对路径。")
	}
	return filepath.Clean(home), nil
}

func runCLI(ctx context.Context, home, cli string, args ...string) ([]byte, error) {
	if !filepath.IsAbs(home) || !filepath.IsAbs(cli) {
		return nil, errors.New("Codex 路径无效。")
	}
	c := exec.CommandContext(ctx, cli, args...)
	c.Dir = home
	c.Env = append(c.Environ(), "CODEX_HOME="+home, "NO_COLOR=1")
	c.WaitDelay = time.Second
	return c.Output()
}

type Endpoint struct {
	Text  string
	Kind  string
	local string
	Stamp [32]byte
}

func parseProxy(values map[string]string, raw string) Endpoint {
	ep := Endpoint{Text: "未启用", Stamp: sha256.Sum256([]byte(raw))}
	switch {
	case values["ProxyAutoConfigEnable"] == "1":
		ep.Kind = "自动配置脚本"
	case values["ProxyAutoDiscoveryEnable"] == "1":
		ep.Kind = "自动发现"
	default:
		for _, scheme := range []string{"HTTPS", "HTTP", "SOCKS"} {
			if values[scheme+"Enable"] != "1" {
				continue
			}
			ep.Kind = scheme + " 代理"
			host := strings.TrimSpace(values[scheme+"Proxy"])
			host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
			port, err := strconv.ParseUint(values[scheme+"Port"], 10, 16)
			addr, addrErr := netip.ParseAddr(host)
			if err != nil || port == 0 || host == "" || len(host) > 253 {
				break
			}
			// IPv6 zones are otherwise arbitrary strings, unlike interface names.
			label := addr.Zone()
			if addrErr != nil {
				label = host
			}
			if strings.IndexFunc(label, func(r rune) bool {
				return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_')
			}) >= 0 {
				break
			}
			ep.Text = net.JoinHostPort(host, strconv.Itoa(int(port)))
			if addr.IsLoopback() || strings.EqualFold(host, "localhost") {
				ep.local = ep.Text
			}
			return ep
		}
	}
	if ep.Kind != "" {
		ep.Text = ep.Kind
	}
	return ep
}

// Only the active loopback proxy is probed. Never contact an arbitrary configured remote host.
func (e Endpoint) Describe() string {
	if e.local != "" {
		conn, err := net.DialTimeout("tcp", e.local, 650*time.Millisecond)
		if err == nil {
			conn.Close()
			return "本机端口有监听"
		}
		if errors.Is(err, syscall.ECONNREFUSED) {
			return "本机端口未监听"
		}
		return "本机端口不可达"
	}
	if e.Kind != "" {
		return e.Kind
	}
	if e.Text == "无法读取" {
		return e.Text
	}
	return "未检测到系统代理"
}
