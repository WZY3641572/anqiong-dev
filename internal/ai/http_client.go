package ai

import (
	"net/http"
	"time"
)

// providerTransport 复用所有模型端点请求的 TCP/TLS 连接。此前每次模型调用都
// 新建 http.Client（也即新建 Transport），连续轮次间无法复用 keep-alive 连接，
// 本地网关及 HTTPS 端点都要重复握手；高轮次任务（100+ 轮）会放大成数千次无谓
// 建连。这里共享一个连接池，同时保留每次调用的总超时语义，测试仍可修改
// providerHTTPTimeout 控制单次请求超时。
var providerTransport = newProviderTransport()

func newProviderTransport() *http.Transport {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			MaxIdleConns:          100,
			MaxIdleConnsPerHost:   20,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   15 * time.Second,
			ExpectContinueTimeout: time.Second,
			ForceAttemptHTTP2:     true,
		}
	}
	tr := base.Clone()
	tr.MaxIdleConns = 100
	tr.MaxIdleConnsPerHost = 20
	tr.IdleConnTimeout = 90 * time.Second
	tr.TLSHandshakeTimeout = 15 * time.Second
	tr.ExpectContinueTimeout = time.Second
	tr.ForceAttemptHTTP2 = true
	return tr
}

// providerHTTPClient returns a lightweight per-request client that shares the
// long-lived transport connection pool.
func providerHTTPClient() *http.Client {
	return &http.Client{Timeout: providerHTTPTimeout, Transport: providerTransport}
}
