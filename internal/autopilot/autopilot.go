package autopilot

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"anqiong/internal/ai"
	"anqiong/internal/competition"
	"anqiong/internal/config"
	"anqiong/internal/engine"
	"anqiong/internal/events"
	"anqiong/internal/model"
	"anqiong/internal/store"
)

// Spec is the headless competition contract. It deliberately contains no
// browser, login, or UI fields: a container can start with this file and begin
// solving without a human clicking anything.
type Spec struct {
	Name               string                  `json:"name"`
	CompetitionID      string                  `json:"competition_id"`
	ProjectID          string                  `json:"project_id"`
	Targets            []string                `json:"targets"`
	AuthorizationBasis string                  `json:"authorization_basis"`
	Competition        *model.CompetitionDraft `json:"competition"`
	VPNConfig          string                  `json:"vpn_config"`
	VPNConfigPath      string                  `json:"vpn_config_path"`
	VPNUser            string                  `json:"vpn_user"`
	VPNPass            string                  `json:"vpn_pass"`
	ChallengeIDs       []string                `json:"challenge_ids"`
	MaxChallenges      int                     `json:"max_challenges"`
	TimeBudgetSeconds  int                     `json:"time_budget_seconds"`
	TokenBudget        int                     `json:"token_budget"`
	PollSeconds        int                     `json:"poll_seconds"`
	Provider           *ProviderSpec           `json:"provider"`
}

type ProviderSpec struct {
	Name        string  `json:"name"`
	Kind        string  `json:"kind"`
	BaseURL     string  `json:"base_url"`
	Model       string  `json:"model"`
	APIKey      string  `json:"api_key"`
	Temperature float64 `json:"temperature"`
	Enabled     bool    `json:"enabled"`
}

type Runner struct {
	cfg    *config.Config
	st     *store.Store
	hub    *events.Hub
	engine *engine.Manager
	comp   *competition.Manager
	ai     *ai.Runner
}

func New(cfg *config.Config, st *store.Store, hub *events.Hub, eng *engine.Manager, comp *competition.Manager, aiRunner *ai.Runner) *Runner {
	return &Runner{cfg: cfg, st: st, hub: hub, engine: eng, comp: comp, ai: aiRunner}
}

func LoadSpec(path string) (*Spec, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Spec
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("解析 task-file: %w", err)
	}
	return &s, nil
}

// Run is the headless entry point. It returns only after all created challenge
// tasks are terminal or the global budget expires. Progress is written to
// stdout as JSON lines so a CI/container log can be parsed without a UI.
func (r *Runner) Run(ctx context.Context, spec *Spec, logf func(format string, args ...any)) error {
	if spec == nil {
		return fmt.Errorf("task-file 为空")
	}
	if logf == nil {
		logf = func(format string, args ...any) { fmt.Printf(format+"\n", args...) }
	}
	if spec.TimeBudgetSeconds <= 0 {
		spec.TimeBudgetSeconds = 8 * 3600
	}
	if spec.TokenBudget <= 0 {
		spec.TokenBudget = 2_000_000
	}
	if spec.PollSeconds <= 0 {
		spec.PollSeconds = 10
	}
	if spec.Provider != nil {
		if err := r.ensureProvider(spec.Provider); err != nil {
			return err
		}
	}
	if spec.VPNConfigPath != "" && strings.TrimSpace(spec.VPNConfig) == "" {
		b, err := os.ReadFile(spec.VPNConfigPath)
		if err != nil {
			return fmt.Errorf("读取 vpn_config_path: %w", err)
		}
		spec.VPNConfig = string(b)
	}
	comp, err := r.ensureCompetition(ctx, spec, logf)
	if err != nil {
		return err
	}
	if strings.TrimSpace(spec.CompetitionID) != "" {
		comp, err = r.st.GetCompetition(spec.CompetitionID)
		if err != nil {
			return fmt.Errorf("读取赛事失败: %w", err)
		}
	}
	if comp == nil {
		return fmt.Errorf("task-file 必须提供 competition_id 或 competition 配置")
	}
	if comp.ProjectID == "" {
		return fmt.Errorf("赛事没有绑定项目")
	}
	if len(spec.Targets) > 0 {
		if _, err := r.comp.ImportTargets(comp.ID, spec.Targets, false); err != nil {
			return fmt.Errorf("任务文件目标导入授权范围失败: %w", err)
		}
	}
	vpnCfg := strings.TrimSpace(spec.VPNConfig)
	_ = vpnCfg // 配置已在 CreateFromDraft 时保存；这里保留字段用于兼容直接挂载文件的调用方。
	if comp.VPNProfileID != "" {
		if comp.VPNStatus == model.VPNRunning {
			logf(`{"event":"vpn","status":"already_running","competition":"%s"}`, comp.ID)
		} else {
			if err := r.comp.ConnectVPN(ctx, comp.ID); err != nil {
				return fmt.Errorf("VPN 连接失败: %w", err)
			}
			logf(`{"event":"vpn","status":"connected","competition":"%s"}`, comp.ID)
		}
	}
	if len(spec.ChallengeIDs) == 0 {
		if _, err := r.comp.SyncChallenges(ctx, comp.ID); err != nil {
			logf(`{"event":"sync_warning","error":%q}`, err.Error())
		}
	}
	challenges, err := r.st.ListChallenges(comp.ID)
	if err != nil {
		return err
	}
	selected := selectChallenges(challenges, spec)
	if len(selected) == 0 {
		return fmt.Errorf("没有可执行的题目（可能都已 solved 或被 challenge_ids 过滤）")
	}
	deadline := time.Now().Add(time.Duration(spec.TimeBudgetSeconds) * time.Second)
	created := []string{}
	for _, ch := range selected {
		if ctx.Err() != nil || time.Now().After(deadline) {
			break
		}
		task, err := r.createChallengeTask(ctx, comp, ch, spec)
		if err != nil {
			logf(`{"event":"challenge_error","challenge":%q,"error":%q}`, ch.Title, err.Error())
			continue
		}
		created = append(created, task.ID)
		logf(`{"event":"challenge_started","challenge":%q,"challenge_id":"%s","task_id":"%s","points":%d}`,
			ch.Title, ch.ID, task.ID, ch.Points)
	}
	logf(`{"event":"queue_created","count":%d}`, len(created))
	if len(created) == 0 {
		return fmt.Errorf("没有成功创建任何解题任务")
	}
	// The engine's semaphore bounds actual concurrency; here we only wait.
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		active := false
		for _, id := range created {
			t, err := r.st.GetTask(id)
			if err != nil {
				continue
			}
			if t.Status == model.TaskQueued || t.Status == model.TaskRunning {
				active = true
				break
			}
		}
		if !active {
			break
		}
		if time.Now().After(deadline) {
			logf(`{"event":"budget_exhausted","time_budget_seconds":%d}`, spec.TimeBudgetSeconds)
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(spec.PollSeconds) * time.Second):
		}
	}
	r.printResult(comp, created, logf)
	return nil
}

func (r *Runner) ensureProvider(p *ProviderSpec) error {
	if strings.TrimSpace(p.BaseURL) == "" || strings.TrimSpace(p.Model) == "" {
		return fmt.Errorf("provider 需要 base_url 和 model")
	}
	providers, _ := r.st.ListProviders()
	for _, existing := range providers {
		if existing.Name == p.Name && existing.BaseURL == p.BaseURL && existing.Model == p.Model {
			return nil
		}
	}
	kind := p.Kind
	if kind == "" {
		kind = "openai"
	}
	enabled := p.Enabled
	if !enabled {
		enabled = true
	}
	provider := &model.Provider{
		Name: p.Name, Kind: kind, BaseURL: p.BaseURL, Model: p.Model,
		Temperature: p.Temperature, Enabled: enabled,
	}
	if provider.Name == "" {
		provider.Name = "headless-" + p.Model
	}
	if err := r.st.CreateProvider(provider, p.APIKey); err != nil {
		return fmt.Errorf("创建模型端点失败: %w", err)
	}
	return nil
}

func (r *Runner) ensureCompetition(ctx context.Context, spec *Spec, logf func(string, ...any)) (*model.Competition, error) {
	if strings.TrimSpace(spec.CompetitionID) != "" {
		return r.st.GetCompetition(spec.CompetitionID)
	}
	draft := spec.Competition
	if draft == nil {
		// A minimal inline draft makes a simple task file still usable.
		draft = &model.CompetitionDraft{Name: spec.Name, Platform: "generic", Targets: spec.Targets}
	}
	if len(draft.Challenges) == 0 && len(spec.Targets) > 0 {
		draft.Challenges = append(draft.Challenges, model.CompetitionChallengeDraft{
			ExternalID: "headless-1", Title: fallbackName(spec.Name), Target: spec.Targets[0], Points: 100,
		})
	}
	if strings.TrimSpace(draft.AuthorizationBasis) == "" {
		draft.AuthorizationBasis = spec.AuthorizationBasis
	}
	comp, err := r.comp.CreateFromDraft(ctx, draft, spec.VPNConfig, spec.VPNUser, spec.VPNPass, "headless")
	if err != nil {
		return nil, err
	}
	logf(`{"event":"competition_created","competition_id":"%s","project_id":"%s"}`, comp.ID, comp.ProjectID)
	return comp, nil
}

func selectChallenges(all []*model.CompetitionChallenge, spec *Spec) []*model.CompetitionChallenge {
	wanted := map[string]bool{}
	for _, id := range spec.ChallengeIDs {
		if id = strings.TrimSpace(id); id != "" {
			wanted[id] = true
		}
	}
	out := []*model.CompetitionChallenge{}
	for _, ch := range all {
		if ch.Status == model.ChallengeSolved {
			continue
		}
		if len(wanted) > 0 {
			if !wanted[ch.ID] && !wanted[ch.ExternalID] {
				continue
			}
		}
		out = append(out, ch)
	}
	// ListChallenges already sorts points DESC; keep a stable title tie-break.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Points == out[j].Points {
			return out[i].Title < out[j].Title
		}
		return out[i].Points > out[j].Points
	})
	if spec.MaxChallenges > 0 && len(out) > spec.MaxChallenges {
		out = out[:spec.MaxChallenges]
	}
	return out
}

func (r *Runner) activeChallengeTask(projectID, challengeID string) *model.Task {
	tasks, err := r.st.ListTasks(projectID, 500)
	if err != nil {
		return nil
	}
	for _, t := range tasks {
		if t.Options.ChallengeID != challengeID {
			continue
		}
		if t.Status == model.TaskQueued || t.Status == model.TaskRunning {
			return t
		}
	}
	return nil
}

func (r *Runner) createChallengeTask(ctx context.Context, comp *model.Competition, ch *model.CompetitionChallenge, spec *Spec) (*model.Task, error) {
	if existing := r.activeChallengeTask(comp.ProjectID, ch.ID); existing != nil {
		return existing, nil
	}
	if strings.TrimSpace(ch.Target) == "" {
		started, err := r.comp.StartChallenge(ctx, ch.ID)
		if err != nil {
			return nil, fmt.Errorf("题目没有目标且启动容器失败: %w", err)
		}
		ch = started
	}
	if strings.TrimSpace(ch.Target) == "" {
		return nil, fmt.Errorf("题目没有目标地址")
	}
	if err := r.comp.EnsureTarget(comp.ID, ch.Target); err != nil {
		return nil, fmt.Errorf("目标无法进入授权范围: %w", err)
	}
	opts := model.TaskOptions{
		Targets: []string{ch.Target}, Ports: "top", Timeout: 4, Intensity: "normal", MaxHosts: 4,
		AI: true, Crawl: boolPtr(true), Subdomain: boolPtr(false), ActiveChecks: boolPtr(true),
		CompetitionID: comp.ID, ChallengeID: ch.ID,
		TimeBudgetSeconds: spec.TimeBudgetSeconds, TokenBudget: spec.TokenBudget, Resume: true,
	}
	task := &model.Task{ProjectID: comp.ProjectID, Name: "赛事解题 · " + ch.Title, Mode: "ai", Options: opts, CreatedBy: "headless"}
	if err := r.st.CreateTask(task); err != nil {
		return nil, err
	}
	_ = r.st.SetChallengeTask(ch.ID, task.ID, model.ChallengeSolving)
	if err := r.engine.Start(task.ID); err != nil {
		_ = r.st.SetChallengeTask(ch.ID, task.ID, model.ChallengeFailed)
		return nil, err
	}
	return task, nil
}

func (r *Runner) printResult(comp *model.Competition, taskIDs []string, logf func(string, ...any)) {
	solved, score, tokens := 0, 0, 0
	for _, id := range taskIDs {
		t, err := r.st.GetTask(id)
		if err == nil {
			tokens += t.TokensTotal
		}
	}
	if latest, err := r.st.GetCompetition(comp.ID); err == nil {
		solved, score = latest.SolvedCount, latest.Score
	}
	payload, _ := json.Marshal(map[string]any{
		"event": "result", "competition_id": comp.ID, "tasks": len(taskIDs),
		"solved": solved, "score": score, "tokens": tokens,
	})
	logf("%s", string(payload))
}

func boolPtr(v bool) *bool { return &v }

func fallbackName(name string) string {
	if strings.TrimSpace(name) == "" {
		return "headless challenge"
	}
	return name
}

// ResolveDataDir is a tiny helper used by the CLI to keep relative task-file
// paths anchored to the process working directory, not to a UI session.
func ResolveDataDir(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
