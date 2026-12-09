package ai

import (
	"strings"
	"testing"
)

func TestParseRawRequest(t *testing.T) {
	raw := "POST /api/jobs?x=1 HTTP/1.1\r\nHost: 10.0.0.5\r\nCookie: sid=abc\r\nContent-Type: application/json\r\nContent-Length: 99\r\n\r\n{\"id\":1}"
	method, target, headers, body, err := parseRawRequest("http://10.0.0.5", raw)
	if err != nil {
		t.Fatal(err)
	}
	if method != "POST" || target != "http://10.0.0.5/api/jobs?x=1" {
		t.Fatalf("method=%s target=%s", method, target)
	}
	if headers["Cookie"] != "sid=abc" || headers["Content-Type"] != "application/json" {
		t.Fatalf("headers=%v", headers)
	}
	if strings.Contains(strings.ToLower(strings.Join(keys(headers), ",")), "content-length") {
		t.Fatal("content-length must be dropped so Go can frame the body")
	}
	if body != `{"id":1}` {
		t.Fatalf("body=%q", body)
	}
}

func TestNormalizeRawRequest(t *testing.T) {
	raw := "POST /x HTTP/1.1\nHost: virtual.example\nContent-Type: text/plain\n\nhello\nworld"
	got := normalizeRawRequest(raw)
	if !strings.Contains(got, "POST /x HTTP/1.1\r\nHost: virtual.example\r\n") {
		t.Fatalf("header not normalized: %q", got)
	}
	if !strings.HasSuffix(got, "\r\n\r\nhello\nworld") {
		t.Fatalf("body should be preserved: %q", got)
	}
	if rawHost(got) != "virtual.example" {
		t.Fatalf("host=%q", rawHost(got))
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
