package api

import (
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"time"

	"anqiong/internal/model"
)

// dynamicBudgetPolicy 是赛事级动态预算策略，存储在 settings 表里，按赛事隔离。
// 它参考公开榜单（前 N 名 Token 均值）给出总池，再由每题的分值/已拿 flag/失败
// 记录计算权重，动态切分软预算；本周实验模式 Unlimited=true 时不硬停 token 与
// 模型请求数，只保留平台要求的 60 分钟单题时间上限并由 Agent 自主申请追加。
type dynamicBudgetPolicy struct {
	Enabled                bool    `json:"enabled"`
	Mode                   string  `json:"mode,omitempty"`
	TotalTokens            int64   `json:"total_tokens"`
	LeaderboardAvgTokens   int64   `json:"leaderboard_avg_tokens,omitempty"`
	LeaderboardEntries     int     `json:"leaderboard_entries,omitempty"`
	LeaderboardSet         string  `json:"leaderboard_set,omitempty"`
	Source                 string  `json:"source,omitempty"`
	ReserveRatio           float64 `json:"reserve_ratio"`
	Unlimited              bool    `json:"unlimited"`
	BaseTaskTimeSeconds    int     `json:"base_task_time_seconds"`
	MaxTaskTimeSeconds     int     `json:"max_task_time_seconds"`
	MaxExtraMinutesPerCall int     `json:"max_extra_minutes_per_call"`
}

type budgetPolicyView struct {
	Policy         dynamicBudgetPolicy `json:"policy"`
	SpentTokens    int64               `json:"spent_tokens"`
	RemainingPool  int64               `json:"remaining_pool"`
	OpenChallenges int                 `json:"open_challenges"`
}

func budgetPolicyKey(competitionID string) string {
	return "budget_policy:" + competitionID
}

func (s *Server) loadBudgetPolicy(competitionID string) dynamicBudgetPolicy {
	raw := strings.TrimSpace(s.st.GetSetting(budgetPolicyKey(competitionID)))
	if raw == "" {
		return dynamicBudgetPolicy{}
	}
	var p dynamicBudgetPolicy
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return dynamicBudgetPolicy{}
	}
	if p.ReserveRatio < 0 || p.ReserveRatio >= 0.8 {
		p.ReserveRatio = 0.2
	}
	if p.BaseTaskTimeSeconds <= 0 {
		p.BaseTaskTimeSeconds = 2400
	}
	if p.MaxTaskTimeSeconds <= 0 || p.MaxTaskTimeSeconds < p.BaseTaskTimeSeconds {
		p.MaxTaskTimeSeconds = 3600
	}
	if p.MaxExtraMinutesPerCall <= 0 || p.MaxExtraMinutesPerCall > 30 {
		p.MaxExtraMinutesPerCall = 30
	}
	if p.TotalTokens <= 0 {
		p.TotalTokens = p.LeaderboardAvgTokens
	}
	if p.Mode == "" {
		if p.Unlimited {
			p.Mode = "unlimited_soft"
		} else {
			p.Mode = "dynamic"
		}
	}
	return p
}

// challengeBudgetWeight 体现真实比赛里的调度直觉：高价值题优先；已经拿到
// 部分 flag 的题说明攻击面已被撕开，权重提高避免在临门一脚时被收回资源；
// 曾经尝试失败过的题给轻微加成，防止重复踩同一道硬题消耗不了预算。
func challengeBudgetWeight(ch *model.CompetitionChallenge) float64 {
	if ch == nil {
		return 1
	}
	w := float64(ch.Points)
	if w < 100 {
		w = 100
	}
	if ch.AcceptedFlags > 0 {
		w *= 1.6
	}
	if ch.Status == model.ChallengeFailed {
		w *= 1.15
	}
	return w
}

// unlimitedTaskTimeSeconds 返回不限额度模式下的单任务时间预算：不设 40/60
// 分钟上限，直接给到赛事剩余总时长（最多 8 小时引擎上限），仅在赛事结束时停止。
func unlimitedTaskTimeSeconds(remaining time.Duration) int {
	const maxSeconds = 8 * 60 * 60
	secs := maxSeconds
	if remaining > 0 {
		usable := int((remaining - 2*time.Minute).Seconds())
		if usable < 60 {
			usable = int(remaining.Seconds())
			if usable < 30 {
				usable = 30
			}
		}
		if usable < secs {
			secs = usable
		}
	}
	if secs < 30 {
		secs = 30
	}
	return secs
}

// applyDynamicBudget 把赛事总池按当前未完成题目的权重切一块软预算给本题。
// 它只在赛事显式开启策略后生效；普通单题任务不会走到这里。
func (s *Server) applyDynamicBudget(comp *model.Competition, ch *model.CompetitionChallenge, opts *model.TaskOptions, remaining time.Duration) bool {
	if s == nil || comp == nil || ch == nil || opts == nil {
		return false
	}
	policy := s.loadBudgetPolicy(comp.ID)
	if !policy.Enabled {
		return false
	}
	base := policy.BaseTaskTimeSeconds
	if ch.Points >= 1000 {
		base += 300
	}
	if ch.AcceptedFlags > 0 {
		base += 300
	}
	maxTask := policy.MaxTaskTimeSeconds
	if base > maxTask {
		base = maxTask
	}
	if remaining > 0 {
		usable := remaining - 2*time.Minute
		if usable < 3*time.Minute {
			usable = remaining / 2
		}
		if usable < 3*time.Minute {
			usable = 3 * time.Minute
		}
		maxSecs := int(usable.Seconds())
		if base > maxSecs {
			base = maxSecs
		}
		if maxTask > maxSecs {
			maxTask = maxSecs
		}
	}
	if policy.Unlimited {
		// 渗透测试不限额度模式：Token、模型请求数与单题时间都不设业务上限，
		// 只保留引擎 8 小时上限和赛事剩余总时长。不再把单题压到 40/60 分钟。
		secs := unlimitedTaskTimeSeconds(remaining)
		base = secs
		maxTask = secs
	}
	if base < 180 {
		base = 180
	}
	if maxTask < base {
		maxTask = base
	}
	opts.TimeBudgetSeconds = base
	opts.MaxTimeBudgetSeconds = maxTask
	opts.BudgetPoolTotal = policy.TotalTokens
	opts.UnlimitedBudget = policy.Unlimited

	spent := s.st.CompetitionTokenSpend(comp.ID)
	poolRemaining := policy.TotalTokens - spent
	if poolRemaining < 0 {
		poolRemaining = 0
	}
	opts.BudgetPoolRemaining = poolRemaining

	var sumW, myW float64
	if list, err := s.st.ListChallenges(comp.ID); err == nil {
		for _, c := range list {
			if c == nil || c.Status == model.ChallengeSolved {
				continue
			}
			w := challengeBudgetWeight(c)
			sumW += w
			if c.ID == ch.ID {
				myW = w
			}
		}
	}
	if myW <= 0 {
		myW = challengeBudgetWeight(ch)
	}
	if sumW < myW || sumW <= 0 {
		sumW = myW
	}
	allocatable := float64(poolRemaining) * (1 - policy.ReserveRatio)
	share := int64(math.Round(allocatable * myW / sumW))
	if share < 400_000 {
		share = 400_000
	}
	if poolRemaining > 0 && share > poolRemaining {
		share = poolRemaining
	}
	opts.SoftTokenBudget = int(share)
	// 按平均每次模型调用约 1.5 万 token 折算成软请求参考数，只作为提醒，
	// 不是硬上限；真实请求数由时间上限和总量兜底。
	softReq := int(share / 15000)
	if softReq < 60 {
		softReq = 60
	}
	opts.SoftRequestBudget = softReq
	if policy.Unlimited {
		// 本周实验模式：请求/Token 都不硬切，软预算只用于系统提醒与 Agent
		// 自主判断是否 request_budget。
		opts.TokenBudget = 0
		opts.MaxModelRequests = 0
	} else {
		opts.TokenBudget = int(share)
		opts.MaxModelRequests = softReq
	}
	return true
}

func (s *Server) handleGetBudgetPolicy(w http.ResponseWriter, r *http.Request) {
	comp, err := s.st.GetCompetition(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "赛事不存在")
		return
	}
	policy := s.loadBudgetPolicy(comp.ID)
	spent := s.st.CompetitionTokenSpend(comp.ID)
	remaining := policy.TotalTokens - spent
	if remaining < 0 {
		remaining = 0
	}
	open := 0
	if list, err := s.st.ListChallenges(comp.ID); err == nil {
		for _, ch := range list {
			if ch != nil && ch.Status != model.ChallengeSolved {
				open++
			}
		}
	}
	writeJSON(w, http.StatusOK, budgetPolicyView{Policy: policy, SpentTokens: spent, RemainingPool: remaining, OpenChallenges: open})
}

func (s *Server) handleSetBudgetPolicy(w http.ResponseWriter, r *http.Request) {
	comp, err := s.st.GetCompetition(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "赛事不存在")
		return
	}
	var in dynamicBudgetPolicy
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if in.TotalTokens <= 0 {
		in.TotalTokens = in.LeaderboardAvgTokens
	}
	if in.TotalTokens <= 0 {
		fail(w, http.StatusBadRequest, "total_tokens 必须大于 0")
		return
	}
	if in.ReserveRatio < 0 || in.ReserveRatio >= 0.8 {
		in.ReserveRatio = 0.2
	}
	if in.BaseTaskTimeSeconds <= 0 {
		in.BaseTaskTimeSeconds = 2400
	}
	if in.MaxTaskTimeSeconds <= 0 || in.MaxTaskTimeSeconds < in.BaseTaskTimeSeconds {
		in.MaxTaskTimeSeconds = 3600
	}
	if in.MaxExtraMinutesPerCall <= 0 || in.MaxExtraMinutesPerCall > 30 {
		in.MaxExtraMinutesPerCall = 30
	}
	in.Enabled = true
	if in.Mode == "" {
		if in.Unlimited {
			in.Mode = "unlimited_soft"
		} else {
			in.Mode = "dynamic"
		}
	}
	raw, _ := json.Marshal(in)
	if err := s.st.SetSetting(budgetPolicyKey(comp.ID), string(raw)); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "competition.budget_policy", comp.ID, "更新动态预算策略")
	s.handleGetBudgetPolicy(w, r)
}
