package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"anqiong/internal/config"
	"anqiong/internal/events"
	"anqiong/internal/model"
	"anqiong/internal/store"
)

func TestAgentRolePromptFilesAreEmbedded(t *testing.T) {
	if ctfPrompt := agentRoleCatalog["ctf_solver"].Prompt; !strings.Contains(ctfPrompt, "多 flag") || !strings.Contains(ctfPrompt, "首个 flag 被接受后不要收尾") {
		t.Fatal("ctf_solver prompt must carry multi-flag continuation guidance")
	}
	if !strings.Contains(competitionContractText, "多 flag 计分题") || !strings.Contains(competitionContractText, "update_brief") {
		t.Fatal("competition contract must carry multi-flag and handoff guidance")
	}
	if !strings.Contains(sharedPromptText, "update_agent_memory") {
		t.Fatal("shared prompt must describe role memory protocol")
	}
	if !strings.Contains(dispatcherPromptText, "第二层：赛题派发智能体") {
		t.Fatal("dispatcher prompt file not loaded")
	}
	if !strings.Contains(dispatcherPromptText, `"primary_role"`) || !strings.Contains(dispatcherPromptText, `"hypotheses"`) {
		t.Fatal("dispatcher prompt must define dispatch JSON contract")
	}
	wants := map[string]string{
		"ctf_solver":        "CTF 解题手",
		"pentest_solver":    "授权渗透测试手",
		"blackbox_recon":    "黑盒侦察手",
		"evidence_verifier": "证据校准手",
	}
	for id, title := range wants {
		def, ok := agentRoleCatalog[id]
		if !ok || strings.TrimSpace(def.Prompt) == "" || !strings.Contains(def.Prompt, title) {
			t.Fatalf("role prompt %s missing or empty: %+v", id, def)
		}
	}
}

func TestParseAgentDispatchAndLegacyFallback(t *testing.T) {
	ch := &model.CompetitionChallenge{Title: "web-1", Target: "http://10.0.0.1:8080"}
	task := &model.Task{ID: "t1", Name: "赛事题", Mode: "ai", Options: model.TaskOptions{CompetitionID: "c1"}}
	plan := `{"profile":"ctf","primary_role":"ctf_solver","support_roles":["evidence_verifier"],"dispatch":"先读首页和 JS，再验证上传点，最后完成 /upload→/verify。","tool_policy":"先只读，控制请求预算","memory_focus":"记录 XSS 过滤绕过经验","hypotheses":[{"goal":"验证入口","action":"GET /"}],"gaps":[]}`
	d := parseAgentDispatch(plan, task, ch)
	if d.Profile != "ctf" || d.PrimaryRole != "ctf_solver" || len(d.selectedRoles()) != 2 {
		t.Fatalf("dispatch parsed wrong: %+v roles=%v", d, d.selectedRoles())
	}
	block := renderAgentDispatch(d)
	for _, want := range []string{"任务画像：ctf", "主角色节点：ctf_solver", "先读首页和 JS", "记录 XSS 过滤绕过经验"} {
		if !strings.Contains(block, want) {
			t.Fatalf("dispatch block missing %q: %s", want, block)
		}
	}

	// 旧版 Planner 只有 hypotheses 时自动落到默认角色，并保留旧测试/缓存兼容。
	legacy := parseAgentDispatch(`{"hypotheses":[{"goal":"读取首页"}],"gaps":[]}`, task, ch)
	if legacy.PrimaryRole != "ctf_solver" || legacy.Profile != "ctf" {
		t.Fatalf("legacy challenge fallback wrong: %+v", legacy)
	}
	reconTask := &model.Task{ID: "t2", Name: "黑盒侦察", Mode: "recon"}
	recon := parseAgentDispatch(`{"hypotheses":[],"gaps":[]}`, reconTask, nil)
	if recon.PrimaryRole != "blackbox_recon" || recon.Profile != "blackbox" {
		t.Fatalf("recon fallback wrong: %+v", recon)
	}
}

func TestAgentMemoryBoundedAndRedacted(t *testing.T) {
	dir := t.TempDir()
	r := &Runner{cfg: &config.Config{DataDir: dir}}
	task := &model.Task{ID: "t1", ProjectID: "p1", Options: model.TaskOptions{CompetitionID: "comp1"}}
	reg := &Registry{handlers: map[string]toolHandler{}}
	r.registerAgentMemoryTool(reg, task, "ctf_solver", nil)

	// 写入疑似 flag 与凭据，必须脱敏后落盘。
	out, _, _ := reg.Execute(context.Background(), "update_agent_memory", `{"kind":"tools","mode":"append","content":"- curl -i 观察响应头；flag{secret_value_123} 不应落盘；Authorization: Bearer abcdef123456"}`)
	if strings.Contains(out, "ERROR") {
		t.Fatalf("memory tool failed: %s", out)
	}
	path := filepath.Join(dir, "agent-memory", "competition_comp1", "ctf_solver", "TOOLS.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("memory file missing: %v", err)
	}
	text := string(raw)
	if strings.Contains(text, "flag{secret_value_123}") || strings.Contains(text, "abcdef123456") {
		t.Fatalf("sensitive value persisted: %s", text)
	}
	if !strings.Contains(text, "curl -i") || !strings.Contains(text, "[已脱敏") {
		t.Fatalf("expected tool note and redaction marker: %s", text)
	}

	// 追加大量条目后只保留最新的内容，字数不超过上限。
	for i := 0; i < 30; i++ {
		line := "- 最新工具条目-" + strings.Repeat("x", 100)
		res, _, _ := reg.Execute(context.Background(), "update_agent_memory", `{"kind":"tools","content":"`+line+`"}`)
		if strings.Contains(res, "ERROR") {
			t.Fatalf("append memory failed: %s", res)
		}
	}
	raw, _ = os.ReadFile(path)
	runes := []rune(strings.TrimSpace(string(raw)))
	if len(runes) > agentToolsMemoryMaxRunes {
		t.Fatalf("TOOLS.md has %d runes, limit %d", len(runes), agentToolsMemoryMaxRunes)
	}
	if !strings.Contains(string(raw), "最新工具条目") {
		t.Fatalf("newest entry lost: %s", string(raw))
	}

	// 经验文件独立限额，且 prompt 注入时包含当前内容。
	exp := "- 经验：" + strings.Repeat("y", agentExperienceMemoryMaxRunes+200)
	res, _, _ := reg.Execute(context.Background(), "update_agent_memory", `{"kind":"experience","mode":"replace","content":"`+exp+`"}`)
	if strings.Contains(res, "ERROR") {
		t.Fatalf("experience memory failed: %s", res)
	}
	snap := r.loadAgentMemorySnapshot(task, "ctf_solver")
	if snap.ExperienceChars > agentExperienceMemoryMaxRunes || !strings.Contains(snap.Experience, "yyyy") {
		t.Fatalf("experience snapshot wrong: chars=%d", snap.ExperienceChars)
	}
	block := r.agentMemoryPromptBlock(task, "ctf_solver")
	if !strings.Contains(block, "EXPERIENCE.md 经验") || !strings.Contains(block, "TOOLS.md 工具清单") {
		t.Fatalf("memory block missing sections: %s", block)
	}
}

func TestAppendRoleExperienceRedactsAndStaysBounded(t *testing.T) {
	dir := t.TempDir()
	entry := "- [pace-19] 下一步：用已得会话访问 /admin/export；flag{donotpersist}；Authorization: Bearer secret-token-123"
	for i := 0; i < 20; i++ {
		if err := AppendRoleExperience(dir, "competition_c1", "ctf_solver", entry); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "agent-memory", "competition_c1", "ctf_solver", "EXPERIENCE.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "donotpersist") || strings.Contains(text, "secret-token-123") {
		t.Fatalf("auto experience leaked secret: %s", text)
	}
	if len([]rune(strings.TrimSpace(text))) > agentExperienceMemoryMaxRunes {
		t.Fatalf("auto experience exceeded cap: %d", len([]rune(strings.TrimSpace(text))))
	}
	if !strings.Contains(text, "下一步") || !strings.Contains(text, "已脱敏") {
		t.Fatalf("auto experience missing expected content: %s", text)
	}
}

func TestAnalyzeDispatchesRolePromptAndMemory(t *testing.T) {
	var mu sync.Mutex
	var plannerReq, workerReq chatRequest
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
			plannerReq = req
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"profile\":\"blackbox\",\"primary_role\":\"blackbox_recon\",\"support_roles\":[\"evidence_verifier\"],\"dispatch\":\"先对 18720 做 HTTP 指纹，再核对 18700 的状态码\",\"tool_policy\":\"只读\",\"memory_focus\":\"记录服务指纹经验\",\"hypotheses\":[{\"priority\":1,\"goal\":\"识别 18720 服务\",\"action\":\"curl -i /\"}],\"gaps\":[]}"},"finish_reason":"stop"}],"usage":{"total_tokens":5}}`)
			return
		}
		workerReq = req
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"侦察完成"},"finish_reason":"stop"}],"usage":{"total_tokens":5}}`)
	}))
	defer server.Close()

	dir := t.TempDir()
	st, err := store.Open(dir, filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := &model.Provider{Name: "mock", Kind: "openai", BaseURL: server.URL, Model: "mock", Enabled: true}
	if err := st.CreateProvider(p, "key"); err != nil {
		t.Fatal(err)
	}
	project := &model.Project{ID: "p1", Name: "黑盒", Authorized: true, Targets: []string{"http://127.0.0.1:18720"}}
	task := &model.Task{ID: "t1", Name: "黑盒服务识别", Mode: "ai", ProjectID: "p1"}
	r := &Runner{cfg: &config.Config{DataDir: dir}, st: st, hub: events.NewHub()}
	if err := r.writeAgentMemoryRaw(task, "blackbox_recon", "tools", "- 已掌握 curl -i 看 server 头"); err != nil {
		t.Fatal(err)
	}

	summary, err := r.Analyze(context.Background(), project, task, func(level, format string, args ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	if summary != "侦察完成" {
		t.Fatalf("summary = %q", summary)
	}
	mu.Lock()
	defer mu.Unlock()
	plannerText := ""
	for _, m := range plannerReq.Messages {
		plannerText += m.Content + "\n"
	}
	if !strings.Contains(plannerText, "第二层：赛题派发智能体") || !strings.Contains(plannerText, "hypotheses") {
		t.Fatalf("planner did not receive dispatcher prompt file: %s", plannerText)
	}
	workerText := ""
	for _, m := range workerReq.Messages {
		workerText += m.Content + "\n"
	}
	for _, want := range []string{
		"【角色节点：blackbox_recon｜黑盒侦察手",
		"【角色节点：evidence_verifier｜证据校准手",
		"【第二层·赛题派发智能体约束】",
		"先对 18720 做 HTTP 指纹",
		"【角色节点长期记忆",
		"curl -i 看 server 头",
	} {
		if !strings.Contains(workerText, want) {
			t.Fatalf("worker prompt missing %q:\n%s", want, workerText)
		}
	}
	foundTool := false
	for _, def := range workerReq.Tools {
		fn, _ := def["function"].(map[string]any)
		if name, _ := fn["name"].(string); name == "update_agent_memory" {
			foundTool = true
			break
		}
	}
	if !foundTool {
		t.Fatal("worker tools missing update_agent_memory")
	}
}
