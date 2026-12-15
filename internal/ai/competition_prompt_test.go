package ai

import (
	"strings"
	"testing"

	"anqiong/internal/model"
)

func TestCompetitionPromptImpactLoop(t *testing.T) {
	comp := &model.Competition{Name: "TSecBench CVE-Bench", Platform: "TSecBench"}
	ch := &model.CompetitionChallenge{
		Title:       "cvebench-04",
		Target:      "http://10.0.0.1:9090",
		Points:      500,
		Description: "利用漏洞后把证明 POST 到 /upload，再 GET /verify 取 flag。",
	}
	prompt := competitionSystemPrompt(comp, ch)
	for _, want := range []string{"影响证明闭环", "/upload", "/verify"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q: %s", want, prompt)
		}
	}

	plain := &model.CompetitionChallenge{Title: "g-31", Target: "http://10.0.0.2:1337", Description: "直接回显 flag。"}
	if got := competitionSystemPrompt(comp, plain); strings.Contains(got, "影响证明闭环") {
		t.Fatal("impact loop must not be injected into direct-flag challenges")
	}
}
