package ai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestRegistryExecuteReturnsWhenContextCanceled 保证忽略 ctx 的工具 handler
// 不会拖住整个任务越过硬 deadline、永久占用 autopilot 并发槽位。
func TestRegistryExecuteReturnsWhenContextCanceled(t *testing.T) {
	unblock := make(chan struct{})
	defer close(unblock)
	reg := &Registry{handlers: map[string]toolHandler{
		"blocked": func(ctx context.Context, args json.RawMessage) (string, bool, string) {
			<-unblock
			return "late", false, ""
		},
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	start := time.Now()
	out, done, summary := reg.Execute(ctx, "blocked", "{}")
	elapsed := time.Since(start)
	if elapsed > 500*time.Millisecond {
		t.Fatalf("Execute blocked %s, want return on context cancellation", elapsed)
	}
	if !strings.Contains(out, "取消") && !strings.Contains(out, "超时") {
		t.Fatalf("result = %q, want cancellation/timeout error", out)
	}
	if done || summary != "" {
		t.Fatalf("done=%v summary=%q, want false/empty", done, summary)
	}
}
