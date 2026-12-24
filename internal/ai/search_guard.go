package ai

import (
	"encoding/json"
	"strings"
)

// search_attempts is a high-value recall tool, but reasoning models tend to
// spray it with speculative keywords (run 75423: 482 calls in 15 minutes on a
// single challenge, each returning up to 6 KB). That floods the context window,
// crowds out real attack actions, and burns millions of prompt tokens without
// producing new evidence. The guard keeps the tool available while forcing the
// agent back to target-facing actions after a small number of lookups.
const (
	maxSearchCallsPerTurn     = 3
	maxSearchCallsBetweenActs = 6
)

type searchGuard struct {
	inTurn      int
	sinceAction int
	seen        map[string]bool
}

func newSearchGuard() *searchGuard {
	return &searchGuard{seen: map[string]bool{}}
}

func (g *searchGuard) beginTurn() {
	g.inTurn = 0
}

// check decides whether a search_attempts call should be skipped. It returns a
// short, actionable hint for the model instead of a long error.
func (g *searchGuard) check(args string) (bool, string) {
	g.inTurn++
	query := searchAttemptsQuery(args)
	norm := normalizeSearchQuery(query)
	if g.inTurn > maxSearchCallsPerTurn {
		return true, "【检索限流】每轮模型回复最多执行 3 次 search_attempts。停止继续检索：立即用 http_request / http_raw / exec_command / port_scan 等动作工具验证一个具体假设；若已获得疑似 flag，立即 submit_flag。"
	}
	if norm != "" && g.seen[norm] {
		return true, "【重复检索已抑制】关键词「" + clipRunes(query, 80) + "」已在本任务检索过，结果未变化。不要重复调用 search_attempts，直接基于已有回执推进验证动作。"
	}
	if g.sinceAction >= maxSearchCallsBetweenActs {
		return true, "【检索限流】已连续检索 6 次而没有触达目标。停止从历史里找线索：立即调用 http_request / http_raw / exec_command / port_scan 对当前最高优先级假设做一次最小验证。"
	}
	if norm != "" {
		g.seen[norm] = true
	}
	g.sinceAction++
	return false, ""
}

func (g *searchGuard) observeTool(name string) {
	if isActionToolForRotation(name) || name == "submit_flag" {
		g.sinceAction = 0
	}
}

func searchAttemptsQuery(args string) string {
	var in struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal([]byte(args), &in); err != nil {
		return ""
	}
	return strings.TrimSpace(in.Query)
}

func normalizeSearchQuery(q string) string {
	return strings.ToLower(strings.Join(strings.Fields(q), " "))
}
