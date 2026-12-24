package engine

import (
	"testing"

	"anqiong/internal/model"
)

func TestShouldUpdateChallengeAfterTask(t *testing.T) {
	cases := []struct {
		name string
		ch   *model.CompetitionChallenge
		task string
		want bool
	}{
		{"nil challenge", nil, "task-a", false},
		{"solved stays solved", &model.CompetitionChallenge{Status: model.ChallengeSolved, TaskID: "task-a"}, "task-a", false},
		{"same task", &model.CompetitionChallenge{Status: model.ChallengeSolving, TaskID: "task-a"}, "task-a", true},
		{"legacy empty task id", &model.CompetitionChallenge{Status: model.ChallengeSolving, TaskID: ""}, "task-a", true},
		{"newer task owns challenge", &model.CompetitionChallenge{Status: model.ChallengeSolving, TaskID: "task-b"}, "task-a", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldUpdateChallengeAfterTask(tc.ch, tc.task); got != tc.want {
				t.Fatalf("shouldUpdateChallengeAfterTask(%+v, %q) = %v, want %v", tc.ch, tc.task, got, tc.want)
			}
		})
	}
}
