package api

import (
	"strings"
	"testing"
	"time"

	"anqiong/internal/model"
)

func TestTargetPortOptionsUsesTicketPort(t *testing.T) {
	ports, custom := targetPortOptions("10.0.189.8:80")
	if ports != "custom" {
		t.Fatalf("ports=%q", ports)
	}
	if !strings.Contains(custom, "80") {
		t.Fatalf("custom=%q", custom)
	}
	if strings.HasPrefix(custom, "1,") {
		t.Fatalf("top list leaked into custom ports: %q", custom)
	}
	if ports, custom := targetPortOptions("10.0.189.8"); ports != "top" || custom != "" {
		t.Fatalf("no-port target should keep top scan, got %q %q", ports, custom)
	}
	if _, custom := targetPortOptions("http://10.0.189.9:8080/app"); !strings.Contains(custom, "8080") {
		t.Fatalf("url port missing: %q", custom)
	}
}

func TestIsModelOutageTask(t *testing.T) {
	outage := &model.Task{Status: model.TaskFailed, Error: "model_unavailable: 所有模型端点均失败：QUOTA_EXCEEDED"}
	if !isModelOutageTask(outage) {
		t.Fatal("model outage task should be detected")
	}
	normal := &model.Task{Status: model.TaskFailed, Error: "扫描失败"}
	if isModelOutageTask(normal) {
		t.Fatal("ordinary failure must not be treated as model outage")
	}
}

func TestChallengeBudgetsShrinkWithDeadline(t *testing.T) {
	full := model.TaskOptions{}
	setChallengeBudgetsWithDeadline(&full, 300, 0)
	if full.TokenBudget != 900_000 || full.MaxModelRequests != 60 {
		t.Fatalf("full budget=%+v", full)
	}
	tight := model.TaskOptions{}
	setChallengeBudgetsWithDeadline(&tight, 300, 10*time.Minute)
	if tight.TimeBudgetSeconds > 480 || tight.TimeBudgetSeconds < 180 {
		t.Fatalf("deadline budget should leave a submit tail, got %d", tight.TimeBudgetSeconds)
	}
	if tight.TokenBudget >= full.TokenBudget {
		t.Fatalf("deadline should shrink tokens: %d vs %d", tight.TokenBudget, full.TokenBudget)
	}
	if tight.MaxModelRequests >= full.MaxModelRequests {
		t.Fatalf("deadline should shrink requests: %d vs %d", tight.MaxModelRequests, full.MaxModelRequests)
	}
	if tight.TokenBudget < 150_000 || tight.MaxModelRequests < 8 {
		t.Fatalf("floor violated: %+v", tight)
	}
	// A generous deadline must not inflate the per-task cap.
	long := model.TaskOptions{}
	setChallengeBudgetsWithDeadline(&long, 300, 6*time.Hour)
	if long.TimeBudgetSeconds != full.TimeBudgetSeconds || long.TokenBudget != full.TokenBudget {
		t.Fatalf("long deadline changed the base budget: %+v", long)
	}
}

func TestChallengePlaybookHasCategoryHints(t *testing.T) {
	ssti := challengePlaybook("ssti, default_credentials")
	if !strings.Contains(ssti, "SSTI") || !strings.Contains(ssti, "{{7*7}}") {
		t.Fatalf("ssti playbook=%q", ssti)
	}
	idor := challengePlaybook("idor")
	if !strings.Contains(idor, "IDOR") {
		t.Fatalf("idor playbook=%q", idor)
	}
	if got := challengePlaybook(""); got != "" {
		t.Fatalf("empty category should not get a playbook: %q", got)
	}
}
