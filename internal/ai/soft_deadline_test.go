package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"anqiong/internal/events"
	"anqiong/internal/model"
	"anqiong/internal/store"
)

func TestSoftBudgetContextStopsBeforeHardDeadline(t *testing.T) {
	hardCtx, hardCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer hardCancel()
	started := time.Now()
	softCtx, softCancel := softBudgetContext(hardCtx, started, 700*time.Millisecond)
	defer softCancel()

	<-softCtx.Done()
	if !errors.Is(softCtx.Err(), context.DeadlineExceeded) {
		t.Fatalf("soft context error = %v, want DeadlineExceeded", softCtx.Err())
	}
	if hardCtx.Err() != nil {
		t.Fatalf("hard context should still be alive when the 120s reserve is preserved: %v", hardCtx.Err())
	}
}

func TestAnalyzeAbortsInflightModelCallAtSoftBudget(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var workerCalls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if len(req.Tools) == 0 {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"hypotheses\":[{\"priority\":1,\"goal\":\"验证入口\",\"precondition\":\"无\",\"action\":\"读取首页\",\"stop_condition\":\"拿到标题\",\"negative_control\":\"404\"}],\"gaps\":[]}"},"finish_reason":"stop"}],"usage":{"total_tokens":10}}`)
			return
		}
		atomic.AddInt32(&workerCalls, 1)
		// Simulate a long reasoning call that started just before the soft
		// rotation deadline and would otherwise consume the whole hard reserve.
		<-r.Context().Done()
	}))
	defer server.Close()

	p := &model.Provider{Name: "mock", Kind: "openai", BaseURL: server.URL, Model: "mock-model", Temperature: 0.2, Enabled: true}
	if err := st.CreateProvider(p, "test-key"); err != nil {
		t.Fatal(err)
	}
	project := &model.Project{ID: "p1", Name: "软预算测试", Authorized: true, Targets: []string{"http://127.0.0.1"}, MandateStrength: "active", AuthorizationBasis: "LAB"}
	task := &model.Task{ID: "t1", Name: "AI 软预算收尾", Mode: "ai", ProjectID: "p1", Options: model.TaskOptions{
		CompetitionID:        "comp1",
		ChallengeID:          "ch1",
		UnlimitedBudget:      true,
		TimeBudgetSeconds:    1,
		MaxTimeBudgetSeconds: 3,
		ScheduleSliceSeconds: 3,
	}}
	parentCtx, parentCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer parentCancel()
	r := &Runner{st: st, hub: events.NewHub()}
	start := time.Now()
	summary, err := r.Analyze(parentCtx, project, task, func(level, format string, args ...any) {})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Analyze returned hard-deadline error instead of graceful soft stop: %v (elapsed %s)", err, elapsed)
	}
	if parentCtx.Err() != nil {
		t.Fatalf("outer hard deadline fired at %s; soft budget should stop earlier", elapsed)
	}
	if !strings.Contains(summary, "公平轮转") || !strings.Contains(summary, "软预算") {
		t.Fatalf("summary = %q, want fair-rotation soft-budget stop message", summary)
	}
	if atomic.LoadInt32(&workerCalls) == 0 {
		t.Fatal("worker model request was never issued")
	}
}
