package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"anqiong/internal/events"
	"anqiong/internal/model"
	"anqiong/internal/store"
)

// TestWorkerSessionResetsContext verifies the v4.5 one-shot worker loop:
// the first worker is cut off at workerLimit turns and the next worker starts
// with a fresh transcript (system + situation + handoff), not the old history.
func TestWorkerSessionResetsContext(t *testing.T) {
	var mu sync.Mutex
	var workerRequests []chatRequest
	workerTurn := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if len(req.Tools) == 0 {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"hypotheses\":[{\"priority\":1,\"goal\":\"验证入口\",\"precondition\":\"无\",\"action\":\"读取首页\",\"stop_condition\":\"拿到标题\",\"negative_control\":\"不存在路径返回 404\"}],\"gaps\":[]}"},"finish_reason":"stop"}],"usage":{"total_tokens":10}}`)
			return
		}
		workerRequests = append(workerRequests, req)
		workerTurn++
		if workerTurn <= 6 {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"先看一下目标账本","tool_calls":[{"id":"call_1","type":"function","function":{"name":"list_goals","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"total_tokens":5}}`)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"Worker 2 最终结论"},"finish_reason":"stop"}],"usage":{"total_tokens":5}}`)
	}))
	defer server.Close()

	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := &model.Provider{Name: "mock", Kind: "openai", BaseURL: server.URL, Model: "mock-model", Temperature: 0.2, Enabled: true}
	if err := st.CreateProvider(p, "test-key"); err != nil {
		t.Fatal(err)
	}
	project := &model.Project{ID: "p1", Name: "测试项目", Authorized: true, Targets: []string{"http://127.0.0.1"}, MandateStrength: "active", AuthorizationBasis: "LAB"}
	task := &model.Task{ID: "t1", Name: "Worker 会话验证", Mode: "ai"}
	r := &Runner{st: st, hub: events.NewHub()}
	summary, err := r.Analyze(context.Background(), project, task, func(level, format string, args ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	if summary != "Worker 2 最终结论" {
		t.Fatalf("summary = %q", summary)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(workerRequests) != 7 {
		t.Fatalf("expected 6 worker-1 turns + 1 worker-2 turn, got %d", len(workerRequests))
	}
	second := workerRequests[6]
	if len(second.Messages) != 2 {
		t.Fatalf("worker 2 must start with a fresh 2-message context, got %d messages", len(second.Messages))
	}
	if second.Messages[0].Role != "system" || second.Messages[1].Role != "user" {
		t.Fatalf("unexpected worker 2 roles: %s / %s", second.Messages[0].Role, second.Messages[1].Role)
	}
	joined := second.Messages[0].Content + "\n" + second.Messages[1].Content
	if !strings.Contains(joined, "Worker 交接") {
		t.Fatalf("worker 2 missing handoff note: %s", joined)
	}
	if !strings.Contains(joined, "上一 Worker 交接") || !strings.Contains(joined, "先看一下目标账本") {
		t.Fatalf("worker 2 missing previous conclusion: %s", joined)
	}
	// The old worker's tool output must not be replayed into the new context.
	if strings.Contains(second.Messages[1].Content, "UNTRUSTED_TOOL_OUTPUT") {
		t.Fatalf("worker 2 leaked previous tool output: %s", second.Messages[1].Content)
	}
}
