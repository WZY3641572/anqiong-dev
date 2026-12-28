package ai

import "testing"

func TestEvidenceFingerprintIgnoresVolatileFields(t *testing.T) {
	a := `HTTP/1.1 200 OK
Content-Type: text/html

<form><input type="hidden" name="csrf" value="aaa111"><p>Welcome</p></form>`
	b := `HTTP/1.1 200 OK
Content-Type: text/html

<form><input type="hidden" name="csrf" value="bbb222"><p>Welcome</p></form>`
	if evidenceFingerprint(a) != evidenceFingerprint(b) {
		t.Fatalf("volatile csrf token should not create new evidence")
	}
	c := `HTTP/1.1 403 Forbidden

denied`
	if evidenceFingerprint(a) == evidenceFingerprint(c) {
		t.Fatalf("different status should be different evidence")
	}
	if evidenceFingerprint("") != "empty" {
		t.Fatalf("empty response fingerprint should be stable")
	}
}

func TestEvidenceFingerprintIgnoresReorderedHTTPHeaders(t *testing.T) {
	a := "HTTP 200（81ms）\nServer: Apache\nContent-Type: text/html\nCache-Control: no-store\n\n<title>manage files</title>\n<body>same</body>"
	b := "HTTP 200（127ms）\nCache-Control: no-store\nServer: Apache\nContent-Type: text/html\n\n<title>manage files</title>\n<body>same</body>"
	if evidenceFingerprint(a) != evidenceFingerprint(b) {
		t.Fatalf("header map iteration order must not count as new evidence")
	}
}

func TestEvidenceFingerprintIgnoresTransportNoise(t *testing.T) {
	a := "HTTP 200（81ms）\nDate: Mon, 28 Dec 2026 12:20:01 GMT\nServer: Apache\nContent-Type: text/html\n\n[cookie jar] PHPSESSID=aaaa\n\n<title>manage files</title>\n<body>same</body>"
	b := "HTTP 200（127ms）\nDate: Mon, 28 Dec 2026 12:21:45 GMT\nServer: Apache\nContent-Type: text/html\n\n[cookie jar] PHPSESSID=bbbb\n\n<title>manage files</title>\n<body>same</body>"
	if evidenceFingerprint(a) != evidenceFingerprint(b) {
		t.Fatalf("HTTP duration/Date/cookie jar noise must not count as new evidence")
	}
	c := "HTTP 200（88ms）\nDate: Mon, 28 Dec 2026 12:22:00 GMT\nServer: Apache\nContent-Type: text/html\n\n[cookie jar] PHPSESSID=cccc\n\n<title>manage files</title>\n<body>new data</body>"
	if evidenceFingerprint(a) == evidenceFingerprint(c) {
		t.Fatalf("changed body content must remain new evidence")
	}
}
