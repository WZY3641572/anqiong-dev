package scan

import (
	"net/http"
	"testing"
)

func TestMMH3KnownVector(t *testing.T) {
	if got := MMH3([]byte("hello")); got != 613153351 {
		t.Fatalf("MMH3(hello) = %d, want 613153351", got)
	}
	if got := MMH3(nil); got != 0 {
		t.Fatalf("MMH3(empty) = %d, want 0", got)
	}
}

func TestFingerprintNginxWithVersion(t *testing.T) {
	h := http.Header{}
	h.Set("Server", "nginx/1.25.3")
	hits := DetectFingerprints(h, "", "", "", 200)
	var nginx *FingerprintHit
	for i := range hits {
		if hits[i].Name == "Nginx" {
			nginx = &hits[i]
			break
		}
	}
	if nginx == nil {
		t.Fatalf("Nginx not detected: %+v", hits)
	}
	if nginx.Version != "1.25.3" {
		t.Fatalf("version = %q", nginx.Version)
	}
	if nginx.CPE != "cpe:2.3:a:nginx:nginx:1.25.3" {
		t.Fatalf("cpe = %q", nginx.CPE)
	}
	if nginx.Confidence < 80 {
		t.Fatalf("confidence too low: %d", nginx.Confidence)
	}
}

func TestFingerprintCookieAndBody(t *testing.T) {
	h := http.Header{}
	h.Add("Set-Cookie", "rememberMe=deleteMe; Path=/")
	hits := DetectFingerprints(h, "<html>Shiro</html>", "", "", 200)
	found := false
	for _, hit := range hits {
		if hit.Name == "Apache Shiro" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Shiro not detected: %+v", hits)
	}
}

func TestFingerprintCloudflareHeader(t *testing.T) {
	h := http.Header{}
	h.Set("CF-Ray", "8a1234567890-LAX")
	hits := DetectFingerprints(h, "", "", "", 200)
	found := false
	for _, hit := range hits {
		if hit.Name == "Cloudflare" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Cloudflare not detected: %+v", hits)
	}
}

func TestPassiveParsersAndFilter(t *testing.T) {
	crt := []byte(`[{"name_value":"www.example.com\n*.api.example.com"},{"name_value":"mail.example.com"}]`)
	if got := parseCRTSH(crt); len(got) != 3 {
		t.Fatalf("crt parse = %#v", got)
	}
	ht := []byte("a.example.com,1.2.3.4\nb.example.com,5.6.7.8\n")
	if got := parseHackerTarget(ht); len(got) != 2 {
		t.Fatalf("hackertarget parse = %#v", got)
	}
	otx := []byte(`{"passive_dns":[{"hostname":"vpn.example.com"}]}`)
	if got := parseOTX(otx); len(got) != 1 {
		t.Fatalf("otx parse = %#v", got)
	}
	if got := passiveHost("example.com", "*.API.Example.com."); got != "api.example.com" {
		t.Fatalf("passiveHost wildcard = %q", got)
	}
	if got := passiveHost("example.com", "evil-example.com"); got != "" {
		t.Fatalf("passiveHost suffix bypass = %q", got)
	}
	if got := passiveHost("example.com", "10.0.0.1"); got != "" {
		t.Fatalf("passiveHost IP = %q", got)
	}
}
