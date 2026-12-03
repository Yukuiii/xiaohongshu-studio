package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sync"

	"github.com/Yukuiii/xiaohongshu-studio/configs"
	"github.com/Yukuiii/xiaohongshu-studio/xiaohongshu"
)

// feedBodyConcurrency 控制一批正文请求的并发数，兼顾等待时长和请求集中度。
const feedBodyConcurrency = 3

// FetchFeedBodies 借用账号浏览器核验一次身份，再用同一会话并发读取参考正文。
func (s *XiaohongshuService) FetchFeedBodies(ctx context.Context, items []FeedBodyRequest) ([]FeedBodyResult, error) {
	b, err := s.newBrowser(ctx)
	if err != nil {
		return nil, err
	}
	defer b.Close()

	userAgent, cookies, err := b.Session(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取账号会话失败: %w", err)
	}
	client, err := newSessionHTTPClient()
	if err != nil {
		return nil, err
	}
	fetcher, err := xiaohongshu.NewFeedBodyFetcher(client, userAgent, cookies)
	if err != nil {
		return nil, fmt.Errorf("准备正文请求失败: %w", err)
	}

	return runFeedBodyBatch(ctx, items, fetcher.Fetch), nil
}

type feedBodyFetchFunc func(context.Context, string, string) (xiaohongshu.FeedBody, error)

// runFeedBodyBatch 限制并发并保持输入顺序，单篇失败只写回该篇。
func runFeedBodyBatch(ctx context.Context, items []FeedBodyRequest, fetch feedBodyFetchFunc) []FeedBodyResult {
	results := make([]FeedBodyResult, len(items))
	slots := make(chan struct{}, feedBodyConcurrency)
	var wait sync.WaitGroup
	for index, item := range items {
		wait.Add(1)
		go func(index int, item FeedBodyRequest) {
			defer wait.Done()
			result := FeedBodyResult{FeedID: item.FeedID}
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				result.Error = "请求已取消"
				results[index] = result
				return
			}
			body, err := fetch(ctx, item.FeedID, item.XsecToken)
			if err != nil {
				result.Error = err.Error()
				results[index] = result
				return
			}
			result.Title = body.Title
			result.Content = body.Content
			result.Author = body.Author
			result.URL = body.URL
			results[index] = result
		}(index, item)
	}
	wait.Wait()
	return results
}

// newSessionHTTPClient 使用启动时的配置，不继承另一套环境代理或故障直连。
func newSessionHTTPClient() (*http.Client, error) {
	cfg := configs.Proxy()
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	switch cfg.Mode {
	case configs.ProxyDirect:
	case configs.ProxyManual:
		proxyURL, err := url.Parse(cfg.Endpoint)
		if err != nil || proxyURL.Hostname() == "" || proxyURL.User != nil {
			return nil, fmt.Errorf("代理配置无效，请检查网络设置")
		}
		// 标准 Transport 原生支持 HTTP CONNECT、HTTPS 代理和 SOCKS5。
		transport.Proxy = func(request *http.Request) (*url.URL, error) {
			if cfg.Bypasses(request.URL.Hostname()) {
				return nil, nil
			}
			return proxyURL, nil
		}
	default:
		return nil, fmt.Errorf("代理模式无效，请检查网络设置")
	}
	return &http.Client{Transport: transport}, nil
}
