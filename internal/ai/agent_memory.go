package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"anqiong/internal/model"
)

// 每个角色节点自行维护两个长期记忆文件：
//   - TOOLS.md       工具清单，上限 1200 字
//   - EXPERIENCE.md  可复用经验，上限 1600 字
//
// 文件保存在 <DataDir>/agent-memory/<scope>/<role>/ 下，scope 为赛事或项目；
// 同一节点在同一赛事/项目内跨任务、跨 worker、跨重启复用。写入前脱敏 flag
// 和凭据，超过字数上限时按行从最新条目向前保留，避免上下文膨胀。
const (
	agentToolsMemoryMaxRunes      = 1200
	agentExperienceMemoryMaxRunes = 1600
	agentToolsMemoryFile          = "TOOLS.md"
	agentExperienceMemoryFile     = "EXPERIENCE.md"
)

var (
	agentMemoryFlagRE   = regexp.MustCompile(`(?i)\b[a-z][a-z0-9_]{1,24}\{[^{}\r\n]{4,200}\}`)
	agentMemoryAnswerRE = regexp.MustCompile(`(?i)\b(?:flag|answer|secret)\s*[:=]\s*[^\s,;，。]{4,200}`)
	agentMemoryKeyRE    = regexp.MustCompile(`(?:sk-|ghp_|gho_|AKIA)[A-Za-z0-9_-]{8,}`)
	agentMemoryAuthRE   = regexp.MustCompile(`(?i)(bearer\s+|(?:token|api[_-]?key|password|passwd|secret|session|cookie)\s*[:=]\s*)([^\s,;]{6,})`)
)

func agentMemoryScope(task *model.Task) string {
	if task == nil {
		return "project_default"
	}
	if strings.TrimSpace(task.Options.CompetitionID) != "" {
		return "competition_" + safeID(task.Options.CompetitionID)
	}
	return "project_" + safeID(task.ProjectID)
}

func agentMemoryLimit(kind string) int {
	if kind == "experience" {
		return agentExperienceMemoryMaxRunes
	}
	return agentToolsMemoryMaxRunes
}

func agentMemoryFileName(kind string) string {
	if kind == "experience" {
		return agentExperienceMemoryFile
	}
	return agentToolsMemoryFile
}

func normalizeMemoryKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "tools", "tool", "工具", "工具清单":
		return "tools"
	case "experience", "exp", "经验", "经验教训":
		return "experience"
	default:
		return ""
	}
}

func agentMemoryDir(r *Runner, task *model.Task, role string) string {
	if r == nil || r.cfg == nil || strings.TrimSpace(r.cfg.DataDir) == "" {
		return ""
	}
	return filepath.Join(r.cfg.DataDir, "agent-memory", agentMemoryScope(task), safeID(role))
}

func agentMemoryCacheKey(task *model.Task, role, kind string) string {
	return agentMemoryScope(task) + "|" + safeID(role) + "|" + kind
}

func (r *Runner) readAgentMemoryRaw(task *model.Task, role, kind string) string {
	dir := agentMemoryDir(r, task, role)
	if dir == "" {
		if r == nil {
			return ""
		}
		r.memMu.Lock()
		defer r.memMu.Unlock()
		if r.mem == nil {
			return ""
		}
		return r.mem[agentMemoryCacheKey(task, role, kind)]
	}
	raw, err := os.ReadFile(filepath.Join(dir, agentMemoryFileName(kind)))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func (r *Runner) writeAgentMemoryRaw(task *model.Task, role, kind, content string) error {
	dir := agentMemoryDir(r, task, role)
	if dir == "" {
		if r == nil {
			return fmt.Errorf("记忆目录未配置")
		}
		r.memMu.Lock()
		if r.mem == nil {
			r.mem = map[string]string{}
		}
		r.mem[agentMemoryCacheKey(task, role, kind)] = content
		r.memMu.Unlock()
		return nil
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	target := filepath.Join(dir, agentMemoryFileName(kind))
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, []byte(content+"\n"), 0o640); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func sanitizeAgentMemory(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = agentMemoryFlagRE.ReplaceAllString(s, "[已脱敏疑似flag]")
	s = agentMemoryAnswerRE.ReplaceAllString(s, "[已脱敏疑似答案]")
	s = agentMemoryKeyRE.ReplaceAllString(s, "[已脱敏凭据]")
	s = agentMemoryAuthRE.ReplaceAllString(s, "${1}[已脱敏]")
	return strings.TrimSpace(s)
}

// compactAgentMemory 在超出字数上限时按行丢弃最早条目，保留最新内容；
// 单行超限时保留该行尾部，确保最终字数（rune）不超过 limit。
func compactAgentMemory(content string, limit int) (string, bool) {
	content = strings.TrimSpace(content)
	if limit <= 0 || len([]rune(content)) <= limit {
		return content, false
	}
	lines := strings.Split(content, "\n")
	kept := make([]string, 0, len(lines))
	used := 0
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		runes := []rune(line)
		cost := len(runes)
		if len(kept) > 0 {
			cost++
		}
		if used+cost > limit {
			if len(kept) == 0 {
				keep := limit - 1
				if keep < 1 {
					keep = 1
				}
				if keep > len(runes) {
					keep = len(runes)
				}
				tail := string(runes[len(runes)-keep:])
				if len([]rune(tail)) < limit {
					tail = "…" + tail
				}
				kept = append(kept, tail)
			}
			break
		}
		kept = append(kept, line)
		used += cost
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	return strings.Join(kept, "\n"), true
}

// AppendRoleExperience 把任务结果自动沉淀到指定角色节点的 EXPERIENCE.md，
// 与 Agent 主动调用 update_agent_memory 写入的记忆共用同一文件与字数上限。
// 这样即使 worker 在预算耗尽前忘记更新记忆，下一轮任务仍能继承已验证路径、
// 死路和下一步假设，形成跨任务/跨重启的可控经验累积。
func AppendRoleExperience(dataDir, scope, role, entry string) error {
	dataDir = strings.TrimSpace(dataDir)
	entry = sanitizeAgentMemory(entry)
	if dataDir == "" || entry == "" {
		return nil
	}
	role = normalizeRoleID(role)
	if role == "" || role == "evidence_verifier" {
		role = "ctf_solver"
	}
	scope = safeID(scope)
	dir := filepath.Join(dataDir, "agent-memory", scope, safeID(role))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	target := filepath.Join(dir, agentExperienceMemoryFile)
	existing := ""
	if raw, err := os.ReadFile(target); err == nil {
		existing = strings.TrimSpace(string(raw))
	}
	combined := entry
	if existing != "" {
		combined = existing + "\n" + entry
	}
	compacted, _ := compactAgentMemory(combined, agentExperienceMemoryMaxRunes)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, []byte(compacted+"\n"), 0o640); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

type agentMemorySnapshot struct {
	Role            string
	Scope           string
	Tools           string
	Experience      string
	ToolsChars      int
	ExperienceChars int
	ToolsLimit      int
	ExperienceLimit int
}

func (r *Runner) loadAgentMemorySnapshot(task *model.Task, role string) agentMemorySnapshot {
	role = normalizeRoleID(role)
	if role == "" {
		role = "pentest_solver"
	}
	snap := agentMemorySnapshot{
		Role: role, Scope: agentMemoryScope(task),
		ToolsLimit: agentToolsMemoryMaxRunes, ExperienceLimit: agentExperienceMemoryMaxRunes,
	}
	snap.Tools = r.readAgentMemoryRaw(task, role, "tools")
	snap.Experience = r.readAgentMemoryRaw(task, role, "experience")
	snap.ToolsChars = len([]rune(snap.Tools))
	snap.ExperienceChars = len([]rune(snap.Experience))
	return snap
}

func renderAgentMemoryBlock(snap agentMemorySnapshot) string {
	if snap.Role == "" {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "【角色节点长期记忆｜范围：%s｜角色：%s】\n", snap.Scope, snap.Role)
	fmt.Fprintf(&b, "- TOOLS.md 工具清单（%d/%d 字）：\n", snap.ToolsChars, snap.ToolsLimit)
	if strings.TrimSpace(snap.Tools) == "" {
		b.WriteString("（暂无，遇到稳定可复用的工具用法时调用 update_agent_memory 写入）\n")
	} else {
		b.WriteString(snap.Tools + "\n")
	}
	fmt.Fprintf(&b, "- EXPERIENCE.md 经验（%d/%d 字）：\n", snap.ExperienceChars, snap.ExperienceLimit)
	if strings.TrimSpace(snap.Experience) == "" {
		b.WriteString("（暂无，遇到可复用经验或失败教训时调用 update_agent_memory 写入）\n")
	} else {
		b.WriteString(snap.Experience + "\n")
	}
	b.WriteString("维护方式：调用 update_agent_memory（kind=tools|experience，mode=append|replace）维护本节点长期文件；超限自动保留最新条目，禁止写入 flag/凭据/隐私。")
	return b.String()
}

func (r *Runner) agentMemoryPromptBlock(task *model.Task, role string) string {
	if r == nil || task == nil {
		return ""
	}
	snap := r.loadAgentMemorySnapshot(task, role)
	if strings.TrimSpace(snap.Tools) == "" && strings.TrimSpace(snap.Experience) == "" {
		return ""
	}
	return renderAgentMemoryBlock(snap)
}

func (r *Runner) registerAgentMemoryTool(reg *Registry, task *model.Task, role string, logf func(level, format string, args ...any)) {
	if reg == nil || task == nil {
		return
	}
	role = normalizeRoleID(role)
	if role == "" || role == "evidence_verifier" {
		role = "pentest_solver"
	}
	reg.defs = append(reg.defs, toolDef("update_agent_memory",
		"维护当前角色节点的长期记忆文件：TOOLS.md 工具清单上限 1200 字、EXPERIENCE.md 经验上限 1600 字。记录稳定可复用的工具用法、参数坑、有效路径或失败教训；禁止写入 flag、token、密码、手机号等敏感信息。超限自动保留最新条目。",
		map[string]any{
			"kind":    map[string]any{"type": "string", "enum": []string{"tools", "experience"}, "description": "tools=工具清单，experience=可复用经验"},
			"mode":    map[string]any{"type": "string", "enum": []string{"append", "replace"}, "description": "append=追加到现有内容后（默认），replace=整体替换"},
			"content": map[string]any{"type": "string", "description": "要写入的短条目，建议一到三行、以 - 开头；不要写敏感信息"},
		}, []string{"kind", "content"}))
	reg.handlers["update_agent_memory"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Kind    string `json:"kind"`
			Mode    string `json:"mode"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数解析失败: " + err.Error(), false, ""
		}
		kind := normalizeMemoryKind(in.Kind)
		if kind == "" {
			return "ERROR: kind 只能是 tools 或 experience", false, ""
		}
		content := sanitizeAgentMemory(in.Content)
		if content == "" {
			return "ERROR: content 不能为空", false, ""
		}
		limit := agentMemoryLimit(kind)
		existing := r.readAgentMemoryRaw(task, role, kind)
		combined := content
		if strings.ToLower(strings.TrimSpace(in.Mode)) != "replace" && strings.TrimSpace(existing) != "" {
			combined = existing + "\n" + content
		}
		compacted, trimmed := compactAgentMemory(combined, limit)
		if err := r.writeAgentMemoryRaw(task, role, kind, compacted); err != nil {
			return "ERROR: 写入角色记忆失败: " + err.Error(), false, ""
		}
		chars := len([]rune(compacted))
		if logf != nil {
			logf("agent-memory", "%s/%s 已更新（%d/%d 字）", role, agentMemoryFileName(kind), chars, limit)
		}
		note := ""
		if trimmed {
			note = "；超出字数上限，已自动保留最新条目并压缩较早内容"
		}
		return fmt.Sprintf("已写入 %s/%s（%d/%d 字，剩余 %d 字%s）。当前内容：\n%s",
			role, agentMemoryFileName(kind), chars, limit, limit-chars, note, compacted), false, ""
	}
}
