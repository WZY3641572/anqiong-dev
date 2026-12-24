package api

import "testing"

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
