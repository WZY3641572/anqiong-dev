package scan

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36 Anqiong/1.0 (authorized-assessment)"

type Fetcher struct {
	client    *http.Client
	scope     *Scope
	timeout   time.Duration
	pace      time.Duration
	mu        sync.Mutex
	last      time.Time
	requested int
}

func NewFetcher(scope *Scope, timeout time.Duration, intensity string) *Fetcher {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	pace := 80 * time.Millisecond
	switch strings.ToLower(intensity) {
	case "quiet", "low":
		pace = 300 * time.Millisecond
	case "aggressive", "high":
		pace = 20 * time.Millisecond
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		TLSClientConfig:       &tls.Config{InsecureSkipVerify: true},
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   10,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		DisableKeepAlives:     false,
	}
	f := &Fetcher{scope: scope, timeout: timeout, pace: pace}
	jar, _ := cookiejar.New(nil)
	f.client = &http.Client{
		Timeout:   timeout + 5*time.Second,
		Transport: transport,
		Jar:       jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 8 {
				return http.ErrUseLastResponse
			}
			if scope != nil {
				if err := scope.CheckURL(req.URL.String()); err != nil {
					return fmt.Errorf("重定向越界: %w", err)
				}
			}
			return nil
		},
	}
	return f
}

type Response struct {
	URL      string
	Status   int
	Headers  http.Header
	Body     []byte
	Duration time.Duration
	TLS      *tls.ConnectionState
}

func (f *Fetcher) Do(ctx context.Context, method, rawURL string, headers map[string]string, body []byte, limit int64) (*Response, error) {
	return f.do(ctx, method, rawURL, headers, body, limit, true)
}

func (f *Fetcher) GetNoRedirect(ctx context.Context, rawURL string) (*Response, error) {
	return f.do(ctx, http.MethodGet, rawURL, nil, nil, 0, false)
}

func (f *Fetcher) do(ctx context.Context, method, rawURL string, headers map[string]string, body []byte, limit int64, follow bool) (*Response, error) {
	if f.scope != nil {
		if err := f.scope.CheckURL(rawURL); err != nil {
			return nil, err
		}
	}
	f.paceRequest()
	if limit <= 0 {
		limit = 512 * 1024
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Connection", "close")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	start := time.Now()
	client := f.client
	if !follow {
		clone := *f.client
		clone.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
		client = &clone
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, limit))
	return &Response{
		URL:      resp.Request.URL.String(),
		Status:   resp.StatusCode,
		Headers:  resp.Header,
		Body:     data,
		Duration: time.Since(start),
		TLS:      resp.TLS,
	}, nil
}

func (f *Fetcher) Get(ctx context.Context, rawURL string) (*Response, error) {
	return f.Do(ctx, http.MethodGet, rawURL, nil, nil, 0)
}

func (f *Fetcher) GetWithHeaders(ctx context.Context, rawURL string, headers map[string]string) (*Response, error) {
	return f.Do(ctx, http.MethodGet, rawURL, headers, nil, 0)
}

func (f *Fetcher) Head(ctx context.Context, rawURL string) (*Response, error) {
	return f.Do(ctx, http.MethodHead, rawURL, nil, nil, 0)
}

func (f *Fetcher) PostJSON(ctx context.Context, rawURL string, payload string) (*Response, error) {
	return f.Do(ctx, http.MethodPost, rawURL, map[string]string{"Content-Type": "application/json"}, []byte(payload), 0)
}

func (f *Fetcher) PostForm(ctx context.Context, rawURL string, form url.Values, headers map[string]string) (*Response, error) {
	h := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	for k, v := range headers {
		h[k] = v
	}
	return f.Do(ctx, http.MethodPost, rawURL, h, []byte(form.Encode()), 0)
}

func (f *Fetcher) paceRequest() {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	if !f.last.IsZero() {
		if wait := f.pace - now.Sub(f.last); wait > 0 {
			time.Sleep(wait)
		}
	}
	f.last = time.Now()
	f.requested++
}

func (f *Fetcher) RequestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requested
}

func ResponseSummary(resp *Response) string {
	if resp == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "HTTP %d\n", resp.Status)
	for _, k := range []string{"Server", "Content-Type", "Content-Length", "Set-Cookie", "Location", "X-Powered-By"} {
		if v := resp.Headers.Get(k); v != "" {
			fmt.Fprintf(&b, "%s: %s\n", k, truncate(redactSecret(v), 200))
		}
	}
	fmt.Fprintf(&b, "\n%s", truncate(string(resp.Body), 800))
	return b.String()
}

var secretPattern = regexp.MustCompile(`(?i)(password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|authorization)\s*[:=]\s*['"]?([^\s'";,]{3,})`)

func redactSecret(s string) string {
	return secretPattern.ReplaceAllString(s, "${1}=<redacted>")
}

func redactEnvConfig(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	assign := regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)$`)
	for _, line := range lines {
		if m := assign.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			value := m[2]
			if value == "" {
				out = append(out, m[1]+"=")
			} else {
				out = append(out, m[1]+"=<redacted>")
			}
			continue
		}
		out = append(out, redactSecret(line))
	}
	return strings.Join(out, "\n")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "...[truncated]"
}

func HeaderBlock(h http.Header) string {
	var b strings.Builder
	for k, vs := range h {
		lower := strings.ToLower(k)
		if lower == "set-cookie" || lower == "authorization" {
			for range vs {
				fmt.Fprintf(&b, "%s: <redacted>\n", k)
			}
			continue
		}
		fmt.Fprintf(&b, "%s: %s\n", k, strings.Join(vs, ", "))
	}
	return b.String()
}
