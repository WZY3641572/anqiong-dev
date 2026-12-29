package ai

import (
	"context"
	"strings"
	"testing"
)

func TestRedteamSkillToolRegisteredAndBounded(t *testing.T) {
	r := &Runner{}
	reg := &Registry{handlers: map[string]toolHandler{}}
	r.registerRedteamSkill(reg)

	foundDef := false
	for _, d := range reg.Definitions() {
		fn, _ := d["function"].(map[string]any)
		if fn["name"] == "search_redteam_skill" {
			foundDef = true
		}
	}
	if !foundDef {
		t.Fatal("search_redteam_skill definition not registered")
	}
	if !builtinToolNames["search_redteam_skill"] {
		t.Fatal("search_redteam_skill must be a builtin tool so Planner requires do not deadlock the intent gate")
	}
	if isActionToolForRotation("search_redteam_skill") {
		t.Fatal("skill retrieval is a meta tool and must not count as attack-surface exhaustion")
	}

	out, done, _ := reg.Execute(context.Background(), "search_redteam_skill", `{"query":"Redis 未授权 CONFIG SET","top_k":5}`)
	if done || strings.HasPrefix(out, "ERROR") {
		t.Fatalf("search_redteam_skill failed: %q", out)
	}
	if !strings.Contains(out, "unauth-exploit") || !strings.Contains(out, "dsh-purge-optimized") {
		t.Fatalf("unexpected skill output: %s", out)
	}
	// top_k is clamped to 2 even when the model asks for 5.
	if strings.Count(out, "\n### ") > 1 {
		t.Fatalf("skill tool returned too many cards: %d", strings.Count(out, "\n### ")+1)
	}

	miss, _, _ := reg.Execute(context.Background(), "search_redteam_skill", `{"query":""}`)
	if strings.HasPrefix(miss, "ERROR") || !strings.Contains(miss, "未命中") {
		t.Fatalf("empty query should return a bounded hint, got: %s", miss)
	}
}
