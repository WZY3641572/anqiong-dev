package ai

import (
	"strings"
	"testing"

	"anqiong/internal/model"
)

func TestNoSubmitModeRemovesSubmitPrompt(t *testing.T) {
	t.Setenv("ANQIONG_NO_SUBMIT", "1")
	ch := &model.CompetitionChallenge{
		Title:       "test-challenge",
		Target:      "http://127.0.0.1:18080/files/local-06/",
		Description: "find the flags",
		FlagCount:   3,
	}
	situation := competitionSituation(nil, ch)
	if !strings.Contains(situation, "禁止提交 flag") || !strings.Contains(situation, "禁止提交") {
		t.Fatalf("situation missing no-submit rule: %q", situation)
	}
	prompt := competitionSystemPrompt(nil, ch)
	if !strings.Contains(prompt, "纯解题模式") || !strings.Contains(prompt, "严禁调用 submit_flag") {
		t.Fatalf("prompt missing no-submit mode: %q", prompt)
	}
	if strings.Contains(prompt, "工具返回 flag 后立即提交") || strings.Contains(prompt, "立即调用 submit_flag") {
		t.Fatalf("prompt still asks to submit in no-submit mode: %q", prompt)
	}
}

func TestNormalModeKeepsSubmitPrompt(t *testing.T) {
	t.Setenv("ANQIONG_NO_SUBMIT", "")
	ch := &model.CompetitionChallenge{Title: "test-challenge", Target: "http://127.0.0.1:18080/", Description: "find the flag"}
	prompt := competitionSystemPrompt(nil, ch)
	if !strings.Contains(prompt, "submit_flag") || strings.Contains(prompt, "纯解题模式") {
		t.Fatalf("normal prompt unexpected: %q", prompt)
	}
}