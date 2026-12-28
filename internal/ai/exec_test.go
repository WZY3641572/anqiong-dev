package ai

import (
	"context"
	"strings"
	"testing"

	"anqiong/internal/config"
	"anqiong/internal/events"
	"anqiong/internal/model"
	"anqiong/internal/scan"
	"anqiong/internal/store"
)

func TestValidateCommandScopeRejectsPublicIP(t *testing.T) {
	scope, err := scan.NewScope(&model.Project{
		Authorized: true, MandateStrength: "active", Targets: []string{"10.0.189.0/24"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := validateCommandScope("curl -s http://10.0.189.9:5000/page", scope); err != nil {
		t.Fatalf("in-scope URL rejected: %v", err)
	}
	if err := validateCommandScope("curl -s http://8.8.8.8/steal", scope); err == nil {
		t.Fatal("out-of-scope URL should be rejected")
	}
}

func TestExecToolRunsInWorkspace(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	t.Setenv("ANQIONG_EXEC_ENABLED", "1")
	t.Setenv("ANQIONG_EXEC_ALLOW", "echo,cat")
	r := &Runner{cfg: &config.Config{DataDir: dir}, st: st, hub: events.NewHub()}
	task := &model.Task{ID: "t-exec", Options: model.TaskOptions{CompetitionID: "c1", ChallengeID: "ch1"}}
	reg := &Registry{handlers: map[string]toolHandler{}}
	r.registerExecTools(reg, nil, task, func(string) error { return nil }, func(string, string, ...any) {})
	out, done, summary := reg.Execute(context.Background(), "exec_command", `{"command":"echo hello"}`)
	if done || summary != "" || !strings.Contains(out, "hello") {
		t.Fatalf("out=%q done=%v summary=%q", out, done, summary)
	}
	if out, _, _ := reg.Execute(context.Background(), "exec_command", `{"command":"whoami"}`); !strings.Contains(out, "不在") {
		t.Fatalf("whitelist did not reject whoami: %q", out)
	}
	if out, _, _ := reg.Execute(context.Background(), "write_file", `{"path":"poc.py","content":"print(1)"}`); !strings.Contains(out, "OK") {
		t.Fatalf("write_file = %q", out)
	}
	if out, _, _ := reg.Execute(context.Background(), "read_file", `{"path":"poc.py"}`); !strings.Contains(out, "print(1)") {
		t.Fatalf("read_file = %q", out)
	}
}

func TestExecDisabledByDefault(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	t.Setenv("ANQIONG_EXEC_ENABLED", "")
	r := &Runner{cfg: &config.Config{DataDir: dir}, st: st, hub: events.NewHub()}
	task := &model.Task{ID: "t-disabled", Options: model.TaskOptions{CompetitionID: "c1"}}
	reg := &Registry{handlers: map[string]toolHandler{}}
	r.registerExecTools(reg, nil, task, func(string) error { return nil }, func(string, string, ...any) {})
	out, _, _ := reg.Execute(context.Background(), "exec_command", `{"command":"echo blocked"}`)
	if !strings.Contains(out, "未启用") {
		t.Fatalf("expected disabled error, got %q", out)
	}
}

func execDefNames(reg *Registry) map[string]bool {
	names := map[string]bool{}
	for _, def := range reg.Definitions() {
		fn, _ := def["function"].(map[string]any)
		if name, _ := fn["name"].(string); name != "" {
			names[name] = true
		}
	}
	return names
}

func TestExecToolsHiddenFromModelWhenDisabled(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r := &Runner{cfg: &config.Config{DataDir: dir}, st: st, hub: events.NewHub()}
	task := &model.Task{ID: "t-hidden", Options: model.TaskOptions{CompetitionID: "c1"}}

	t.Setenv("ANQIONG_EXEC_ENABLED", "")
	disabled := &Registry{handlers: map[string]toolHandler{}}
	r.registerExecTools(disabled, nil, task, func(string) error { return nil }, func(string, string, ...any) {})
	names := execDefNames(disabled)
	for _, name := range []string{"exec_command", "read_file", "write_file"} {
		if names[name] {
			t.Fatalf("disabled tool %q must not be advertised to the model", name)
		}
		if _, ok := disabled.handlers[name]; !ok {
			t.Fatalf("disabled tool %q handler should stay registered for a precise direct-call error", name)
		}
	}
	if !names["jsfuck_payload"] || !names["scope_check"] {
		t.Fatalf("non-exec competition tools must remain advertised: %v", names)
	}

	t.Setenv("ANQIONG_EXEC_ENABLED", "1")
	enabled := &Registry{handlers: map[string]toolHandler{}}
	r.registerExecTools(enabled, nil, task, func(string) error { return nil }, func(string, string, ...any) {})
	names = execDefNames(enabled)
	for _, name := range []string{"exec_command", "read_file", "write_file"} {
		if !names[name] {
			t.Fatalf("enabled tool %q should be advertised", name)
		}
	}
}
