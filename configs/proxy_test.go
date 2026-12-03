package configs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestParseProxy(t *testing.T) {
	for _, test := range []struct {
		input string
		want  string
	}{
		{"", ""},
		{"http://Proxy.Example:7890/", "http://proxy.example:7890"},
		{"https://proxy.example", "https://proxy.example:443"},
		{"http://proxy.example", "http://proxy.example:80"},
		{"socks5://127.0.0.1", "socks5://127.0.0.1:1080"},
		{"socks5h://127.0.0.1:1081", "socks5://127.0.0.1:1081"},
		{"http://[::1]:7890", "http://[::1]:7890"},
	} {
		t.Run(test.input, func(t *testing.T) {
			cfg, err := ParseProxy(test.input, nil)
			require.NoError(t, err)
			require.Equal(t, test.want, cfg.Endpoint)
			if test.want == "" {
				require.Equal(t, ProxyDirect, cfg.Mode)
			} else {
				require.Equal(t, ProxyManual, cfg.Mode)
			}
		})
	}
	for _, invalid := range []string{
		"127.0.0.1:7890", "ftp://proxy:21", "http://", "http://proxy:",
		"http://proxy:0", "http://proxy:65536", "http://proxy:abc", "http://proxy/a",
		"http://proxy?token=private-secret", "http://proxy#fragment", "http://proxy;direct",
		"http://private-user:private-secret@proxy:7890", "http://[bad-address]:7890",
	} {
		_, err := ParseProxy(invalid, nil)
		require.Error(t, err, invalid)
		require.NotContains(t, err.Error(), "private-secret")
		require.NotContains(t, err.Error(), "private-user")
	}
}

func TestProxyBypassMatchesChromiumRules(t *testing.T) {
	bypass := []string{"192.168.0.0/16", "2001:db8::/32", "10.0.0.3", "[2001:db9::3]", "*.internal.test", "exact.test", "<local>"}
	cfg, err := ParseProxy("http://proxy:7890", bypass)
	require.NoError(t, err)
	bypass[0] = "*"
	list := cfg.BypassList()
	list[0] = "*"
	require.Equal(t, "192.168.0.0/16", cfg.BypassList()[0], "不得共享可修改的配置切片")
	for _, test := range []struct {
		host string
		want bool
	}{
		{"127.2.3.4", true}, {"::1", true}, {"::ffff:127.0.0.1", true},
		{"localhost", true}, {"sub.localhost", true}, {"LOCALHOST.", true},
		{"169.254.2.3", true}, {"fe80::1", true}, {"192.168.50.1", true},
		{"2001:db8::9", true}, {"2001:db9::3", true}, {"2001:db9::4", false},
		{"10.0.0.3", true}, {"10.0.0.4", false},
		{"a.internal.test", true}, {"A.INTERNAL.TEST.", true}, {"internal.test", false},
		{"exact.test", true}, {"sub.exact.test", false}, {"printer", true},
		{"www.xiaohongshu.com", false}, {"creator.xiaohongshu.com", false},
		{"example.internal.test.attacker.test", false},
	} {
		t.Run(test.host, func(t *testing.T) {
			require.Equal(t, test.want, cfg.Bypasses(test.host))
		})
	}
	for _, rule := range []string{"http://example.test", "example.test:443", "10.0.0.0/33", "<unsupported>", "host;*"} {
		_, err := ParseProxy("http://proxy:7890", []string{rule})
		require.Error(t, err, rule)
	}
	all, err := ParseProxy("http://proxy:7890", []string{"*"})
	require.NoError(t, err)
	require.True(t, all.Bypasses("www.xiaohongshu.com"), "显式全旁路规则需按用户配置执行")
}

func TestResolveProxyPriorityAndFailures(t *testing.T) {
	for _, test := range []struct {
		name     string
		explicit string
		system   systemProxy
		readErr  error
		want     string
		wantErr  bool
	}{
		{name: "显式覆盖自动代理", explicit: "http://proxy:7890", system: systemProxy{Automatic: true}, want: "http://proxy:7890"},
		{name: "无效显式配置不回退", explicit: "bad-value", system: systemProxy{HTTPS: "http://proxy:7890"}, wantErr: true},
		{name: "HTTPS优先", system: systemProxy{HTTPS: "http://https-proxy:80", HTTP: "http://http-proxy:81", SOCKS: "socks5://socks:1080"}, want: "http://https-proxy:80"},
		{name: "HTTP次选", system: systemProxy{HTTP: "http://proxy:7890", SOCKS: "socks5://socks:1080"}, want: "http://proxy:7890"},
		{name: "SOCKS次选", system: systemProxy{SOCKS: "socks5://socks:1080"}, want: "socks5://socks:1080"},
		{name: "系统禁用", want: ""},
		{name: "读取失败", readErr: errors.New("fixture read failure"), wantErr: true},
		{name: "自动配置不猜测", system: systemProxy{Automatic: true, HTTPS: "http://proxy:7890"}, wantErr: true},
		{name: "无效系统代理不直连", system: systemProxy{HTTPS: "http://proxy:0"}, wantErr: true},
		{name: "未知旁路不直连", system: systemProxy{HTTPS: "http://proxy:7890", Bypass: []string{"<unknown>"}}, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			read := false
			cfg, err := resolveProxy(context.Background(), test.explicit, func(ctx context.Context) (systemProxy, error) {
				read = true
				deadline, ok := ctx.Deadline()
				require.True(t, ok)
				require.LessOrEqual(t, time.Until(deadline), 2*time.Second)
				return test.system, test.readErr
			})
			require.Equal(t, strings.TrimSpace(test.explicit) == "", read)
			if test.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.want, cfg.Endpoint)
			if read {
				require.Equal(t, "系统设置", cfg.Source)
			} else {
				require.Equal(t, "XHS_PROXY", cfg.Source)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := resolveProxy(ctx, "", func(ctx context.Context) (systemProxy, error) { return systemProxy{}, ctx.Err() })
	require.ErrorIs(t, err, context.Canceled)
}

func TestMacSystemProxyFixtures(t *testing.T) {
	manual := `<dictionary> {
  ExceptionsList : <array> {
    0 : 127.0.0.1
    1 : 192.168.0.0/16
    2 : *.local
    3 : <local>
  }
  FTPPassive : 1
  HTTPEnable : 1
  HTTPPort : 7891
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7890
  HTTPSProxy : ::1
  SOCKSEnable : 1
  SOCKSPort : 1080
  SOCKSProxy : proxy.test
  ProxyAutoConfigEnable : 0
  ProxyAutoDiscoveryEnable : 0
}`
	settings, err := parseMacSystemProxy(manual)
	require.NoError(t, err)
	require.Equal(t, "http://[::1]:7890", settings.HTTPS, "HTTPS 项是普通 CONNECT 代理，不是 TLS 代理")
	require.Equal(t, "http://127.0.0.1:7891", settings.HTTP)
	require.Equal(t, "socks5://proxy.test:1080", settings.SOCKS)
	require.Equal(t, []string{"127.0.0.1", "192.168.0.0/16", "*.local", "<local>"}, settings.Bypass)
	_, err = ParseProxy(settings.HTTPS, settings.Bypass)
	require.NoError(t, err)
	for _, key := range []string{"ProxyAutoConfigEnable", "ProxyAutoDiscoveryEnable"} {
		automatic, err := parseMacSystemProxy(strings.Replace(manual, key+" : 0", key+" : 1", 1))
		require.NoError(t, err)
		require.True(t, automatic.Automatic)
	}
	disabled, err := parseMacSystemProxy("<dictionary> {\nHTTPEnable : 0\nHTTPProxy : stale-value\n}")
	require.NoError(t, err)
	require.Empty(t, disabled.HTTP)
	for _, input := range []string{
		"", "unrecognized output", "<dictionary> {", "<dictionary> {\nHTTPEnable : yes\n}",
		"<dictionary> {\nHTTPEnable : 1\n}", "<dictionary> {\nHTTPEnable : 0\nHTTPEnable : 1\n}",
		"<dictionary> {\nScoped : <dictionary> {\n}\n}",
		"<dictionary> {\nExceptionsList : <array> {\ninvalid\n}\n}",
	} {
		_, err := parseMacSystemProxy(input)
		require.Error(t, err, input)
	}
}

func TestSystemProxyReadHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := readSystemProxy(ctx)
	require.ErrorIs(t, err, context.Canceled)
}

func TestWindowsSystemProxyFixtures(t *testing.T) {
	for _, test := range []struct {
		server string
		https  string
		http   string
		socks  string
	}{
		{"", "", "", ""},
		{"proxy:7890", "http://proxy:7890", "", ""},
		{"https://proxy:8443", "https://proxy:8443", "", ""},
		{"http=web:80;https=secure:81;socks=local:1080", "http://secure:81", "http://web:80", "socks5://local:1080"},
		{" https = [::1]:7890 ; socks = socks5://local:1080 ", "http://[::1]:7890", "", "socks5://local:1080"},
	} {
		settings, err := parseWindowsSystemProxy(test.server, "localhost;*.local;<local>", false)
		require.NoError(t, err)
		require.Equal(t, test.https, settings.HTTPS)
		require.Equal(t, test.http, settings.HTTP)
		require.Equal(t, test.socks, settings.SOCKS)
		require.Equal(t, []string{"localhost", "*.local", "<local>"}, settings.Bypass)
	}
	automatic, err := parseWindowsSystemProxy("proxy:7890", "", true)
	require.NoError(t, err)
	require.True(t, automatic.Automatic)
	for _, input := range []string{"https=", "https=a:1;https=b:2", "https=a:1;bad-value", "unknown=proxy:7890"} {
		_, err := parseWindowsSystemProxy(input, "", false)
		require.Error(t, err, input)
	}
}
