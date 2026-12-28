package ai

import (
	"context"
	"encoding/json"
	"strings"

	"anqiong/internal/model"
)

// The 62387 run burned 900k+ tokens on single challenges without converging.
// The logs show the model rediscovering the same dead ends every few turns:
// no durable "what I already know / what already failed" reached it, because
// history was the only memory and history is both too long and too noisy.
//
// briefState is the deterministic ledger the loop maintains: four short lists
// the model can extend through update_brief, plus entries the harness derives
// itself (repeated identical calls). It is injected as a compact block on every
// request by rewriting the system message, so it never accumulates in history.
type briefState struct {
	Facts    []string `json:"facts,omitempty"`
	DeadEnds []string `json:"dead_ends,omitempty"`
	Excluded []string `json:"excluded,omitempty"`
	Next     []string `json:"next,omitempty"`
}

const (
	briefMaxPerSection = 4
	briefMaxBytes      = 1600
)

func (b *briefState) add(section, text string) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\n", " "))
	if text == "" {
		return
	}
	if len([]rune(text)) > 160 {
		text = string([]rune(text)[:160]) + "…"
	}
	push := func(list *[]string, item string) {
		for _, old := range *list {
			if old == item {
				return
			}
		}
		*list = append(*list, item)
		if len(*list) > briefMaxPerSection {
			*list = (*list)[len(*list)-briefMaxPerSection:]
		}
	}
	switch section {
	case "fact":
		push(&b.Facts, text)
	case "dead_end":
		push(&b.DeadEnds, text)
	case "excluded":
		push(&b.Excluded, text)
	case "next":
		push(&b.Next, text)
	}
}

// Render produces the block injected into the system prompt. It is deliberately
// terse: this text is paid for on every single request.
func (b *briefState) Render() string {
	if b == nil || (len(b.Facts) == 0 && len(b.DeadEnds) == 0 && len(b.Excluded) == 0 && len(b.Next) == 0) {
		return ""
	}
	var out strings.Builder
	out.WriteString("【作战简报（由你此前记录，滚动覆盖，勿重复已排除路径）】\n")
	write := func(label string, items []string) {
		if len(items) == 0 {
			return
		}
		out.WriteString(label)
		out.WriteString("：\n")
		for _, it := range items {
			out.WriteString("- ")
			out.WriteString(it)
			out.WriteString("\n")
		}
	}
	write("已确认事实", b.Facts)
	write("已试无效", b.DeadEnds)
	write("已排除攻击面", b.Excluded)
	write("下一步假设", b.Next)
	s := out.String()
	if len(s) > briefMaxBytes {
		s = cutUTF8(s, briefMaxBytes) + "\n…（简报已截断）"
	}
	return s
}

// cutUTF8 truncates a string to at most n bytes without splitting a rune.
func cutUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	return s[:cut]
}

func (r *Runner) loadBrief(taskID string) *briefState {
	b := &briefState{}
	raw := strings.TrimSpace(r.st.GetSetting("task_brief:" + taskID))
	if raw == "" {
		return b
	}
	if err := json.Unmarshal([]byte(raw), b); err != nil {
		return &briefState{}
	}
	return b
}

func (b *briefState) hasContent() bool {
	return b != nil && (len(b.Facts) > 0 || len(b.DeadEnds) > 0 || len(b.Excluded) > 0 || len(b.Next) > 0)
}

// merge 将上一任务的作战简报并入当前简报。各 section 仍按 briefState.add 的
// 上限滚动截断，保持注入成本有界。
func (b *briefState) merge(other *briefState) {
	if b == nil || other == nil {
		return
	}
	for _, it := range other.Facts {
		b.add("fact", it)
	}
	for _, it := range other.DeadEnds {
		b.add("dead_end", it)
	}
	for _, it := range other.Excluded {
		b.add("excluded", it)
	}
	for _, it := range other.Next {
		b.add("next", it)
	}
}

// loadOrInheritBrief 先读取当前任务的简报（续跑/进程内恢复）；如果这是该题
// 新建的任务（例如网关中断或版本部署后的重启），则继承同赛事同题最近一个
// 历史任务保存的简报。brief 原按 task_id 存储，重启后新 task_id 会丢交接，
// 导致已排除路径和下一步假设被重学一遍；只继承 1.6KB 上限的简报，不复制
// 原始对话历史，也不携带其他题目的任何内容。
func (r *Runner) loadOrInheritBrief(task *model.Task) (*briefState, bool) {
	b := r.loadBrief(task.ID)
	if b.hasContent() || task == nil || r.st == nil || task.Options.CompetitionID == "" || task.Options.ChallengeID == "" {
		return b, false
	}
	tasks, err := r.st.ListTasks(task.ProjectID, 200)
	if err != nil {
		return b, false
	}
	for _, old := range tasks {
		if old == nil || old.ID == task.ID {
			continue
		}
		if old.Options.CompetitionID != task.Options.CompetitionID || old.Options.ChallengeID != task.Options.ChallengeID {
			continue
		}
		prev := r.loadBrief(old.ID)
		if !prev.hasContent() {
			continue
		}
		b.merge(prev)
		r.saveBrief(task.ID, b)
		return b, true
	}
	return b, false
}

func (r *Runner) saveBrief(taskID string, b *briefState) {
	if b == nil {
		return
	}
	if raw, err := json.Marshal(b); err == nil {
		_ = r.st.SetSetting("task_brief:"+taskID, string(raw))
	}
}

func (r *Runner) registerBrief(reg *Registry, brief *briefState, logf func(level, format string, args ...any)) {
	reg.defs = append(reg.defs, toolDef("update_brief",
		"更新作战简报（跨轮持久，写入后每轮自动注入你的上下文）。发现新事实、确认某条路走不通、排除某个攻击面、确定下一步假设时立即调用；这是你唯一可靠的长期记忆，不要靠聊天历史记住。",
		map[string]any{
			"section": map[string]any{"type": "string", "description": "分类", "enum": []string{"fact", "dead_end", "excluded", "next"}},
			"text":    map[string]any{"type": "string", "description": "一句话，具体到可执行（如「/api/login 存在报错型 SQLi」「sqlmap --level 3 无效」），不要写空话"},
		}, []string{"section", "text"}))
	reg.handlers["update_brief"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Section string `json:"section"`
			Text    string `json:"text"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数解析失败: " + err.Error(), false, ""
		}
		brief.add(in.Section, in.Text)
		r.saveBrief(reg.taskID, brief)
		label := map[string]string{"fact": "已确认事实", "dead_end": "已试无效", "excluded": "已排除攻击面", "next": "下一步假设"}[in.Section]
		if label == "" {
			label = in.Section
		}
		logf("brief", "%s + %s", label, in.Text)
		return "已记入简报（" + label + "）。当前简报：\n" + brief.Render(), false, ""
	}
}

// noteDeadEnd records an action that produced a byte-identical answer twice.
// It is written by the harness, not the model, so it survives even when the
// model forgets to call update_brief.
func (b *briefState) noteDeadEnd(name, args string) {
	sig := strings.TrimSpace(name + " " + args)
	if len([]rune(sig)) > 120 {
		sig = string([]rune(sig)[:120]) + "…"
	}
	b.add("dead_end", sig+" → 响应无变化")
}

// condenseHistory replaces the middle of the conversation with a deterministic
// checkpoint. Unlike a model-written summary it cannot hallucinate, costs no
// tokens to produce, and keeps the exact action list that matters for avoiding
// repeats. The tail is preserved verbatim so the model can still see recent
// responses in full.
func condenseHistory(messages []ChatMessage, keepTail int) ([]ChatMessage, bool) {
	if len(messages) <= keepTail+6 {
		return messages, false
	}
	head := messages[0] // system
	start := len(messages) - keepTail
	// Never start the preserved tail on a tool result: it would arrive without
	// the assistant tool_calls that produced it and most providers reject the
	// request. Drop the partial pair into the checkpoint instead.
	for start < len(messages) && messages[start].Role == "tool" {
		start++
	}
	if start >= len(messages) {
		return messages, false
	}
	tail := messages[start:]
	mid := messages[1:start]

	var b strings.Builder
	b.WriteString("【历史压缩检查点】以下是先前动作与结果的确定性摘要（原文已移除以控制上下文）。不要重复其中已失败的路径。\n")
	lines := 0
	for i := 0; i < len(mid) && lines < 42; i++ {
		m := mid[i]
		switch m.Role {
		case "assistant":
			for _, tc := range m.ToolCalls {
				args := strings.ReplaceAll(tc.Function.Arguments, "\n", " ")
				if len([]rune(args)) > 100 {
					args = string([]rune(args)[:100]) + "…"
				}
				b.WriteString("→ ")
				b.WriteString(tc.Function.Name)
				b.WriteString("(")
				b.WriteString(args)
				b.WriteString(")\n")
				lines++
			}
		case "tool":
			body := strings.ReplaceAll(m.Content, "\n", " ")
			body = strings.ReplaceAll(body, "\t", " ")
			if len([]rune(body)) > 150 {
				body = string([]rune(body)[:150]) + "…"
			}
			b.WriteString("← ")
			b.WriteString(body)
			b.WriteString("\n")
			lines++
		}
		if lines >= 42 {
			b.WriteString("…（更早的记录已省略）\n")
			break
		}
	}
	out := make([]ChatMessage, 0, keepTail+2)
	out = append(out, head)
	out = append(out, ChatMessage{Role: "user", Content: b.String()})
	out = append(out, tail...)
	return out, true
}

// bindTask binds a registry to a task so brief writes persist correctly even
// when the registry outlives a single request cycle.
func (reg *Registry) bindTask(taskID string) { reg.taskID = taskID }
