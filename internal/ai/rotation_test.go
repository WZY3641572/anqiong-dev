package ai

import (
	"strings"
	"testing"

	"anqiong/internal/model"
)

func TestRotationOnlyCountsActionTools(t *testing.T) {
	for _, name := range []string{"http_request", "http_raw", "run_checks", "path_scan", "port_scan", "exec_command"} {
		if !isActionToolForRotation(name) {
			t.Fatalf("%s 应计入重复动作轮换", name)
		}
	}
	for _, name := range []string{"list_goals", "list_intents", "start_intent", "search_attempts", "search_knowledge", "update_brief", "compute", "record_fact"} {
		if isActionToolForRotation(name) {
			t.Fatalf("%s 是元操作，不应触发攻击面轮换", name)
		}
	}
}

func TestRotationOnlyCountsSameActionResponse(t *testing.T) {
	if !isSameActionResponse(true, "HTTP 200 same", "HTTP 200 same") {
		t.Fatal("相同响应应计为无新证据并触发轮换")
	}
	if isSameActionResponse(true, "HTTP 200 v1", "HTTP 200 v2") {
		t.Fatal("同动作返回不同响应属于有效探测，不应触发轮换")
	}
	if isSameActionResponse(false, "", "") {
		t.Fatal("首次调用没有历史响应，不应触发轮换")
	}
}

func TestSameActionResponseIgnoresHTTPNoise(t *testing.T) {
	a := "HTTP 200（91ms）\nDate: Mon, 28 Dec 2026 12:26:25 GMT\nContent-Type: text/html\n\n[cookie jar] PHPSESSID=aaa\n\n<title>manage files</title>"
	b := "HTTP 200（140ms）\nDate: Mon, 28 Dec 2026 12:27:25 GMT\nContent-Type: text/html\n\n[cookie jar] PHPSESSID=bbb\n\n<title>manage files</title>"
	if !isSameActionResponse(true, a, b) {
		t.Fatal("transport noise must not make the same response look new")
	}
	c := "HTTP 200（95ms）\nDate: Mon, 28 Dec 2026 12:28:25 GMT\nContent-Type: text/html\n\n<title>different page</title>"
	if isSameActionResponse(true, a, c) {
		t.Fatal("different body must not be treated as duplicate")
	}
}

func TestSameActionResponseIgnoresReorderedHTTPHeaders(t *testing.T) {
	a := "HTTP 200（91ms）\nServer: Apache\nContent-Type: text/html\nCache-Control: no-store\n\n[cookie jar] PHPSESSID=aaa\n\n<title>manage files</title>"
	b := "HTTP 200（140ms）\nCache-Control: no-store\nServer: Apache\nContent-Type: text/html\n\n[cookie jar] PHPSESSID=bbb\n\n<title>manage files</title>"
	if !isSameActionResponse(true, a, b) {
		t.Fatal("reordered HTTP headers must not make the same response look new")
	}
	c := "HTTP 200（95ms）\nCache-Control: no-store\nContent-Type: text/html\nServer: Apache\n\n<title>different page</title>"
	if isSameActionResponse(true, a, c) {
		t.Fatal("different body must not be treated as duplicate")
	}
}

func TestNormalizeAttemptKeyIgnoresJSONFormatting(t *testing.T) {
	a := normalizeAttemptKey("http_request", `{"url":"http://x/a","method":"GET"}`)
	b := normalizeAttemptKey("http_request", "{ \"method\": \"GET\",\n \"url\": \"http://x/a\" }")
	if a != b {
		t.Fatalf("JSON formatting/order should normalize to the same attempt key: %q != %q", a, b)
	}
	c := normalizeAttemptKey("http_request", `{"url":"http://x/b","method":"GET"}`)
	if a == c {
		t.Fatal("different URL must produce different attempt key")
	}
}

func TestRenderIntentsBriefCarriesIDs(t *testing.T) {
	intents := []*model.Intent{
		{ID: "i-running", Status: model.IntentRunning, Title: "验证 SQL 注入"},
		{ID: "i-done", Status: model.IntentDone, Title: "已结束"},
		{ID: "i-planned", Status: model.IntentPlanned, Title: "探测备用入口"},
	}
	out := renderIntentsBrief(intents)
	if !strings.Contains(out, "i-running") || !strings.Contains(out, "i-planned") || !strings.Contains(out, "running") {
		t.Fatalf("缺少未结束意图的 id/状态: %q", out)
	}
	if strings.Contains(out, "i-done") {
		t.Fatalf("已结束意图不应再注入: %q", out)
	}
}
