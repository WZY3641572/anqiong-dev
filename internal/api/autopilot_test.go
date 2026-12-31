package api

import (
	"testing"
	"time"

	"anqiong/internal/model"
)

func TestPlanPartialFlagFollowup(t *testing.T) {
	ch := func(status string, accepted, flags int) *model.CompetitionChallenge {
		return &model.CompetitionChallenge{Status: status, AcceptedFlags: accepted, FlagCount: flags}
	}
	cases := []struct {
		name       string
		latest     *model.CompetitionChallenge
		retries    int
		productive bool
		remaining  bool
		want       partialFlagAction
	}{
		{"nil challenge", nil, 0, true, true, partialFollowupClose},
		{"solved", ch(model.ChallengeSolved, 3, 3), 0, true, true, partialFollowupClose},
		{"unproductive task", ch(model.ChallengeSolving, 1, 3), 0, false, true, partialFollowupClose},
		{"no remaining time", ch(model.ChallengeSolving, 1, 3), 0, true, false, partialFollowupClose},
		{"single flag challenge", ch(model.ChallengeSolving, 0, 1), 0, true, true, partialFollowupClose},
		{"no accepted flag", ch(model.ChallengeSolving, 0, 3), 0, true, true, partialFollowupClose},
		{"first partial retry", ch(model.ChallengeSolving, 1, 3), 0, true, true, partialFollowupResume},
		{"second partial retry", ch(model.ChallengeSolving, 1, 3), 1, true, true, partialFollowupResume},
		{"retry quota exhausted releases container for requeue", ch(model.ChallengeSolving, 1, 3), 2, true, true, partialFollowupDefer},
		{"imported partial challenge is requeued", ch(model.ChallengeImported, 1, 3), 2, true, true, partialFollowupDefer},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := planPartialFlagFollowup(tc.latest, tc.retries, tc.productive, tc.remaining); got != tc.want {
				t.Fatalf("planPartialFlagFollowup(...) = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPrioritizeReusableChallenges(t *testing.T) {
	mk := func(title, target string) *model.CompetitionChallenge {
		return &model.CompetitionChallenge{Title: title, Target: target}
	}
	in := []*model.CompetitionChallenge{
		mk("pace-20", ""),
		mk("pace-21", "10.0.161.145:80"),
		mk("pace-22", ""),
		mk("pace-24", "10.0.161.150:80"),
	}
	got := prioritizeReusableChallenges(in)
	want := []string{"pace-21", "pace-24", "pace-20", "pace-22"}
	for i, title := range want {
		if got[i].Title != title {
			t.Fatalf("queue[%d]=%s want %s (full=%v)", i, got[i].Title, title, got)
		}
	}
}

func TestOrderAutopilotQueuePrioritizesNeverStartedOverAttempted(t *testing.T) {
	in := []*model.CompetitionChallenge{
		{Title: "pace-18", Difficulty: "hard", Points: 2100, FlagCount: 3, AcceptedFlags: 1, TaskID: "task-18"},
		{Title: "pace-04", Difficulty: "hard", Points: 700, FlagCount: 1, TaskID: "task-04"},
		{Title: "pace-21", Difficulty: "hard", Points: 2100, FlagCount: 3},
		{Title: "pace-22", Difficulty: "hard", Points: 2100, FlagCount: 3},
		{Title: "pace-24", Difficulty: "medium", Target: "10.0.161.150:80", Points: 1350, FlagCount: 3, AcceptedFlags: 2, TaskID: "task-24"},
	}
	got := orderAutopilotQueue(in, true)
	want := []string{"pace-24", "pace-21", "pace-22", "pace-18", "pace-04"}
	for i, title := range want {
		if got[i].Title != title {
			t.Fatalf("queue[%d]=%s want %s (full=%v)", i, got[i].Title, title, got)
		}
	}
}

func TestOrderAutopilotQueueFairBreadthFirst(t *testing.T) {
	mk := func(title, difficulty, target string, points, flags, accepted int) *model.CompetitionChallenge {
		return &model.CompetitionChallenge{Title: title, Difficulty: difficulty, Target: target, Points: points, FlagCount: flags, AcceptedFlags: accepted}
	}
	in := []*model.CompetitionChallenge{
		mk("pace-18", "hard", "", 2100, 3, 0),
		mk("pace-19", "hard", "", 2100, 3, 0),
		mk("pace-20", "hard", "", 2100, 3, 0),
		mk("pace-24", "medium", "10.0.161.150:80", 1350, 3, 2),
		mk("pace-03", "hard", "", 700, 1, 0),
		mk("pace-01", "medium", "", 450, 1, 0),
		mk("pace-02", "easy", "", 250, 1, 0),
		mk("pace-25", "medium", "", 1350, 3, 0),
	}
	got := orderAutopilotQueue(in, true)
	want := []string{"pace-24", "pace-02", "pace-01", "pace-25", "pace-03", "pace-18", "pace-19", "pace-20"}
	for i, title := range want {
		if got[i].Title != title {
			t.Fatalf("fair queue[%d]=%s want %s (full=%v)", i, got[i].Title, title, got)
		}
	}
	// 关闭公平轮转仍只按可复用容器优先，保持兼容回滚路径。
	legacy := orderAutopilotQueue(in, false)
	if legacy[0].Title != "pace-24" {
		t.Fatalf("legacy queue should keep reusable target first, got %s", legacy[0].Title)
	}
}

func TestPromoteNeverStartedChallengesAfterRotation(t *testing.T) {
	mk := func(title, taskID, target string) *model.CompetitionChallenge {
		return &model.CompetitionChallenge{ID: title, Title: title, TaskID: taskID, Target: target}
	}
	in := []*model.CompetitionChallenge{
		mk("pace-18", "task-18", ""),
		mk("pace-22", "", ""),
		mk("pace-24", "task-24", "10.0.160.139:80"),
		mk("xt-imported", "", "http://10.0.15.1:45233"),
		mk("pace-04", "task-04", ""),
		mk("pace-21", "", ""),
		mk("pace-20", "task-20", "10.0.160.138:80"),
	}
	got := promoteNeverStartedChallenges(in)
	// 从未启动题必须排在可复用 Target 题之前：否则 3 个 Target 题正好填满
	// 全部槽位，未覆盖题在一次 409/503 退避后仍会整场 0 任务。预置 Target
	// 但尚未派过任务的题（TaskID 为空）也必须保留在未启动优先级中。
	want := []string{"pace-22", "xt-imported", "pace-21", "pace-24", "pace-20", "pace-18", "pace-04"}
	if len(got) != len(want) {
		t.Fatalf("promoted queue length=%d want %d", len(got), len(want))
	}
	for i, title := range want {
		if got[i].Title != title {
			t.Fatalf("promoted queue[%d]=%s want %s (full=%v)", i, got[i].Title, title, got)
		}
	}
	if !hasNeverStartedChallenge(got) || hasNeverStartedChallenge(got[3:]) {
		t.Fatal("never-started detection must match every challenge without a task")
	}
	if len(promoteNeverStartedChallenges(nil)) != 0 {
		t.Fatal("nil queue must stay nil")
	}
	// 一次 409/503 退避把未启动题放到队尾后，补槽前再次提升必须让它回到最前。
	requeued := requeueAfterStartConflict([]*model.CompetitionChallenge{in[2], in[4], in[6]}, in[5], false, startConflictPriorityRetries+1)
	if got2 := promoteNeverStartedChallenges(requeued); got2[0].Title != "pace-21" {
		t.Fatalf("re-promotion after start backoff must restore never-started head, got %v", got2)
	}
}

func TestRequeueAfterStartConflictPrioritizesUnstartedChallenge(t *testing.T) {
	mk := func(title string) *model.CompetitionChallenge {
		return &model.CompetitionChallenge{ID: title, Title: title}
	}
	first, second := mk("pace-17"), mk("pace-29")
	unstarted := mk("pace-22")
	queue := []*model.CompetitionChallenge{first, second}

	got := requeueAfterStartConflict(queue, unstarted, false, 1)
	if len(got) != 3 || got[0].Title != "pace-22" || got[1].Title != "pace-17" || got[2].Title != "pace-29" {
		t.Fatalf("first conflict should keep unstarted challenge at front: %v", got)
	}
	got = requeueAfterStartConflict(queue, unstarted, false, startConflictPriorityRetries)
	if got[0].Title != "pace-22" {
		t.Fatalf("last priority retry should stay at front: %v", got)
	}
	got = requeueAfterStartConflict(queue, unstarted, false, startConflictPriorityRetries+1)
	if got[0].Title != "pace-17" || got[2].Title != "pace-22" {
		t.Fatalf("exhausted retries should rotate unstarted challenge to tail: %v", got)
	}
	withTarget := &model.CompetitionChallenge{ID: "pace-24", Title: "pace-24", Target: "10.0.160.139:80"}
	got = requeueAfterStartConflict(queue, withTarget, true, 1)
	if got[0].Title != "pace-17" || got[2].Title != "pace-24" {
		t.Fatalf("challenge with an existing target should not jump queue: %v", got)
	}
}

func TestRequeueAfterResourceUnavailablePreservesUnstartedPriority(t *testing.T) {
	mk := func(id, taskID, target string) *model.CompetitionChallenge {
		return &model.CompetitionChallenge{ID: id, Title: id, TaskID: taskID, Target: target}
	}
	target := mk("pace-24", "task-24", "10.0.160.139:80")
	otherUnstarted := mk("pace-22", "", "")
	attempted := mk("pace-18", "task-18", "")
	ch := mk("pace-21", "", "")
	queue := []*model.CompetitionChallenge{target, otherUnstarted, attempted}

	got := requeueAfterResourceUnavailable(queue, ch, 1)
	want := []string{"pace-24", "pace-22", "pace-21", "pace-18"}
	for i, title := range want {
		if got[i].Title != title {
			t.Fatalf("503 requeue[%d]=%s want %s (full=%v)", i, got[i].Title, title, got)
		}
	}
	got = requeueAfterResourceUnavailable(queue, ch, startResourcePriorityRetries)
	if got[2].Title != "pace-21" || got[3].Title != "pace-18" {
		t.Fatalf("last priority retry should keep unstarted challenge ahead of attempted: %v", got)
	}
	got = requeueAfterResourceUnavailable(queue, ch, startResourcePriorityRetries+1)
	if got[0].Title != "pace-24" || got[3].Title != "pace-21" {
		t.Fatalf("exhausted 503 retries should rotate unstarted challenge to tail: %v", got)
	}
}

func TestRequeueResourceUnavailableFailuresKeepsUnstartedPriority(t *testing.T) {
	mk := func(id, taskID, target string) *model.CompetitionChallenge {
		return &model.CompetitionChallenge{ID: id, Title: id, TaskID: taskID, Target: target}
	}
	target := mk("pace-24", "task-24", "10.0.160.139:80")
	attempted := mk("pace-18", "task-18", "")
	u21 := mk("pace-21", "", "")
	u22 := mk("pace-22", "", "")
	attempts := map[string]int{"pace-21": 1, "pace-22": 2}
	queue := []*model.CompetitionChallenge{target, attempted}

	got := requeueResourceUnavailableFailures(queue, []*model.CompetitionChallenge{u21, u22}, attempts)
	want := []string{"pace-24", "pace-21", "pace-22", "pace-18"}
	for i, title := range want {
		if got[i].Title != title {
			t.Fatalf("batch 503 requeue[%d]=%s want %s (full=%v)", i, got[i].Title, title, got)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("batch 503 requeue length=%d want %d", len(got), len(want))
	}

	// 超过优先重试额度的题退回队尾，并清零计数，下一轮重新获得有限优先机会。
	over := mk("pace-26", "", "")
	attempts[over.ID] = startResourcePriorityRetries + 1
	got = requeueResourceUnavailableFailures([]*model.CompetitionChallenge{target, attempted}, []*model.CompetitionChallenge{over}, attempts)
	if got[0].Title != "pace-24" || got[1].Title != "pace-18" || got[2].Title != "pace-26" {
		t.Fatalf("exhausted 503 retry should rotate to tail: %v", got)
	}
	if _, ok := attempts[over.ID]; ok {
		t.Fatalf("exhausted retry counter should reset after rotating to tail: %v", attempts)
	}
}

func TestShouldBackoffAfterResourceBurst(t *testing.T) {
	if shouldBackoffAfterResourceBurst(1, startResourceFailBurstLimit, 3) {
		t.Fatal("one 503 with remaining candidates must not freeze the whole fill")
	}
	if !shouldBackoffAfterResourceBurst(startResourceFailBurstLimit, startResourceFailBurstLimit, 3) {
		t.Fatal("hitting burst limit must trigger backoff")
	}
	if !shouldBackoffAfterResourceBurst(1, startResourceFailBurstLimit, 0) {
		t.Fatal("no remaining candidate must trigger backoff")
	}
}

func TestStartResourceUnavailableIsTransientAndBackedOff(t *testing.T) {
	errMsg := `题目未启动且自动启动失败: 远端服务暂时不可用（HTTP 503），稍后重试: {"code":"resource_unavailable","message":"resource not ready or request timeout, please retry later"}`
	if !isStartResourceUnavailable(errMsg) {
		t.Fatal("TSecBench HTTP 503 resource_unavailable must be classified as transient start backpressure")
	}
	if isStartResourceUnavailable("HTTP 409 max active containers") {
		t.Fatal("409 slot conflict must stay on the existing conflict-requeue path")
	}
	if isStartResourceUnavailable("dial tcp: connection refused") {
		t.Fatal("ordinary start errors must still count toward the hard-failure threshold")
	}
	if got := startResourceBackoff(1); got != startResourceInitialBackoff {
		t.Fatalf("first 503 backoff = %s, want %s", got, startResourceInitialBackoff)
	}
	if got := startResourceBackoff(2); got != startResourceSecondBackoff {
		t.Fatalf("second 503 backoff = %s, want %s", got, startResourceSecondBackoff)
	}
	for _, level := range []int{3, 4, 20} {
		if got := startResourceBackoff(level); got != startResourceMaxBackoff {
			t.Fatalf("503 backoff level %d = %s, want bounded %s", level, got, startResourceMaxBackoff)
		}
	}
}

func TestStartPendingClassificationAndPollBackoff(t *testing.T) {
	errMsg := `题目未启动且自动启动失败: 远端实例正在启动（container_status=pending），稍后重试`
	if !isStartPending(errMsg) {
		t.Fatal("pending container must be classified as start pending")
	}
	if isStartPending("远端服务暂时不可用（HTTP 503）") {
		t.Fatal("generic 503 is not yet confirmed pending")
	}
	if startPendingPollBackoff != 8*time.Second || startPendingPollLimit != 15 {
		t.Fatalf("pending poll policy changed: backoff=%s limit=%d", startPendingPollBackoff, startPendingPollLimit)
	}
}

func TestFairRotationSlice(t *testing.T) {
	// 8 小时、3 槽、30 题：总槽时 1440 分钟 / 30 * 60% = 28.8 分钟，预留续跑时间。
	if got := fairRotationSlice(8*time.Hour, 3, 30, 0); got < 20*time.Minute || got > 35*time.Minute {
		t.Fatalf("8h/3slots/30 pending slice = %s, want 20-35m", got)
	}
	if got := fairRotationSlice(8*time.Hour, 3, 3, 0); got != 0 {
		t.Fatalf("pending <= slots should not rotate, got %s", got)
	}
	if got := fairRotationSlice(8*time.Hour, 3, 30, 25); got != 25*time.Minute {
		t.Fatalf("explicit slice = %s, want 25m", got)
	}
	if got := fairRotationSlice(8*time.Hour, 3, 30, -1); got != 0 {
		t.Fatalf("negative config should disable rotation, got %s", got)
	}
	if got := fairRotationSlice(5*time.Minute, 3, 30, 0); got != 0 {
		t.Fatalf("near deadline should not start a slice, got %s", got)
	}
}

func TestFairPartialFollowupAndRequeueGate(t *testing.T) {
	if got := effectivePartialFollowup(partialFollowupResume, true); got != partialFollowupDefer {
		t.Fatalf("fair rotation should defer partial followup instead of monopolizing slot, got %v", got)
	}
	if got := effectivePartialFollowup(partialFollowupResume, false); got != partialFollowupResume {
		t.Fatalf("legacy mode should keep resume behavior, got %v", got)
	}
	if !shouldRequeueAfterRotation(true, 20*time.Minute, 30*time.Minute, 2*time.Hour, 0) {
		t.Fatal("productive task that used most of its slice should be requeued")
	}
	if shouldRequeueAfterRotation(true, 5*time.Minute, 30*time.Minute, 2*time.Hour, 0) {
		t.Fatal("early conclusion should not tight-loop requeue before half slice")
	}
	if shouldRequeueAfterRotation(false, 30*time.Minute, 30*time.Minute, 2*time.Hour, 0) {
		t.Fatal("unproductive task should not be requeued")
	}
	if shouldRequeueAfterRotation(true, 20*time.Minute, 30*time.Minute, 5*time.Minute, 0) {
		t.Fatal("near-deadline should not requeue")
	}
	if shouldRequeueAfterRotation(true, 20*time.Minute, 30*time.Minute, 2*time.Hour, 4) {
		t.Fatal("max_challenges quota should not be exceeded by rotation requeue")
	}
}

func TestApplyUnlimitedScheduleSlice(t *testing.T) {
	opts := model.TaskOptions{UnlimitedBudget: true, TimeBudgetSeconds: 28000, MaxTimeBudgetSeconds: 28000, TokenBudget: 0, MaxModelRequests: 0}
	applyUnlimitedScheduleSlice(&opts, 30*time.Minute)
	if opts.ScheduleSliceSeconds != 1800 || opts.MaxTimeBudgetSeconds != 1800 {
		t.Fatalf("unlimited schedule slice not applied: %+v", opts)
	}
	if opts.TimeBudgetSeconds != 1680 {
		t.Fatalf("TimeBudgetSeconds should reserve 120s for graceful wrap-up, got %d", opts.TimeBudgetSeconds)
	}
	if opts.TokenBudget != 0 || opts.MaxModelRequests != 0 {
		t.Fatalf("schedule slice must not introduce token/request caps: %+v", opts)
	}
	limited := model.TaskOptions{TimeBudgetSeconds: 2400, MaxTimeBudgetSeconds: 3600}
	applyUnlimitedScheduleSlice(&limited, 30*time.Minute)
	if limited.ScheduleSliceSeconds != 0 || limited.TimeBudgetSeconds != 2400 {
		t.Fatalf("limited budget mode should be untouched: %+v", limited)
	}
	short := model.TaskOptions{UnlimitedBudget: true}
	applyUnlimitedScheduleSlice(&short, 30*time.Second)
	if short.ScheduleSliceSeconds != 180 || short.MaxTimeBudgetSeconds != 180 {
		t.Fatalf("schedule slice should have a 3m floor, got %+v", short)
	}
	if short.TimeBudgetSeconds != 144 {
		t.Fatalf("3m slice should reserve 36s for wrap-up, got %d", short.TimeBudgetSeconds)
	}
	if got := scheduleSliceWrapReserve(30 * time.Minute); got != 120*time.Second {
		t.Fatalf("30m slice reserve = %s, want 120s", got)
	}
	if got := scheduleSliceWrapReserve(3 * time.Minute); got != 36*time.Second {
		t.Fatalf("3m slice reserve = %s, want 36s", got)
	}
}

func TestAutoTaskFinishedRequiresEngineNotRunning(t *testing.T) {
	cases := []struct {
		name          string
		status        string
		engineRunning bool
		want          bool
	}{
		{"running not finished", "running", true, false},
		{"queued not finished", "queued", false, false},
		{"failed externally while engine still running", "failed", true, false},
		{"failed after engine stopped", "failed", false, true},
		{"stopped after engine stopped", "stopped", false, true},
		{"done after engine stopped", "done", false, true},
		{"done while finishing goroutine still registered", "done", true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := autoTaskFinished(tc.status, tc.engineRunning); got != tc.want {
				t.Fatalf("autoTaskFinished(%q, %v) = %v, want %v", tc.status, tc.engineRunning, got, tc.want)
			}
		})
	}
}
