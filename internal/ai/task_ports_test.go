package ai

import (
	"testing"

	"anqiong/internal/model"
)

func TestTaskPortSet(t *testing.T) {
	task := &model.Task{Options: model.TaskOptions{Ports: "443,8443"}}
	set, limited := taskPortSet(task)
	if !limited || !set[443] || !set[8443] || set[9000] {
		t.Fatalf("unexpected port set: %v limited=%v", set, limited)
	}
	if got := urlPort("https://49.233.245.105:9000/login"); got != 9000 {
		t.Fatalf("urlPort explicit = %d", got)
	}
	if got := urlPort("https://49.233.245.105/auth/login"); got != 443 {
		t.Fatalf("urlPort default https = %d", got)
	}
	if got := urlPort("http://49.233.245.105/"); got != 80 {
		t.Fatalf("urlPort default http = %d", got)
	}

	top := &model.Task{Options: model.TaskOptions{Ports: "top"}}
	if _, limited := taskPortSet(top); limited {
		t.Fatal("top port profile must not be treated as an explicit whitelist")
	}
	if _, limited := taskPortSet(nil); limited {
		t.Fatal("nil task must not be limited")
	}
}
