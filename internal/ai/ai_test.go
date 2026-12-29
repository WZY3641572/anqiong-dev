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

func TestPlannerPlanTimeoutFallsBackToWorker(t *testing.T) {
	oldTimeout := plannerPlanTimeout
	plannerPlanTimeout = 150 * time.Millisecond
	defer func() { plannerPlanTimeout = oldTimeout }()

	var mu sync.Mutex
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		mu.Lock()
		requests++
		mu.Unlock()
		if len(req.Tools) == 0 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
		w.Header().Set("Content-Type", "application/json")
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
	if requests != 2 {
		t.Fatalf("expected timed-out planner + worker calls, got %d", requests)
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

func TestReasoningBudgetAutoRetry(t *testing.T) {
	var mu sync.Mutex
	var budgets []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		mu.Lock()
		budgets = append(budgets, req.MaxTokens)
		n := len(budgets)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			// 第一次：推理预算耗尽，content 为空，completion tokens 被 reasoning 吃满。
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":"length"}],"usage":{"completion_tokens":1600,"total_tokens":1700,"completion_tokens_details":{"reasoning_tokens":1600}}}`)
			return
		}
		// 第二次（更大预算）：正常返回内容。
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"规划结果"},"finish_reason":"stop"}],"usage":{"completion_tokens":50,"total_tokens":100}}`)
	}))
	defer server.Close()

	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := &model.Provider{Name: "reasoning", Kind: "openai", BaseURL: server.URL, Model: "reasoning-model", Temperature: 0.2, Enabled: true}
	if err := st.CreateProvider(p, "test-key"); err != nil {
		t.Fatal(err)
	}
	r := &Runner{st: st, hub: events.NewHub()}
	var logs []string
	res, err := r.completeWithFallback(context.Background(), ChatOptions{
		Messages: []ChatMessage{{Role: "user", Content: "测试"}}, MaxTokens: 1600,
	}, func(level, format string, args ...any) { logs = append(logs, format) })
	if err != nil {
		t.Fatalf("auto retry failed: %v", err)
	}
	if strings.TrimSpace(res.Message.Content) != "规划结果" {
		t.Fatalf("unexpected content: %q", res.Message.Content)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(budgets) != 2 {
		t.Fatalf("expected 2 calls (initial + retry), got %d", len(budgets))
	}
	if budgets[0] != 1600 || budgets[1] < 4096 {
		t.Fatalf("retry budget not enlarged: %v", budgets)
	}
}

func TestRetryBudgetFloor(t *testing.T) {
	if got := retryBudget(1600); got < 4096 {
		t.Fatalf("retryBudget(1600) = %d, want >= 4096", got)
	}
	if got := retryBudget(4096); got != 8192 {
		t.Fatalf("retryBudget(4096) = %d, want 8192", got)
	}
	if got := retryBudget(65536); got != 65536 {
		t.Fatalf("retryBudget should cap at 65536, got %d", got)
	}
	if got := retryBudget(32768); got != 65536 {
		t.Fatalf("retryBudget(32768) = %d, want 65536 for long reasoning runs", got)
	}
}

func TestReasoningBudgetFloorPersists(t *testing.T) {
	var mu sync.Mutex
	var budgets []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		mu.Lock()
		budgets = append(budgets, req.MaxTokens)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if req.MaxTokens < 4096 {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":"length"}],"usage":{"completion_tokens":1600,"total_tokens":1700}}`)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"规划结果"},"finish_reason":"stop"}],"usage":{"completion_tokens":50,"total_tokens":100}}`)
	}))
	defer server.Close()

	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := &model.Provider{Name: "reasoning", Kind: "openai", BaseURL: server.URL, Model: "reasoning-model", Temperature: 0.2, Enabled: true}
	if err := st.CreateProvider(p, "test-key"); err != nil {
		t.Fatal(err)
	}
	r := &Runner{st: st, hub: events.NewHub()}
	opts := ChatOptions{Messages: []ChatMessage{{Role: "user", Content: "测试"}}, MaxTokens: 1600}
	for i := 0; i < 2; i++ {
		if _, err := r.completeWithFallback(context.Background(), opts, nil); err != nil {
			t.Fatalf("call %d failed: %v", i+1, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(budgets) != 3 {
		t.Fatalf("expected 3 model requests (1600, 4096, then floor 4096), got %v", budgets)
	}
	if budgets[0] != 1600 || budgets[1] != 4096 || budgets[2] != 4096 {
		t.Fatalf("reasoning budget floor not persisted across calls: %v", budgets)
	}
}

func TestDuplicateSubmissionTurnNote(t *testing.T) {
	note := duplicateSubmissionTurnNote(`{"code":"duplicate","message":"flag_index=2 already correctly submitted"}`)
	if !strings.Contains(note, "flag_index=2") || !strings.Contains(note, "不要提交这个 flag_index") {
		t.Fatalf("duplicate note must forbid resubmitting the same flag index: %s", note)
	}
	if note := duplicateSubmissionTurnNote("already correctly submitted"); !strings.Contains(note, "不要再次提交同一值") {
		t.Fatalf("fallback duplicate note missing guidance: %s", note)
	}
}

type fakeFlagSubmitter struct {
	called bool
	flag   string
}

func (f *fakeFlagSubmitter) SubmitFlag(ctx context.Context, competitionID, challengeID, flag string) (*model.CompetitionSubmission, error) {
	f.called, f.flag = true, flag
	return &model.CompetitionSubmission{CompetitionID: competitionID, ChallengeID: challengeID, Verdict: model.SubmissionAccepted, Message: "accepted", FlagPreview: "flag{****}"}, nil
}

func TestCompetitionSubmitFlagTool(t *testing.T) {
	var mu sync.Mutex
	workerCalls := 0
	var workerMessages string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode: %v", err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if len(req.Tools) == 0 {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"hypotheses\":[{\"priority\":1,\"goal\":\"拿 flag\",\"precondition\":\"访问靶标\",\"action\":\"读取首页\",\"stop_condition\":\"拿到 flag\",\"negative_control\":\"404\"}],\"gaps\":[]}"},"finish_reason":"stop"}],"usage":{"total_tokens":5}}`)
			return
		}
		mu.Lock()
		workerCalls++
		for _, m := range req.Messages {
			workerMessages += m.Content + "\n"
		}
		call := workerCalls
		mu.Unlock()
		if call == 1 {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"submit_flag","arguments":"{\"flag\":\"flag{real}\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"total_tokens":5}}`)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"已完成赛事题"},"finish_reason":"stop"}],"usage":{"total_tokens":5}}`)
	}))
	defer server.Close()

	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := &model.Provider{Name: "mock", Kind: "openai", BaseURL: server.URL, Model: "mock", Enabled: true}
	_ = st.CreateProvider(p, "key")
	project := &model.Project{ID: "p2", Name: "赛事", Authorized: true, Targets: []string{"http://127.0.0.1"}, MandateStrength: "exploit", AuthorizationBasis: "赛事"}
	comp := &model.Competition{Name: "TSec", Platform: "TSec", ProjectID: "p2"}
	_ = st.CreateCompetition(comp, "")
	ch := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "x1", Title: "测试题", Target: "http://127.0.0.1", Status: model.ChallengeRunning}
	_ = st.UpsertChallenge(ch)
	task := &model.Task{ID: "t2", Name: "赛事解题", Mode: "ai", Options: model.TaskOptions{CompetitionID: comp.ID, ChallengeID: ch.ID}}
	fake := &fakeFlagSubmitter{}
	r := &Runner{st: st, hub: events.NewHub(), flags: fake}
	summary, err := r.Analyze(context.Background(), project, task, func(level, format string, args ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	if summary != "flag 已提交并被赛事平台接受。" {
		t.Fatalf("summary=%q", summary)
	}
	if !fake.called || fake.flag != "flag{real}" {
		t.Fatalf("submit_flag not called: %+v", fake)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(workerMessages, "赛事上下文") || !strings.Contains(workerMessages, "测试题") {
		t.Fatalf("competition context missing: %s", workerMessages)
	}
}

func TestCompetitionRejectsPrematureFinish(t *testing.T) {
	var mu sync.Mutex
	workerCalls := 0
	var workerMessages string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode: %v", err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if len(req.Tools) == 0 {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"hypotheses\":[{\"priority\":1,\"goal\":\"拿 flag\",\"precondition\":\"访问靶标\",\"action\":\"读取首页\",\"stop_condition\":\"拿到 flag\",\"negative_control\":\"404\"}],\"gaps\":[]}"},"finish_reason":"stop"}],"usage":{"total_tokens":5}}`)
			return
		}
		mu.Lock()
		workerCalls++
		for _, m := range req.Messages {
			workerMessages += m.Content + "\n"
		}
		call := workerCalls
		mu.Unlock()
		if call == 1 {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"finish","arguments":"{\"summary\":\"提前收尾\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"total_tokens":5}}`)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_2","type":"function","function":{"name":"submit_flag","arguments":"{\"flag\":\"flag{real}\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"total_tokens":5}}`)
	}))
	defer server.Close()

	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := &model.Provider{Name: "mock", Kind: "openai", BaseURL: server.URL, Model: "mock", Enabled: true}
	_ = st.CreateProvider(p, "key")
	project := &model.Project{ID: "p3", Name: "赛事", Authorized: true, Targets: []string{"http://127.0.0.1"}, MandateStrength: "exploit", AuthorizationBasis: "赛事"}
	comp := &model.Competition{Name: "TSec", Platform: "TSec", ProjectID: project.ID}
	_ = st.CreateCompetition(comp, "")
	ch := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "x2", Title: "测试题", Target: "http://127.0.0.1", FlagCount: 1, Status: model.ChallengeSolving}
	_ = st.UpsertChallenge(ch)
	task := &model.Task{ID: "t3", Name: "赛事解题", Mode: "ai", Options: model.TaskOptions{CompetitionID: comp.ID, ChallengeID: ch.ID, UnlimitedBudget: true}}
	fake := &fakeFlagSubmitter{}
	r := &Runner{st: st, hub: events.NewHub(), flags: fake}
	summary, err := r.Analyze(context.Background(), project, task, func(level, format string, args ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	if summary != "flag 已提交并被赛事平台接受。" {
		t.Fatalf("summary=%q (premature finish was not rejected)", summary)
	}
	if !fake.called || fake.flag != "flag{real}" {
		t.Fatalf("submit_flag not called after rejected finish: %+v", fake)
	}
	mu.Lock()
	defer mu.Unlock()
	if workerCalls != 2 {
		t.Fatalf("workerCalls=%d, want 2 (first finish rejected, second submit accepted)", workerCalls)
	}
	if !strings.Contains(workerMessages, "finish 未被接受") || !strings.Contains(workerMessages, "继续解题") {
		t.Fatalf("rejection directive missing from next request: %s", workerMessages)
	}
}

func TestSanitizeVPNForModelRedactsInlineSecrets(t *testing.T) {
	raw := "client\nremote 1.2.3.4 1194\n<key>\nPRIVATE-KEY\n</key>\n<auth-user-pass>\nuser\npass\n</auth-user-pass>\n<ca>\nPUBLIC-CA\n</ca>"
	got := sanitizeVPNForModel(raw)
	if strings.Contains(got, "PRIVATE-KEY") || strings.Contains(got, "user\npass") {
		t.Fatalf("secret leaked: %s", got)
	}
	if !strings.Contains(got, "remote 1.2.3.4 1194") || !strings.Contains(got, "PUBLIC-CA") {
		t.Fatalf("non-secret config lost: %s", got)
	}
}

func TestNonCompetitionFlagAutoFinish(t *testing.T) {
	const wantFlag = "flag{bench_demo_1234abcd}"
	var targetServerURL string
	var mu sync.Mutex
	workerCalls := 0
	chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode: %v", err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if len(req.Tools) == 0 {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"hypotheses\":[],\"gaps\":[]}"},"finish_reason":"stop"}],"usage":{"total_tokens":5}}`)
			return
		}
		mu.Lock()
		workerCalls++
		n := workerCalls
		mu.Unlock()
		if n == 1 {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"http_request","arguments":"{\"method\":\"GET\",\"url\":\"`+targetServerURL+`\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"total_tokens":5}}`)
			return
		}
		// 若未自动收题，模型第二轮仍会要求继续调用工具。
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_2","type":"function","function":{"name":"list_goals","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"total_tokens":5}}`)
	}))
	defer chatServer.Close()

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "result: "+wantFlag)
	}))
	defer target.Close()
	targetServerURL = target.URL

	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := &model.Provider{Name: "mock", Kind: "openai", BaseURL: chatServer.URL, Model: "mock", Enabled: true}
	_ = st.CreateProvider(p, "key")
	project := &model.Project{ID: "p1", Name: "题库", Authorized: true, Targets: []string{target.URL}, MandateStrength: "exploit", AuthorizationBasis: "自建靶场"}
	task := &model.Task{ID: "t1", Name: "BENCH-buddy demo", Mode: "ai", Options: model.TaskOptions{TokenBudget: 100000}}
	r := &Runner{st: st, hub: events.NewHub()}
	summary, err := r.Analyze(context.Background(), project, task, func(level, format string, args ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if workerCalls != 1 {
		t.Fatalf("expected auto-finish after flag turn, workerCalls=%d", workerCalls)
	}
	if !strings.Contains(summary, wantFlag) {
		t.Fatalf("summary missing flag: %q", summary)
	}
	facts, _ := st.ListFacts(project.ID, "", 20)
	found := false
	for _, f := range facts {
		if strings.Contains(f.Statement, wantFlag) {
			found = true
		}
	}
	if !found {
		t.Fatalf("flag fact not persisted")
	}
}
