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
