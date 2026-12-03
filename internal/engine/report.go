package engine

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"anqiong/internal/model"
	"anqiong/internal/store"
)

var severityOrder = map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3, "info": 4}

var Version = "2.8.0"

func severityName(s string) string {
	switch s {
	case "critical":
		return "严重"
	case "high":
		return "高危"
	case "medium":
		return "中危"
	case "low":
		return "低危"
	default:
		return "信息"
	}
}

func BuildReport(project *model.Project, task *model.Task, assets []*model.Asset, findings []*model.Finding) string {
	return BuildReportDocument(project, task, "", assets, findings, nil, model.DeliveryGate{Deliverable: true}, nil)
}

func BuildReportWithChains(project *model.Project, task *model.Task, assets []*model.Asset, findings []*model.Finding, chains []*model.Chain, gate model.DeliveryGate) string {
	return BuildReportDocument(project, task, "", assets, findings, chains, gate, nil)
}

// BuildReportDocument renders the deliverable report. reportID is the archived
// report's own ID; it is used as the report number so regenerating the same
// report never changes its identity (task IDs are not report IDs).
func BuildReportDocument(project *model.Project, task *model.Task, reportID string, assets []*model.Asset, findings []*model.Finding, chains []*model.Chain, gate model.DeliveryGate, audit *model.ScopeAudit, research ...*model.ResearchState) string {
	var researchState *model.ResearchState
	if len(research) > 0 {
		researchState = research[0]
	}
	sort.SliceStable(findings, func(i, j int) bool {
		oi, oj := severityOrder[findings[i].Severity], severityOrder[findings[j].Severity]
		if oi != oj {
			return oi < oj
		}
		return findings[i].CreatedAt.After(findings[j].CreatedAt)
	})
	counts := map[string]int{}
	for _, f := range findings {
		counts[f.Severity]++
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s — 渗透测试报告\n\n", project.Name)
	fmt.Fprintf(&b, "> 报告编号：%s  \n> 任务编号：%s  \n> 生成时间：%s  \n> 任务：%s（%s）  \n> 平台：黯穹 ANQIONG %s\n\n",
		reportNumber(reportID, task.ID), task.ID, time.Now().Format("2006-01-02 15:04:05 -07:00"), task.Name, task.ID, Version)
	b.WriteString("## 一、测试授权与范围\n\n")
	fmt.Fprintf(&b, "- 客户/单位：%s\n", fallback(project.Client, "未填写"))
	fmt.Fprintf(&b, "- 授权依据：%s\n", fallback(project.AuthorizationBasis, "未填写"))
	fmt.Fprintf(&b, "- 授权状态：%s\n", map[bool]string{true: "已确认书面授权", false: "未确认"}[project.Authorized])
	fmt.Fprintf(&b, "- 测试目标：\n")
	for _, t := range project.Targets {
		fmt.Fprintf(&b, "  - `%s`\n", t)
	}
	fmt.Fprintf(&b, "- 扫描端口：%s\n", portDisplay(task.Options))
	fmt.Fprintf(&b, "- 授权强度：%s（%s）\n", mandateStrengthText(project), strengthExplain(project))
	fmt.Fprintf(&b, "- 授权有效期：%s\n", mandateExpiryText(project))
	if project.PathScoped {
		fmt.Fprintf(&b, "- 路径约束：已启用，仅允许目标中声明的路径前缀\n")
	}
	fmt.Fprintf(&b, "- 测试模式：%s\n", modeDisplay(task.Mode))
	if audit != nil && audit.Total > 0 {
		fmt.Fprintf(&b, "- 边界拦截：本次任务共拒绝 **%d** 次越界请求（明细见本节末与审计日志）\n", audit.Total)
	}
	b.WriteString("\n")
	if audit != nil && audit.Total > 0 {
		b.WriteString("### 越界拦截记录\n\n")
		b.WriteString("| 时间 | 方法 | 目标 | 拒绝原因 |\n| --- | --- | --- | --- |\n")
		for _, d := range audit.Recent {
			fmt.Fprintf(&b, "| %s | %s | `%s` | %s |\n", d.CreatedAt.Local().Format("01-02 15:04:05"), d.Method, escapeCell(truncateText(d.URL, 90)), escapeCell(d.Reason))
		}
		if audit.Total > len(audit.Recent) {
			fmt.Fprintf(&b, "\n> 另有 %d 条记录未展开，可在平台审计日志中查询。\n", audit.Total-len(audit.Recent))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 二、执行摘要\n\n")
	fmt.Fprintf(&b, "本次任务共发现 **%d** 个资产、**%d** 个安全问题，其中严重 %d 个、高危 %d 个、中危 %d 个、低危 %d 个、信息 %d 个。\n\n",
		len(assets), len(findings), counts["critical"], counts["high"], counts["medium"], counts["low"], counts["info"])
	if task.AISummary != "" {
		b.WriteString("### 智能分析结论\n\n")
		b.WriteString(task.AISummary + "\n\n")
	}
	b.WriteString("| 严重级别 | 数量 |\n| --- | --- |\n")
	for _, sev := range []string{"critical", "high", "medium", "low", "info"} {
		fmt.Fprintf(&b, "| %s | %d |\n", severityName(sev), counts[sev])
	}
	b.WriteString("\n")
	if len(findings) > 0 {
		reviewCounts := map[string]int{}
		for _, f := range findings {
			status := f.ReviewStatus
			if status == "" {
				status = model.FindingReviewPending
			}
			reviewCounts[status]++
		}
		b.WriteString("### 独立复核\n\n")
		fmt.Fprintf(&b, "未复核 %d 条、已独立验证 %d 条、本轮未复现 %d 条、待补证 %d 条。复核结论与原始发现分开记录，原始发现不能自证。\n\n",
			reviewCounts[model.FindingReviewPending], reviewCounts[model.FindingReviewVerified],
			reviewCounts[model.FindingReviewNotReproduced], reviewCounts[model.FindingReviewNeedsEvidence])
	}

	b.WriteString("## 三、资产清单\n\n")
	if len(assets) == 0 {
		b.WriteString("未发现可记录资产。\n\n")
	} else {
		b.WriteString("| 类型 | 资产 | 端口 | 标题/指纹 |\n| --- | --- | --- | --- |\n")
		limit := len(assets)
		if limit > 200 {
			limit = 200
		}
		for _, a := range assets[:limit] {
			label := a.Value
			if a.URL != "" {
				label = a.URL
			}
			tech := strings.Join(a.Tech, ", ")
			if a.Title != "" {
				tech = strings.TrimSpace(a.Title + " " + tech)
			}
			fmt.Fprintf(&b, "| %s | %s | %d | %s |\n", a.Kind, escapeCell(label), a.Port, escapeCell(tech))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 四、漏洞总览\n\n")
	if len(findings) == 0 {
		b.WriteString("本次自动化检测未发现明确漏洞。建议结合人工测试扩大覆盖率。\n\n")
	} else {
		b.WriteString("| # | 级别 | 漏洞 | 地址 | 检查项 |\n| --- | --- | --- | --- | --- |\n")
		for i, f := range findings {
			fmt.Fprintf(&b, "| %d | %s | %s | %s | %s |\n", i+1, severityName(f.Severity), escapeCell(f.Title), escapeCell(f.URL), f.CheckID)
		}
		b.WriteString("\n")

		// Same check hitting several URLs (e.g. .git/config + .git/HEAD,
		// /actuator + /actuator/env) is one issue with many locations, not many
		// issues. Keep per-URL evidence in section five, but surface the merge
		// here so reviewers stop re-triaging the same root cause.
		if len(findings) > 1 {
			type findingGroup struct {
				check string
				title string
				urls  []string
			}
			groups := []*findingGroup{}
			byKey := map[string]*findingGroup{}
			for _, f := range findings {
				key := f.CheckID + "\x00" + f.Title
				g := byKey[key]
				if g == nil {
					g = &findingGroup{check: f.CheckID, title: f.Title}
					byKey[key] = g
					groups = append(groups, g)
				}
				g.urls = append(g.urls, f.URL)
			}
			merged := 0
			for _, g := range groups {
				if len(g.urls) > 1 {
					merged += len(g.urls) - 1
				}
			}
			if merged > 0 {
				fmt.Fprintf(&b, "**同源归并**：%d 条记录按「检查项 + 标题」归并后减少 %d 条重复条目；逐条证据仍保留在第五节。\n\n", len(findings), merged)
				b.WriteString("| 检查项 | 问题 | 影响地址数 | 地址 |\n| --- | --- | --- | --- |\n")
				for _, g := range groups {
					if len(g.urls) < 2 {
						continue
					}
					list := g.urls
					suffix := ""
					if len(list) > 3 {
						list = list[:3]
						suffix = fmt.Sprintf(" 等 %d 处", len(g.urls))
					}
					fmt.Fprintf(&b, "| %s | %s | %d | %s%s |\n", g.check, escapeCell(g.title), len(g.urls), escapeCell(strings.Join(list, "；")), suffix)
				}
				b.WriteString("\n")
			}
		}

	}
	b.WriteString("## 五、漏洞详情\n\n")
	if len(findings) == 0 {
		b.WriteString("无。\n\n")
	}
	for i, f := range findings {
		fmt.Fprintf(&b, "### 5.%d [%s] %s\n\n", i+1, severityName(f.Severity), f.Title)
		fmt.Fprintf(&b, "- **地址**：`%s`\n", f.URL)
		fmt.Fprintf(&b, "- **检查项**：`%s`\n", f.CheckID)
		fmt.Fprintf(&b, "- **分类**：%s\n", fallback(f.Category, "未分类"))
		if f.CVSS > 0 {
			fmt.Fprintf(&b, "- **CVSS**：%.1f\n", f.CVSS)
		}
		fmt.Fprintf(&b, "- **状态**：%s\n", statusName(f.Status))
		fmt.Fprintf(&b, "- **复核结论**：%s\n", reviewName(f.ReviewStatus))
		if f.ReviewedBy != "" || f.ReviewedAt != "" {
			who := fallback(f.ReviewedBy, "未记录")
			when := f.ReviewedAt
			if when == "" {
				when = "未记录"
			}
			fmt.Fprintf(&b, "- **复核人 / 时间**：%s / %s\n", who, when)
		}
		if f.ReviewNote != "" {
			fmt.Fprintf(&b, "\n> **复核说明**：%s\n\n", strings.ReplaceAll(f.ReviewNote, "\n", " "))
		}
		if f.ReviewRequest != "" || f.ReviewResponse != "" || f.ReviewNegativeControl != "" {
			b.WriteString("**复核证据副本**\n\n")
			if f.ReviewRequest != "" {
				fmt.Fprintf(&b, "复核请求：\n\n```http\n%s\n```\n\n", truncateText(f.ReviewRequest, 2000))
			}
			if f.ReviewResponse != "" {
				fmt.Fprintf(&b, "复核响应：\n\n```http\n%s\n```\n\n", truncateText(f.ReviewResponse, 2000))
			}
			if f.ReviewNegativeControl != "" {
				fmt.Fprintf(&b, "负对照：\n\n```text\n%s\n```\n\n", truncateText(f.ReviewNegativeControl, 1000))
			}
		}
		hash := f.EvidenceHash
		if hash == "" {
			hash = model.EvidenceDigest(f)
		}
		fmt.Fprintf(&b, "- **证据哈希（SHA-256）**：`%s`\n\n", hash)
		if f.Description != "" {
			fmt.Fprintf(&b, "**漏洞描述**\n\n%s\n\n", f.Description)
		}
		if f.Evidence != "" {
			fmt.Fprintf(&b, "**证据**\n\n```text\n%s\n```\n\n", sanitizeFence(f.Evidence))
		}
		if f.Request != "" {
			fmt.Fprintf(&b, "**原始请求**\n\n```http\n%s\n```\n\n", sanitizeFence(f.Request))
		}
		if f.Response != "" {
			fmt.Fprintf(&b, "**原始响应**\n\n```http\n%s\n```\n\n", sanitizeFence(f.Response))
		}
		if f.Remediation != "" {
			fmt.Fprintf(&b, "**修复建议**\n\n%s\n\n", f.Remediation)
		}
		if f.NextStep != "" {
			fmt.Fprintf(&b, "**下一步验证/利用建议**\n\n%s\n\n", f.NextStep)
		}
		b.WriteString("---\n\n")
	}

	b.WriteString("## 六、利用链与交付闸门\n\n")
	if len(chains) > 0 {
		b.WriteString("| 利用链 | 深度 | 状态 | 尝试 | 打穿 | 被拦 | 收口说明 |\n| --- | --- | --- | --- | --- | --- | --- |\n")
		for _, c := range chains {
			reason := c.CloseReason
			if reason == "" {
				reason = "—"
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %d | %d | %d | %s |\n",
				escapeCell(c.Title), escapeCell(c.DepthLabel), chainStatusText(c.Status),
				c.AttemptCount, c.ExploitedCount, c.BlockedCount, escapeCell(reason))
		}
		if gate.Open > 0 {
			fmt.Fprintf(&b, "\n> **交付闸门未通过**：仍有 %d 条利用链未收口。漏洞确认不等于交付完成。\n\n", gate.Open)
		} else {
			b.WriteString("\n> 交付闸门通过：所有利用链已收口或明确放弃。\n\n")
		}
	} else {
		b.WriteString("本次任务未建立利用链。建议对中高危漏洞建立利用链，记录从确认到实际影响的完整证据。\n\n")
	}

	b.WriteString("## 七、攻击链研判\n\n")
	b.WriteString(attackChain(findings))
	b.WriteString("\n\n")

	b.WriteString("## 八、研究状态与能力\n\n")
	if researchState == nil || (len(researchState.Facts) == 0 && len(researchState.Capabilities) == 0 && len(researchState.Intents) == 0) {
		b.WriteString("本次任务未记录结构化研究事实、能力或意图。\n\n")
	} else {
		b.WriteString("### 研究事实\n\n")
		if len(researchState.Facts) == 0 {
			b.WriteString("（未记录）\n\n")
		} else {
			b.WriteString("| 状态 | 置信度 | 事实 | 来源 | 版本 |\n| --- | --- | --- | --- | --- |\n")
			for _, f := range researchState.Facts {
				fmt.Fprintf(&b, "| %s | %s | %s | %s | v%d |\n", factStatusText(f.Status), f.Confidence,
					escapeCell(truncateText(f.Statement, 120)), escapeCell(truncateText(f.Source, 80)), maxInt(f.Version, 1))
			}
			b.WriteString("\n> `verified` 仅代表人工复核通过；`observed` 仍需独立验证，`refuted/stale` 不得作为后续动作前提。\n\n")
		}
		b.WriteString("### 能力状态\n\n")
		if len(researchState.Capabilities) == 0 {
			b.WriteString("（未记录）\n\n")
		} else {
			b.WriteString("| 状态 | 能力 | 类型 | 身份/入口 | 到期 |\n| --- | --- | --- | --- | --- |\n")
			for _, c := range researchState.Capabilities {
				entry := c.Identity
				if c.Entry != "" {
					if entry != "" {
						entry += " / "
					}
					entry += c.Entry
				}
				expiry := "未设"
				if c.ExpiresAt != nil && !c.ExpiresAt.IsZero() {
					expiry = c.ExpiresAt.Local().Format("2006-01-02 15:04")
				}
				fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", capabilityStatusText(c.EffectiveStatus()),
					escapeCell(truncateText(c.Name, 100)), escapeCell(c.Kind), escapeCell(truncateText(entry, 120)), expiry)
			}
			if researchState.Blocked > 0 {
				fmt.Fprintf(&b, "\n> 共有 %d 个 blocked/expired 能力；依赖它们的计划应标记为阻断，需先重新获取能力。\n\n", researchState.Blocked)
			}
		}
		b.WriteString("### Planner 意图\n\n")
		if len(researchState.Intents) == 0 {
			b.WriteString("（未记录）\n\n")
		} else {
			b.WriteString("| 状态 | 意图 | 依赖能力 | 动作 | 阻断原因 |\n| --- | --- | --- | --- | --- |\n")
			for _, it := range researchState.Intents {
				fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", intentStatusText(it.Status),
					escapeCell(truncateText(it.Title, 100)), escapeCell(truncateText(strings.Join(it.Requires, ", "), 80)),
					escapeCell(truncateText(it.Action, 100)), escapeCell(truncateText(it.BlockedReason, 80)))
			}
			if researchState.BlockedPlans > 0 {
				fmt.Fprintf(&b, "\n> 共有 %d 条意图被能力闸门阻断；需先重新获取对应能力，再 start_intent。\n\n", researchState.BlockedPlans)
			}
		}
	}

	b.WriteString("## 九、说明\n\n")
	b.WriteString("1. 本报告由黯穹平台自动化引擎生成，所有结论均需安全工程师人工复核。\n")
	b.WriteString("2. 报告中不包含任何未授权目标的测试数据；`Authorization`、`Cookie`、`Set-Cookie` 与口令类字段已做脱敏处理，原始报文按 1–2 KB 截断。\n")
	b.WriteString("3. 证据哈希算法：`SHA-256(check_id \\x00 title \\x00 url \\x00 evidence \\x00 request \\x00 response)`；任一字段被篡改哈希即失效，可在平台「证据校验」处复核。\n")
	b.WriteString("4. 建议在修复后使用平台的复测功能验证整改效果。\n\n")
	fmt.Fprintf(&b, "---\n\n*黯穹 ANQIONG · 全链自动化渗透作战平台 · %s*\n", time.Now().Format("2006-01-02 15:04:05"))
	return b.String()
}

func factStatusText(s string) string {
	switch s {
	case model.FactVerified:
		return "已复核"
	case model.FactRefuted:
		return "已推翻"
	case model.FactStale:
		return "已过期"
	default:
		return "观察"
	}
}

func capabilityStatusText(s string) string {
	switch s {
	case model.CapabilityActive:
		return "可用"
	case model.CapabilityBlocked:
		return "已阻断"
	case model.CapabilityExpired:
		return "已过期"
	default:
		return "未知"
	}
}

func intentStatusText(s string) string {
	switch s {
	case model.IntentPlanned:
		return "计划"
	case model.IntentRunning:
		return "执行中"
	case model.IntentDone:
		return "完成"
	case model.IntentFailed:
		return "失败"
	case model.IntentAbandoned:
		return "已放弃"
	case model.IntentBlocked:
		return "已阻断"
	default:
		return s
	}
}

func maxInt(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

func chainStatusText(s string) string {
	switch s {
	case model.ChainClosed:
		return "已收口"
	case model.ChainDropped:
		return "已放弃"
	default:
		return "进行中"
	}
}

func fallback(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func mandateStrengthText(p *model.Project) string {
	switch strings.ToLower(strings.TrimSpace(p.MandateStrength)) {
	case "read":
		return "read（只读侦察）"
	case "exploit":
		return "exploit（允许利用/写入）"
	default:
		return "active（主动探测）"
	}
}

func strengthExplain(p *model.Project) string {
	switch strings.ToLower(strings.TrimSpace(p.MandateStrength)) {
	case "read":
		return "仅 GET/HEAD/OPTIONS，不做提交类请求"
	case "exploit":
		return "允许 POST/PUT/PATCH/DELETE，仍需逐条比对范围"
	default:
		return "允许 GET/POST/PUT/PATCH，禁止 DELETE/TRACE/CONNECT"
	}
}

func mandateExpiryText(p *model.Project) string {
	if p.MandateExpiresAt == nil || p.MandateExpiresAt.IsZero() {
		return "未设置（按项目存续期）"
	}
	return p.MandateExpiresAt.Local().Format("2006-01-02 15:04")
}

func truncateText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// reportNumber derives a stable, human-readable report number from the archived
// report ID. Falls back to the task ID only for legacy reports that predate it.
func reportNumber(reportID, taskID string) string {
	id := reportID
	if strings.TrimSpace(id) == "" {
		id = taskID
	}
	id = strings.ToUpper(strings.ReplaceAll(id, "-", ""))
	if len(id) > 12 {
		id = id[:12]
	}
	if id == "" {
		return "ANQ-UNASSIGNED"
	}
	return "ANQ-" + id
}

// SnapshotChains loads the chain ledger and summarises the delivery gate, so
// the report archived at task completion reflects chains exactly like the
// on-demand regenerate endpoint does.
func SnapshotChains(st *store.Store, projectID, taskID string) ([]*model.Chain, model.DeliveryGate) {
	gate := model.DeliveryGate{ProjectID: projectID, Deliverable: true, Reasons: []string{}, Blocking: []model.GateItem{}}
	if st == nil {
		return nil, gate
	}
	chains, err := st.ListChains(projectID, taskID, "", 1000)
	if err != nil {
		return nil, gate
	}
	for _, c := range chains {
		attempts, blocked, exploited, last, _ := st.ChainStats(c.ID)
		c.AttemptCount, c.BlockedCount, c.ExploitedCount, c.LastVerdict = attempts, blocked, exploited, last
		c.IdleStreak, _ = st.IdleStreak(c.ID)
		c.StopLoss = c.IdleStreak >= 3
		c.HardStop = c.IdleStreak >= 6
		if c.StopLoss {
			gate.Reasons = append(gate.Reasons, fmt.Sprintf("利用链「%s」已连续 %d 次无打穿，进入止损轮", c.Title, c.IdleStreak))
		}
		gate.Chains++
		gate.Exploited += exploited
		gate.Blocked += blocked
		switch c.Status {
		case model.ChainClosed:
			gate.Closed++
		case model.ChainDropped:
			gate.Dropped++
		default:
			gate.Open++
			gate.Deliverable = false
			gate.Blocking = append(gate.Blocking, model.GateItem{ChainID: c.ID, Title: c.Title, Depth: c.Depth, Status: c.Status, Attempts: attempts})
		}
	}
	if gate.Open > 0 {
		gate.Reasons = append(gate.Reasons, fmt.Sprintf("%d 条利用链仍未收口", gate.Open))
	}
	return chains, gate
}

func portDisplay(opts model.TaskOptions) string {
	if strings.TrimSpace(opts.CustomPorts) != "" {
		return opts.CustomPorts
	}
	switch opts.Ports {
	case "", "top", "top100", "default":
		return "常用端口（Top 180）"
	case "full":
		return "全端口 1-65535"
	default:
		return opts.Ports
	}
}

func modeDisplay(mode string) string {
	switch mode {
	case "recon":
		return "侦察模式"
	case "ai":
		return "AI 自主模式"
	default:
		return "全量模式"
	}
}

func statusName(s string) string {
	switch s {
	case "confirmed":
		return "已确认"
	case "fixed":
		return "已修复"
	case "ignored":
		return "已忽略"
	default:
		return "待复核"
	}
}

func reviewName(s string) string {
	switch s {
	case model.FindingReviewVerified:
		return "已独立验证"
	case model.FindingReviewNotReproduced:
		return "本轮未复现"
	case model.FindingReviewNeedsEvidence:
		return "待补证"
	default:
		return "未复核"
	}
}

func escapeCell(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 160 {
		return s[:160] + "..."
	}
	return s
}

func sanitizeFence(s string) string {
	return strings.ReplaceAll(s, "```", "'''")
}

func attackChain(findings []*model.Finding) string {
	has := map[string]bool{}
	for _, f := range findings {
		has[f.Category] = true
		has[f.CheckID] = true
	}
	var steps []string
	if has["信息泄露"] || has["git_exposure"] || has["env_exposure"] || has["backup_files"] {
		steps = append(steps, "**情报收集**：还原泄露的源码/配置/备份，提取数据库连接串、云密钥、硬编码口令与内网资产。")
	}
	if has["weak_basic"] || has["weak_form_login"] || has["弱口令"] {
		steps = append(steps, "**初始访问**：使用弱口令登录后台或管理入口，寻找文件上传、模板编辑、数据导出等可执行能力。")
	}
	if has["actuator"] || has["未授权访问"] {
		steps = append(steps, "**凭据提取**：从 Actuator env/heapdump、未授权 API 与配置中提取凭据，评估同口令复用。")
	}
	if has["shiro"] || has["thinkphp"] || has["组件识别"] {
		steps = append(steps, "**组件利用**：确认中间件/框架版本，在授权范围内验证对应历史漏洞（Shiro、ThinkPHP 等）。")
	}
	if has["admin_panel"] || has["攻击面"] {
		steps = append(steps, "**后台利用**：枚举管理后台功能，重点检查上传、备份恢复、SQL 执行与命令执行类功能。")
	}
	if has["注入漏洞"] || has["文件读取"] || has["reflected_xss"] || has["sqli_error"] || has["path_traversal"] {
		steps = append(steps, "**参数级验证**：对反射 XSS、报错型 SQL 注入、路径穿越进行人工复核，确认可利用性与影响范围。")
	}
	if len(steps) == 0 {
		return "当前未形成明确攻击链。建议继续扩大端口与路径覆盖，或结合人工测试验证业务逻辑漏洞。"
	}
	steps = append(steps, "**横向与提权**：使用已获取凭据尝试 SSH/SMB/RDP/数据库横向，结合本地提权漏洞获取更高权限。")
	steps = append(steps, "**证据留存与复测**：对每个关键步骤保存请求响应证据，修复后执行复测关闭问题。")

	var b strings.Builder
	for i, s := range steps {
		fmt.Fprintf(&b, "%d. %s\n", i+1, s)
	}
	return strings.TrimRight(b.String(), "\n")
}
