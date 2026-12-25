package competition

import (
	"context"
	"strings"
	"testing"
)

func TestSubmitFlagRefusesInNoSubmitMode(t *testing.T) {
	t.Setenv("ANQIONG_NO_SUBMIT", "1")
	m := &Manager{}
	sub, err := m.SubmitFlag(context.Background(), "comp", "chal", "flag{test-only}")
	if err == nil {
		t.Fatalf("expected error in no-submit mode, got submission=%+v", sub)
	}
	if !strings.Contains(err.Error(), "纯解题模式") {
		t.Fatalf("unexpected error: %v", err)
	}
}