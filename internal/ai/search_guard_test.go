package ai

import (
	"strings"
	"testing"
)

func TestSearchGuardLimitsTurnAndRequiresAction(t *testing.T) {
	g := newSearchGuard()
	g.beginTurn()
	for i, q := range []string{"q1", "q2", "q3"} {
		if skip, reason := g.check(`{"query":"` + q + `"}`); skip {
			t.Fatalf("query %d should be allowed, got suppressed: %s", i+1, reason)
		}
	}
	if skip, reason := g.check(`{"query":"q4"}`); !skip || !strings.Contains(reason, "每轮") {
		t.Fatalf("4th call in same turn must be suppressed, got skip=%v reason=%s", skip, reason)
	}

	// Next turn allows more unique queries until the between-action cap.
	g.beginTurn()
	for _, q := range []string{"q5", "q6", "q7"} {
		if skip, reason := g.check(`{"query":"` + q + `"}`); skip {
			t.Fatalf("query %s should be allowed within between-action cap, got: %s", q, reason)
		}
	}
	g.beginTurn()
	if skip, reason := g.check(`{"query":"q8"}`); !skip || !strings.Contains(reason, "6 次") {
		t.Fatalf("7th search before any action must be suppressed, got skip=%v reason=%s", skip, reason)
	}

	g.observeTool("http_request")
	g.beginTurn()
	if skip, reason := g.check(`{"query":"q8"}`); skip {
		t.Fatalf("search after a real action should be allowed, got: %s", reason)
	}
}

func TestSearchGuardDedupesNormalizedQuery(t *testing.T) {
	g := newSearchGuard()
	g.beginTurn()
	if skip, _ := g.check(`{"query":"  SQL  Error "}`); skip {
		t.Fatal("first search should run")
	}
	if skip, reason := g.check(`{"query":"sql error"}`); !skip || !strings.Contains(reason, "重复检索") {
		t.Fatalf("normalized duplicate should be suppressed, got skip=%v reason=%s", skip, reason)
	}
}

func TestSearchGuardIgnoresNonActionTools(t *testing.T) {
	g := newSearchGuard()
	g.observeTool("update_brief")
	g.observeTool("list_goals")
	if g.sinceAction != 0 {
		t.Fatalf("non-action tools must not reset search streak, got %d", g.sinceAction)
	}
	g.observeTool("submit_flag")
	if g.sinceAction != 0 {
		t.Fatalf("submit_flag should reset streak")
	}
}
