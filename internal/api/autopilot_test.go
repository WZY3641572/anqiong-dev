package api

import (
	"testing"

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
