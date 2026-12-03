//go:build integration

package browser

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yukuiii/xiaohongshu-studio/configs"
	"github.com/stretchr/testify/require"
)

func TestBrowserProxyRoutesFixtureRequests(t *testing.T) {
	_ = cachedFixtureBrowser(t)
	var sawHTTP, sawCONNECT atomic.Bool
	var sawCookies atomic.Bool
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			sawCookies.Store(true)
		}
		if r.Method == http.MethodConnect {
			if r.Host == "secure-proxy-fixture.invalid:443" {
				sawCONNECT.Store(true)
			}
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if r.Host != "proxy-fixture.invalid" || r.URL.Path != "/fixture" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		sawHTTP.Store(true)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, "<!doctype html><h1>proxy fixture</h1>")
	}))
	defer proxy.Close()
	cfg, err := configs.ParseProxy(proxy.URL, []string{"*.local", "192.168.0.0/16"})
	require.NoError(t, err)
	b, err := Open(true,
		WithUserDataDir(filepath.Join(t.TempDir(), "profile")),
		WithCookies(nil), WithProxy(cfg.Endpoint), WithProxyBypass(cfg.BypassList()),
	)
	require.NoError(t, err)
	defer b.Close()
	page := b.NewPage().Timeout(15 * time.Second)
	defer page.Close()
	require.NoError(t, page.Navigate("http://proxy-fixture.invalid/fixture"))
	require.NoError(t, page.WaitLoad())
	heading, err := page.Element("h1")
	require.NoError(t, err)
	text, err := heading.Text()
	require.NoError(t, err)
	require.Equal(t, "proxy fixture", text)
	require.True(t, sawHTTP.Load())

	err = page.Navigate("https://secure-proxy-fixture.invalid/fixture")
	require.Error(t, err, "本地代理明确拒绝 CONNECT 时不能绕过代理")
	require.True(t, sawCONNECT.Load(), "HTTPS 必须先经过代理 CONNECT")
	require.False(t, sawCookies.Load(), "临时浏览器不得导入真实账号 Cookie")
}

func TestBrowserProxyKeepsLoopbackDirect(t *testing.T) {
	_ = cachedFixtureBrowser(t)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, "<!doctype html><h1>loopback direct</h1>")
	}))
	defer origin.Close()
	var throughProxy atomic.Bool
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host == origin.Listener.Addr().String() {
			throughProxy.Store(true)
		}
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	b, err := Open(true, WithUserDataDir(filepath.Join(t.TempDir(), "profile")), WithCookies(nil), WithProxy(proxy.URL))
	require.NoError(t, err)
	defer b.Close()
	page := b.NewPage().Timeout(15 * time.Second)
	defer page.Close()
	require.NoError(t, page.Navigate(origin.URL))
	require.NoError(t, page.WaitLoad())
	heading, err := page.Element("h1")
	require.NoError(t, err)
	text, err := heading.Text()
	require.NoError(t, err)
	require.Equal(t, "loopback direct", text)
	require.False(t, throughProxy.Load(), "本机页面不能被错误交给代理")
}
