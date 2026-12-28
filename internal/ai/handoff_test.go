package ai

import (
	"strings"
	"testing"

	"anqiong/internal/store"
)

func TestWorkerHandoffHistoryPersistsAndCaps(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r := &Runner{st: st}
	for i := 1; i <= 5; i++ {
		r.recordWorkerHandoff("t1", "handoff-"+string(rune('0'+i)))
	}
	items := r.loadHandoffHistory("t1")
	if len(items) != handoffHistoryStoreLimit {
		t.Fatalf("history len = %d, want %d", len(items), handoffHistoryStoreLimit)
	}
	if items[0] != "handoff-2" || items[len(items)-1] != "handoff-5" {
		t.Fatalf("unexpected history window: %v", items)
	}
	out := r.renderEarlierHandoffs("t1", "handoff-5")
	if !strings.Contains(out, "handoff-4") || !strings.Contains(out, "handoff-3") {
		t.Fatalf("earlier handoffs missing: %q", out)
	}
	if strings.Contains(out, "handoff-5") || strings.Contains(out, "handoff-2") {
		t.Fatalf("should exclude current and older-than-two entries: %q", out)
	}
	// Identical consecutive handoff is not stored twice.
	r.recordWorkerHandoff("t1", "handoff-5")
	if got := len(r.loadHandoffHistory("t1")); got != handoffHistoryStoreLimit {
		t.Fatalf("duplicate handoff was stored again: len=%d", got)
	}
}
