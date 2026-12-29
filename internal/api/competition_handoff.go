package api

import (
	"encoding/json"
	"fmt"
	"strings"

	"anqiong/internal/model"
)

type taskBriefData struct {
	Facts    []string `json:"facts"`
	DeadEnds []string `json:"dead_ends"`
	Excluded []string `json:"excluded"`
	Next     []string `json:"next"`
}

// priorTaskHandoff 把同一道题历史任务的作战简报、事实和最近动作交给新任务。
// 赛事任务的事实/简报按 task_id 隔离；若重启或部分 flag 续跑时丢掉这些信息，
// 新 Agent 会从零重踩几十次已验证无效的路径（run 75423 实测每轮重扫同题）。
//
// 注意 competition_challenges.project_id 可能为空（TSecBench 导入路径未填），
// 因此项目 ID 由调用方传入；候选任务从同项目的同名历史任务中挑选，避免仅依赖
// ch.TaskID 在连续重启后指向一个刚启动、尚未积累简报的新任务。
//
// v4.11.0：不再只取最近一条非空简报就停，而是按“最新优先”合并同一题多个历史
// 任务的简报，并优先保留目标动作最多的那一轮作为动作线索。这样部分 flag 续跑
// 或服务重启后，先前拿到的会话、RCE、内网地址和死路不会因为新任务只有浅层
// 指纹简报而被覆盖。
func (s *Server) priorTaskHandoff(projectID string, ch *model.CompetitionChallenge) string {
	if ch == nil || ch.Status == model.ChallengeSolved {
		return ""
	}
	candidates := make([]string, 0, 16)
	if strings.TrimSpace(ch.TaskID) != "" {
		candidates = append(candidates, ch.TaskID)
	}
	wantName := "赛事解题 · " + ch.Title
	if tasks, err := s.st.ListTasks(projectID, 300); err == nil {
		for _, t := range tasks {
			if t == nil || t.ID == ch.TaskID || t.Name != wantName {
				continue
			}
			candidates = append(candidates, t.ID)
			if len(candidates) >= 16 {
				break
			}
		}
	}

	// Merge newest-to-oldest with dedupe and per-section caps. Newer task briefs
	// get priority, while old hard-won facts are kept until the cap is reached.
	facts := make([]string, 0, 8)
	excluded := make([]string, 0, 8)
	deadEnds := make([]string, 0, 6)
	next := make([]string, 0, 6)
	seen := map[string]bool{}
	addUnique := func(dst *[]string, raw string, limit int) {
		if len(*dst) >= limit {
			return
		}
		it := strings.Join(strings.Fields(sanitizeHandoffValue(raw)), " ")
		it = clipHandoff(it, 220)
		if it == "" {
			return
		}
		key := strings.ToLower(strings.TrimSpace(it))
		if seen[key] {
			return
		}
		seen[key] = true
		*dst = append(*dst, it)
	}
	for _, id := range candidates {
		raw := strings.TrimSpace(s.st.GetSetting("task_brief:" + id))
		if raw == "" {
			continue
		}
		var b taskBriefData
		if json.Unmarshal([]byte(raw), &b) != nil {
			continue
		}
		for _, it := range b.Facts {
			addUnique(&facts, it, 6)
		}
		for _, it := range b.Excluded {
			addUnique(&excluded, it, 6)
		}
		for _, it := range b.DeadEnds {
			addUnique(&deadEnds, it, 4)
		}
		for _, it := range b.Next {
			addUnique(&next, it, 5)
		}
	}
	if len(facts) == 0 {
		for _, id := range candidates {
			factsList, err := s.st.ListFacts(projectID, id, 60)
			if err != nil {
				continue
			}
			for _, f := range factsList {
				if f == nil || strings.TrimSpace(f.Statement) == "" {
					continue
				}
				addUnique(&facts, f.Statement, 5)
			}
			if len(facts) > 0 {
				break
			}
		}
	}

	// 选同题历史任务中“目标动作”最多的那一轮作为动作线索来源：新重启的
	// 任务只有浅层指纹探测，旧任务往往已经拿到 RCE/会话/内部地址，不能丢。
	var bestAttempts []*model.TaskAttempt
	bestActionCount := 0
	for _, id := range candidates {
		attempts, err := s.st.ListAttempts(id, 120)
		if err != nil {
			continue
		}
		count := 0
		for _, a := range attempts {
			if a != nil && isHandoffActionTool(a.Tool) && strings.TrimSpace(a.Result) != "" {
				count++
			}
		}
		if count > bestActionCount {
			bestActionCount = count
			bestAttempts = attempts
		}
	}

	// Keep one latest meaningful conclusion, but strip engine boilerplate so it
	// does not convince the next worker that the challenge is already exhausted.
	summary := ""
	for _, id := range candidates {
		t, err := s.st.GetTask(id)
		if err != nil || t == nil {
			continue
		}
		cand := strings.TrimSpace(sanitizeHandoffValue(t.AISummary))
		cand = strings.Join(strings.Fields(cand), " ")
		cand = stripHandoffBoilerplate(cand)
		if cand != "" {
			summary = clipHandoff(cand, 260)
			break
		}
	}

	var out strings.Builder
	if ch.FlagCount > 1 && ch.AcceptedFlags > 0 && ch.AcceptedFlags < ch.FlagCount {
		fmt.Fprintf(&out, "当前进度：已接受 %d/%d 个 flag，仍需 %d 个。保留并复用已确认入口、会话、凭据与执行能力，直接从“下一步假设/最近动作”继续找剩余 flag；不要从零重扫，也不要重复已经接受的值。\n",
			ch.AcceptedFlags, ch.FlagCount, ch.FlagCount-ch.AcceptedFlags)
	}
	addSection := func(label string, items []string, limit int) {
		if len(items) == 0 {
			return
		}
		var section strings.Builder
		for i, it := range items {
			if i >= limit {
				break
			}
			it = strings.Join(strings.Fields(sanitizeHandoffValue(it)), " ")
			if it == "" {
				continue
			}
			section.WriteString("- ")
			section.WriteString(clipHandoff(it, 220))
			section.WriteString("\n")
		}
		if section.Len() > 0 {
			out.WriteString(label)
			out.WriteString("：\n")
			out.WriteString(section.String())
		}
	}
	addSection("已确认事实（可直接复用）", facts, 6)
	addSection("已排除/已试无效（勿重试）", append(append([]string{}, excluded...), deadEnds...), 7)
	addSection("上一轮下一步假设（优先验证）", next, 5)
	if summary != "" {
		out.WriteString("上一轮最后结论（已去噪）：\n- ")
		out.WriteString(summary)
		out.WriteString("\n")
	}

	var lines []string
	for _, a := range bestAttempts {
		if a == nil || !isHandoffActionTool(a.Tool) || strings.TrimSpace(a.Result) == "" {
			continue
		}
		line := fmt.Sprintf("%s %s → %s", a.Tool, clipHandoff(strings.Join(strings.Fields(a.Args), " "), 140), clipHandoff(strings.Join(strings.Fields(sanitizeHandoffValue(a.Result)), " "), 220))
		lines = append(lines, line)
		if len(lines) >= 4 {
			break
		}
	}
	if len(lines) > 0 {
		out.WriteString("最近动作线索（供接手定位，不要原样重复）：\n")
		for _, line := range lines {
			out.WriteString("- ")
			out.WriteString(line)
			out.WriteString("\n")
		}
	}
	if out.Len() == 0 {
		return ""
	}
	return "【上一轮同题任务交接（同一题目/同一容器，已确认事实与排除项；禁止重踩已验证无效路径，先验证“下一步假设”）】\n" + out.String()
}

func stripHandoffBoilerplate(s string) string {
	for _, noise := range []string{
		"连续 4 次重复同一个动作且没有新增证据，已停止该路径；建议人工换攻击面或补充前置能力。",
		"连续 10 轮工具调用没有产生新的证据，已停止该路径；建议人工换攻击面或补充前置能力。",
		"已轮换全部攻击面且无新增证据，收题；建议人工补充前置能力。",
		"连续重复同一动作且无新证据，已轮换全部攻击面，收题；建议人工补充前置能力。",
		"连续 40 轮工具调用没有产生新的证据，已收题；建议人工换攻击面或补充前置能力。",
		"已达到模型请求预算",
		"已达到 token 预算",
		"已达到时间预算",
		"本轮公平轮转时段",
		"停止本轮以释放容器槽位",
		"flag 已提交并被赛事平台接受。",
		"智能体未返回结论，请检查模型配置或人工复核资产与漏洞数据。",
	} {
		s = strings.ReplaceAll(s, noise, "")
	}
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "；;，,。"))
}

func isHandoffActionTool(name string) bool {
	switch name {
	case "http_request", "http_raw", "run_checks", "path_scan", "port_scan", "exec_command":
		return true
	}
	return false
}

// sanitizeHandoffValue keeps already-submitted flag values out of the new task's
// prompt: models otherwise re-submit the accepted flag and waste turns/receipts.
// It is a display-level redaction only, not a flag-format detector.
func sanitizeHandoffValue(s string) string {
	low := strings.ToLower(s)
	if strings.Contains(low, "flag") && strings.Contains(s, "{") && strings.Contains(s, "}") {
		return "已出现疑似 flag 值（具体值已隐去，勿重复提交；继续寻找剩余 flag）"
	}
	return s
}

func clipHandoff(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "…"
}
