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
	"time"

	"anqiong/internal/events"
	"anqiong/internal/model"
	"anqiong/internal/scan"
	"anqiong/internal/store"
)

func TestPlannerPrePlanning(t *testing.T) {
	var mu sync.Mutex
	var requests []chatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		mu.Lock()
		requests = append(requests, req)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if len(req.Tools) == 0 {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"hypotheses\":[{\"priority\":1,\"goal\":\"验证入口\",\"precondition\":\"无\",\"action\":\"读取首页\",\"stop_condition\":\"拿到标题\",\"negative_control\":\"不存在路径返回 404\"}],\"gaps\":[]}"},"finish_reason":"stop"}],"usage":{"total_tokens":10}}`)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"Worker 最终结论"},"finish_reason":"stop"}],"usage":{"total_tokens":5}}`)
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
	task := &model.Task{ID: "t1", Name: "AI 验证", Mode: "ai"}
	r := &Runner{st: st, hub: events.NewHub()}
	summary, err := r.Analyze(context.Background(), project, task, func(level, format string, args ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	if summary != "Worker 最终结论" {
		t.Fatalf("summary = %q", summary)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 2 {
		t.Fatalf("expected planner + worker calls, got %d", len(requests))
	}
	if len(requests[0].Tools) != 0 {
		t.Fatalf("planner should not receive tools")
	}
	joined := ""
	for _, msg := range requests[1].Messages {
		joined += msg.Content + "\n"
	}
	if !strings.Contains(joined, "Planner 前置计划") || !strings.Contains(joined, "验证入口") {
		t.Fatalf("worker did not receive planner context: %s", joined)
	}
	intents, err := st.ListIntents("p1", "t1", 20)
	if err != nil || len(intents) != 1 {
		t.Fatalf("intents=%d err=%v", len(intents), err)
	}
	if !strings.Contains(joined, "intent_id") || intents[0].Status != model.IntentPlanned {
		t.Fatalf("intent not injected: %+v", intents[0])
	}
}

func TestIntentGateBlocksActionTool(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	project := &model.Project{ID: "p1", Name: "工具闸门", Authorized: true, Targets: []string{"http://127.0.0.1"}, MandateStrength: "active", AuthorizationBasis: "LAB"}
	task := &model.Task{ID: "t1", Name: "AI 验证", Mode: "ai"}
	in := &model.Intent{ProjectID: "p1", TaskID: "t1", Title: "读取首页", Action: "GET /", Status: model.IntentPlanned}
	if err := st.InsertIntent(in); err != nil {
		t.Fatal(err)
	}
	scope, err := scan.NewScope(project)
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{st: st, hub: events.NewHub()}
	reg := r.tools(scope, project, task, func(level, format string, args ...any) {})
	out, _, _ := reg.Execute(context.Background(), "http_request", `{"method":"GET","url":"http://127.0.0.1:9/"}`)
	if !strings.Contains(out, "intent_id") {
		t.Fatalf("action tool should require intent_id: %s", out)
	}
	out, _, _ = reg.Execute(context.Background(), "start_intent", `{"id":"`+in.ID+`"}`)
	if strings.Contains(out, "ERROR") {
		t.Fatalf("start_intent failed: %s", out)
	}
	out, _, _ = reg.Execute(context.Background(), "http_request", `{"method":"GET","url":"http://127.0.0.1:9/","intent_id":"`+in.ID+`"}`)
	if strings.Contains(out, "能力闸门") {
		t.Fatalf("running intent should pass gate: %s", out)
	}
}

func TestGuardPlanBlocksExpiredCapability(t *testing.T) {
	expired := time.Now().Add(-time.Hour).UTC()
	caps := []*model.Capability{
		{ID: "cap-1", Name: "后台管理员会话", Status: model.CapabilityActive, ExpiresAt: &expired},
		{ID: "cap-2", Name: "普通用户身份", Status: model.CapabilityActive},
	}
	plan := `{"hypotheses":[{"goal":"验证越权","requires":["后台管理员会话"]},{"goal":"浏览页面","requires":["普通用户身份"]}],"gaps":[]}`
	out := guardPlan(plan, caps)
	if !strings.Contains(out, "能力阻断") || !strings.Contains(out, `"blocked":true`) {
		t.Fatalf("expired capability did not block plan: %s", out)
	}
	var doc struct {
		Hypotheses []map[string]any `json:"hypotheses"`
	}
	body := out[strings.Index(out, "{"):]
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("guard output is not JSON: %v\n%s", err, out)
	}
	if doc.Hypotheses[0]["blocked"] != true {
		t.Fatalf("first hypothesis should be blocked: %+v", doc.Hypotheses[0])
	}
	if doc.Hypotheses[1]["blocked"] == true {
		t.Fatalf("active-capability hypothesis should not be blocked: %+v", doc.Hypotheses[1])
	}
}
