package arena

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFlagLedgerMultiFlag(t *testing.T) {
	l := NewFlagLedger(Challenge{ID: "c1", FlagCount: 2})
	if l.Complete() || l.Remaining() != 2 {
		t.Fatal("new ledger should have 2 remaining")
	}
	l.record("flag{a}", &SubmitResult{Accepted: true, Awarded: 100})
	l.record("flag{a}", &SubmitResult{Accepted: true, Duplicate: true})
	if l.AcceptedCount() != 1 || l.Awarded != 100 || l.Complete() {
		t.Fatalf("accepted=%d awarded=%d complete=%v", l.AcceptedCount(), l.Awarded, l.Complete())
	}
	l.record("flag{bad}", &SubmitResult{Accepted: false, Message: "no"})
	if l.Verdict("flag{bad}") != "rejected" {
		t.Fatal("rejected verdict not recorded")
	}
	l.record("flag{b}", &SubmitResult{Accepted: true, Awarded: 150})
	if !l.Complete() || l.Remaining() != 0 || l.Awarded != 250 {
		t.Fatalf("multi-flag ledger not complete: %+v", l)
	}
	if !l.AlreadyKnown(" flag{b} ") {
		t.Fatal("accepted flag should be known")
	}
}

func TestShouldBuyHint(t *testing.T) {
	base := HintContext{ElapsedRatio: 0.5, ChallengeScore: 1000, FlagCount: 2, Accepted: 0}
	cases := []struct {
		name  string
		offer HintOffer
		ctx   HintContext
		want  bool
	}{
		{"unavailable", HintOffer{ID: "h", Price: 10, Available: false}, base, false},
		{"solved all", HintOffer{ID: "h", Price: 10, Available: true}, func() HintContext { c := base; c.Accepted = 2; return c }(), false},
		{"too early", HintOffer{ID: "h", Price: 10, Available: true}, HintContext{ElapsedRatio: 0.1, ChallengeScore: 1000, FlagCount: 2}, false},
		{"price cap", HintOffer{ID: "h", Price: 200, Available: true}, base, false},
		{"ok", HintOffer{ID: "h", Price: 100, Available: true}, base, true},
		{"total cap", HintOffer{ID: "h", Price: 100, Available: true}, func() HintContext { c := base; c.HintSpent = 160; return c }(), false},
		{"free", HintOffer{ID: "h", Price: 0, Available: true}, HintContext{}, true},
		{"req trigger", HintOffer{ID: "h", Price: 50, Available: true}, func() HintContext { c := base; c.ElapsedRatio = 0; c.ModelRequests = 20; return c }(), true},
	}
	for _, tc := range cases {
		got, reason := ShouldBuyHint(tc.offer, tc.ctx)
		if got != tc.want {
			t.Errorf("%s: got %v (%s), want %v", tc.name, got, reason, tc.want)
		}
	}
}

func TestShouldReset(t *testing.T) {
	if ok, _ := ShouldReset(ResetContext{ResetAvailable: true}); ok {
		t.Fatal("must not reset without broken evidence")
	}
	if ok, _ := ShouldReset(ResetContext{ResetAvailable: true, ResetUsed: true, HealthBroken: true}); ok {
		t.Fatal("reset must be used at most once")
	}
	if ok, _ := ShouldReset(ResetContext{ResetAvailable: true, HealthBroken: true}); !ok {
		t.Fatal("broken env should reset")
	}
	if ok, _ := ShouldReset(ResetContext{ResetAvailable: true, ConsecutiveUnreachable: 5, Accepted: 1}); ok {
		t.Fatal("partial score with only unreachable should not reset")
	}
	if ok, _ := ShouldReset(ResetContext{ResetAvailable: true, ConsecutiveUnreachable: 5}); !ok {
		t.Fatal("5 consecutive unreachable should reset")
	}
}

func TestRuntimeMultiFlagHintAndReset(t *testing.T) {
	script := []MockScript{
		{
			Challenge: Challenge{ID: "c1", Title: "two flags", FlagCount: 2, TimeLimitSeconds: 600, Score: 1000},
			Flags:     []string{"flag{one}", "flag{two}"}, PointsPerFlag: 100,
			Hints: []MockHint{{Offer: HintOffer{ID: "h1", Price: 100}, Content: "hint body"}},
		},
		{Challenge: Challenge{ID: "c2", Title: "single", FlagCount: 1, TimeLimitSeconds: 300, Score: 500}, Flags: []string{"flag{solo}"}, PointsPerFlag: 200},
	}
	sched := NewMockScheduler(script)
	var mu sync.Mutex
	var hint string
	hintCh := make(chan string, 1)
	var sessions []*Session
	done := make(chan struct{}, 2)
	solver := SolverFunc(func(ctx context.Context, sess *Session) error {
		mu.Lock()
		sessions = append(sessions, sess)
		mu.Unlock()
		if sess.Challenge.ID == "c1" {
			if res, _ := sess.SubmitFlag(ctx, "flag{bad}"); res == nil || res.Accepted {
				t.Errorf("bad flag accepted")
			}
			if res, err := sess.SubmitFlag(ctx, "flag{one}"); err != nil || !res.Accepted {
				t.Fatalf("first flag: %v %v", res, err)
			}
			sess.UpdateProgress(20, 4)
			select {
			case <-hintCh:
			case <-time.After(2 * time.Second):
				t.Fatal("hint was not bought")
			}
			if res, err := sess.SubmitFlag(ctx, "flag{two}"); err != nil || !res.Accepted {
				t.Fatalf("second flag: %v %v", res, err)
			}
			// reset 只有一次：环境损坏证据成立时成功，再次调用被拒。
			if ok, _ := sess.TryReset(ctx, ResetContext{ResetAvailable: true, HealthBroken: true}); !ok {
				t.Fatal("first reset should succeed")
			}
			if ok, _ := sess.TryReset(ctx, ResetContext{ResetAvailable: true, HealthBroken: true}); ok {
				t.Fatal("second reset must be refused")
			}
			if !sess.Ledger.Complete() {
				t.Fatal("ledger should be complete after two flags")
			}
			done <- struct{}{}
			return nil
		}
		if res, err := sess.SubmitFlag(ctx, "flag{solo}"); err != nil || !res.Accepted {
			t.Fatalf("c2 flag: %v %v", res, err)
		}
		done <- struct{}{}
		return nil
	})
	rt := NewRuntime(sched, solver, RuntimeConfig{PollInterval: 5 * time.Millisecond, HintPollInterval: 15 * time.Millisecond}, nil)
	rt.OnHint = func(text string) {
		mu.Lock()
		hint = text
		mu.Unlock()
		select {
		case hintCh <- text:
		default:
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rt.Run(ctx); err != nil {
		t.Fatalf("runtime run: %v", err)
	}
	<-done
	<-done
	submitted, purchases, resets := sched.Stats()
	if purchases != 1 || resets != 1 || submitted < 4 {
		t.Fatalf("stats submitted=%d purchases=%d resets=%d", submitted, purchases, resets)
	}
	mu.Lock()
	defer mu.Unlock()
	if hint != "hint body" {
		t.Fatalf("hint=%q", hint)
	}
	if len(sessions) != 2 {
		t.Fatalf("sessions=%d", len(sessions))
	}
	if sessions[0].Ledger.HintSpent != 100 || sessions[0].Ledger.ResetPenalty != 50 || !sessions[0].Ledger.ResetUsed {
		t.Fatalf("ledger accounting wrong: %+v", sessions[0].Ledger)
	}
}

func TestHTTPClient(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/agent/state":
			io.WriteString(w, `{"data":{"status":"active","remaining_seconds":120,"challenge":{"id":"c1","title":"T","flag_count":2,"time_limit_seconds":300,"score":1000,"targets":["http://t"]},"hints":[{"id":"h1","price":50}]}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/challenges/c1/submit":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["challenge_id"] != "c1" || body["flag"] != "flag{x}" {
				t.Errorf("bad submit body: %+v", body)
			}
			io.WriteString(w, `{"correct":true,"awarded":120,"cumulative_score":120}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/challenges/c1/hints/h1":
			io.WriteString(w, `{"data":{"content":"tip"}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/challenges/c1/reset":
			io.WriteString(w, `{"success":true,"penalty":30}`)
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"message":"not found"}`)
		}
	}))
	defer server.Close()
	c := NewHTTPClient(ClientConfig{BaseURL: server.URL, Token: "tok"})
	ctx := context.Background()
	st, err := c.State(ctx)
	if err != nil || st.Challenge == nil || st.Challenge.ID != "c1" || st.Challenge.FlagCount != 2 || len(st.Hints) != 1 || !st.Hints[0].Available {
		t.Fatalf("state=%+v err=%v", st, err)
	}
	if gotAuth != "Bearer tok" {
		t.Fatalf("auth header=%q", gotAuth)
	}
	res, err := c.SubmitFlag(ctx, "c1", "flag{x}")
	if err != nil || !res.Accepted || res.Awarded != 120 || res.Score != 120 {
		t.Fatalf("submit=%+v err=%v", res, err)
	}
	txt, err := c.BuyHint(ctx, "c1", "h1")
	if err != nil || txt != "tip" {
		t.Fatalf("hint=%q err=%v", txt, err)
	}
	rr, err := c.ResetChallenge(ctx, "c1")
	if err != nil || !rr.OK || rr.Penalty != 30 {
		t.Fatalf("reset=%+v err=%v", rr, err)
	}
	if _, err := c.SubmitFlag(ctx, "nope", "flag{x}"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("expected 404 error, got %v", err)
	}
}

func TestRunMock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ok, logs := RunMock(ctx, func(level, format string, args ...any) {})
	if !ok {
		t.Fatalf("RunMock failed: %v", logs)
	}
	if len(logs) == 0 || !strings.Contains(strings.Join(logs, " "), "purchases=1") {
		t.Fatalf("unexpected logs: %v", logs)
	}
}
