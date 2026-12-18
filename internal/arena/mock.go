package arena

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// MockHint 是 MockScheduler 里的一档提示。
type MockHint struct {
	Offer   HintOffer
	Content string
}

// MockScript 描述 MockScheduler 的一题：题面、所有合法 flag 与提示档位。
type MockScript struct {
	Challenge     Challenge
	Flags         []string
	PointsPerFlag int
	Hints         []MockHint
}

// MockScheduler 在内存中模拟赛事调度网关，用于本地回归状态机、多 flag 账本、
// 提示宝箱与 reset 决策，不依赖任何外网协议。
type MockScheduler struct {
	mu       sync.Mutex
	script   []MockScript
	idx      int
	accepted map[string]map[string]bool
	flagsOf  map[string][]string
	points   map[string]int
	hintsOf  map[string][]MockHint
	sold     map[string]map[string]bool

	Submitted   int
	Purchases   int
	Resets      int
	LastPenalty int
}

func NewMockScheduler(script []MockScript) *MockScheduler {
	m := &MockScheduler{
		script: script, accepted: map[string]map[string]bool{}, flagsOf: map[string][]string{},
		points: map[string]int{}, hintsOf: map[string][]MockHint{}, sold: map[string]map[string]bool{},
	}
	for _, s := range script {
		id := s.Challenge.ID
		m.accepted[id] = map[string]bool{}
		m.flagsOf[id] = append([]string(nil), s.Flags...)
		m.points[id] = s.PointsPerFlag
		if m.points[id] <= 0 {
			m.points[id] = 100
		}
		m.hintsOf[id] = append([]MockHint(nil), s.Hints...)
		m.sold[id] = map[string]bool{}
	}
	return m
}

func (m *MockScheduler) allAcceptedLocked(id string) bool {
	want := m.flagsOf[id]
	if len(want) == 0 {
		return false
	}
	for _, f := range want {
		if !m.accepted[id][normalizeFlag(f)] {
			return false
		}
	}
	return true
}

func (m *MockScheduler) State(ctx context.Context) (*TeamState, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for m.idx < len(m.script) && m.allAcceptedLocked(m.script[m.idx].Challenge.ID) {
		m.idx++
	}
	if m.idx >= len(m.script) {
		return &TeamState{Status: "finished"}, nil
	}
	cur := m.script[m.idx]
	ch := *cur.Challenge.clone()
	ch.FlagCount = len(cur.Flags)
	st := &TeamState{Status: "active", Challenge: &ch, RemainingSeconds: ch.TimeLimitSeconds}
	if st.RemainingSeconds <= 0 {
		st.RemainingSeconds = 600
	}
	for _, h := range cur.Hints {
		o := h.Offer
		if o.ID != "" && o.Price >= 0 && !m.sold[ch.ID][o.ID] {
			o.Available = true
		}
		st.Hints = append(st.Hints, o)
	}
	return st, nil
}

// Stats 返回提交/提示/重置计数（并发安全）。
func (m *MockScheduler) Stats() (submitted, purchases, resets int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Submitted, m.Purchases, m.Resets
}

func (m *MockScheduler) SubmitFlag(ctx context.Context, challengeID, flag string) (*SubmitResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	flags, ok := m.flagsOf[challengeID]
	if !ok {
		return nil, fmt.Errorf("未知题目 %s", challengeID)
	}
	m.Submitted++
	f := normalizeFlag(flag)
	for _, want := range flags {
		if normalizeFlag(want) != f {
			continue
		}
		if m.accepted[challengeID][f] {
			return &SubmitResult{Accepted: true, Duplicate: true, Message: "duplicate"}, nil
		}
		m.accepted[challengeID][f] = true
		return &SubmitResult{Accepted: true, Awarded: m.points[challengeID], Message: "accepted"}, nil
	}
	return &SubmitResult{Accepted: false, Message: "incorrect flag"}, nil
}

func (m *MockScheduler) BuyHint(ctx context.Context, challengeID, hintID string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, h := range m.hintsOf[challengeID] {
		if h.Offer.ID != hintID {
			continue
		}
		if m.sold[challengeID][hintID] {
			return "", fmt.Errorf("提示已售出")
		}
		m.sold[challengeID][hintID] = true
		m.Purchases++
		return h.Content, nil
	}
	return "", fmt.Errorf("未知提示 %s", hintID)
}

func (m *MockScheduler) ResetChallenge(ctx context.Context, challengeID string) (*ResetResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.flagsOf[challengeID]; !ok {
		return nil, fmt.Errorf("未知题目 %s", challengeID)
	}
	m.Resets++
	m.LastPenalty = 50
	return &ResetResult{OK: true, Message: "reset ok", Penalty: 50}, nil
}

// RunMock 用 MockScheduler + 演示求解器跑一遍完整状态机（开发/镜像自检用）：
// 多 flag 题（2 flag，第一面提交后买提示再提交第二个）→ 第二道单 flag 题 →
// finished。返回事件日志与是否全部完成。
func RunMock(ctx context.Context, logf func(level, format string, args ...any)) (bool, []string) {
	if logf == nil {
		logf = func(string, string, ...any) {}
	}
	script := []MockScript{
		{
			Challenge: Challenge{ID: "mock-multi", Title: "多 flag 演示题", Description: "两个 flag，分别位于首页与 /admin/flag2", FlagCount: 2, TimeLimitSeconds: 600, Score: 1000, Targets: []string{"http://127.0.0.1:18101"}},
			Flags:     []string{"flag{mock_one}", "flag{mock_two}"}, PointsPerFlag: 150,
			Hints: []MockHint{{Offer: HintOffer{ID: "h1", Title: "后半段提示", Price: 100}, Content: "提示：第二个 flag 在 /admin/flag2 的响应头里"}},
		},
		{
			Challenge: Challenge{ID: "mock-single", Title: "单 flag 演示题", FlagCount: 1, TimeLimitSeconds: 300, Score: 500, Targets: []string{"http://127.0.0.1:18102"}},
			Flags:     []string{"flag{mock_single}"}, PointsPerFlag: 200,
		},
	}
	sched := NewMockScheduler(script)
	var hintMu sync.Mutex
	var gotHint string
	hintCh := make(chan string, 1)
	solver := SolverFunc(func(ctx context.Context, sess *Session) error {
		switch sess.Challenge.ID {
		case "mock-multi":
			// 先交错误猜测与第一个 flag，再模拟卡住（请求数/无进展轮次达到
			// 提示阈值），让 hintWatcher 在求解期间自动买提示并注入。
			if res, err := sess.SubmitFlag(ctx, "flag{wrong_guess}"); err != nil {
				return err
			} else if res.Accepted {
				return fmt.Errorf("wrong guess should be rejected")
			}
			if res, err := sess.SubmitFlag(ctx, "flag{mock_one}"); err != nil || !res.Accepted {
				return fmt.Errorf("first flag not accepted: %v", err)
			}
			sess.UpdateProgress(20, 4)
			select {
			case <-hintCh:
			case <-time.After(2 * time.Second):
				return fmt.Errorf("hint was not bought by hintWatcher in time")
			case <-ctx.Done():
				return ctx.Err()
			}
			if _, err := sess.SubmitFlag(ctx, "flag{mock_two}"); err != nil {
				return err
			}
			return nil
		default:
			_, err := sess.SubmitFlag(ctx, script[1].Flags[0])
			return err
		}
	})
	cfg := RuntimeConfig{PollInterval: 10 * time.Millisecond, HintPollInterval: 30 * time.Millisecond}
	rt := NewRuntime(sched, solver, cfg, logf)
	rt.OnHint = func(text string) {
		hintMu.Lock()
		gotHint = text
		hintMu.Unlock()
		select {
		case hintCh <- text:
		default:
		}
	}
	if err := rt.Run(ctx); err != nil {
		return false, []string{"run error: " + err.Error()}
	}
	submitted, purchases, resets := sched.Stats()
	hintMu.Lock()
	hint := strings.TrimSpace(gotHint)
	hintMu.Unlock()
	logs := []string{
		fmt.Sprintf("submitted=%d purchases=%d resets=%d", submitted, purchases, resets),
		fmt.Sprintf("hint=%s", hint),
	}
	ok := purchases >= 1 && submitted >= 4 && hint != ""
	return ok, logs
}
