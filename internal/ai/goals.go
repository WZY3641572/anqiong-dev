package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strings"

	"anqiong/internal/model"
)

// 任务总览的目标账本。设计约束：
//   - 每次模型请求都重新读取，指挥员在运行中追加的短句下一轮就能看到；
//   - 渲染成固定顺序的紧凑块，长度有上限，避免把上下文撑爆；
//   - 状态只能由 update_goal 改，完成即消失于「待办」，但在总览页保留记录。

const (
	goalsBlockLimit   = 14
	goalsTextMaxRunes = 90
)

func clipRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

func goalStatusLabel(status string) string {
	switch status {
	case model.GoalPending:
		return "待处理"
	case model.GoalActive:
		return "进行中"
	case model.GoalDone:
		return "已完成"
	case model.GoalFailed:
		return "未达成"
	case model.GoalDropped:
		return "已放弃"
	default:
		return status
	}
}

// renderGoals 生成注入 system 消息的目标块。没有目标时返回空串。
func renderGoals(goals []*model.TaskGoal) string {
	if len(goals) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("【任务目标（总览页维护，每轮刷新；这是指挥员的直接意图，优先级高于 Planner 假设）】\n")
	shown := 0
	var constraints []string
	for _, g := range goals {
		if g.Kind == model.GoalKindConstraint {
			constraints = append(constraints, "- "+clipRunes(g.Text, goalsTextMaxRunes))
			continue
		}
		if shown >= goalsBlockLimit {
			continue
		}
		shown++
		fmt.Fprintf(&b, "- [%s] %s %s", goalStatusLabel(g.Status), g.ID, clipRunes(g.Text, goalsTextMaxRunes))
		if g.Status == model.GoalDone || g.Status == model.GoalFailed || g.Status == model.GoalDropped {
			b.WriteString("（已结束，不要重复做）")
		}
		if g.Source == "agent" {
			b.WriteString("（你此前自行拆分）")
		}
		b.WriteString("\n")
	}
	if len(constraints) > 0 {
		b.WriteString("约束（必须遵守，违反即视为任务失败）：\n")
		for i, c := range constraints {
			if i >= 6 {
				break
			}
			b.WriteString(c + "\n")
		}
	}
	if shown > 0 {
		b.WriteString("规则：待处理/进行中的目标必须实际推进；做完一项立刻 update_goal 标记 done 并写证据；" +
			"确实做不到才标 failed 并说明缺什么。不要新建同名目标。\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func goalsRevision(goals []*model.TaskGoal) string {
	h := fnv.New64a()
	for _, g := range goals {
		fmt.Fprintf(h, "%s|%s|%s|%d\n", g.ID, g.Status, g.Text, g.UpdatedAt.UnixNano())
	}
	return fmt.Sprintf("%x", h.Sum64())
}

// goalChangeDirective 在目标集合发生变化时插一条 user 消息，确保模型不会
// 因为 system 块被压缩或忽略而错过指挥员的新指令。
func goalChangeDirective(goals []*model.TaskGoal) string {
	var pending []string
	for _, g := range goals {
		if g.Kind != model.GoalKindGoal {
			continue
		}
		if g.Status == model.GoalPending || g.Status == model.GoalActive {
			pending = append(pending, fmt.Sprintf("- %s：%s", g.ID, clipRunes(g.Text, goalsTextMaxRunes)))
		}
	}
	if len(pending) == 0 {
		return ""
	}
	return "【指挥员更新了任务目标】当前未完成的目标：\n" + strings.Join(pending, "\n") +
		"\n先判断这些目标是否已被现有证据满足：满足就 update_goal 标记 done；未满足就把下一条动作对准其中优先级最高的一条，不要另起炉灶。"
}

// registerGoalTools 注册目标读写工具。add_goal 允许 Agent 自己拆子任务，
// update_goal 是唯一的状态变更入口，保证总览页与模型认知一致。
func (r *Runner) registerGoalTools(reg *Registry, project *model.Project, task *model.Task, logf func(level, format string, args ...any)) {
	reg.defs = append(reg.defs, toolDef("list_goals", "查询任务总览里的目标/子任务及状态。开始新一轮动作前先看这里，避免重复已完成的目标。",
		map[string]any{}, nil))
	reg.handlers["list_goals"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		goals, err := r.st.ListTaskGoals(task.ID)
		if err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		return toJSON(goals), false, ""
	}

	reg.defs = append(reg.defs, toolDef("add_goal",
		"把一个大目标拆成可独立验证的子任务并登记到任务总览。仅在目标确实需要多步、且现有目标未覆盖时使用；不要登记同义重复项。",
		map[string]any{
			"text": map[string]any{"type": "string", "description": "一句话子任务，尽量可验证"},
			"kind": map[string]any{"type": "string", "enum": []string{"goal", "constraint"}, "description": "goal=要做的事，constraint=必须遵守的限制"},
		}, []string{"text"}))
	reg.handlers["add_goal"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Text string `json:"text"`
			Kind string `json:"kind"`
		}
		_ = json.Unmarshal(args, &in)
		text := strings.TrimSpace(in.Text)
		if text == "" {
			return "ERROR: text 不能为空", false, ""
		}
		kind := strings.TrimSpace(in.Kind)
		if kind != model.GoalKindConstraint {
			kind = model.GoalKindGoal
		}
		existing, _ := r.st.ListTaskGoals(task.ID)
		for _, g := range existing {
			if strings.EqualFold(strings.TrimSpace(g.Text), text) {
				return "已存在同名目标 " + g.ID + "（" + goalStatusLabel(g.Status) + "），直接推进或 update_goal 即可", false, ""
			}
		}
		g := &model.TaskGoal{ProjectID: project.ID, TaskID: task.ID, Text: text, Kind: kind, Source: "agent", CreatedBy: "agent"}
		if err := r.st.InsertTaskGoal(g); err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		r.publishGoal(g)
		logf("ai", "Agent 自行拆分目标: %s", text)
		return "已登记目标 " + g.ID + "；完成后调用 update_goal 标记 done", false, ""
	}

	reg.defs = append(reg.defs, toolDef("update_goal",
		"更新目标状态。做完一项立即标 done 并写证据；做不到标 failed 并说明缺什么；被指挥员撤销的标 dropped。",
		map[string]any{
			"id":     map[string]any{"type": "string"},
			"status": map[string]any{"type": "string", "enum": []string{"pending", "active", "done", "failed", "dropped"}},
			"note":   map[string]any{"type": "string", "description": "完成证据或失败原因，一句话"},
		}, []string{"id", "status"}))
	reg.handlers["update_goal"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Note   string `json:"note"`
		}
		_ = json.Unmarshal(args, &in)
		g, err := r.st.GetTaskGoal(strings.TrimSpace(in.ID))
		if err != nil || g.TaskID != task.ID {
			return "ERROR: 目标不存在或不属于当前任务", false, ""
		}
		status := strings.ToLower(strings.TrimSpace(in.Status))
		switch status {
		case model.GoalPending, model.GoalActive, model.GoalDone, model.GoalFailed, model.GoalDropped:
		default:
			return "ERROR: 状态只能是 pending/active/done/failed/dropped", false, ""
		}
		g.Status = status
		if note := strings.TrimSpace(in.Note); note != "" {
			g.Note = note
		}
		if err := r.st.UpdateTaskGoal(g); err != nil {
			return "ERROR: " + err.Error(), false, ""
		}
		r.publishGoal(g)
		logf("ai", "目标[%s] %s：%s", status, g.Text, clipRunes(g.Note, 80))
		return "目标已更新为 " + goalStatusLabel(status) + "；总览页同步可见", false, ""
	}
}

func (r *Runner) publishGoal(g *model.TaskGoal) {
	if r.hub == nil || g == nil {
		return
	}
	r.hub.Publish(model.Event{Type: "goal", TaskID: g.TaskID, ProjectID: g.ProjectID,
		Data: map[string]any{"id": g.ID, "status": g.Status, "text": g.Text, "source": g.Source}})
}

// mirrorIntentGoal 把 Planner 拆出来的假设同步成总览页上的子任务，来源标记
// 为 agent。这样「总任务下发后 Agent 自己规划子任务」在界面可见，而不是
// 只藏在意图表里。
func (r *Runner) mirrorIntentGoal(project *model.Project, task *model.Task, in *model.Intent, logf func(level, format string, args ...any)) {
	if in == nil || strings.TrimSpace(in.Title) == "" {
		return
	}
	if existing, _ := r.st.ListTaskGoals(task.ID); len(existing) > 0 {
		for _, g := range existing {
			if g.Ref == in.ID {
				return
			}
		}
	}
	status := model.GoalPending
	note := ""
	switch in.Status {
	case model.IntentRunning:
		status = model.GoalActive
	case model.IntentDone:
		status = model.GoalDone
	case model.IntentBlocked:
		status = model.GoalFailed
		note = in.BlockedReason
	}
	g := &model.TaskGoal{ProjectID: project.ID, TaskID: task.ID, Text: in.Title, Kind: model.GoalKindGoal,
		Status: status, Source: "agent", Note: note, Ref: in.ID, CreatedBy: "planner"}
	if err := r.st.InsertTaskGoal(g); err != nil {
		logf("warn", "Planner 子任务入库失败: %v", err)
		return
	}
	r.publishGoal(g)
}

// syncPlannerGoals 每轮把 intent 的状态回写到对应子任务。指挥员手动改过的
// 目标（ref 为空）不受影响。
func (r *Runner) syncPlannerGoals(task *model.Task, goals []*model.TaskGoal) []*model.TaskGoal {
	refs := map[string]bool{}
	for _, g := range goals {
		if g.Ref != "" && g.Status != model.GoalDone && g.Status != model.GoalDropped && g.Status != model.GoalFailed {
			refs[g.Ref] = true
		}
	}
	if len(refs) == 0 {
		return goals
	}
	intents, err := r.st.ListIntents(task.ProjectID, task.ID, 100)
	if err != nil {
		return goals
	}
	byID := map[string]*model.Intent{}
	for _, in := range intents {
		byID[in.ID] = in
	}
	changed := false
	for _, g := range goals {
		if g.Ref == "" {
			continue
		}
		in := byID[g.Ref]
		if in == nil {
			continue
		}
		status := g.Status
		note := g.Note
		switch in.Status {
		case model.IntentRunning:
			status = model.GoalActive
		case model.IntentDone:
			status = model.GoalDone
			if in.Note != "" {
				note = in.Note
			}
		case model.IntentBlocked:
			status = model.GoalFailed
			if in.BlockedReason != "" {
				note = in.BlockedReason
			}
		}
		if status != g.Status || note != g.Note {
			g.Status, g.Note = status, note
			if err := r.st.UpdateTaskGoal(g); err == nil {
				changed = true
				r.publishGoal(g)
			}
		}
	}
	if changed {
		if latest, err := r.st.ListTaskGoals(task.ID); err == nil {
			return latest
		}
	}
	return goals
}
