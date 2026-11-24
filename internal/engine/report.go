package engine

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"anqiong/internal/model"
)

var severityOrder = map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3, "info": 4}

var Version = "2.3.0"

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
	fmt.Fprintf(&b, "> 报告编号：%s  \n> 生成时间：%s  \n> 任务：%s（%s）  \n> 平台：黯穹 ANQIONG %s\n\n",
		task.ID, time.Now().Format("2006-01-02 15:04:05"), task.Name, task.ID, Version)
	b.WriteString("## 一、测试授权与范围\n\n")
	fmt.Fprintf(&b, "- 客户/单位：%s\n", fallback(project.Client, "未填写"))
	fmt.Fprintf(&b, "- 授权依据：%s\n", fallback(project.AuthorizationBasis, "未填写"))
	fmt.Fprintf(&b, "- 授权状态：%s\n", map[bool]string{true: "已确认书面授权", false: "未确认"}[project.Authorized])
	fmt.Fprintf(&b, "- 测试目标：\n")
	for _, t := range project.Targets {
		fmt.Fprintf(&b, "  - `%s`\n", t)
	}
	fmt.Fprintf(&b, "- 扫描端口：%s\n", portDisplay(task.Options))
	fmt.Fprintf(&b, "- 测试模式：%s\n\n", modeDisplay(task.Mode))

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
		if f.Remediation != "" {
			fmt.Fprintf(&b, "**修复建议**\n\n%s\n\n", f.Remediation)
		}
		if f.NextStep != "" {
			fmt.Fprintf(&b, "**下一步验证/利用建议**\n\n%s\n\n", f.NextStep)
		}
		b.WriteString("---\n\n")
	}

	b.WriteString("## 六、攻击链研判\n\n")
	b.WriteString(attackChain(findings))
	b.WriteString("\n\n")

	b.WriteString("## 七、说明\n\n")
	b.WriteString("1. 本报告由黯穹平台自动化引擎生成，所有结论均需安全工程师人工复核。\n")
	b.WriteString("2. 报告中不包含任何未授权目标的测试数据；敏感值已做脱敏处理。\n")
	b.WriteString("3. 建议在修复后使用平台的复测功能验证整改效果。\n\n")
	fmt.Fprintf(&b, "---\n\n*黯穹 ANQIONG · 全链自动化渗透作战平台 · %s*\n", time.Now().Format("2006-01-02 15:04:05"))
	return b.String()
}

func fallback(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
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
		steps = append(steps, "1. **情报收集**：还原泄露的源码/配置/备份，提取数据库连接串、云密钥、硬编码口令与内网资产。")
	}
	if has["weak_basic"] || has["weak_form_login"] || has["弱口令"] {
		steps = append(steps, "2. **初始访问**：使用弱口令登录后台或管理入口，寻找文件上传、模板编辑、数据导出等可执行能力。")
	}
	if has["actuator"] || has["未授权访问"] {
		steps = append(steps, "3. **凭据提取**：从 Actuator env/heapdump、未授权 API 与配置中提取凭据，评估同口令复用。")
	}
	if has["shiro"] || has["thinkphp"] || has["组件识别"] {
		steps = append(steps, "4. **组件利用**：确认中间件/框架版本，在授权范围内验证对应历史漏洞（Shiro、ThinkPHP 等）。")
	}
	if has["admin_panel"] || has["攻击面"] {
		steps = append(steps, "5. **后台利用**：枚举管理后台功能，重点检查上传、备份恢复、SQL 执行与命令执行类功能。")
	}
	if has["注入漏洞"] || has["文件读取"] || has["reflected_xss"] || has["sqli_error"] || has["path_traversal"] {
		steps = append(steps, "6. **参数级验证**：对反射 XSS、报错型 SQL 注入、路径穿越进行人工复核，确认可利用性与影响范围。")
	}
	if len(steps) == 0 {
		return "当前未形成明确攻击链。建议继续扩大端口与路径覆盖，或结合人工测试验证业务逻辑漏洞。"
	}
	steps = append(steps, fmt.Sprintf("%d. **横向与提权**：使用已获取凭据尝试 SSH/SMB/RDP/数据库横向，结合本地提权漏洞获取更高权限。", len(steps)+1))
	steps = append(steps, fmt.Sprintf("%d. **证据留存与复测**：对每个关键步骤保存请求响应证据，修复后执行复测关闭问题。", len(steps)+1))
	return strings.Join(steps, "\n")
}
