package api

import (
	"encoding/json"
	"fmt"
	"strings"

	"anqiong/internal/model"
)

// priorTaskHandoff 把同一道题上一轮任务的作战简报、事实和最近动作交给新任务。
// 赛事任务的事实/简报按 task_id 隔离；若重启或部分 flag 续跑时丢掉这些信息，
// 新 Agent 会从零重踩几十次已验证无效的路径（run 75423 实测每轮重扫同题）。
//
// 注意 competition_challenges.project_id 可能为空（TSecBench 导入路径未填），
// 因此项目 ID 由调用方传入；候选任务从同项目的同名历史任务中挑选，避免仅依赖
// ch.TaskID 在连续重启后指向一个刚启动、尚未积累简报的新任务。
func (s *Server) priorTaskHandoff(projectID string, ch *model.CompetitionChallenge) string {
	if ch == nil || ch.TaskID == "" || ch.Status == model.ChallengeSolved {
		return ""
	}
	candidates := []string{ch.TaskID}
	wantName := "赛事解题 · " + ch.Title
	if tasks, err := s.st.ListTasks(projectID, 200); err == nil {
		for _, t := range tasks {
			if t == nil || t.ID == ch.TaskID || t.Name != wantName {
				continue
			}
			candidates = append(candidates, t.ID)
			if len(candidates) >= 8 {
				break
			}
		}
	}

	var brief struct {
		Facts    []string `json:"facts"`
		DeadEnds []string `json:"dead_ends"`
		Excluded []string `json:"excluded"`
		Next     []string `json:"next"`
	}
	for _, id := range candidates {
		raw := strings.TrimSpace(s.st.GetSetting("task_brief:" + id))
		if raw == "" {
			continue
		}
		var b struct {
			Facts    []string `json:"facts"`
			DeadEnds []string `json:"dead_ends"`
			Excluded []string `json:"excluded"`
			Next     []string `json:"next"`
		}
		if json.Unmarshal([]byte(raw), &b) != nil {
			continue
		}
		if len(b.Facts)+len(b.DeadEnds)+len(b.Excluded)+len(b.Next) == 0 {
			continue
		}
		brief = b
		break
	}
	if len(brief.Facts) == 0 {
		for _, id := range candidates {
			facts, err := s.st.ListFacts(projectID, id, 60)
			if err != nil {
				continue
			}
			for _, f := range facts {
				if f == nil || strings.TrimSpace(f.Statement) == "" {
					continue
				}
				brief.Facts = append(brief.Facts, strings.TrimSpace(f.Statement))
				if len(brief.Facts) >= 4 {
					break
				}
			}
			if len(brief.Facts) > 0 {
				break
			}
		}
	}

	// 选同题历史任务中“目标动作”最多的那一轮作为动作线索来源：新重启的
	// 任务只有浅层指纹探测，旧任务往往已经拿到 RCE/会话/内部地址，不能丢。
	var bestAttempts []*model.TaskAttempt
	bestActionCount := 0
	for _, id := range candidates {
		attempts, err := s.st.ListAttempts(id, 80)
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

	var out strings.Builder
	addSection := func(label string, items []string) {
		if len(items) == 0 {
			return
		}
		var section strings.Builder
		for i, it := range items {
			if i >= 4 {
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
	addSection("已确认事实", brief.Facts)
	addSection("已排除/已试无效（勿重试）", append(brief.Excluded, brief.DeadEnds...))
	addSection("上一轮下一步假设", brief.Next)

	var lines []string
	for _, a := range bestAttempts {
		if a == nil || !isHandoffActionTool(a.Tool) || strings.TrimSpace(a.Result) == "" {
			continue
		}
		line := fmt.Sprintf("%s %s → %s", a.Tool, clipHandoff(strings.Join(strings.Fields(a.Args), " "), 140), clipHandoff(strings.Join(strings.Fields(sanitizeHandoffValue(a.Result)), " "), 220))
		lines = append(lines, line)
		if len(lines) >= 3 {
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
