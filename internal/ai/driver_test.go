package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"anqiong/internal/model"
	"anqiong/internal/store"
)

func testProvider(kind, base string) *model.ProviderSecret {
	return &model.ProviderSecret{
		Provider: model.Provider{Kind: kind, BaseURL: base, Model: "test-model", Temperature: 0.2},
		APIKey:   "test-key",
	}
}

func TestOpenAIEndpointVariants(t *testing.T) {
	cases := map[string]string{
		"https://api.openai.com":                            "https://api.openai.com/v1/chat/completions",
		"https://api.deepseek.com/v1":                       "https://api.deepseek.com/v1/chat/completions",
		"https://open.bigmodel.cn/api/paas/v4":              "https://open.bigmodel.cn/api/paas/v4/chat/completions",
		"https://dashscope.aliyuncs.com/compatible-mode/v1": "https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions",
		"http://127.0.0.1:11434/v1":                         "http://127.0.0.1:11434/v1/chat/completions",
	}
	for in, want := range cases {
		if got := openAIEndpoint(in); got != want {
			t.Fatalf("openAIEndpoint(%q)=%q want %q", in, got, want)
		}
	}
}

func TestOpenAINonStream(t *testing.T) {
	var gotPath, gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"你好"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":3,"total_tokens":5}}`)
	}))
	defer server.Close()
	result, err := (&Runner{}).complete(context.Background(), testProvider("openai", server.URL), ChatOptions{
		Messages: []ChatMessage{{Role: "user", Content: "hi"}}, MaxTokens: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/chat/completions" || gotAuth != "Bearer test-key" {
		t.Fatalf("path=%s auth=%s", gotPath, gotAuth)
	}
	if result.Message.Content != "你好" || result.TotalTokens != 5 {
		t.Fatalf("unexpected result %+v", result)
	}
}

func TestOpenAIStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你\"}}]}\n\n")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"好\"}}]}\n\n")
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	var streamed strings.Builder
	result, err := (&Runner{}).complete(context.Background(), testProvider("openai", server.URL), ChatOptions{
		Messages: []ChatMessage{{Role: "user", Content: "hi"}}, MaxTokens: 32, Stream: true,
		OnDelta: func(s string) error { streamed.WriteString(s); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Message.Content != "你好" || streamed.String() != "你好" {
		t.Fatalf("content=%q streamed=%q", result.Message.Content, streamed.String())
	}
}

func TestAnthropic(t *testing.T) {
	var gotVersion, gotKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotVersion = r.Header.Get("anthropic-version")
		gotKey = r.Header.Get("x-api-key")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["system"] != "system prompt" {
			t.Errorf("system=%v", body["system"])
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"content":[{"type":"text","text":"ok"},{"type":"tool_use","id":"toolu_1","name":"get_findings","input":{"limit":1}}],"stop_reason":"tool_use"}`)
	}))
	defer server.Close()
	result, err := (&Runner{}).complete(context.Background(), testProvider("anthropic", server.URL), ChatOptions{
		Messages: []ChatMessage{{Role: "system", Content: "system prompt"}, {Role: "user", Content: "hi"}}, MaxTokens: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotVersion != "2023-06-01" || gotKey != "test-key" {
		t.Fatalf("headers version=%s key=%s", gotVersion, gotKey)
	}
	if result.Message.Content != "ok" || len(result.Message.ToolCalls) != 1 || result.Message.ToolCalls[0].Function.Name != "get_findings" {
		t.Fatalf("unexpected result %+v", result.Message)
	}
}

func TestCompleteWithFallback(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"error":{"message":"quota exceeded"}}`)
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"fallback ok"},"finish_reason":"stop"}],"usage":{"total_tokens":3}}`)
	}))
	defer good.Close()

	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p1 := testProvider("openai", bad.URL)
	p1.Name = "bad-429"
	p1.Enabled = true
	p2 := testProvider("openai", good.URL)
	p2.Name = "good"
	p2.Enabled = true
	if err := st.CreateProvider(&p1.Provider, "k1"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	if err := st.CreateProvider(&p2.Provider, "k2"); err != nil {
		t.Fatal(err)
	}
	r := &Runner{st: st}
	res, err := r.completeWithFallback(context.Background(), ChatOptions{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, MaxTokens: 32}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Message.Content != "fallback ok" {
		t.Fatalf("unexpected fallback result: %+v", res.Message)
	}
}

func TestFilterRoleProvidersKeepsEnabledFallbacks(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetSetting("ai.role.executor", "role-primary"); err != nil {
		t.Fatal(err)
	}
	fallback := testProvider("openai", "http://127.0.0.1:18700/v1")
	fallback.Name = "role-fallback"
	fallback.Enabled = true
	primary := testProvider("openai", "http://127.0.0.1:18720/v1")
	primary.Name = "role-primary"
	primary.Enabled = true
	got := (&Runner{st: st}).filterRoleProviders([]*model.ProviderSecret{fallback, primary}, "executor")
	if len(got) != 2 {
		t.Fatalf("want bound primary plus fallback pool, got %d providers", len(got))
	}
	if got[0].Name != primary.Name || got[1].Name != fallback.Name {
		t.Fatalf("provider order=%q,%q want %q,%q", got[0].Name, got[1].Name, primary.Name, fallback.Name)
	}
}

func TestRoleBoundEndpointTimeoutFallsBackToOtherEnabled(t *testing.T) {
	oldTimeout, oldDelays, oldWait := providerHTTPTimeout, providerRetryDelays, waitProviderRetry
	providerHTTPTimeout = 60 * time.Millisecond
	providerRetryDelays = []time.Duration{0}
	waitProviderRetry = func(context.Context, time.Duration) error { return nil }
	defer func() {
		providerHTTPTimeout, providerRetryDelays, waitProviderRetry = oldTimeout, oldDelays, oldWait
	}()

	var slowCalls, fallbackCalls atomic.Int32
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slowCalls.Add(1)
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"fallback after timeout"},"finish_reason":"stop"}],"usage":{"total_tokens":3}}`)
	}))
	defer fallback.Close()

	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	pSlow := testProvider("openai", slow.URL)
	pSlow.Name = "stalled-primary"
	pSlow.Enabled = true
	if err := st.CreateProvider(&pSlow.Provider, "k1"); err != nil {
		t.Fatal(err)
	}
	pFallback := testProvider("openai", fallback.URL)
	pFallback.Name = "healthy-fallback"
	pFallback.Enabled = true
	if err := st.CreateProvider(&pFallback.Provider, "k2"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting("ai.role.executor", pSlow.Name); err != nil {
		t.Fatal(err)
	}
	res, err := (&Runner{st: st}).completeWithFallback(context.Background(), ChatOptions{
		Messages: []ChatMessage{{Role: "user", Content: "hi"}}, MaxTokens: 32, Role: "executor",
	}, nil)
	if err != nil {
		t.Fatalf("role-bound timeout should fall back to enabled endpoint: %v", err)
	}
	if res.Message.Content != "fallback after timeout" || slowCalls.Load() != 1 || fallbackCalls.Load() != 1 {
		t.Fatalf("content=%q slowCalls=%d fallbackCalls=%d", res.Message.Content, slowCalls.Load(), fallbackCalls.Load())
	}
}

func TestTimesOutProviderDeprioritizedForSubsequentCalls(t *testing.T) {
	oldTimeout, oldDelays, oldWait, oldCooldown := providerHTTPTimeout, providerRetryDelays, waitProviderRetry, providerTimeoutCooldown
	providerHTTPTimeout = 60 * time.Millisecond
	providerRetryDelays = []time.Duration{0}
	waitProviderRetry = func(context.Context, time.Duration) error { return nil }
	providerTimeoutCooldown = time.Hour
	defer func() {
		providerHTTPTimeout, providerRetryDelays, waitProviderRetry, providerTimeoutCooldown = oldTimeout, oldDelays, oldWait, oldCooldown
	}()

	var slowCalls, fastCalls atomic.Int32
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slowCalls.Add(1)
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fastCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"fast endpoint"},"finish_reason":"stop"}],"usage":{"total_tokens":3}}`)
	}))
	defer fast.Close()

	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	pSlow := testProvider("openai", slow.URL)
	pSlow.Name = "stalled-primary"
	pSlow.Enabled = true
	if err := st.CreateProvider(&pSlow.Provider, "k1"); err != nil {
		t.Fatal(err)
	}
	pFast := testProvider("openai", fast.URL)
	pFast.Name = "healthy-fallback"
	pFast.Enabled = true
	if err := st.CreateProvider(&pFast.Provider, "k2"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting("ai.role.executor", pSlow.Name); err != nil {
		t.Fatal(err)
	}
	r := &Runner{st: st}
	opts := ChatOptions{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, MaxTokens: 32, Role: "executor"}
	for call := 1; call <= 2; call++ {
		res, err := r.completeWithFallback(context.Background(), opts, nil)
		if err != nil {
			t.Fatalf("call %d: %v", call, err)
		}
		if res.Message.Content != "fast endpoint" {
			t.Fatalf("call %d content=%q", call, res.Message.Content)
		}
	}
	if slowCalls.Load() != 1 || fastCalls.Load() != 2 {
		t.Fatalf("slowCalls=%d fastCalls=%d, timed-out endpoint should be deprioritized after first timeout", slowCalls.Load(), fastCalls.Load())
	}
}

func TestProviderClientTimeoutIgnoresExpiredParentContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if isProviderClientTimeout(context.DeadlineExceeded, ctx) {
		t.Fatal("parent context expiration must not cool down a provider")
	}
	activeCtx := context.Background()
	timeoutErr := &url.Error{Op: "Post", URL: "http://127.0.0.1:18720/v1/chat/completions", Err: context.DeadlineExceeded}
	if !isProviderClientTimeout(timeoutErr, activeCtx) {
		t.Fatal("client-side request timeout should cool down the provider while parent context is active")
	}
}

func TestShouldRetrySameProvider(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"workbuddy busy not quota", &APIError{Status: 429, Message: "模型繁忙，并非账号额度问题"}, true},
		{"workbuddy gateway pool restricted 502", &APIError{Status: 502, Message: `{"error":{"message":"workbuddy: 模型 deepseek-v4.1-flash 所有账号均受限，请稍后再试","type":"server_error","code":"QUOTA_EXCEEDED"}}`}, true},
		{"quota exhausted", &APIError{Status: 429, Message: "quota exceeded"}, false},
		{"quota chinese", &APIError{Status: 403, Message: "配额不足"}, false},
		{"canceled", context.Canceled, false},
		{"bad gateway", &APIError{Status: 502, Message: "transport error"}, true},
		{"gateway candidates rate limited", &APIError{Status: 502, Message: `aggregate: 候选当前都在限流中（raccoon / workbuddy），最近解禁 09:01，解禁后重新发送即可`}, true},
		{"unsupported reasoning effort", &APIError{Status: 502, Message: `aggregate: raccoon 上游失败：provider "raccoon" model "sn-deepseek-v4-1-flash" does not support reasoning effort "on" code=UNSUPPORTED_REASONING_EFFORT`}, false},
		{"model not found", &APIError{Status: 404, Message: "model_not_found"}, false},
		{"reasoning budget exhausted", fmt.Errorf("%w: 已消耗 65536 tokens", ErrReasoningBudget), false},
	}
	for _, tc := range cases {
		if got := shouldRetrySameProvider(tc.err, false); got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
	if shouldRetrySameProvider(&APIError{Status: 429, Message: "model busy"}, true) {
		t.Fatal("streaming response must not be retried after partial output")
	}
}

func TestRetryDelaysForTransportOutage(t *testing.T) {
	outage := fmt.Errorf("Post http://192.168.3.104:18720/v1/chat/completions: dial tcp 192.168.3.104:18720: connectex: No connection could be made because the target machine actively refused it.")
	if !isTransportOutage(outage) {
		t.Fatal("connection refused must be treated as a transport outage")
	}
	got := retryDelaysForError(outage)
	if len(got) != len(providerOutageRetryDelays) {
		t.Fatalf("outage retry attempts=%d want=%d", len(got), len(providerOutageRetryDelays))
	}
	var total time.Duration
	for _, d := range got {
		total += d
	}
	if total < 4*time.Minute {
		t.Fatalf("outage retry window %s is shorter than docker desktop restart window", total)
	}
	if got := retryDelaysForError(&APIError{Status: 429, Message: "model busy"}); len(got) != len(providerRetryDelays) {
		t.Fatalf("rate limit retry attempts=%d want=%d", len(got), len(providerRetryDelays))
	}
}

func TestCompleteWithFallbackRetriesTransientBusy(t *testing.T) {
	oldDelays, oldWait := providerRetryDelays, waitProviderRetry
	providerRetryDelays = []time.Duration{0}
	waitProviderRetry = func(context.Context, time.Duration) error { return nil }
	defer func() { providerRetryDelays, waitProviderRetry = oldDelays, oldWait }()

	var calls atomic.Int32
	busyThenOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":{"message":"workbuddy: 模型 deepseek-v4.1-flash 当前请求量饱和（上游 14003 model busy，模型繁忙，请换模型或稍后重试）；此为该模型整体繁忙，并非账号额度问题","code":"RATE_LIMIT"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"retry ok"},"finish_reason":"stop"}],"usage":{"total_tokens":3}}`)
	}))
	defer busyThenOK.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := testProvider("openai", busyThenOK.URL)
	p.Name = "busy-then-ok"
	p.Enabled = true
	if err := st.CreateProvider(&p.Provider, "k1"); err != nil {
		t.Fatal(err)
	}
	r := &Runner{st: st}
	res, err := r.completeWithFallback(context.Background(), ChatOptions{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, MaxTokens: 32}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Message.Content != "retry ok" || calls.Load() != 2 {
		t.Fatalf("content=%q calls=%d", res.Message.Content, calls.Load())
	}
}

func TestReasoningBudgetEscalatesTo65536WithoutBlindReplay(t *testing.T) {
	var budgets []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode: %v", err)
			return
		}
		budgets = append(budgets, req.MaxTokens)
		w.Header().Set("Content-Type", "application/json")
		// Every call burns its entire output budget on hidden reasoning.
		fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":"length"}],"usage":{"completion_tokens":%d,"total_tokens":%d}}`, req.MaxTokens, req.MaxTokens+100)
	}))
	defer server.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := testProvider("openai", server.URL)
	p.Name = "reasoning-exhausted"
	p.Enabled = true
	if err := st.CreateProvider(&p.Provider, "k1"); err != nil {
		t.Fatal(err)
	}
	r := &Runner{st: st}
	_, err = r.completeWithFallback(context.Background(), ChatOptions{
		Messages: []ChatMessage{{Role: "user", Content: "长程多 flag 题"}}, MaxTokens: 16384,
	}, nil)
	if !errors.Is(err, ErrReasoningBudget) {
		t.Fatalf("want ErrReasoningBudget, got %v", err)
	}
	if IsModelUnavailable(err) {
		t.Fatal("reasoning truncation must not be reported as model_unavailable or autopilot will restart the task")
	}
	want := []int{16384, 32768, 65536}
	if len(budgets) != len(want) {
		t.Fatalf("budgets=%v, want exactly %v (no silent same-prompt replay)", budgets, want)
	}
	for i := range want {
		if budgets[i] != want[i] {
			t.Fatalf("budgets=%v, want %v", budgets, want)
		}
	}
}

func TestCompleteWithFallbackRetriesGatewayPoolRestriction(t *testing.T) {
	oldDelays, oldWait := providerRetryDelays, waitProviderRetry
	providerRetryDelays = []time.Duration{0}
	waitProviderRetry = func(context.Context, time.Duration) error { return nil }
	defer func() { providerRetryDelays, waitProviderRetry = oldDelays, oldWait }()

	var calls atomic.Int32
	restrictedThenOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			io.WriteString(w, `{"error":{"message":"workbuddy: 模型 deepseek-v4.1-flash 所有账号均受限，请稍后再试","type":"server_error","code":"QUOTA_EXCEEDED"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"pool retry ok"},"finish_reason":"stop"}],"usage":{"total_tokens":3}}`)
	}))
	defer restrictedThenOK.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := testProvider("openai", restrictedThenOK.URL)
	p.Name = "gateway-pool-then-ok"
	p.Enabled = true
	if err := st.CreateProvider(&p.Provider, "k1"); err != nil {
		t.Fatal(err)
	}
	r := &Runner{st: st}
	res, err := r.completeWithFallback(context.Background(), ChatOptions{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, MaxTokens: 32}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Message.Content != "pool retry ok" || calls.Load() != 2 {
		t.Fatalf("content=%q calls=%d", res.Message.Content, calls.Load())
	}
}

func TestCompleteWithFallbackRetriesPoolAfterMixedTransientAndParameterFailure(t *testing.T) {
	oldDelays, oldPoolDelays, oldWait := providerRetryDelays, providerPoolRetryDelays, waitProviderRetry
	providerRetryDelays = nil
	providerPoolRetryDelays = []time.Duration{0}
	waitProviderRetry = func(context.Context, time.Duration) error { return nil }
	defer func() {
		providerRetryDelays, providerPoolRetryDelays, waitProviderRetry = oldDelays, oldPoolDelays, oldWait
	}()

	var primaryCalls, backupCalls atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if primaryCalls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			io.WriteString(w, `{"error":{"message":"aggregate: 候选当前都在限流中（raccoon / workbuddy），最近解禁 09:01","type":"server_error","code":"MISSING_CREDENTIAL"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"pool recovered"},"finish_reason":"stop"}],"usage":{"total_tokens":3}}`)
	}))
	defer primary.Close()
	backup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		backupCalls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
		io.WriteString(w, `{"error":{"message":"aggregate: provider raccoon does not support reasoning effort \"on\" code=UNSUPPORTED_REASONING_EFFORT","code":"UNSUPPORTED_REASONING_EFFORT"}}`)
	}))
	defer backup.Close()

	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	pPrimary := testProvider("openai", primary.URL)
	pPrimary.Name = "rate-limited-primary"
	pPrimary.Enabled = true
	if err := st.CreateProvider(&pPrimary.Provider, "k1"); err != nil {
		t.Fatal(err)
	}
	pBackup := testProvider("openai", backup.URL)
	pBackup.Name = "unsupported-reasoning-backup"
	pBackup.Enabled = true
	if err := st.CreateProvider(&pBackup.Provider, "k2"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting("ai.role.executor", pPrimary.Name); err != nil {
		t.Fatal(err)
	}
	res, err := (&Runner{st: st}).completeWithFallback(context.Background(), ChatOptions{
		Messages: []ChatMessage{{Role: "user", Content: "hi"}}, MaxTokens: 32, Role: "executor",
	}, nil)
	if err != nil {
		t.Fatalf("pool retry should recover without model_unavailable: %v", err)
	}
	if res.Message.Content != "pool recovered" || primaryCalls.Load() != 2 || backupCalls.Load() != 1 {
		t.Fatalf("content=%q primaryCalls=%d backupCalls=%d", res.Message.Content, primaryCalls.Load(), backupCalls.Load())
	}
}

func TestCompleteWithFallbackMarksModelUnavailable(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		io.WriteString(w, `{"error":{"message":"CodeBuddy quota exceeded","code":"QUOTA_EXCEEDED"}}`)
	}))
	defer bad.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := testProvider("openai", bad.URL)
	p.Name = "quota-dead"
	p.Enabled = true
	if err := st.CreateProvider(&p.Provider, "k1"); err != nil {
		t.Fatal(err)
	}
	r := &Runner{st: st}
	_, err = r.completeWithFallback(context.Background(), ChatOptions{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, MaxTokens: 32}, nil)
	if err == nil {
		t.Fatal("expected model unavailable error")
	}
	if !IsModelUnavailable(err) {
		t.Fatalf("error should be classified as model unavailable: %v", err)
	}
	if !strings.Contains(err.Error(), ModelUnavailableMarker) {
		t.Fatalf("error missing marker: %v", err)
	}
}

func TestGemini(t *testing.T) {
	var gotKey, gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-goog-api-key")
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"ok"},{"functionCall":{"name":"get_assets","args":{"limit":2}}}]}}]}`)
	}))
	defer server.Close()
	result, err := (&Runner{}).complete(context.Background(), testProvider("gemini", server.URL), ChatOptions{
		Messages: []ChatMessage{{Role: "user", Content: "hi"}}, MaxTokens: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "test-key" || gotPath != "/v1beta/models/test-model:generateContent" {
		t.Fatalf("key=%s path=%s", gotKey, gotPath)
	}
	if result.Message.Content != "ok" || len(result.Message.ToolCalls) != 1 || result.Message.ToolCalls[0].Function.Name != "get_assets" {
		t.Fatalf("unexpected result %+v", result.Message)
	}
}

func TestProviderHTTPClientReusesConnection(t *testing.T) {
	var newConns atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"total_tokens":1}}`)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			newConns.Add(1)
		}
	}
	server.Start()
	defer server.Close()

	provider := testProvider("openai", server.URL)
	for i := 0; i < 4; i++ {
		res, err := (&Runner{}).openAI(context.Background(), provider, ChatOptions{
			Messages: []ChatMessage{{Role: "user", Content: "hi"}}, MaxTokens: 16,
		})
		if err != nil {
			t.Fatalf("call %d failed: %v", i, err)
		}
		if res.Message.Content != "ok" {
			t.Fatalf("call %d unexpected content: %q", i, res.Message.Content)
		}
	}
	if got := newConns.Load(); got != 1 {
		t.Fatalf("expected 1 reused TCP connection across 4 calls, got %d", got)
	}
}
