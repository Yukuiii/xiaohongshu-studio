package configs

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type ProxyMode string

const (
	ProxyDirect ProxyMode = "direct"
	ProxyManual ProxyMode = "manual"
)

// ProxyConfig 是启动时确定的网络配置，旁路规则不向调用者开放修改。
type ProxyConfig struct {
	Mode     ProxyMode
	Endpoint string
	Source   string
	rules    []proxyBypassRule
}

type proxyBypassRule struct {
	text    string
	local   bool
	prefix  netip.Prefix
	address netip.Addr
	host    *regexp.Regexp
}

type systemProxy struct {
	HTTP      string
	HTTPS     string
	SOCKS     string
	Bypass    []string
	Automatic bool
}

var currentProxy atomic.Pointer[ProxyConfig]

// SetProxy 仅在启动或测试装配时替换配置，已有客户端继续使用自己的快照。
func SetProxy(cfg ProxyConfig) {
	currentProxy.Store(&cfg)
}

func Proxy() ProxyConfig {
	if cfg := currentProxy.Load(); cfg != nil {
		return *cfg
	}
	return ProxyConfig{Mode: ProxyDirect, Source: "未配置"}
}

// ResolveProxy 显式配置优先；系统读取失败不能当作未启用代理。
func ResolveProxy(ctx context.Context) (ProxyConfig, error) {
	return resolveProxy(ctx, ProxyFromEnv(), readSystemProxy)
}

func resolveProxy(ctx context.Context, explicit string, read func(context.Context) (systemProxy, error)) (ProxyConfig, error) {
	if explicit = strings.TrimSpace(explicit); explicit != "" {
		cfg, err := ParseProxy(explicit, nil)
		cfg.Source = "XHS_PROXY"
		return cfg, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	settings, err := read(ctx)
	if err != nil {
		return ProxyConfig{}, fmt.Errorf("读取系统代理失败，请检查系统设置或指定 XHS_PROXY: %w", err)
	}
	if settings.Automatic {
		return ProxyConfig{}, errors.New("暂不支持系统 PAC 或自动发现代理，请通过 XHS_PROXY 指定手动代理")
	}
	endpoint := settings.HTTPS
	if endpoint == "" {
		endpoint = settings.HTTP
	}
	if endpoint == "" {
		endpoint = settings.SOCKS
	}
	cfg, err := ParseProxy(endpoint, settings.Bypass)
	if err != nil {
		return ProxyConfig{}, fmt.Errorf("系统代理配置不可用，请检查设置或指定 XHS_PROXY: %w", err)
	}
	cfg.Source = "系统设置"
	return cfg, nil
}

// ParseProxy 验证两种网络实现都能使用的配置，错误不回显原始地址或凭据。
func ParseProxy(endpoint string, bypass []string) (ProxyConfig, error) {
	cfg := ProxyConfig{Mode: ProxyDirect}
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return cfg, nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Opaque != "" || u.Hostname() == "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(endpoint, "#") || (u.Path != "" && u.Path != "/") {
		return ProxyConfig{}, errors.New("代理地址必须是完整的 http、https 或 socks5 地址")
	}
	if u.User != nil {
		return ProxyConfig{}, errors.New("暂不支持带账号密码的浏览器代理，请使用无需认证的本地代理")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	var defaultPort string
	switch u.Scheme {
	case "http":
		defaultPort = "80"
	case "https":
		defaultPort = "443"
	case "socks5", "socks5h":
		u.Scheme = "socks5"
		defaultPort = "1080"
	default:
		return ProxyConfig{}, errors.New("代理协议仅支持 http、https 和 socks5")
	}
	host := strings.ToLower(u.Hostname())
	if !validProxyHost(host) {
		return ProxyConfig{}, errors.New("代理主机地址无效")
	}
	port := u.Port()
	if strings.HasSuffix(u.Host, ":") {
		return ProxyConfig{}, errors.New("代理端口不能为空")
	}
	if port == "" {
		port = defaultPort
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return ProxyConfig{}, errors.New("代理端口必须在 1 到 65535 之间")
	}
	u.Host = net.JoinHostPort(host, strconv.Itoa(number))
	u.Path, u.RawPath = "", ""
	cfg.Mode, cfg.Endpoint = ProxyManual, u.String()
	for _, text := range bypass {
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		rule, err := parseProxyBypass(text)
		if err != nil {
			return ProxyConfig{}, err
		}
		cfg.rules = append(cfg.rules, rule)
	}
	return cfg, nil
}

func validProxyHost(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return !strings.Contains(host, "%")
	}
	if strings.Trim(host, ".") == "" {
		return false
	}
	for _, ch := range host {
		if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_' || ch == '.') {
			return false
		}
	}
	return true
}

func parseProxyBypass(text string) (proxyBypassRule, error) {
	text = strings.ToLower(text)
	rule := proxyBypassRule{text: text}
	if text == "<local>" {
		rule.local = true
		return rule, nil
	}
	if prefix, err := netip.ParsePrefix(text); err == nil {
		rule.prefix = prefix.Masked()
		rule.text = rule.prefix.String()
		return rule, nil
	}
	if address, err := netip.ParseAddr(strings.Trim(text, "[]")); err == nil {
		rule.address = address.Unmap()
		rule.text = rule.address.String()
		if rule.address.Is6() {
			rule.text = "[" + rule.text + "]"
		}
		return rule, nil
	}
	// 只接受主机通配语法，避免把未知的 URL/端口规则解释成更宽的直连范围。
	pattern := strings.TrimSuffix(text, ".")
	if strings.HasPrefix(pattern, ".") {
		pattern = "*" + pattern
	}
	if !validProxyHost(strings.ReplaceAll(pattern, "*", "a")) {
		return proxyBypassRule{}, errors.New("系统代理包含不支持的旁路规则，请使用 XHS_PROXY 显式配置")
	}
	rule.text = pattern
	rule.host = regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, ".*") + "$")
	return rule, nil
}

// BypassList 返回独立切片，供 Chromium 使用同一组规则。
func (p ProxyConfig) BypassList() []string {
	result := make([]string, 0, len(p.rules))
	for _, rule := range p.rules {
		result = append(result, rule.text)
	}
	return result
}

// Bypasses 与 Chromium 一样，始终旁路回环和链路本地地址。
func (p ProxyConfig) Bypasses(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	address, err := netip.ParseAddr(host)
	if err == nil {
		address = address.Unmap()
		if address.IsLoopback() || address.IsLinkLocalUnicast() {
			return true
		}
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	for _, rule := range p.rules {
		switch {
		case rule.local && err != nil && !strings.Contains(host, "."):
			return true
		case rule.address.IsValid() && rule.address == address:
			return true
		case rule.prefix.IsValid() && rule.prefix.Contains(address):
			return true
		case rule.host != nil && rule.host.MatchString(host):
			return true
		}
	}
	return false
}
