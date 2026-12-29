package ai

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"anqiong/internal/events"
	"anqiong/internal/model"
	"anqiong/internal/scan"
	"anqiong/internal/store"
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
		{"弱口令 登录 默认口令 运维后台 admin", "弱口令"},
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

// TestHTTPRequestFormURLEncoded 防止回归：传统表单必须默认 urlencoded，
// 否则服务端读不到 username/password（曾导致弱口令题被判失败）。
func TestHTTPRequestFormURLEncoded(t *testing.T) {
	var gotUser, gotPass, gotCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotUser = r.PostFormValue("username")
		gotPass = r.PostFormValue("password")
		gotCT = r.Header.Get("Content-Type")
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	project := &model.Project{ID: "p1", Name: "表单编码", Authorized: true, Targets: []string{srv.URL}, MandateStrength: "active", AuthorizationBasis: "LAB"}
	task := &model.Task{ID: "t1", Name: "表单", Mode: "ai"}
	in := &model.Intent{ProjectID: "p1", TaskID: "t1", Title: "登录", Action: "POST /login", Status: model.IntentPlanned}
	if err := st.InsertIntent(in); err != nil {
		t.Fatal(err)
	}
	scope, err := scan.NewScope(project)
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{st: st, hub: events.NewHub()}
	reg := r.tools(scope, project, task, func(level, format string, args ...any) {})
	if out, _, _ := reg.Execute(context.Background(), "start_intent", `{"id":"`+in.ID+`"}`); strings.Contains(out, "ERROR") {
		t.Fatalf("start_intent: %s", out)
	}
	args := `{"method":"POST","url":"` + srv.URL + `/login","form":{"username":"admin","password":"123456"},"intent_id":"` + in.ID + `"}`
	if out, _, _ := reg.Execute(context.Background(), "http_request", args); strings.Contains(out, "ERROR") {
		t.Fatalf("http_request: %s", out)
	}
	if gotUser != "admin" || gotPass != "123456" {
		t.Fatalf("server saw username=%q password=%q, want admin/123456 (ct=%q)", gotUser, gotPass, gotCT)
	}
	if !strings.Contains(gotCT, "application/x-www-form-urlencoded") {
		t.Fatalf("content-type = %q, want urlencoded", gotCT)
	}
}

func TestHTTPRequestAcceptsJSONEncodedFormAndHeaders(t *testing.T) {
	var gotUser, gotPass, gotHeader, gotCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotUser = r.PostFormValue("username")
		gotPass = r.PostFormValue("password")
		gotHeader = r.Header.Get("X-From-String")
		gotCT = r.Header.Get("Content-Type")
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	project := &model.Project{ID: "p1", Name: "字符串化对象参数", Authorized: true, Targets: []string{srv.URL}, MandateStrength: "active", AuthorizationBasis: "LAB"}
	task := &model.Task{ID: "t1", Name: "登录", Mode: "ai"}
	in := &model.Intent{ProjectID: "p1", TaskID: "t1", Title: "登录", Action: "POST /login", Status: model.IntentPlanned}
	if err := st.InsertIntent(in); err != nil {
		t.Fatal(err)
	}
	scope, err := scan.NewScope(project)
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{st: st, hub: events.NewHub()}
	reg := r.tools(scope, project, task, func(level, format string, args ...any) {})
	if out, _, _ := reg.Execute(context.Background(), "start_intent", `{"id":"`+in.ID+`"}`); strings.Contains(out, "ERROR") {
		t.Fatalf("start_intent: %s", out)
	}
	args := `{"method":"POST","url":"` + srv.URL + `/login","headers":"{\"X-From-String\":\"yes\"}","form":"{\"username\":\"admin\",\"password\":\"123456\"}","form_encoding":"urlencoded","intent_id":"` + in.ID + `"}`
	out, _, _ := reg.Execute(context.Background(), "http_request", args)
	if strings.Contains(out, "ERROR") {
		t.Fatalf("http_request with JSON-encoded nested objects failed: %s", out)
	}
	if gotUser != "admin" || gotPass != "123456" || gotHeader != "yes" {
		t.Fatalf("server saw user=%q pass=%q header=%q (ct=%q)", gotUser, gotPass, gotHeader, gotCT)
	}
	if !strings.Contains(gotCT, "application/x-www-form-urlencoded") {
		t.Fatalf("content-type = %q, want urlencoded", gotCT)
	}
}

func TestExtractFlagStrings(t *testing.T) {
	in := `响应: flag{bench_weak_cred_dcb20f7b} 以及占位符 flag{...} 和非法 flag{a b}`
	got := extractFlagStrings(in)
	if len(got) != 1 || got[0] != "flag{bench_weak_cred_dcb20f7b}" {
		t.Fatalf("extractFlagStrings = %v, want only the real flag", got)
	}
	if len(extractFlagStrings("no flag here")) != 0 {
		t.Fatal("should not match plain text")
	}
	upper := extractFlagStrings("token FLAG{pace_upper_1234} leaked")
	if len(upper) != 1 || upper[0] != "FLAG{pace_upper_1234}" {
		t.Fatalf("uppercase FLAG not extracted: %v", upper)
	}
	custom := extractFlagStrings("congrats DASCTF{web_1s_h4rd} and answer: raw_token_98765; body return{a:1}")
	if len(custom) != 2 || custom[0] != "DASCTF{web_1s_h4rd}" || custom[1] != "raw_token_98765" {
		t.Fatalf("custom/kv flags extracted = %v", custom)
	}
	// 源码中的环境变量解引用/模板占位符不是 flag，不能触发自动提交。
	code := `foreach my $var (sort(keys(%ENV))) { my $val = $ENV{$var}; print "${var}"; }`
	if got := extractFlagStrings(code); len(got) != 0 {
		t.Fatalf("source-code placeholders extracted as flags: %v", got)
	}
	sourceFlag := extractFlagStrings(`leaked ENV{actual_secret_1a2b3c} and $ENV{$var} and %ENV{$var}`)
	if len(sourceFlag) != 1 || sourceFlag[0] != "ENV{actual_secret_1a2b3c}" {
		t.Fatalf("literal flag next to source placeholder extracted = %v", sourceFlag)
	}
	if got := extractFlagStrings("flag{$var} PREFIX{${name}}"); len(got) != 0 {
		t.Fatalf("template variable bodies extracted as flags: %v", got)
	}
}
