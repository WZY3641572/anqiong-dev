package scan

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"anqiong/internal/model"
)

func TestHeaderBlockIsStableSorted(t *testing.T) {
	h := http.Header{
		"Server":        []string{"Apache"},
		"Content-Type":  []string{"text/html"},
		"Cache-Control": []string{"no-store"},
		"Date":          []string{"Mon, 28 Dec 2026 12:00:00 GMT"},
	}
	want := "Cache-Control: no-store\nContent-Type: text/html\nDate: Mon, 28 Dec 2026 12:00:00 GMT\nServer: Apache\n"
	for i := 0; i < 20; i++ {
		if got := HeaderBlock(h); got != want {
			t.Fatalf("HeaderBlock order changed at iteration %d:\n%s", i, got)
		}
	}
}

func TestDoRawPreservesHostAndBody(t *testing.T) {
	var seenHost, seenBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenHost = r.Host
		buf := make([]byte, 8)
		n, _ := r.Body.Read(buf)
		seenBody = string(buf[:n])
		fmt.Fprintf(w, "host=%s body=%s", seenHost, seenBody)
	}))
	defer srv.Close()

	project := &model.Project{Name: "raw", Authorized: true, AuthorizationBasis: "test", Targets: []string{srv.URL}}
	scope, err := NewScope(project)
	if err != nil {
		t.Fatal(err)
	}
	f := NewFetcher(scope, 3*time.Second, "quiet")
	raw := "POST /raw HTTP/1.1\r\nHost: virtual.example\r\nContent-Length: 4\r\nContent-Type: text/plain\r\n\r\nhi!!"
	resp, err := f.DoRaw(context.Background(), srv.URL, raw, 64*1024)
	if err != nil {
		t.Fatalf("do raw: %v", err)
	}
	if resp.Status != http.StatusOK {
		t.Fatalf("status=%d", resp.Status)
	}
	if seenHost != "virtual.example" {
		t.Fatalf("Host was rewritten: %q", seenHost)
	}
	if !strings.Contains(string(resp.Body), "host=virtual.example") {
		t.Fatalf("body=%q", string(resp.Body))
	}
}
