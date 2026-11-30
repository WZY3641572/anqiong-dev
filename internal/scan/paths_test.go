package scan

import (
	"net/http"
	"testing"
)

func TestSoftNotFoundMatchesBaseline(t *testing.T) {
	body := []byte("<html><title>Login</title></html>")
	resp := &Response{Status: 200, Body: body, Headers: http.Header{"Content-Type": []string{"text/html"}}}
	hash := bodyDigest(body)
	if !isSoftNotFound(resp, ".env", hash, 200) {
		t.Fatal("identical SPA fallback should be treated as soft 404")
	}
	different := &Response{Status: 200, Body: []byte("<html><title>Real file</title></html>"), Headers: http.Header{"Content-Type": []string{"text/html"}}}
	if isSoftNotFound(different, ".git/HEAD", hash, 200) {
		t.Fatal("different body should not be treated as soft 404")
	}
}
