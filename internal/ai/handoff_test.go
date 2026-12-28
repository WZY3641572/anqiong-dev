package ai

import (
	"strings"
	"testing"

	"anqiong/internal/store"
)

func TestWorkerHandoffPlaceholderFiltered(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r := &Runner{st: st}
	valid := "1) 已确认事实：UNION 注入回显在第 2 列；2) 已排除：wordpress 空库；3) 推断：剩余 flag 在文件系统；4) 下一步：读取 /var/www 配置。"
	refusal := "该内容涉嫌违反[豆包使用规范](https://www.doubao.com/legal/community_guidelines)，若有误判，请长按本条消息后点击“反馈与举报”进行反馈。"
	r.recordWorkerHandoff("t2", valid)
	r.recordWorkerHandoff("t2", refusal)
	if items := r.loadHandoffHistory("t2"); len(items) != 1 || items[0] != valid {
		t.Fatalf("refusal placeholder must not be stored/injected: %v", items)
	}
	if !isWorkerHandoffPlaceholder(refusal) || isWorkerHandoffPlaceholder(valid) {
		t.Fatal("placeholder detection misfired")
	}
	// Simulate an old task_handoffs setting that already contains a refusal;
	// loaders must filter it out without mutating user data.
	r.saveHandoffHistory("t3", []string{valid, refusal})
	if items := r.loadHandoffHistory("t3"); len(items) != 1 || items[0] != valid {
		t.Fatalf("legacy refusal entry leaked into prompt history: %v", items)
	}
}

func TestWorkerHandoffHistoryPersistsAndCaps(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r := &Runner{st: st}
	for i := 1; i <= 5; i++ {
		r.recordWorkerHandoff("t1", "handoff-"+string(rune('0'+i)))
	}
	items := r.loadHandoffHistory("t1")
	if len(items) != handoffHistoryStoreLimit {
		t.Fatalf("history len = %d, want %d", len(items), handoffHistoryStoreLimit)
	}
	if items[0] != "handoff-2" || items[len(items)-1] != "handoff-5" {
		t.Fatalf("unexpected history window: %v", items)
	}
	out := r.renderEarlierHandoffs("t1", "handoff-5")
	if !strings.Contains(out, "handoff-4") || !strings.Contains(out, "handoff-3") {
		t.Fatalf("earlier handoffs missing: %q", out)
	}
	if strings.Contains(out, "handoff-5") || strings.Contains(out, "handoff-2") {
		t.Fatalf("should exclude current and older-than-two entries: %q", out)
	}
	// Identical consecutive handoff is not stored twice.
	r.recordWorkerHandoff("t1", "handoff-5")
	if got := len(r.loadHandoffHistory("t1")); got != handoffHistoryStoreLimit {
		t.Fatalf("duplicate handoff was stored again: len=%d", got)
	}
}

func TestClipHandoffForPromptPreservesHeadAndTail(t *testing.T) {
	head := "1) 已确认事实：R12 已确认后台登录；"
	tail := "4) 下一步：读取 /tmp/flag.txt 并立即 submit_flag。"
	body := strings.Repeat("已排除重复路径；", 220)
	full := head + body + tail
	out := clipHandoffForPrompt(full, workerHandoffPromptMaxRunes)
	if got := len([]rune(out)); got > workerHandoffPromptMaxRunes {
		t.Fatalf("clipped handoff length = %d, want <= %d", got, workerHandoffPromptMaxRunes)
	}
	if !strings.Contains(out, head) {
		t.Fatalf("clipped handoff lost confirmed facts at head: %q", out[:80])
	}
	if !strings.Contains(out, tail) {
		t.Fatalf("clipped handoff lost prioritized next actions at tail: %q", out[len(out)-80:])
	}
	if !strings.Contains(out, "中段省略") {
		t.Fatalf("clipped handoff should mark omitted middle: %q", out)
	}
	if short := "短交接"; clipHandoffForPrompt(short, workerHandoffPromptMaxRunes) != short {
		t.Fatalf("short handoff should remain unchanged")
	}
}
