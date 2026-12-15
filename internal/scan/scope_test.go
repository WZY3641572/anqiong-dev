package scan

import (
	"strings"
	"testing"
	"time"

	"anqiong/internal/model"
)

func TestScopeMatching(t *testing.T) {
	project := &model.Project{
		Authorized: true,
		Targets:    []string{"127.0.0.1", "10.10.0.0/24", "example.com", "https://app.example.com:8443"},
	}
	scope, err := NewScope(project)
	if err != nil {
		t.Fatalf("new scope: %v", err)
	}
	allowed := []string{"127.0.0.1", "10.10.0.9", "example.com", "sub.example.com", "app.example.com"}
	for _, host := range allowed {
		if err := scope.CheckHost(host); err != nil {
			t.Errorf("host %s should be allowed: %v", host, err)
		}
	}
	denied := []string{"127.0.0.2", "10.10.1.1", "evil.invalid", "example.com.evil.invalid"}
	for _, host := range denied {
		if err := scope.CheckHost(host); err == nil {
			t.Errorf("host %s should be denied", host)
		}
	}
	if err := scope.CheckURL("https://app.example.com:8443/api"); err != nil {
		t.Errorf("url should be allowed: %v", err)
	}
	if err := scope.CheckURL("http://evil.invalid/"); err == nil {
		t.Error("out of scope url should be denied")
	}
}

func TestScopeIPWithPortTarget(t *testing.T) {
	project := &model.Project{Authorized: true, Targets: []string{"10.0.190.209:1337"}}
	scope, err := NewScope(project)
	if err != nil {
		t.Fatalf("new scope: %v", err)
	}
	if err := scope.CheckHost("10.0.190.209"); err != nil {
		t.Errorf("bare IP from an IP:port target must be allowed: %v", err)
	}
	if err := scope.CheckHostPort("10.0.190.209", 1337); err != nil {
		t.Errorf("declared port must be allowed: %v", err)
	}
	if err := scope.CheckHostPort("10.0.190.209", 80); err == nil {
		t.Error("port 80 must stay outside the 1337-only target")
	}
}

func TestScopePortConstraint(t *testing.T) {
	project := &model.Project{Authorized: true, Targets: []string{"https://49.233.245.105:443/auth/login"}}
	scope, err := NewScope(project)
	if err != nil {
		t.Fatalf("new scope: %v", err)
	}
	if err := scope.CheckURL("https://49.233.245.105/auth/login"); err != nil {
		t.Errorf("default 443 must be allowed: %v", err)
	}
	for _, raw := range []string{
		"https://49.233.245.105:8443/",
		"http://49.233.245.105:9000/login",
		"http://49.233.245.105/",
	} {
		if err := scope.CheckURL(raw); err == nil {
			t.Errorf("url %s must be rejected by the 443-only scope", raw)
		}
	}
	if err := scope.CheckHostPort("49.233.245.105", 9000); err == nil {
		t.Error("port scan on 9000 must be rejected")
	}
	if err := scope.CheckHostPort("49.233.245.105", 443); err != nil {
		t.Errorf("port 443 must be allowed: %v", err)
	}
}

func TestScopeBlocksMetadata(t *testing.T) {
	project := &model.Project{Authorized: true, Targets: []string{"169.254.169.254"}}
	scope, err := NewScope(project)
	if err != nil {
		t.Fatalf("new scope: %v", err)
	}
	if err := scope.CheckHost("169.254.169.254"); err == nil {
		t.Fatal("metadata address must always be blocked")
	}
}

func TestScopeRequiresAuthorization(t *testing.T) {
	project := &model.Project{Authorized: false, Targets: []string{"127.0.0.1"}}
	if _, err := NewScope(project); err == nil {
		t.Fatal("unauthorized project must be rejected")
	}
}

func TestParsePorts(t *testing.T) {
	ports, err := ParsePorts("80,443,8000-8002")
	if err != nil {
		t.Fatalf("parse ports: %v", err)
	}
	expected := []int{80, 443, 8000, 8001, 8002}
	if len(ports) != len(expected) {
		t.Fatalf("expected %d ports, got %d", len(expected), len(ports))
	}
	for i := range expected {
		if ports[i] != expected[i] {
			t.Fatalf("port mismatch at %d: %d != %d", i, ports[i], expected[i])
		}
	}
	if _, err := ParsePorts("70000"); err == nil {
		t.Fatal("invalid port should fail")
	}
	if _, err := ParsePorts("9000-8000"); err == nil {
		t.Fatal("reversed range should fail")
	}
	top, err := ParsePorts("top")
	if err != nil || len(top) < 100 {
		t.Fatalf("top ports invalid: %d %v", len(top), err)
	}
}

func TestScopeMethodStrength(t *testing.T) {
	project := &model.Project{Authorized: true, Targets: []string{"127.0.0.1"}, MandateStrength: "read"}
	scope, err := NewScope(project)
	if err != nil {
		t.Fatalf("new scope: %v", err)
	}
	if err := scope.CheckRequest("GET", "http://127.0.0.1/"); err != nil {
		t.Errorf("GET must pass read strength: %v", err)
	}
	if err := scope.CheckRequest("POST", "http://127.0.0.1/login"); err == nil {
		t.Error("POST must be refused at read strength")
	}

	project.MandateStrength = "active"
	scope, err = NewScope(project)
	if err != nil {
		t.Fatalf("new scope: %v", err)
	}
	if err := scope.CheckRequest("POST", "http://127.0.0.1/login"); err != nil {
		t.Errorf("POST must pass active strength: %v", err)
	}
	if err := scope.CheckRequest("DELETE", "http://127.0.0.1/user/1"); err == nil {
		t.Error("DELETE must be refused at active strength")
	}

	project.MandateStrength = "exploit"
	scope, err = NewScope(project)
	if err != nil {
		t.Fatalf("new scope: %v", err)
	}
	if err := scope.CheckRequest("DELETE", "http://127.0.0.1/user/1"); err != nil {
		t.Errorf("DELETE must pass at exploit strength: %v", err)
	}
}

func TestScopeExpiry(t *testing.T) {
	past := time.Now().Add(-time.Minute)
	if _, err := NewScope(&model.Project{Authorized: true, Targets: []string{"127.0.0.1"}, MandateExpiresAt: &past}); err == nil {
		t.Fatal("expired mandate must be rejected")
	}
	future := time.Now().Add(time.Hour)
	scope, err := NewScope(&model.Project{Authorized: true, Targets: []string{"127.0.0.1"}, MandateExpiresAt: &future})
	if err != nil {
		t.Fatalf("future mandate must be accepted: %v", err)
	}
	if err := scope.CheckURL("http://127.0.0.1/"); err != nil {
		t.Errorf("valid mandate must allow request: %v", err)
	}
}

func TestScopePathConstraint(t *testing.T) {
	project := &model.Project{Authorized: true, PathScoped: true, Targets: []string{"https://49.233.245.105/auth/login"}}
	scope, err := NewScope(project)
	if err != nil {
		t.Fatalf("new scope: %v", err)
	}
	if err := scope.CheckRequest("GET", "https://49.233.245.105/auth/login"); err != nil {
		t.Errorf("declared path must be allowed: %v", err)
	}
	if err := scope.CheckRequest("GET", "https://49.233.245.105/auth/login/sms"); err != nil {
		t.Errorf("sub path must be allowed: %v", err)
	}
	for _, raw := range []string{"https://49.233.245.105/", "https://49.233.245.105/admin/", "https://49.233.245.105/web-console/"} {
		if err := scope.CheckRequest("GET", raw); err == nil {
			t.Errorf("path %s must be rejected when path scope is on", raw)
		}
	}
	// A scope without any explicit path cannot enable path scoping.
	if _, err := NewScope(&model.Project{Authorized: true, PathScoped: true, Targets: []string{"example.com"}}); err == nil || !strings.Contains(err.Error(), "路径") {
		t.Errorf("path scope without a path must fail, got %v", err)
	}
}
