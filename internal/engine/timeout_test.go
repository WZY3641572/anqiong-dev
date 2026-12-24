package engine

import (
	"testing"
	"time"

	"anqiong/internal/model"
)

func TestTaskTimeoutHonorsDynamicExtensionCeiling(t *testing.T) {
	cases := []struct {
		name string
		opts model.TaskOptions
		want time.Duration
	}{
		{"non-competition default", model.TaskOptions{}, 60 * time.Minute},
		{"competition default", model.TaskOptions{CompetitionID: "c"}, 90 * time.Minute},
		{"competition base only", model.TaskOptions{CompetitionID: "c", TimeBudgetSeconds: 3000}, 50 * time.Minute},
		{"competition base and max", model.TaskOptions{CompetitionID: "c", TimeBudgetSeconds: 3000, MaxTimeBudgetSeconds: 3600}, 60 * time.Minute},
		{"max below base keeps base", model.TaskOptions{CompetitionID: "c", TimeBudgetSeconds: 3000, MaxTimeBudgetSeconds: 2400}, 50 * time.Minute},
		{"clamp huge", model.TaskOptions{CompetitionID: "c", TimeBudgetSeconds: 40000, MaxTimeBudgetSeconds: 50000}, 8 * time.Hour},
		{"clamp tiny", model.TaskOptions{CompetitionID: "c", TimeBudgetSeconds: 10}, time.Minute},
	}
	for _, tc := range cases {
		if got := taskTimeoutForOptions(tc.opts); got != tc.want {
			t.Fatalf("%s: got %s want %s", tc.name, got, tc.want)
		}
	}
}