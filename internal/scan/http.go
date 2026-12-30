package scan

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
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

	// exchanges keeps the last raw request/response seen for each URL so
	// findings can carry reproducible evidence into the report.
	exMu      sync.Mutex
	exchanges map[string]rawExchange
}

type rawExchange struct {
	request  string
	response string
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
	f := &Fetcher{scope: scope, timeout: timeout, pace: pace, exchanges: map[string]rawExchange{}}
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

// DoNoRedirect sends one request and returns the first response without
// following Location. It is used for raw replay and upload-style flows where
// the intermediate 3xx response itself is the evidence.
func (f *Fetcher) DoNoRedirect(ctx context.Context, method, rawURL string, headers map[string]string, body []byte, limit int64) (*Response, error) {
	return f.do(ctx, method, rawURL, headers, body, limit, false)
}

// Cookies returns the cookies the jar currently holds for rawURL. It lets the
// model inspect a session without adding any new network primitive.
func (f *Fetcher) Cookies(rawURL string) []*http.Cookie {
	if f == nil || f.client == nil || f.client.Jar == nil {
		return nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil
	}
	return f.client.Jar.Cookies(u)
}

// AddCookie writes one cookie into the shared jar. This is the primitive
// behind "reuse a token captured in one request for the next request".
func (f *Fetcher) AddCookie(rawURL string, cookie *http.Cookie) error {
	if f == nil || f.client == nil || f.client.Jar == nil || cookie == nil {
		return fmt.Errorf("cookie jar 不可用")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	f.client.Jar.SetCookies(u, []*http.Cookie{cookie})
	return nil
}

// GetNoRedirect sends a GET and returns the first response, leaving 3xx
// responses un-followed for raw evidence capture.
func (f *Fetcher) GetNoRedirect(ctx context.Context, rawURL string) (*Response, error) {
	return f.do(ctx, http.MethodGet, rawURL, nil, nil, 0, false)
}

// DoRaw sends the exact HTTP/1.x bytes supplied by the caller over a fresh
// TCP/TLS connection. Unlike net/http, it does not rewrite Host, drop
// Content-Length, normalize requests, or add a second framing layer; this is
// what makes virtual-host and malformed-request replay meaningful.
func (f *Fetcher) DoRaw(ctx context.Context, rawURL, raw string, limit int64) (*Response, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("url 必须是 http(s)://host[:port] 形式")
	}
	method := rawMethod(raw)
	if f.scope != nil {
		if err := f.scope.CheckRequest(method, rawURL); err != nil {
			return nil, err
		}
	}
	if limit <= 0 {
		limit = 512 * 1024
	}
	f.paceRequest()
	addr := u.Host
	if u.Port() == "" {
		if u.Scheme == "https" {
			addr += ":443"
		} else {
			addr += ":80"
		}
	}
	dialer := &net.Dialer{Timeout: f.timeout}
	var conn net.Conn
	if u.Scheme == "https" {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
			ServerName:         u.Hostname(),
			InsecureSkipVerify: true,
		})
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	deadline := time.Now().Add(f.timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	start := time.Now()
	if _, err := io.WriteString(conn, raw); err != nil {
		return nil, err
	}
	req := &http.Request{Method: method}
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, limit))
	var state *tls.ConnectionState
	if tc, ok := conn.(*tls.Conn); ok {
		s := tc.ConnectionState()
		state = &s
	}
	f.recordExchange(raw, dumpResponse(resp, data), rawURL)
	return &Response{
		URL:      rawURL,
		Status:   resp.StatusCode,
		Headers:  resp.Header,
		Body:     data,
		Duration: time.Since(start),
		TLS:      state,
	}, nil
}

func rawMethod(raw string) string {
	head := raw
	if i := strings.Index(head, "\r\n"); i >= 0 {
		head = head[:i]
	} else if i := strings.Index(head, "\n"); i >= 0 {
		head = head[:i]
	}
	fields := strings.Fields(head)
	if len(fields) == 0 {
		return http.MethodGet
	}
	return strings.ToUpper(fields[0])
}

func (f *Fetcher) do(ctx context.Context, method, rawURL string, headers map[string]string, body []byte, limit int64, follow bool) (*Response, error) {
	if f.scope != nil {
		if err := f.scope.CheckRequest(method, rawURL); err != nil {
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
	reqDump := dumpRequest(req, body)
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
		f.recordExchange(reqDump, "", rawURL)
		return nil, err
	}
	// A 101 Switching Protocols response hands the connection to an arbitrary
	// upgraded protocol (WebSocket, Jenkins CLI duplex, ...). net/http returns
	// the live stream as resp.Body, and io.ReadAll on that body can block
	// forever after the client timeout has fired (observed on Jenkins /cli/ws:
	// the task stayed pending 18+ minutes past its hard deadline). A generic
	// HTTP client has no frame boundary for upgraded streams, so stop at the
	// handshake headers and let raw/custom tooling handle the stream.
	if resp.StatusCode == http.StatusSwitchingProtocols {
		_ = resp.Body.Close()
		f.recordExchange(reqDump, dumpResponse(resp, nil), rawURL, resp.Request.URL.String())
		return &Response{
			URL:      resp.Request.URL.String(),
			Status:   resp.StatusCode,
			Headers:  resp.Header,
			Body:     nil,
			Duration: time.Since(start),
			TLS:      resp.TLS,
		}, nil
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, limit))
	f.recordExchange(reqDump, dumpResponse(resp, data), rawURL, resp.Request.URL.String())
	return &Response{
		URL:      resp.Request.URL.String(),
		Status:   resp.StatusCode,
		Headers:  resp.Header,
		Body:     data,
		Duration: time.Since(start),
		TLS:      resp.TLS,
	}, nil
}

// Exchange returns the raw request/response captured for rawURL, if any.
// It is a best-effort match: exact URL first, then ignoring a trailing slash.
func (f *Fetcher) Exchange(rawURL string) (string, string) {
	if f == nil {
		return "", ""
	}
	f.exMu.Lock()
	defer f.exMu.Unlock()
	for _, key := range []string{rawURL, strings.TrimRight(rawURL, "/")} {
		if ex, ok := f.exchanges[key]; ok {
			return ex.request, ex.response
		}
	}
	return "", ""
}

func (f *Fetcher) recordExchange(reqDump, respDump string, urls ...string) {
	if f == nil {
		return
	}
	f.exMu.Lock()
	defer f.exMu.Unlock()
	if f.exchanges == nil {
		f.exchanges = map[string]rawExchange{}
	}
	if len(f.exchanges) >= 256 {
		for k := range f.exchanges {
			delete(f.exchanges, k)
			break
		}
	}
	ex := rawExchange{request: reqDump, response: respDump}
	for _, u := range urls {
		if u == "" {
			continue
		}
		f.exchanges[u] = ex
		f.exchanges[strings.TrimRight(u, "/")] = ex
	}
}

func dumpRequest(req *http.Request, body []byte) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s HTTP/1.1\n", req.Method, req.URL.RequestURI())
	fmt.Fprintf(&b, "Host: %s\n", req.URL.Host)
	keys := make([]string, 0, len(req.Header))
	for k := range req.Header {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.EqualFold(k, "Authorization") || strings.EqualFold(k, "Cookie") {
			fmt.Fprintf(&b, "%s: <redacted>\n", k)
			continue
		}
		fmt.Fprintf(&b, "%s: %s\n", k, strings.Join(req.Header[k], ", "))
	}
	if len(body) > 0 {
		fmt.Fprintf(&b, "\n%s", truncate(redactSecret(string(body)), 600))
	}
	return truncate(b.String(), 1200)
}

func dumpResponse(resp *http.Response, body []byte) string {
	var b strings.Builder
	fmt.Fprintf(&b, "HTTP/1.1 %d %s\n", resp.StatusCode, http.StatusText(resp.StatusCode))
	keys := make([]string, 0, len(resp.Header))
	for k := range resp.Header {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.EqualFold(k, "Set-Cookie") {
			fmt.Fprintf(&b, "%s: <redacted>\n", k)
			continue
		}
		fmt.Fprintf(&b, "%s: %s\n", k, strings.Join(resp.Header[k], ", "))
	}
	if len(body) > 0 {
		fmt.Fprintf(&b, "\n%s", truncate(redactSecret(string(body)), 1500))
	}
	return truncate(b.String(), 2200)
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

var (
	secretPattern = regexp.MustCompile(`(?i)(password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|authorization)\s*[:=]\s*['"]?([^\s'";,]{3,})`)
	assignPattern = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)$`)
)

func redactSecret(s string) string {
	return secretPattern.ReplaceAllString(s, "${1}=<redacted>")
}

func redactEnvConfig(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if m := assignPattern.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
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
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "...[truncated]"
}

func HeaderBlock(h http.Header) string {
	var b strings.Builder
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		li, lj := strings.ToLower(keys[i]), strings.ToLower(keys[j])
		if li == lj {
			return keys[i] < keys[j]
		}
		return li < lj
	})
	for _, k := range keys {
		vs := h[k]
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
