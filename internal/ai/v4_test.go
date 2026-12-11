package ai

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestSearchKnowledgeFindsRightCard(t *testing.T) {
	cases := []struct {
		query string
		want  string
	}{
		{"SQL 注入 UNION 列数", "SQL 注入"},
		{"SSTI Jinja2 读文件", "SSTI"},
		{"JWT alg none 绕过", "JWT"},
		{"文件上传 竞争 后缀", "文件上传"},
		{"Redis 未授权 gopher SSRF", "SSRF"},
		{"反序列化 phpggc", "反序列化"},
		{"路径穿越 读 /etc/passwd", "路径穿越"},
		{"越权 IDOR 遍历 order_id", "越权"},
	}
	for _, c := range cases {
		got := searchKnowledge(c.query, 3)
		if len(got) == 0 {
			t.Fatalf("query %q returned nothing", c.query)
		}
		if !strings.Contains(got[0].Title, c.want) {
			t.Fatalf("query %q top card = %q, want containing %q", c.query, got[0].Title, c.want)
		}
	}
}

func TestComputeRoundTrips(t *testing.T) {
	out, err := runCompute("base64_encode", "hello", "", "", "", 0, 0, "", "")
	if err != nil || out != base64.StdEncoding.EncodeToString([]byte("hello")) {
		t.Fatalf("b64 encode = %q err=%v", out, err)
	}
	back, err := runCompute("base64_decode", out, "", "", "", 0, 0, "", "")
	if err != nil || back != "hello" {
		t.Fatalf("b64 decode = %q err=%v", back, err)
	}
	if sum, _ := runCompute("sha256", "abc", "", "", "", 0, 0, "", ""); !strings.HasPrefix(sum, "ba7816bf") {
		t.Fatalf("sha256 wrong: %q", sum)
	}
	if mac, err := runCompute("hmac_sha256", "data", "key", "", "", 0, 0, "", ""); err != nil || len(mac) != 64 {
		t.Fatalf("hmac = %q err=%v", mac, err)
	}
}

func TestComputeJWT(t *testing.T) {
	tok, err := runCompute("jwt_sign", `{"sub":"admin","role":"admin"}`, "secret", "HS256", "", 0, 0, "", "")
	if err != nil {
		t.Fatalf("jwt_sign: %v", err)
	}
	if strings.Count(tok, ".") != 2 {
		t.Fatalf("jwt has wrong segment count: %q", tok)
	}
	dec, err := runCompute("jwt_decode", tok, "", "", "", 0, 0, "", "")
	if err != nil || !strings.Contains(dec, `"role":"admin"`) {
		t.Fatalf("jwt decode = %q err=%v", dec, err)
	}
	none, err := runCompute("jwt_sign", `{"role":"admin"}`, "", "none", "", 0, 0, "", "")
	if err != nil || !strings.HasSuffix(none, ".") {
		t.Fatalf("alg none = %q err=%v", none, err)
	}
}

func TestComputeRegexAndJSON(t *testing.T) {
	got, err := runCompute("regex_extract", "flag is FLAG{abc_123} end", "", "", `FLAG\{([^}]+)\}`, 1, 0, "", "")
	if err != nil || got != "abc_123" {
		t.Fatalf("regex = %q err=%v", got, err)
	}
	got, err = runCompute("json_get", `{"data":{"items":[{"token":"tk"}]}}`, "", "", "", 0, 0, "", "data.items.0.token")
	if err != nil || got != "tk" {
		t.Fatalf("json_get = %q err=%v", got, err)
	}
}

func TestBriefRendersAndPersistsShape(t *testing.T) {
	b := &briefState{}
	b.add("fact", "/api/login 存在报错型 SQLi")
	b.add("dead_end", "sqlmap --level 3 无效")
	b.add("excluded", "无文件上传入口")
	b.add("next", "尝试时间盲注")
	out := b.Render()
	for _, want := range []string{"已确认事实", "已试无效", "已排除攻击面", "下一步假设", "SQLi"} {
		if !strings.Contains(out, want) {
			t.Fatalf("brief missing %q:\n%s", want, out)
		}
	}
	if len(out) > briefMaxBytes+64 {
		t.Fatalf("brief too long: %d bytes", len(out))
	}
	// Duplicate writes must not grow the section.
	for i := 0; i < 20; i++ {
		b.add("fact", "/api/login 存在报错型 SQLi")
	}
	if len(b.Facts) != 1 {
		t.Fatalf("facts dedupe broken: %v", b.Facts)
	}
}

func TestCondenseHistoryKeepsTailAndActions(t *testing.T) {
	msgs := []ChatMessage{{Role: "system", Content: "sys"}, {Role: "user", Content: "task"}}
	for i := 0; i < 20; i++ {
		msgs = append(msgs, ChatMessage{Role: "assistant", ToolCalls: []ToolCall{{
			ID: "c", Type: "function",
			Function: struct {
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			}{Name: "http_request", Arguments: `{"url":"http://x/1"}`},
		}}})
		msgs = append(msgs, ChatMessage{Role: "tool", Name: "http_request", ToolCallID: "c", Content: strings.Repeat("A", 300)})
	}
	out, ok := condenseHistory(msgs, 10)
	if !ok {
		t.Fatal("expected condensation")
	}
	if len(out) != 12 {
		t.Fatalf("condensed length = %d, want 12", len(out))
	}
	if out[0].Role != "system" {
		t.Fatalf("head not preserved: %+v", out[0])
	}
	if !strings.Contains(out[1].Content, "历史压缩检查点") || !strings.Contains(out[1].Content, "http_request") {
		t.Fatalf("checkpoint missing action digest:\n%s", out[1].Content)
	}
	if len(out[1].Content) > 6000 {
		t.Fatalf("checkpoint too large: %d bytes", len(out[1].Content))
	}
}
