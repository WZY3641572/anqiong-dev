package api

import (
	"testing"
	"time"
)

func TestUnlimitedTaskTimeSeconds(t *testing.T) {
	cases := []struct {
		name      string
		remaining time.Duration
		want      int
	}{
		{"no deadline keeps engine max", 0, 8 * 3600},
		{"long contest capped at 8h", 20 * time.Hour, 8 * 3600},
		{"three hours left uses full remaining minus tail", 3 * time.Hour, 3*3600 - 120},
		{"ten minutes left uses full remaining minus tail", 10 * time.Minute, 8 * 60},
		{"two minutes left falls back to remaining", 2 * time.Minute, 120},
		{"very short remaining keeps minimum", 10 * time.Second, 30},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := unlimitedTaskTimeSeconds(tc.remaining); got != tc.want {
				t.Fatalf("unlimitedTaskTimeSeconds(%s) = %d, want %d", tc.remaining, got, tc.want)
			}
		})
	}
}