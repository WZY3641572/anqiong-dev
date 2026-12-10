package api

import (
	"context"
	"net/http"
	"strings"
	"time"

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
		MaxConcurrent: in.MaxConcurrent, RetryFailed: in.RetryFailed, StartedAt: now, UpdatedAt: now,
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

	go s.runAutopilot(ctx, comp, state, in.MaxChallenges, in.MaxConcurrent, in.StopOnFail, in.RetryFailed)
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

func (s *Server) runAutopilot(ctx context.Context, comp *model.Competition, state *autopilotState, maxChallenges, maxConcurrent int, stopOnFail, retryFailed bool) {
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
		queue = append(queue, ch)
	}
	type job struct {
		ch   *model.CompetitionChallenge
		task *model.Task
	}
	active := map[string]*job{}
	attempted := 0
	fill := func() {
		for len(active) < maxConcurrent && len(queue) > 0 {
			if maxChallenges > 0 && attempted >= maxChallenges {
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
					active[t.ID] = &job{ch: ch, task: t}
					attempted++
					continue
				}
			}
			attempted++
			task, err := s.createChallengeTask(ctx, comp, ch, comp.CreatedBy)
			if err != nil {
				s.setAutoError(state, "启动「"+ch.Title+"」失败: "+err.Error())
				if stopOnFail {
					queue = nil
					return
				}
				continue
			}
			active[task.ID] = &job{ch: ch, task: task}
			s.autoMu.Lock()
			state.Current = ch.ID
			state.CurrentTitle = ch.Title
			state.CurrentTask = task.ID
			state.Active = len(active)
			state.LastError = ""
			state.UpdatedAt = time.Now().UTC()
			s.autoMu.Unlock()
		}
	}
	for {
		if ctx.Err() != nil {
			s.setAutoError(state, "自动解题已停止")
			return
		}
		fill()
		if len(active) == 0 {
			break
		}
		finished := make([]string, 0, len(active))
		for id := range active {
			if t, err := s.st.GetTask(id); err == nil && t != nil && isTerminalTask(t.Status) {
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
			latest, _ := s.st.GetChallenge(j.ch.ID)
			if latest != nil && latest.Status == model.ChallengeSolved {
				s.incAutoDone(state)
				s.setAutoError(state, "")
			} else {
				msg := "未拿到 flag 或未提交成功"
				if latest != nil && latest.LastError != "" {
					msg = latest.LastError
				}
				s.setAutoError(state, "「"+j.ch.Title+"」"+msg)
				if stopOnFail {
					for aid := range active {
						s.engine.Stop(aid)
					}
					return
				}
			}
			closeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			if err := s.comp.CloseChallenge(closeCtx, j.ch.ID); err != nil {
				s.setAutoError(state, "关闭「"+j.ch.Title+"」容器失败: "+err.Error())
			}
			cancel()
			delete(active, id)
			s.autoMu.Lock()
			state.Active = len(active)
			state.Current = ""
			state.CurrentTitle = ""
			state.CurrentTask = ""
			state.UpdatedAt = time.Now().UTC()
			s.autoMu.Unlock()
		}
	}
}

func isTerminalTask(status string) bool {
	switch status {
	case model.TaskDone, model.TaskFailed, model.TaskStopped, model.TaskCanceled:
		return true
	}
	return false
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
			return true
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
