package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yukuiii/xiaohongshu-studio/configs"
	"github.com/stretchr/testify/require"
)

func sessionProxyClient(t *testing.T, endpoint string, bypass ...string) *http.Client {
	t.Helper()
	previous := configs.Proxy()
	cfg, err := configs.ParseProxy(endpoint, bypass)
	require.NoError(t, err)
	configs.SetProxy(cfg)
	t.Cleanup(func() { configs.SetProxy(previous) })
	client, err := newSessionHTTPClient()
	require.NoError(t, err)
	client.Timeout = 5 * time.Second
	t.Cleanup(client.CloseIdleConnections)
	return client
}

func TestSessionHTTPClientRoutesThroughProxy(t *testing.T) {
	requests := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.URL.String()
		_, _ = io.WriteString(w, "via-proxy")
	}))
	defer proxy.Close()
	t.Setenv("HTTP_PROXY", "http://wrong-proxy.invalid:9999")
	t.Setenv("NO_PROXY", "*")
	client := sessionProxyClient(t, proxy.URL)
	response, err := client.Get("http://proxy-route.invalid/fixture")
	require.NoError(t, err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, "via-proxy", string(body))
	select {
	case target := <-requests:
		require.Equal(t, "http://proxy-route.invalid/fixture", target)
	default:
		t.Fatal("请求未到达指定代理")
	}
}

func TestSessionHTTPClientUsesCONNECTForHTTPS(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "via-connect")
	}))
	defer origin.Close()
	connections := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != "tls-route.invalid:443" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		upstream, err := net.DialTimeout("tcp", origin.Listener.Addr().String(), time.Second)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		client, buffer, err := w.(http.Hijacker).Hijack()
		if err != nil {
			upstream.Close()
			return
		}
		defer client.Close()
		defer upstream.Close()
		_ = client.SetDeadline(time.Now().Add(5 * time.Second))
		_ = upstream.SetDeadline(time.Now().Add(5 * time.Second))
		_, _ = buffer.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		_ = buffer.Flush()
		connections <- r.Host
		go func() {
			_, _ = io.Copy(upstream, buffer)
			_ = upstream.Close()
		}()
		_, _ = io.Copy(client, upstream)
	}))
	defer proxy.Close()
	client := sessionProxyClient(t, proxy.URL)
	// 仅本地自签名 TLS fixture 跳过证书校验。
	client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	response, err := client.Get("https://tls-route.invalid/fixture")
	require.NoError(t, err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, "via-connect", string(body))
	require.Equal(t, "tls-route.invalid:443", <-connections)
}

func TestSessionHTTPClientBypassesOnlyConfiguredHosts(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "direct")
	}))
	defer origin.Close()
	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxied.Add(1)
		_, _ = io.WriteString(w, "proxied")
	}))
	defer proxy.Close()
	client := sessionProxyClient(t, proxy.URL, "bypass-route.invalid")
	transport := client.Transport.(*http.Transport)
	originalDial := transport.DialContext
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == "bypass-route.invalid:80" {
			address = origin.Listener.Addr().String()
		}
		return originalDial(ctx, network, address)
	}
	for _, target := range []string{origin.URL, "http://bypass-route.invalid/fixture"} {
		response, err := client.Get(target)
		require.NoError(t, err)
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		require.NoError(t, err)
		require.Equal(t, "direct", string(body))
	}
	require.Zero(t, proxied.Load())
	response, err := client.Get("http://not-bypass-route.invalid/fixture")
	require.NoError(t, err)
	response.Body.Close()
	require.EqualValues(t, 1, proxied.Load())
}

func TestSessionHTTPClientDirectIgnoresEnvironment(t *testing.T) {
	client := sessionProxyClient(t, "")
	t.Setenv("HTTP_PROXY", "http://wrong-proxy.invalid:9999")
	t.Setenv("HTTPS_PROXY", "http://wrong-proxy.invalid:9999")
	require.Nil(t, client.Transport.(*http.Transport).Proxy)
}

func TestSessionHTTPClientDoesNotFallBackWhenProxyFails(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())
	client := sessionProxyClient(t, "http://"+address)
	response, err := client.Get("http://no-fallback.invalid/fixture")
	require.Error(t, err)
	require.Nil(t, response)
	require.Contains(t, err.Error(), address)
	require.Contains(t, err.Error(), "proxyconnect")
}

func TestSessionHTTPClientRoutesThroughSOCKS5(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	done := make(chan error, 1)
	go func() {
		done <- serveSOCKSFixture(listener)
	}()
	client := sessionProxyClient(t, "socks5://"+listener.Addr().String())
	response, err := client.Get("http://socks-route.invalid/fixture")
	require.NoError(t, err)
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	require.NoError(t, err)
	require.Equal(t, "via-socks", string(body))
	require.NoError(t, <-done)
}

func serveSOCKSFixture(listener net.Listener) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	greeting := make([]byte, 2)
	if _, err := io.ReadFull(conn, greeting); err != nil {
		return err
	}
	methods := make([]byte, int(greeting[1]))
	if _, err := io.ReadFull(conn, methods); err != nil {
		return err
	}
	if greeting[0] != 5 {
		return fmt.Errorf("不是 SOCKS5 握手")
	}
	if _, err := conn.Write([]byte{5, 0}); err != nil {
		return err
	}
	header := make([]byte, 4)
	if _, err := io.ReadFull(conn, header); err != nil {
		return err
	}
	if header[0] != 5 || header[1] != 1 || header[3] != 3 {
		return fmt.Errorf("未通过 SOCKS5 发送域名连接请求")
	}
	length := make([]byte, 1)
	if _, err := io.ReadFull(conn, length); err != nil {
		return err
	}
	host := make([]byte, int(length[0])+2)
	if _, err := io.ReadFull(conn, host); err != nil {
		return err
	}
	if string(host[:len(host)-2]) != "socks-route.invalid" || host[len(host)-2] != 0 || host[len(host)-1] != 80 {
		return fmt.Errorf("SOCKS5 连接目标不匹配")
	}
	if _, err := conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}); err != nil {
		return err
	}
	request, err := http.ReadRequest(bufio.NewReader(conn))
	if err != nil {
		return err
	}
	defer request.Body.Close()
	if request.Host != "socks-route.invalid" || request.URL.Path != "/fixture" {
		return fmt.Errorf("SOCKS5 通道中的 HTTP 请求不匹配")
	}
	_, err = io.Copy(conn, strings.NewReader("HTTP/1.1 200 OK\r\nContent-Length: 9\r\nConnection: close\r\n\r\nvia-socks"))
	return err
}
