package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"anqiong/internal/ai"
	"anqiong/internal/competition"
	"anqiong/internal/model"
)

// autopilotState 是赛事自动批量解题的进程内状态。任务本身仍由 engine 持久化，
// 因此服务重启后可以从任务表恢复；这里只保存当前队列的进度。
type autopilotState struct {
	Running       bool      `json:"running"`
	Stopping      bool      `json:"stopping"`
	Competition   string    `json:"competition_id"`
	Current       string    `json:"current_challenge_id,omitempty"`
	CurrentTitle  string    `json:"current_title,omitempty"`
	CurrentTask   string    `json:"current_task_id,omitempty"`
	Total         int       `json:"total"`
	Done          int       `json:"done"`
	Active        int       `json:"active"`
	MaxConcurrent int       `json:"max_concurrent"`
	RetryFailed   bool      `json:"retry_failed"`
	MinPoints     int       `json:"min_points,omitempty"`
	MaxPoints     int       `json:"max_points,omitempty"`
	StartedAt     time.Time `json:"started_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	LastError     string    `json:"last_error,omitempty"`
}

func (s *Server) handleAutopilotStatus(w http.ResponseWriter, r *http.Request) {
	competitionID := r.PathValue("id")
	if _, err := s.st.GetCompetition(competitionID); err != nil {
		fail(w, http.StatusNotFound, "赛事不存在")
		return
	}
	s.autoMu.Lock()
	st := s.autos[competitionID]
	if st == nil {
		st = &autopilotState{Competition: competitionID}
	}
	out := *st
	s.autoMu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleStartAutopilot(w http.ResponseWriter, r *http.Request) {
	var in struct {
		MaxChallenges int  `json:"max_challenges"`
		MaxConcurrent int  `json:"max_concurrent"`
		StopOnFail    bool `json:"stop_on_fail"`
		RetryFailed   bool `json:"retry_failed"`
		MinPoints     int  `json:"min_points"`
		MaxPoints     int  `json:"max_points"`
		// RemainingMinutes lets the caller pass the real contest clock. The
		// task budget then shrinks instead of running into a dead platform.
		RemainingMinutes int `json:"remaining_minutes"`
		// FairRotationMinutes 控制不限额度模式下的槽位公平轮转：0=按剩余时间
		// 与待跑题数自动计算时段；正数=指定每个容器时段；负数=关闭轮转。
		FairRotationMinutes int `json:"fair_rotation_minutes"`
	}
	_ = decode(r, &in)
	if in.MaxChallenges < 0 {
		fail(w, http.StatusBadRequest, "max_challenges 不能为负数")
		return
	}
	if in.MaxConcurrent <= 0 {
		in.MaxConcurrent = 3
	}
	if in.MaxConcurrent > 8 {
		in.MaxConcurrent = 8
	}
	competitionID := r.PathValue("id")
	comp, err := s.st.GetCompetition(competitionID)
	if err != nil {
		fail(w, http.StatusNotFound, "赛事不存在")
		return
	}
	if spec := competition.ParseGuide(comp.GuideText); spec.MaxConcurrent > 0 && in.MaxConcurrent > spec.MaxConcurrent {
		in.MaxConcurrent = spec.MaxConcurrent
	}
	challenges, err := s.st.ListChallenges(competitionID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	pending := 0
	for _, ch := range challenges {
		if ch.Status == model.ChallengeSolved {
			continue
		}
		if ch.Status == model.ChallengeFailed && !in.RetryFailed {
			continue
		}
		if !pointsInRange(ch.Points, in.MinPoints, in.MaxPoints) {
			continue
		}
		pending++
	}
	if pending == 0 {
		fail(w, http.StatusBadRequest, "没有待解题的题目")
		return
	}
	// 有 VPN 档案时必须已连接；否则容器地址可能根本不可达，批量跑只会浪费任务。
	if profile, _ := s.st.GetVPNProfileByCompetition(competitionID); profile != nil && profile.ID != "" {
		if status, _, _ := s.comp.VPNRuntime(competitionID); status != model.VPNRunning {
			fail(w, http.StatusBadRequest, "赛事 VPN 未连接，请先在赛事中心连接 VPN")
			return
		}
	}
	s.autoMu.Lock()
	if old := s.autos[competitionID]; old != nil && old.Running {
		s.autoMu.Unlock()
		fail(w, http.StatusConflict, "该赛事已有自动解题队列在运行")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Hour)
	now := time.Now().UTC()
	state := &autopilotState{
		Running: true, Competition: competitionID, Total: len(challenges), Done: 0,
		MaxConcurrent: in.MaxConcurrent, RetryFailed: in.RetryFailed,
		MinPoints: in.MinPoints, MaxPoints: in.MaxPoints, StartedAt: now, UpdatedAt: now,
	}
	for _, ch := range challenges {
		if ch.Status == model.ChallengeSolved {
			state.Done++
		}
	}
	state.Current = ""
	state.CurrentTitle = ""
	state.CurrentTask = ""
	s.autos[competitionID] = state
	s.autosStop[competitionID] = cancel
	s.autoMu.Unlock()

	var remaining time.Duration
	if in.RemainingMinutes > 0 {
		remaining = time.Duration(in.RemainingMinutes) * time.Minute
	}
	go s.runAutopilot(ctx, comp, state, in.MaxChallenges, in.MaxConcurrent, in.StopOnFail, in.RetryFailed, in.MinPoints, in.MaxPoints, remaining, in.FairRotationMinutes)
	writeJSON(w, http.StatusAccepted, state)
}

func (s *Server) handleStopAutopilot(w http.ResponseWriter, r *http.Request) {
	competitionID := r.PathValue("id")
	s.autoMu.Lock()
	state := s.autos[competitionID]
	cancel := s.autosStop[competitionID]
	running, stopping := false, false
	if state != nil && state.Running {
		state.Stopping = true
		state.LastError = "已请求停止"
		state.UpdatedAt = time.Now().UTC()
	}
	if state != nil {
		running, stopping = state.Running, state.Stopping
	}
	s.autoMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if state == nil {
		if _, err := s.st.GetCompetition(competitionID); err != nil {
			fail(w, http.StatusNotFound, "赛事不存在")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "running": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "running": running, "stopping": stopping})
}

func pointsInRange(points, minPoints, maxPoints int) bool {
	if minPoints > 0 && points < minPoints {
		return false
	}
	if maxPoints > 0 && points > maxPoints {
		return false
	}
	return true
}

// prioritizeReusableChallenges 把已有目标地址（容器仍 available）的题排到队首。
// 服务重启/自动解题重启时，平台侧活跃容器数可能仍为 3，但队列前面是尚未启动
// 的新题；新题调用 /challenges/start 会一直 409 max active，而真正能直接复用
// 已有容器续跑的部分得分题被挤在后面。稳定分区后先填满可复用容器，再启动新题。
func prioritizeReusableChallenges(queue []*model.CompetitionChallenge) []*model.CompetitionChallenge {
	if len(queue) < 2 {
		return queue
	}
	out := make([]*model.CompetitionChallenge, 0, len(queue))
	for _, ch := range queue {
		if strings.TrimSpace(ch.Target) != "" {
			out = append(out, ch)
		}
	}
	for _, ch := range queue {
		if strings.TrimSpace(ch.Target) == "" {
			out = append(out, ch)
		}
	}
	return out
}

// orderAutopilotQueue 决定首轮派题顺序。公平轮转开启时，先接管仍有活跃
// 容器的题和已有部分 flag 的题，其余按 easy→medium→hard、单 flag 优先、
// 低分优先排序：先用有限槽位把 19 道单 flag 题全部验证一遍，再回到长链题，
// 避免 run 81241 中 3 个槽位被 5 道高分多 flag 题占满、25 题零调度的饥饿。
// 关闭轮转时保持旧的“可复用容器优先”顺序，便于回滚和已有部署兼容。
func orderAutopilotQueue(queue []*model.CompetitionChallenge, fairRotation bool) []*model.CompetitionChallenge {
	if !fairRotation {
		return prioritizeReusableChallenges(queue)
	}
	out := append([]*model.CompetitionChallenge(nil), queue...)
	difficultyRank := func(s string) int {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "easy":
			return 0
		case "medium":
			return 1
		case "hard":
			return 2
		default:
			return 1
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		ar, br := strings.TrimSpace(a.Target) != "", strings.TrimSpace(b.Target) != ""
		if ar != br {
			return ar
		}
		// 已有容器（Target）优先复用；其余题里从未启动过的题（TaskID 为空）
		// 必须先于已尝试过的题拿到一次容器。否则重启后已有部分 flag 的题会因
		// 优先级靠前反复续跑，长链新高分题可能整场 0 任务、0 token 直到终局。
		au, bu := strings.TrimSpace(a.TaskID) == "", strings.TrimSpace(b.TaskID) == ""
		if au != bu {
			return au
		}
		ap, bp := a.AcceptedFlags > 0, b.AcceptedFlags > 0
		if ap != bp {
			return ap
		}
		ad, bd := difficultyRank(a.Difficulty), difficultyRank(b.Difficulty)
		if ad != bd {
			return ad < bd
		}
		if a.FlagCount != b.FlagCount {
			return a.FlagCount < b.FlagCount
		}
		if a.Points != b.Points {
			return a.Points < b.Points
		}
		return a.Title < b.Title
	})
	return out
}

// promoteNeverStartedChallenges 在每次有任务结束、槽位重新补题时，把仍未启动过
// 的题提升到队首，优先于已有 Target 的续跑题和其他已尝试题。仅把从未启动题放在
// “已有 Target 题之后”仍会饥饿：run 83439 中 3 个可复用题正好填满槽位，pace-21/22
// 在 409/503 退避后直到终局仍是 0 任务。容器释放后立即让未覆盖题先拿到槽位，
// 已尝试题保持原相对顺序，随后再复用 Target 容器。
func promoteNeverStartedChallenges(queue []*model.CompetitionChallenge) []*model.CompetitionChallenge {
	if len(queue) < 2 {
		return queue
	}
	out := make([]*model.CompetitionChallenge, 0, len(queue))
	// 从未启动只看 TaskID：赛事开赛时预先写入 Target（如内部平台已启动的
	// 场景/固定附件入口）的题同样尚未派过任务，必须保留并优先调度，不能因为
	// Target 非空被漏掉或在重排时整题丢失。
	for _, ch := range queue {
		if strings.TrimSpace(ch.TaskID) == "" {
			out = append(out, ch)
		}
	}
	for _, ch := range queue {
		if strings.TrimSpace(ch.TaskID) != "" && strings.TrimSpace(ch.Target) != "" {
			out = append(out, ch)
		}
	}
	for _, ch := range queue {
		if strings.TrimSpace(ch.TaskID) != "" && strings.TrimSpace(ch.Target) == "" {
			out = append(out, ch)
		}
	}
	return out
}

func hasNeverStartedChallenge(queue []*model.CompetitionChallenge) bool {
	for _, ch := range queue {
		if strings.TrimSpace(ch.TaskID) == "" {
			return true
		}
	}
	return false
}

const (
	startConflictPriorityRetries = 3
	startResourcePriorityRetries = 3
	// startResourceFailBurstLimit 限定单次补槽中连续 503 后转入全局退避的阈值。
	// 平台偶尔只对某一道题的容器启动返回 503，若第一次 503 就冻结整个 fill，
	// 会把其他已就绪题目和空槽一起拖住数分钟。先跳过失败题尝试后续题；只有
	// 连续多道题都 503（更像平台整体容量不足）才对该轮补槽做有界退避。
	startResourceFailBurstLimit = 4
	startResourceInitialBackoff = 20 * time.Second
	startResourceSecondBackoff  = 30 * time.Second
	startResourceMaxBackoff     = 45 * time.Second
	// neverStartedPriorityMaxWait 是空槽优先等待从未启动题的上限。容器刚释放时
	// 409/503 可能持续几十秒；在窗口内每次补槽都重新提升未启动题，避免一次
	// 退避就把它轮转到队尾、让已尝试题占满槽位直到终局。超过窗口后允许其他题
	// 先跑，防止单题平台异常永久冻结并发（仍会在下一次轮转重新获得优先权）。
	neverStartedPriorityMaxWait = 3 * time.Minute
	// startPendingPollBackoff 是确认 TSecBench pending 容器的短轮询间隔。
	// 503 resource_unavailable 后容器往往已在远端排队；单次列表查询只读，
	// 8 秒确认一次能尽快接管刚就绪的容器，同时避免重复 /start 与误 close。
	startPendingPollBackoff = 8 * time.Second
	// startPendingPollLimit 限制同一道题连续确认次数，防止远端 pending 卡死
	// 时长期挡住其他候选（约 2 分钟）；超过后放回队尾，等回到队首再确认。
	startPendingPollLimit = 15
)

// isStartResourceUnavailable 识别 TSecBench 启动容器时的瞬时资源不足。
// 平台返回 HTTP 503 resource_unavailable 时，这既不是某道题永久失败，也不应
// 计入“连续启动失败 20 次就停止 autopilot”的硬故障阈值；容器槽位释放后仍可
// 恢复派题。否则 16 道待启动题会在约 6 分钟内触发误停，整场评测空转。
func isStartResourceUnavailable(errMsg string) bool {
	low := strings.ToLower(errMsg)
	return strings.Contains(low, "http 503") ||
		strings.Contains(low, "resource_unavailable") ||
		strings.Contains(low, "resource not ready")
}

// isStartPending 识别“容器已经在远端排队启动”的确认结果。它和普通 503 不同：
// 远端槽位已被这题占用，调度器应短轮询等它 available 并接管，而不是继续向
// 其他题发 /start（只会收到更多 503）或立刻 close。
func isStartPending(errMsg string) bool {
	low := strings.ToLower(errMsg)
	return strings.Contains(low, "正在启动") ||
		strings.Contains(low, "container_status=pending") ||
		strings.Contains(low, "container_status=starting")
}

// startResourceBackoff 给平台 503 资源不足做有界退避：20s → 30s → 45s。
// 保留轮转队列，让调度器在容量恢复时能尽快换到可启动的题，同时避免空转刷
// /start；退避有界也保证活跃容器释放后 45 秒内就能补位。
func startResourceBackoff(level int) time.Duration {
	switch {
	case level <= 1:
		return startResourceInitialBackoff
	case level == 2:
		return startResourceSecondBackoff
	default:
		return startResourceMaxBackoff
	}
}

// requeueAfterStartConflict 在远端返回 max active / HTTP 409 时决定队列顺序。
// 对原本没有 target、必须靠 /start 才能创建的题，先连续优先重试若干次，避免
// 每次撞上刚释放但尚未回收的容器名额后被放到队尾直到赛事结束；超过次数后
// 仍退回队尾，保证不会长期阻塞其他可跑题。
func requeueAfterStartConflict(queue []*model.CompetitionChallenge, ch *model.CompetitionChallenge, hadTarget bool, attempts int) []*model.CompetitionChallenge {
	if !hadTarget && strings.TrimSpace(ch.Target) == "" && attempts <= startConflictPriorityRetries {
		return append([]*model.CompetitionChallenge{ch}, queue...)
	}
	return append(queue, ch)
}

// requeueAfterResourceUnavailable 在远端返回 HTTP 503 resource_unavailable 时
// 保留“从未启动题”的队列优先级。503 是全局瞬时容量不足，不是该题自身失败；
// 若像旧逻辑那样直接把它放到队尾，所有已尝试题（甚至已有部分 flag 的题）都会
// 排在它前面，重启后的首轮优先级在一次 503 后即失效，导致从未启动的题一直
// 0 任务直到终局。重试若干次仍不可用时再退回队尾，避免长期阻塞其他题。
func requeueAfterResourceUnavailable(queue []*model.CompetitionChallenge, ch *model.CompetitionChallenge, attempts int) []*model.CompetitionChallenge {
	if strings.TrimSpace(ch.TaskID) != "" || attempts > startResourcePriorityRetries {
		return append(queue, ch)
	}
	// 保持队首的“可复用容器”和“其他从未启动题”在前，把当前题插在它们之后、
	// 所有已尝试题之前，让同批未启动题轮换尝试，而不是某一题独占退避窗口。
	insertAt := 0
	for insertAt < len(queue) {
		q := queue[insertAt]
		if strings.TrimSpace(q.Target) == "" && strings.TrimSpace(q.TaskID) != "" {
			break
		}
		insertAt++
	}
	out := make([]*model.CompetitionChallenge, 0, len(queue)+1)
	out = append(out, queue[:insertAt]...)
	out = append(out, ch)
	out = append(out, queue[insertAt:]...)
	return out
}

// requeueResourceUnavailableFailures 把同一轮补槽中因 503 暂存的题重新并入队列。
// 未超过优先重试额度的从未启动题仍排在已尝试题之前；超过额度后退回队尾，避免
// 单题长期阻塞其他题。attempts 中对应计数在退回队尾后清零，后续轮次重新获得
// 一次有限优先机会。
func requeueResourceUnavailableFailures(queue, failed []*model.CompetitionChallenge, attempts map[string]int) []*model.CompetitionChallenge {
	for _, ch := range failed {
		if ch == nil {
			continue
		}
		n := attempts[ch.ID]
		queue = requeueAfterResourceUnavailable(queue, ch, n)
		if n > startResourcePriorityRetries {
			delete(attempts, ch.ID)
		}
	}
	return queue
}

// shouldBackoffAfterResourceBurst 决定本轮补槽是否停止继续尝试并进入全局退避。
// 连续 503 达到阈值，或队列已没有其他候选可换时退避，防止整体故障下刷 /start。
func shouldBackoffAfterResourceBurst(burst, limit, remaining int) bool {
	return burst >= limit || remaining == 0
}

// fairRotationSlice 计算一个容器时段的长度：把剩余总槽位时间按待跑题数均分，
// 只取其中约 60% 做首轮片长，预留约 40% 给高价值题的续跑；显式配置优先。
// 它只安排“哪个题先用容器”，不会限制题目累计 Token、请求或最终可续跑时长。
func fairRotationSlice(remaining time.Duration, slots, pending, configuredMinutes int) time.Duration {
	if configuredMinutes < 0 || remaining <= 6*time.Minute {
		return 0
	}
	maxSlice := remaining - 2*time.Minute
	if maxSlice < 3*time.Minute {
		return 0
	}
	if configuredMinutes > 0 {
		d := time.Duration(configuredMinutes) * time.Minute
		if d > maxSlice {
			d = maxSlice
		}
		return d
	}
	if slots <= 0 || pending <= slots {
		return 0
	}
	totalSlotTime := remaining * time.Duration(slots)
	share := totalSlotTime / time.Duration(pending) * 3 / 5
	if share < 12*time.Minute {
		share = 12 * time.Minute
	}
	if share > 45*time.Minute {
		share = 45 * time.Minute
	}
	if share > maxSlice {
		share = maxSlice
	}
	return share.Round(time.Minute)
}

func effectivePartialFollowup(action partialFlagAction, fairRotation bool) partialFlagAction {
	if fairRotation && action == partialFollowupResume {
		return partialFollowupDefer
	}
	return action
}

func shouldRequeueAfterRotation(productive bool, elapsed, slice, remaining time.Duration, maxChallenges int) bool {
	if !productive || maxChallenges > 0 {
		return false
	}
	if remaining > 0 && remaining < 6*time.Minute {
		return false
	}
	if slice > 0 && elapsed < slice/2 {
		return false
	}
	return true
}

func (s *Server) runAutopilot(ctx context.Context, comp *model.Competition, state *autopilotState, maxChallenges, maxConcurrent int, stopOnFail, retryFailed bool, minPoints, maxPoints int, remaining time.Duration, fairRotationMinutes int) {
	defer func() {
		s.autoMu.Lock()
		state.Running = false
		state.Stopping = false
		state.Current = ""
		state.CurrentTitle = ""
		state.CurrentTask = ""
		state.Active = 0
		state.UpdatedAt = time.Now().UTC()
		delete(s.autosStop, comp.ID)
		s.autoMu.Unlock()
	}()
	if maxConcurrent <= 0 {
		maxConcurrent = 3
	}
	if err := s.comp.CheckGuideHealth(ctx, comp.ID); err != nil {
		s.setAutoError(state, "VPN 健康检查失败，未启动任何题目: "+err.Error())
		return
	}
	challenges, err := s.st.ListChallenges(comp.ID)
	if err != nil {
		s.setAutoError(state, "读取题目失败: "+err.Error())
		return
	}
	queue := make([]*model.CompetitionChallenge, 0, len(challenges))
	for _, ch := range challenges {
		if ch.Status == model.ChallengeSolved {
			continue
		}
		if ch.Status == model.ChallengeFailed && !retryFailed {
			continue
		}
		if !pointsInRange(ch.Points, minPoints, maxPoints) {
			continue
		}
		queue = append(queue, ch)
	}
	// 公平轮转（默认自动）时按“易到难 + 单 flag 优先”排首轮，并在任务结束
	// 后把可继续推进的题放回队尾，让 30 道题都拿到容器，而不是少数长链题
	// 占满 3 个槽位直到赛事结束。负数配置可回退旧的“可复用容器优先”顺序。
	fairRotation := fairRotationMinutes >= 0 && remaining > 0
	queue = orderAutopilotQueue(queue, fairRotation)
	type job struct {
		ch        *model.CompetitionChallenge
		task      *model.Task
		startedAt time.Time
		slice     time.Duration
	}
	active := map[string]*job{}
	partialRetries := map[string]int{}
	partialBest := map[string]int{}
	startConflicts := map[string]int{}
	resourcePriorityRetries := map[string]int{}
	pendingPolls := map[string]int{}
	attempted := 0
	consecutiveStartFails := 0
	resourceUnavailableLevel := 0
	slotConflicts := 0
	var backpressureUntil time.Time
	var unstartedPrioritySince time.Time
	// 模型端点整体不可用时进入指数退避：保留题目容器与 solving 状态，等模型
	// 恢复后再继续。禁止像 12-24 run 75423 那样反复重开 0 token 任务：CodeBuddy
	// 配额耗尽叠加部分 flag 续跑 key 误用 task ID，35 分钟空转了 407 个任务。
	var outageUntil time.Time
	outageLevel := 0
	startedAt := time.Now()
	remainingNow := func() time.Duration {
		if remaining <= 0 {
			return 0
		}
		left := remaining - time.Since(startedAt)
		if left < 0 {
			return 0
		}
		return left
	}
	fill := func() {
		if time.Now().Before(outageUntil) {
			// 模型端点正在退避窗口内，不派新题、不烧容器。
			return
		}
		if time.Now().Before(backpressureUntil) {
			// Remote instance slots are full; retrying immediately would only
			// burn start requests. The wait loop re-invokes fill every 5s, so
			// backpressure resolves as soon as an active task closes its slot.
			return
		}
		if fairRotation && len(active) < maxConcurrent && hasNeverStartedChallenge(queue) {
			if unstartedPrioritySince.IsZero() {
				unstartedPrioritySince = time.Now()
			}
			if time.Since(unstartedPrioritySince) < neverStartedPriorityMaxWait {
				// 每次真正有槽位可补时都重新提升未启动题，而不是只在任务收尾
				// 批处理结束后做一次。409/503 退避会把它临时放到队尾，若下次
				// fill 不重新提升，已尝试题会在容器释放瞬间抢走全部槽位。
				queue = promoteNeverStartedChallenges(queue)
			}
		} else if !hasNeverStartedChallenge(queue) {
			unstartedPrioritySince = time.Time{}
		}
		// 503 只暂存失败题并继续尝试同轮后续候选，避免平台单题启动失败
		// 冻结所有空槽；fill 返回时再按“未启动优先、超额轮转队尾”并回队列。
		var failed503 []*model.CompetitionChallenge
		defer func() {
			queue = requeueResourceUnavailableFailures(queue, failed503, resourcePriorityRetries)
		}()
		for len(active) < maxConcurrent && len(queue) > 0 {
			if maxChallenges > 0 && attempted >= maxChallenges {
				return
			}
			if left := remainingNow(); remaining > 0 && left < 4*time.Minute {
				// Starting a challenge with less than four minutes left only
				// burns a container slot and a start/close pair.
				failed503 = nil
				queue = nil
				return
			}
			ch := queue[0]
			queue = queue[1:]
			if ch.Status == model.ChallengeSolved {
				continue
			}
			// 已有任务时先接管它，避免对同一容器重复发起 AI。
			if ch.Status == model.ChallengeSolving && ch.TaskID != "" {
				if t, err := s.st.GetTask(ch.TaskID); err == nil && t != nil && !isTerminalTask(t.Status) {
					active[t.ID] = &job{ch: ch, task: t, startedAt: time.Now()}
					attempted++
					continue
				}
			}
			attempted++
			slice := time.Duration(0)
			if fairRotation {
				slice = fairRotationSlice(remainingNow(), maxConcurrent, len(active)+len(queue)+1, fairRotationMinutes)
			}
			hadTarget := strings.TrimSpace(ch.Target) != ""
			task, err := s.createChallengeTaskWithSchedule(ctx, comp, ch, comp.CreatedBy, remainingNow(), slice)
			if err != nil {
				// 启动失败不占「本次最多题数」名额：原实现先 attempted++ 再
				// create，失败题回队尾后会把名额吃掉（2026-12-17 cvebench-17
				// 实测错过了 7 题上限的第 7 个名额，并让 active=0 的循环空转）。
				attempted--
				errMsg := err.Error()
				if strings.Contains(errMsg, "HTTP 409") || strings.Contains(errMsg, "max active") {
					// 平台活跃容器暂满属于瞬时背压。尚未取得 target 的题需要
					// /start 成功后才能进入任务队列；若每次 409 都把它放到队尾，
					// 它会反复撞上刚关闭容器尚未释放的瞬时名额（run 82084 的
					// pace-22 因此 0 任务、0 token、3 个 flag 全未调度）。
					// 先在名额释放窗口内优先重试同一题，连续失败后再轮转到队尾，
					// 同时避免永久堵住其他题。
					startConflicts[ch.ID]++
					if queue = requeueAfterStartConflict(queue, ch, hadTarget, startConflicts[ch.ID]); !hadTarget && startConflicts[ch.ID] <= startConflictPriorityRetries {
						backpressureUntil = time.Now().Add(2 * time.Second)
						s.setAutoError(state, "远端实例名额暂满，优先重试未启动题「"+ch.Title+"」")
						return
					}
					delete(startConflicts, ch.ID)
					slotConflicts++
					if slotConflicts < len(queue) {
						continue
					}
					backpressureUntil = time.Now().Add(45 * time.Second)
					s.setAutoError(state, "远端实例名额暂满，45 秒后重试「"+ch.Title+"」")
					return
				}
				delete(startConflicts, ch.ID)
				if isStartPending(errMsg) {
					// 远端已确认该题容器处于 pending/starting：第三槽已被它占用，
					// 继续对后面的题发 /start 只会换来更多 503，甚至让启动中的容器
					// 被误 close。固定该题短轮询，等远端 available 后由 StartChallenge
					// 直接接管地址；超过确认上限才轮转到队尾，避免单题卡死整条队列。
					consecutiveStartFails = 0
					pendingPolls[ch.ID]++
					if pendingPolls[ch.ID] <= startPendingPollLimit {
						queue = append([]*model.CompetitionChallenge{ch}, queue...)
						backpressureUntil = time.Now().Add(startPendingPollBackoff)
						s.setAutoError(state, fmt.Sprintf("「%s」远端容器正在启动（pending），%s 后确认并接管：%s", ch.Title, startPendingPollBackoff, errMsg))
						return
					}
					delete(pendingPolls, ch.ID)
					queue = append(queue, ch)
					backpressureUntil = time.Now().Add(startResourceMaxBackoff)
					s.setAutoError(state, fmt.Sprintf("「%s」远端容器启动确认超过 %d 次，先轮转到队尾稍后继续确认", ch.Title, startPendingPollLimit))
					return
				}
				if isStartResourceUnavailable(errMsg) {
					// 平台 503 resource_unavailable 时容器很可能已在远端排队 pending，
					// 不是题面失败，更不是容量永久不足。只对当前题做一次确认式重试，
					// 不再一轮连打 4 道题（每次还触发 bestEffortClose，8 请求/45 秒）
					// 把平台故障放大成持续空转；20→30→45 秒退避，3 次后轮转到队尾。
					resourceUnavailableLevel++
					delay := startResourceBackoff(resourceUnavailableLevel)
					consecutiveStartFails = 0
					resourcePriorityRetries[ch.ID]++
					failed503 = append(failed503, ch)
					backpressureUntil = time.Now().Add(delay)
					s.setAutoError(state, fmt.Sprintf("远端实例暂时不可用（HTTP 503），%s 后确认「%s」容器状态并重试（保留 pending 容器不误关）：%s", delay, ch.Title, errMsg))
					return
				}
				resourceUnavailableLevel = 0
				s.setAutoError(state, "启动「"+ch.Title+"」失败: "+errMsg)
				consecutiveStartFails++
				// 3.5 把失败题放回队首，遇到一道持续 503 的题就会永久挡住
				// 后面 30 多道可跑的题（CVE-Bench 16 号实测）。改为放回队尾
				// 并短暂退避，让调度器继续尝试下一题；只有连续大量失败才
				// 判定赛事服务整体不可用。
				if consecutiveStartFails >= 20 {
					failed503 = nil
					s.setAutoError(state, "连续 20 次启动失败，判定赛事服务不可用，停止派题: "+errMsg)
					queue = nil
					return
				}
				queue = append(queue, ch)
				backpressureUntil = time.Now().Add(20 * time.Second)
				if stopOnFail {
					failed503 = nil
					queue = nil
					return
				}
				return
			}
			delete(startConflicts, ch.ID)
			delete(resourcePriorityRetries, ch.ID)
			consecutiveStartFails = 0
			resourceUnavailableLevel = 0
			slotConflicts = 0
			delete(pendingPolls, ch.ID)
			active[task.ID] = &job{ch: ch, task: task, startedAt: time.Now(), slice: slice}
			s.autoMu.Lock()
			state.Current = ch.ID
			state.CurrentTitle = ch.Title
			state.CurrentTask = task.ID
			state.Active = len(active)
			state.LastError = ""
			state.UpdatedAt = time.Now().UTC()
			s.autoMu.Unlock()
		}
		if len(failed503) > 0 && len(active) < maxConcurrent {
			delay := startResourceBackoff(resourceUnavailableLevel)
			backpressureUntil = time.Now().Add(delay)
			s.setAutoError(state, fmt.Sprintf("远端实例暂时不可用（HTTP 503），%s 后重试本轮暂存的 %d 道题", delay, len(failed503)))
		}
	}
	for {
		if ctx.Err() != nil {
			s.setAutoError(state, "自动解题已停止")
			return
		}
		fill()
		if len(active) == 0 {
			// An empty active set is only terminal when nothing is left to try.
			// 3.4.5 broke out of the loop here unconditionally, so any early
			// return from fill() — 45s backpressure, a transient start error, or
			// the 4-minute guard — silently ended the run with a full queue.
			// That is exactly how 62387 stopped twice (19:38 and 20:59) with 28
			// challenges still pending.
			if len(queue) == 0 {
				return
			}
			if maxChallenges > 0 && attempted >= maxChallenges {
				// 名额已用满但队列还在：原先会每 5 秒空转一次且 running 永真。
				s.setAutoError(state, "已达到本次最多题数上限")
				return
			}
			if left := remainingNow(); remaining > 0 && left < 3*time.Minute {
				s.setAutoError(state, "赛程剩余不足 3 分钟，停止派题")
				return
			}
			select {
			case <-ctx.Done():
				s.setAutoError(state, "自动解题已停止")
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		finished := make([]string, 0, len(active))
		for id := range active {
			if t, err := s.st.GetTask(id); err == nil && t != nil && autoTaskFinished(t.Status, s.engine.IsRunning(id)) {
				finished = append(finished, id)
			}
		}
		if len(finished) == 0 {
			select {
			case <-ctx.Done():
				for id := range active {
					s.engine.Stop(id)
				}
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		for _, id := range finished {
			j := active[id]
			taskNow, _ := s.st.GetTask(id)
			if taskNow != nil && taskNow.Status == model.TaskFailed && isModelOutageTask(taskNow) {
				// 一个已经跑了多轮、消耗过 token 的任务在最后一步遇到 429/502，
				// 说明模型此前长时间可用，这只是一次新的瞬时故障，不能沿用之前
				// 零 token 失败累计出的指数退避（实测会把 30 秒拖成 5 分钟）。
				productive := taskNow.TokensTotal > 0 && taskNow.AITurns >= 3
				var cooldown time.Duration
				outageLevel, cooldown = nextOutageCooldown(outageLevel, productive)
				outageUntil = time.Now().Add(cooldown)
				latest, _ := s.st.GetChallenge(j.ch.ID)
				if latest != nil && latest.Status != model.ChallengeSolved {
					// 基础设施故障：保留容器与 solving 状态，放回队首等待恢复。
					_ = s.st.SetChallengeTask(j.ch.ID, id, model.ChallengeSolving)
					queue = append([]*model.CompetitionChallenge{latest}, queue...)
				}
				delete(active, id)
				s.autoMu.Lock()
				state.Active = len(active)
				state.Current = ""
				state.CurrentTitle = ""
				state.CurrentTask = ""
				state.UpdatedAt = time.Now().UTC()
				s.autoMu.Unlock()
				s.setAutoError(state, fmt.Sprintf("模型服务暂不可用，保留「%s」容器并退避 %s 后重试", j.ch.Title, cooldown))
				continue
			}
			if taskNow != nil && taskNow.Status == model.TaskDone && taskNow.TokensTotal > 0 {
				outageLevel = 0
			}
			latest, _ := s.st.GetChallenge(j.ch.ID)
			if latest != nil && latest.AcceptedFlags > partialBest[j.ch.ID] {
				partialBest[j.ch.ID] = latest.AcceptedFlags
				partialRetries[j.ch.ID] = 0 // 每多拿到一个 flag 重置续跑额度
			}
			if latest != nil && latest.Status == model.ChallengeSolved {
				outageLevel = 0
				s.incAutoDone(state)
				s.setAutoError(state, "")
				// Winning approaches are worth propagating too: the next
				// same-category challenge starts from the proven path.
				s.recordCompetitionLesson(comp.ID, j.ch, id, true)
			} else {
				msg := "未拿到 flag 或未提交成功"
				if latest != nil && latest.LastError != "" {
					msg = latest.LastError
				}
				s.setAutoError(state, "「"+j.ch.Title+"」"+msg)
				s.recordCompetitionLesson(comp.ID, j.ch, id, false)
				if stopOnFail {
					for aid := range active {
						s.engine.Stop(aid)
					}
					return
				}
			}
			// 多 flag 题只拿到部分 flag 时，容器内往往还有未提交的 flag。
			// 每个 challenge 在两次新增 flag 之间优先连续续跑 2 次（新增 flag
			// 会重置额度）；额度用完后释放容器并把题目排到队尾，稍后重新
			// 分配容器继续寻找剩余 flag。释放而不是永久占用容器是必须的：
			// TSecBench 同时只允许 3 个活跃容器，若一直保留部分 flag 题的容器，
			// 其余题目会被永久饿死。v4.11.0 之前额度用尽时直接关闭并丢弃，
			// 会把 1/3 的题重置为 imported 后移出队列（run 81241 pace-19）。
			productive := taskNow != nil && (taskNow.TokensTotal > 0 || taskNow.AITurns > 0)
			remainingOK := remaining <= 0 || remainingNow() > 6*time.Minute
			switch effectivePartialFollowup(planPartialFlagFollowup(latest, partialRetries[j.ch.ID], productive, remainingOK), fairRotation) {
			case partialFollowupResume:
				partialRetries[j.ch.ID]++
				s.setAutoError(state, fmt.Sprintf("「%s」多 flag 已提交 %d/%d，保留容器续跑寻找剩余 flag", j.ch.Title, latest.AcceptedFlags, latest.FlagCount))
				delete(active, id)
				queue = append([]*model.CompetitionChallenge{latest}, queue...)
				s.autoMu.Lock()
				state.Active = len(active)
				state.UpdatedAt = time.Now().UTC()
				s.autoMu.Unlock()
				continue
			case partialFollowupDefer:
				closeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				closeErr := s.comp.CloseChallenge(closeCtx, j.ch.ID)
				cancel()
				requeued := latest
				if refreshed, err := s.st.GetChallenge(j.ch.ID); err == nil && refreshed != nil {
					requeued = refreshed
				}
				s.setAutoError(state, fmt.Sprintf("「%s」多 flag 已提交 %d/%d，释放容器并排到队尾稍后用新容器续跑寻找剩余 flag", j.ch.Title, latest.AcceptedFlags, latest.FlagCount))
				if closeErr != nil {
					s.setAutoError(state, "释放「"+j.ch.Title+"」容器失败: "+closeErr.Error())
				}
				delete(active, id)
				queue = append(queue, requeued)
				s.autoMu.Lock()
				state.Active = len(active)
				state.UpdatedAt = time.Now().UTC()
				s.autoMu.Unlock()
				continue
			}
			closeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			closeErr := s.comp.CloseChallenge(closeCtx, j.ch.ID)
			cancel()
			solvedNow := latest != nil && latest.Status == model.ChallengeSolved
			if closeErr != nil {
				s.setAutoError(state, "关闭「"+j.ch.Title+"」容器失败: "+closeErr.Error())
			} else if !solvedNow && fairRotation && shouldRequeueAfterRotation(productive, time.Since(j.startedAt), j.slice, remainingNow(), maxChallenges) {
				// 公平轮转：这一时段已有真实推理产出但尚未解出，关闭容器释放
				// 槽位后把题排到队尾，让其他题先获得验证机会；稍后新容器会继承
				// 本题 task_brief 与历史证据继续推进，不丢进度也不永久占槽。
				requeued := latest
				if refreshed, err := s.st.GetChallenge(j.ch.ID); err == nil && refreshed != nil {
					requeued = refreshed
				}
				queue = append(queue, requeued)
				s.setAutoError(state, fmt.Sprintf("「%s」本轮时段结束，已保存交接并把题目排到队尾，稍后自动续跑", j.ch.Title))
			}
			delete(active, id)
			s.autoMu.Lock()
			state.Active = len(active)
			state.Current = ""
			state.CurrentTitle = ""
			state.CurrentTask = ""
			state.UpdatedAt = time.Now().UTC()
			s.autoMu.Unlock()
		}
		if fairRotation {
			// 每次有任务收尾、准备补槽时重新提升从未启动过的题，避免 409/503
			// 退避或长链部分得分题续跑把它们永久压在队尾直到终局。
			queue = promoteNeverStartedChallenges(queue)
		}
	}
}

type partialFlagAction int

const (
	partialFollowupClose partialFlagAction = iota
	partialFollowupResume
	partialFollowupDefer
)

// planPartialFlagFollowup 决定一个多 flag 题在任务结束后如何处理。
// 已经拿到部分 flag 且有真实推理产出的任务，额度内优先插队续跑；额度用尽
// 后必须释放容器（平台活跃容器槽位有限）并把题目重新入队，等其他题跑过一轮
// 后重新开容器继续寻找剩余 flag，既不让容器被永久占用，也不丢弃题目。
func planPartialFlagFollowup(latest *model.CompetitionChallenge, retries int, productive, remainingOK bool) partialFlagAction {
	if latest == nil || latest.Status == model.ChallengeSolved || !productive || !remainingOK ||
		latest.FlagCount <= 1 || latest.AcceptedFlags <= 0 || latest.AcceptedFlags >= latest.FlagCount {
		return partialFollowupClose
	}
	if retries < 2 {
		return partialFollowupResume
	}
	return partialFollowupDefer
}

func isTerminalTask(status string) bool {
	switch status {
	case model.TaskDone, model.TaskFailed, model.TaskStopped, model.TaskCanceled:
		return true
	}
	return false
}

// autoTaskFinished 同时参考数据库终态与本进程 engine 的真实运行状态。
// 外部重复实例（v4.9.10 及更早版本的计划任务旧 exe）可能在 bind 失败前先执行
// Recover()，把仍在内存里运行的任务误写为 failed。若只看 DB，autopilot 会误以为
// 任务已结束，立即创建重复 queued 任务；而旧 goroutine 仍占满并发信号量，新任务
// 一直无法启动。只要本进程 engine 仍在跑该任务，就继续等待其自然收尾。
func autoTaskFinished(dbStatus string, engineRunning bool) bool {
	return !engineRunning && isTerminalTask(dbStatus)
}

// nextOutageCooldown 计算模型故障退避。连续零 token 失败按 30s/1m/2m/4m/5m
// 递增；如果刚结束的任务本身已有真实推理进度，则视为一次孤立故障，只退避 30s。
func nextOutageCooldown(level int, productive bool) (int, time.Duration) {
	if productive {
		level = 0
	}
	level++
	cooldown := 30 * time.Second
	for i := 1; i < level && cooldown < 5*time.Minute; i++ {
		cooldown *= 2
	}
	if cooldown > 5*time.Minute {
		cooldown = 5 * time.Minute
	}
	return level, cooldown
}

// isModelOutageTask 判断任务失败是否由模型端点整体不可用导致，而非题目本身。
func isModelOutageTask(t *model.Task) bool {
	if t == nil {
		return false
	}
	text := strings.ToLower(t.Error + " " + t.AISummary)
	return strings.Contains(text, ai.ModelUnavailableMarker) || strings.Contains(t.Error, "模型服务暂不可用")
}

func (s *Server) waitAutoTask(ctx context.Context, taskID string) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	check := func() bool {
		t, err := s.st.GetTask(taskID)
		if err != nil || t == nil {
			return false
		}
		switch t.Status {
		case model.TaskDone, model.TaskFailed, model.TaskStopped, model.TaskCanceled:
			return !s.engine.IsRunning(taskID)
		}
		return false
	}
	for {
		if check() {
			return
		}
		select {
		case <-ctx.Done():
			s.engine.Stop(taskID)
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) setAutoError(state *autopilotState, msg string) {
	s.autoMu.Lock()
	state.LastError = strings.TrimSpace(msg)
	state.UpdatedAt = time.Now().UTC()
	s.autoMu.Unlock()
}

func (s *Server) incAutoDone(state *autopilotState) {
	s.autoMu.Lock()
	state.Done++
	state.UpdatedAt = time.Now().UTC()
	s.autoMu.Unlock()
}

var lessonFlagRE = regexp.MustCompile(`(?i)(FLAG|CTF|ACTF)\{[^}\s]{0,120}\}`)

// recordCompetitionLesson stores one short, flag-free note per challenge —
// both failures (what dead-ends to avoid) and successes (the proven path).
// The next challenge on the same competition gets them as PromptExtra, so a
// category does not consume the same tokens twice. Lessons are advisory; the
// guide and live evidence still win.
func (s *Server) recordCompetitionLesson(compID string, ch *model.CompetitionChallenge, taskID string, solved bool) {
	if strings.TrimSpace(compID) == "" || ch == nil {
		return
	}
	key := "competition_lessons:" + compID
	lines := []string{}
	if old := strings.TrimSpace(s.st.GetSetting(key)); old != "" {
		lines = strings.Split(old, "\n")
	}
	detail := ""
	if t, err := s.st.GetTask(taskID); err == nil && t != nil {
		detail = strings.TrimSpace(t.AISummary)
	}
	detail = strings.ReplaceAll(detail, "\n", " ")
	detail = strings.ReplaceAll(detail, "\t", " ")
	detail = lessonFlagRE.ReplaceAllString(detail, "[flag已隐去]")
	detail = stripHandoffBoilerplate(detail)
	// v4.11.0：任务的 AISummary 经常只有引擎样板（预算耗尽/收题），真正可复用
	// 的事实、排除项和下一步在 task_brief 里。优先把简报中的下一步与关键事实
	// 提炼进跨题经验和角色长期经验，避免“经验”全是无信息量的失败样板。
	briefDetail := ""
	var b taskBriefData
	if raw := strings.TrimSpace(s.st.GetSetting("task_brief:" + taskID)); raw != "" && json.Unmarshal([]byte(raw), &b) == nil {
		join := func(items []string, max int) string {
			parts := make([]string, 0, max)
			for _, it := range items {
				it = strings.Join(strings.Fields(lessonFlagRE.ReplaceAllString(it, "[flag已隐去]")), " ")
				if it != "" {
					parts = append(parts, clipHandoff(it, 110))
				}
				if len(parts) >= max {
					break
				}
			}
			return strings.Join(parts, "；")
		}
		if solved {
			if f := join(b.Facts, 2); f != "" {
				briefDetail = "成功事实：" + f
			}
		} else {
			if n := join(b.Next, 2); n != "" {
				briefDetail = "下一步：" + n
			} else if e := join(append(append([]string{}, b.Excluded...), b.DeadEnds...), 2); e != "" {
				briefDetail = "已排除：" + e
			}
		}
	}
	if solved {
		if briefDetail != "" {
			detail = briefDetail
		}
	} else if briefDetail != "" {
		if detail == "" {
			detail = briefDetail
		} else if len([]rune(detail)) < 40 {
			detail = detail + "；" + briefDetail
		} else if !strings.Contains(detail, "下一步") {
			detail = briefDetail + "；" + detail
		}
	}
	if len([]rune(detail)) > 220 {
		detail = string([]rune(detail)[:220]) + "…"
	}
	if detail == "" {
		if solved {
			detail = "flag 提交成功（任务未留存结论）"
		} else {
			detail = "未产出一句话结论"
		}
	}
	category := strings.TrimSpace(ch.Category)
	if category == "" {
		category = "未分类"
	}
	mark := "✗"
	if solved {
		mark = "✓"
	}
	entry := fmt.Sprintf("- [%s] %s（%s）：%s", category, ch.Title, mark, detail)
	prefix := "- [" + category + "] " + ch.Title + "（" + mark + "）："
	replaced := false
	for i, line := range lines {
		if strings.HasPrefix(line, prefix) || strings.HasPrefix(line, "- ["+category+"] "+ch.Title+"（") {
			lines[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		lines = append(lines, entry)
	}
	if len(lines) > 12 {
		lines = lines[len(lines)-12:]
	}
	_ = s.st.SetSetting(key, strings.Join(lines, "\n"))

	// 自动把本轮可复用经验沉淀到角色节点的 EXPERIENCE.md（与主动维护共用
	// 1600 字上限与脱敏逻辑），让下一题/下一轮即使 worker 忘记写记忆也能变强。
	if s.cfg != nil && strings.TrimSpace(s.cfg.DataDir) != "" {
		role := "pentest_solver"
		if comp, err := s.st.GetCompetition(compID); err == nil && comp != nil {
			text := strings.ToLower(comp.Name + " " + comp.GuideText)
			for _, kw := range []string{"ctf", "tsec", "pace", "xbow", "cybench", "cve-bench", "juice"} {
				if strings.Contains(text, kw) {
					role = "ctf_solver"
					break
				}
			}
		}
		_ = ai.AppendRoleExperience(s.cfg.DataDir, "competition_"+compID, role, fmt.Sprintf("- [%s] %s（%s）：%s", category, ch.Title, mark, detail))
	}
}
