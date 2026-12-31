//go:build windows

package ai

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"anqiong/internal/config"
	"anqiong/internal/events"
	"anqiong/internal/model"
	"anqiong/internal/store"
)

// TestExecWindowsPreservesQuotedArguments guards against os/exec passing
// `python -c "print(...)"` to cmd.exe with backslash-escaped quotes. That made
// Python receive a literal leading quote ("import ...) and fail with
// SyntaxError on every quoted -c one-liner during the xt exercises run.
func TestExecWindowsPreservesQuotedArguments(t *testing.T) {
	if _, err := exec.LookPath("python"); err != nil {
		t.Skip("python not available on PATH")
	}
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	t.Setenv("ANQIONG_EXEC_ENABLED", "1")
	t.Setenv("ANQIONG_EXEC_ALLOW", "python")
	r := &Runner{cfg: &config.Config{DataDir: dir}, st: st, hub: events.NewHub()}
	task := &model.Task{ID: "t-win-quote", Options: model.TaskOptions{CompetitionID: "c1", ChallengeID: "ch1"}}
	reg := &Registry{handlers: map[string]toolHandler{}}
	r.registerExecTools(reg, nil, task, func(string) error { return nil }, func(string, string, ...any) {})
	out, _, _ := reg.Execute(context.Background(), "exec_command", `{"command":"python -c \"print('WINDOWS_QUOTE_OK')\""}`)
	if !strings.Contains(out, "WINDOWS_QUOTE_OK") || strings.Contains(out, "SyntaxError") {
		t.Fatalf("quoted python -c command was mangled: %q", out)
	}
}
