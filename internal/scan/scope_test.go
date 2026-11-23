package scan

import (
	"testing"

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
