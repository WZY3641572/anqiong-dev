package ai

import (
	"strings"
	"testing"

	"anqiong/internal/model"
)

func TestTaskStepLimitsUnlimitedHasNoLocalCap(t *testing.T) {
	if turns, tools := taskStepLimits(true, false); turns != 200 || tools != 400 {
		t.Fatalf("limited challenge limits = %d/%d, want 200/400", turns, tools)
	}
	if turns, tools := taskStepLimits(false, false); turns != 14 || tools != 36 {
		t.Fatalf("normal task limits = %d/%d, want 14/36", turns, tools)
	}
	if turns, tools := taskStepLimits(true, true); turns != 0 || tools != 0 {
		t.Fatalf("unlimited challenge limits = %d/%d, want 0/0 (no local cap)", turns, tools)
	}
}

func TestDecideTextOnlyContinuation(t *testing.T) {
	tests := []struct {
		name        string
		hasCh       bool
		chID        string
		status      string
		noSubmit    bool
		unlimited   bool
		consecutive int
		wantKeep    bool
		wantCount   int
	}{
		{"unlimited never gives up on prose stop", true, "ch1", "solving", false, true, 7, true, 8},
		{"limited first nudge", true, "ch1", "solving", false, false, 0, true, 1},
		{"limited second nudge", true, "ch1", "solving", false, false, 1, true, 2},
		{"limited third prose reply may finish", true, "ch1", "solving", false, false, 2, false, 2},
		{"solved challenge never nudges", true, "ch1", model.ChallengeSolved, false, true, 0, false, 0},
		{"pure solving mode respects no-submit", true, "ch1", "solving", true, true, 0, false, 0},
		{"non challenge task unchanged", false, "", "solving", false, true, 0, false, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			keep, count := decideTextOnlyContinuation(tc.hasCh, tc.chID, tc.status, tc.noSubmit, tc.unlimited, tc.consecutive)
			if keep != tc.wantKeep || count != tc.wantCount {
				t.Fatalf("decideTextOnlyContinuation = (%v,%d), want (%v,%d)", keep, count, tc.wantKeep, tc.wantCount)
			}
		})
	}
}

func TestTextOnlyContinuationPromptReflectsToolAvailability(t *testing.T) {
	t.Setenv("ANQIONG_EXEC_ENABLED", "")
	disabled := textOnlyContinuationPrompt()
	if !strings.Contains(disabled, "只输出至少一个真实工具调用") || !strings.Contains(disabled, "禁止只输出计划") {
		t.Fatalf("prompt must demand a real tool call: %q", disabled)
	}
	if strings.Contains(disabled, "exec_command") {
		t.Fatalf("disabled exec_command must not be suggested: %q", disabled)
	}
	if !strings.Contains(disabled, "http_raw/http_request") {
		t.Fatalf("prompt should point at available HTTP tools: %q", disabled)
	}

	t.Setenv("ANQIONG_EXEC_ENABLED", "1")
	enabled := textOnlyContinuationPrompt()
	if !strings.Contains(enabled, "exec_command") {
		t.Fatalf("enabled exec_command should remain available in the hint: %q", enabled)
	}
}

func TestShouldRejectEarlyFinish(t *testing.T) {
	tests := []struct {
		name      string
		hasCh     bool
		chID      string
		ch        *model.CompetitionChallenge
		noSubmit  bool
		unlimited bool
		want      bool
	}{
		{"unlimited unfinished finish rejected", true, "ch1", &model.CompetitionChallenge{Status: model.ChallengeSolving, FlagCount: 1, AcceptedFlags: 0}, false, true, true},
		{"multi flag partial finish rejected", true, "ch1", &model.CompetitionChallenge{Status: model.ChallengeSolving, FlagCount: 3, AcceptedFlags: 2}, false, true, true},
		{"solved challenge allowed", true, "ch1", &model.CompetitionChallenge{Status: model.ChallengeSolved, FlagCount: 1, AcceptedFlags: 1}, false, true, false},
		{"accepted count reached allowed", true, "ch1", &model.CompetitionChallenge{Status: model.ChallengeSolving, FlagCount: 3, AcceptedFlags: 3}, false, true, false},
		{"limited budget unchanged", true, "ch1", &model.CompetitionChallenge{Status: model.ChallengeSolving, FlagCount: 1, AcceptedFlags: 0}, false, false, false},
		{"pure solving mode unchanged", true, "ch1", &model.CompetitionChallenge{Status: model.ChallengeSolving, FlagCount: 1, AcceptedFlags: 0}, true, true, false},
		{"non challenge task unchanged", false, "", &model.CompetitionChallenge{Status: model.ChallengeSolving, FlagCount: 1}, false, true, false},
		{"missing challenge unchanged", true, "ch1", nil, false, true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldRejectEarlyFinish(tc.hasCh, tc.chID, tc.ch, tc.noSubmit, tc.unlimited); got != tc.want {
				t.Fatalf("shouldRejectEarlyFinish = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestEarlyFinishContinuationPromptDemandsAction(t *testing.T) {
	t.Setenv("ANQIONG_EXEC_ENABLED", "")
	got := earlyFinishContinuationPrompt(1, 3)
	if !strings.Contains(got, "finish 未被接受") || !strings.Contains(got, "1/3") {
		t.Fatalf("prompt must explain rejection and progress: %q", got)
	}
	if !strings.Contains(got, "submit_flag") || !strings.Contains(got, "http_raw/http_request") {
		t.Fatalf("prompt must demand concrete target-facing action: %q", got)
	}
	if strings.Contains(got, "exec_command") {
		t.Fatalf("disabled exec_command must not be suggested: %q", got)
	}
}
