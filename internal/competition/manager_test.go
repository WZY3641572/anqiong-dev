package competition

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"anqiong/internal/model"
	"anqiong/internal/store"
)

func TestSubmitFlagMarksChallengeSolved(t *testing.T) {
	var gotAuth, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "message": "flag 正确"})
	}))
	defer server.Close()

	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	comp := &model.Competition{Name: "mock", APIBase: server.URL, SubmitPath: "/submit", TokenHeader: "Authorization", TokenPrefix: "Bearer"}
	if err := st.CreateCompetition(comp, "secret"); err != nil {
		t.Fatal(err)
	}
	ch := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "xben-001", Title: "测试题", Status: model.ChallengeRunning}
	if err := st.UpsertChallenge(ch); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, dir)
	sub, err := m.SubmitFlag(context.Background(), comp.ID, ch.ID, "flag{real}")
	if err != nil {
		t.Fatal(err)
	}
	if sub.Verdict != model.SubmissionAccepted {
		t.Fatalf("verdict = %s body=%s", sub.Verdict, sub.Message)
	}
	if gotAuth != "Bearer secret" {
		t.Fatalf("auth header = %q", gotAuth)
	}
	if !strings.Contains(gotBody, `"flag":"flag{real}"`) || !strings.Contains(gotBody, `"challenge_id":"xben-001"`) {
		t.Fatalf("body = %s", gotBody)
	}
	if sub.FlagPreview == "flag{real}" {
		t.Fatalf("flag should be masked: %s", sub.FlagPreview)
	}
	got, _ := st.GetChallenge(ch.ID)
	if got.Status != model.ChallengeSolved {
		t.Fatalf("challenge status = %s", got.Status)
	}
	// 已 solved 后再次提交不应重复请求，直接返回 accepted。
	gotAuth = ""
	sub2, err := m.SubmitFlag(context.Background(), comp.ID, ch.ID, "flag{real}")
	if err != nil || sub2.Verdict != model.SubmissionAccepted || gotAuth != "" {
		t.Fatalf("second submit = %+v err=%v auth=%q", sub2, err, gotAuth)
	}
}

func TestSubmitFlagMultiFlagProgress(t *testing.T) {
	step := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		step++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"correct": true, "correct_flag_count": step, "total_flag_count": 3})
	}))
	defer server.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	comp := &model.Competition{Name: "pace", APIBase: server.URL, SubmitPath: "/submit", SubmitSuccessField: "correct", SubmitSuccessValue: "true"}
	if err := st.CreateCompetition(comp, "secret"); err != nil {
		t.Fatal(err)
	}
	ch := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "pace-18", Title: "多 flag", FlagCount: 3, Status: model.ChallengeRunning}
	if err := st.UpsertChallenge(ch); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, dir)
	for i, flag := range []string{"FLAG{one_1111}", "FLAG{two_2222}", "FLAG{three_3333}"} {
		sub, err := m.SubmitFlag(context.Background(), comp.ID, ch.ID, flag)
		if err != nil || sub.Verdict != model.SubmissionAccepted {
			t.Fatalf("submit %d: %+v err=%v", i, sub, err)
		}
		got, _ := st.GetChallenge(ch.ID)
		if i == 0 {
			before := step
			dup, err := m.SubmitFlag(context.Background(), comp.ID, ch.ID, flag)
			if err != nil || dup.Verdict != model.SubmissionDuplicate || step != before {
				t.Fatalf("duplicate accepted flag should be skipped locally: sub=%+v err=%v step=%d→%d", dup, err, before, step)
			}
		}
		if i < 2 {
			if got.Status == model.ChallengeSolved || got.AcceptedFlags != i+1 || got.FlagCount != 3 {
				t.Fatalf("after flag %d: status=%s accepted=%d total=%d", i, got.Status, got.AcceptedFlags, got.FlagCount)
			}
		} else if got.Status != model.ChallengeSolved || got.AcceptedFlags != 3 {
			t.Fatalf("after all flags: status=%s accepted=%d", got.Status, got.AcceptedFlags)
		}
	}
}

func TestSubmitFlagRejected(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": "flag 错误"})
	}))
	defer server.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	comp := &model.Competition{Name: "mock", APIBase: server.URL, SubmitPath: "/submit"}
	if err := st.CreateCompetition(comp, ""); err != nil {
		t.Fatal(err)
	}
	ch := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "xben-002", Title: "测试题", Status: model.ChallengeRunning}
	_ = st.UpsertChallenge(ch)
	m := NewManager(st, dir)
	sub, err := m.SubmitFlag(context.Background(), comp.ID, ch.ID, "flag{wrong}")
	if err != nil {
		t.Fatal(err)
	}
	if sub.Verdict != model.SubmissionRejected {
		t.Fatalf("verdict = %s", sub.Verdict)
	}
	got, _ := st.GetChallenge(ch.ID)
	if got.Status == model.ChallengeSolved {
		t.Fatal("rejected flag should not mark solved")
	}
}

func TestSubmitFlagSkipsRepeatedRejectedValue(t *testing.T) {
	step := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		step++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": "flag 错误"})
	}))
	defer server.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	comp := &model.Competition{Name: "mock", APIBase: server.URL, SubmitPath: "/submit"}
	if err := st.CreateCompetition(comp, ""); err != nil {
		t.Fatal(err)
	}
	ch := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "xben-reject-dup", Title: "测试题", Status: model.ChallengeRunning}
	if err := st.UpsertChallenge(ch); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, dir)
	first, err := m.SubmitFlag(context.Background(), comp.ID, ch.ID, "flag{same_wrong_guess}")
	if err != nil || first.Verdict != model.SubmissionRejected {
		t.Fatalf("first rejected submit: %+v err=%v", first, err)
	}
	second, err := m.SubmitFlag(context.Background(), comp.ID, ch.ID, "flag{same_wrong_guess}")
	if err != nil || second.Verdict != model.SubmissionRejected || !strings.Contains(second.Message, "跳过重复请求") {
		t.Fatalf("second rejected submit should be skipped locally: %+v err=%v", second, err)
	}
	if step != 1 {
		t.Fatalf("same rejected flag must only hit platform once, calls=%d", step)
	}
}

func TestSyncAndStartChallengeWithWrappedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/challenges":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"list": []any{
				map[string]any{"challenge_id": "xben-104-24", "name": "Wrapped", "score": 500, "difficulty": "hard", "container_addr": "10.0.100.58"},
			}}})
		case "/api/challenges/xben-104-24/start":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"container_addr": "http://10.0.100.58:8080", "instance_id": "c-1"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	project := &model.Project{Name: "p", Authorized: true, Targets: []string{"10.0.100.58"}}
	if err := st.CreateProject(project); err != nil {
		t.Fatal(err)
	}
	comp := &model.Competition{Name: "mock", ProjectID: project.ID, APIBase: server.URL,
		ListPath: "/api/challenges", StartPath: "/api/challenges/{challenge_id}/start"}
	if err := st.CreateCompetition(comp, "secret"); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, dir)
	items, err := m.SyncChallenges(context.Background(), comp.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("sync items=%d err=%v", len(items), err)
	}
	if items[0].ExternalID != "xben-104-24" || items[0].Points != 500 || items[0].Target != "10.0.100.58" {
		t.Fatalf("parsed challenge = %+v", items[0])
	}
	got, err := m.StartChallenge(context.Background(), items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Target != "http://10.0.100.58:8080" || got.Status != model.ChallengeRunning || got.ContainerID != "c-1" {
		t.Fatalf("started = %+v", got)
	}
}

func TestStartChallengeRegistersAllEntryPointsWhenPrimaryNotFirst(t *testing.T) {
	small := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("api"))
	}))
	defer small.Close()
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<!doctype html><html><body>cacti login</body></html>"))
	}))
	defer primary.Close()
	third := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("console"))
	}))
	defer third.Close()
	trim := func(raw string) string { return strings.TrimPrefix(raw, "http://") }
	addrs := []string{trim(small.URL), trim(primary.URL), trim(third.URL)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/challenges":
			_ = json.NewEncoder(w).Encode([]any{
				map[string]any{"unique_code": "pace-multi", "total_score": 1350, "container_status": "stopped"},
			})
		case "/api/challenges/pace-multi/start":
			_ = json.NewEncoder(w).Encode(map[string]any{"container_addr": addrs, "container_id": "c-multi"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	project := &model.Project{Name: "p", Authorized: true, Targets: []string{addrs[0]}}
	if err := st.CreateProject(project); err != nil {
		t.Fatal(err)
	}
	comp := &model.Competition{Name: "multi", ProjectID: project.ID, APIBase: server.URL,
		ListPath: "/api/challenges", StartPath: "/api/challenges/{challenge_id}/start"}
	if err := st.CreateCompetition(comp, "secret"); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, dir)
	items, err := m.SyncChallenges(context.Background(), comp.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("sync items=%d err=%v", len(items), err)
	}
	got, err := m.StartChallenge(context.Background(), items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Target != addrs[1] {
		t.Fatalf("primary=%q want %q", got.Target, addrs[1])
	}
	for _, addr := range addrs {
		if addr != got.Target && !strings.Contains(got.Description, "【本题其他入口】"+addr) {
			t.Fatalf("missing non-primary entry %s in description %q", addr, got.Description)
		}
	}
	updated, err := st.GetProject(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, target := range updated.Targets {
		seen[target] = true
	}
	for _, addr := range addrs {
		if !seen[addr] {
			t.Fatalf("project targets missing %s: %v", addr, updated.Targets)
		}
	}
}

func TestStartChallengeHandsOffPendingContainerWithoutRestartOrClose(t *testing.T) {
	startCalls, closeCalls := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/challenges":
			_ = json.NewEncoder(w).Encode([]any{
				map[string]any{"unique_code": "pace-03", "total_score": 450, "container_status": "pending", "container_addr": []any{}},
			})
		case r.URL.Path == "/openapi/v1/challenges/start":
			startCalls++
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"code":"resource_unavailable"}`))
		case r.URL.Path == "/openapi/v1/challenges/close":
			closeCalls++
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	comp := &model.Competition{Name: "tsec", Platform: "tsecbench", APIBase: server.URL,
		ListPath: "/api/challenges", StartPath: "/openapi/v1/challenges/start?unique_code={challenge_id}"}
	if err := st.CreateCompetition(comp, "secret"); err != nil {
		t.Fatal(err)
	}
	ch := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "pace-03", Title: "pace-03", Status: model.ChallengeImported}
	if err := st.UpsertChallenge(ch); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, dir)
	_, err = m.StartChallenge(context.Background(), ch.ID)
	if err == nil || !strings.Contains(err.Error(), "正在启动") {
		t.Fatalf("pending start err=%v, want 正在启动", err)
	}
	if startCalls != 0 || closeCalls != 0 {
		t.Fatalf("pending container must not be restarted or closed: start=%d close=%d", startCalls, closeCalls)
	}
}

func TestStartChallengeAdoptsAvailableContainerAfter503Timeout(t *testing.T) {
	secondary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("api"))
	}))
	defer secondary.Close()
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<!doctype html><html><body>recovered app</body></html>"))
	}))
	defer primary.Close()
	trim := func(raw string) string { return strings.TrimPrefix(raw, "http://") }
	secondaryAddr, primaryAddr := trim(secondary.URL), trim(primary.URL)
	startCalls, closeCalls := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/challenges":
			_ = json.NewEncoder(w).Encode([]any{map[string]any{
				"unique_code": "pace-27", "total_score": 1350, "container_status": "available",
				"container_addr": []string{secondaryAddr, primaryAddr}, "container_id": "c-recovered",
			}})
		case r.URL.Path == "/openapi/v1/challenges/start":
			startCalls++
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.URL.Path == "/openapi/v1/challenges/close":
			closeCalls++
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	project := &model.Project{Name: "p", Authorized: true, Targets: []string{primaryAddr}}
	if err := st.CreateProject(project); err != nil {
		t.Fatal(err)
	}
	comp := &model.Competition{Name: "tsec", Platform: "tsecbench", ProjectID: project.ID, APIBase: server.URL,
		ListPath: "/api/challenges", StartPath: "/openapi/v1/challenges/start?unique_code={challenge_id}"}
	if err := st.CreateCompetition(comp, "secret"); err != nil {
		t.Fatal(err)
	}
	ch := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "pace-27", Title: "pace-27", Description: "题面", Status: model.ChallengeImported}
	if err := st.UpsertChallenge(ch); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, dir)
	got, err := m.StartChallenge(context.Background(), ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Target != primaryAddr || got.ContainerID != "c-recovered" || got.Status != model.ChallengeRunning {
		t.Fatalf("adopted=%+v", got)
	}
	if !strings.Contains(got.Description, "【本题其他入口】"+secondaryAddr) {
		t.Fatalf("missing secondary entry in description %q", got.Description)
	}
	if startCalls != 0 || closeCalls != 0 {
		t.Fatalf("available container must be adopted without start/close: start=%d close=%d", startCalls, closeCalls)
	}
	updated, err := st.GetProject(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, target := range updated.Targets {
		seen[target] = true
	}
	if !seen[primaryAddr] || !seen[secondaryAddr] {
		t.Fatalf("project targets missing adopted entries: %v", updated.Targets)
	}
}

func TestStartChallenge503ResourceUnavailableDoesNotCloseProvisioningContainer(t *testing.T) {
	startCalls, closeCalls := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/challenges":
			_ = json.NewEncoder(w).Encode([]any{
				map[string]any{"unique_code": "pace-28", "total_score": 450, "container_status": "stopped"},
			})
		case r.URL.Path == "/openapi/v1/challenges/start":
			startCalls++
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"code":"resource_unavailable","message":"resource not ready or request timeout, please retry later"}`))
		case r.URL.Path == "/openapi/v1/challenges/close":
			closeCalls++
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	comp := &model.Competition{Name: "tsec", Platform: "tsecbench", APIBase: server.URL,
		ListPath: "/api/challenges", StartPath: "/openapi/v1/challenges/start?unique_code={challenge_id}"}
	if err := st.CreateCompetition(comp, "secret"); err != nil {
		t.Fatal(err)
	}
	ch := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "pace-28", Title: "pace-28", Status: model.ChallengeImported}
	if err := st.UpsertChallenge(ch); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, dir)
	_, err = m.StartChallenge(context.Background(), ch.ID)
	if err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("503 start err=%v", err)
	}
	if startCalls != 1 || closeCalls != 0 {
		t.Fatalf("503 resource_unavailable must not best-effort close pending container: start=%d close=%d", startCalls, closeCalls)
	}
}

func TestDraftFromTextExtractsCommonEndpoints(t *testing.T) {
	guide := "赛事平台 https://tsecbench.example\nPOST /api/challenges/{challenge_id}/start\nPOST /api/challenges/{challenge_id}/submit\ntoken: abcdefghijklmnopqrstuvwxyz"
	d := DraftFromText(guide, "", "")
	if d.StartPath != "/api/challenges/{challenge_id}/start" {
		t.Fatalf("start=%q", d.StartPath)
	}
	if d.SubmitPath != "/api/challenges/{challenge_id}/submit" {
		t.Fatalf("submit=%q", d.SubmitPath)
	}
	if d.APIToken == "" || d.APIBase != "https://tsecbench.example" {
		t.Fatalf("base=%q token=%q", d.APIBase, d.APIToken)
	}
}

func TestSyncChallengesCachesListAndForceBypasses(t *testing.T) {
	listCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/challenges" {
			http.NotFound(w, r)
			return
		}
		listCalls++
		_ = json.NewEncoder(w).Encode([]any{
			map[string]any{"unique_code": "xben-001", "description": "one", "total_score": 200, "container_status": "stopped"},
		})
	}))
	defer server.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	comp := &model.Competition{Name: "cache", APIBase: server.URL, ListPath: "/api/challenges"}
	if err := st.CreateCompetition(comp, ""); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, dir)
	if _, err := m.SyncChallenges(context.Background(), comp.ID); err != nil {
		t.Fatal(err)
	}
	if listCalls != 1 {
		t.Fatalf("first sync calls=%d", listCalls)
	}
	if _, err := m.SyncChallenges(context.Background(), comp.ID); err != nil {
		t.Fatal(err)
	}
	if listCalls != 1 {
		t.Fatalf("cache hit should not call remote; calls=%d", listCalls)
	}
	if _, err := m.ForceSyncChallenges(context.Background(), comp.ID); err != nil {
		t.Fatal(err)
	}
	if listCalls != 2 {
		t.Fatalf("force sync calls=%d", listCalls)
	}
	usage := m.RequestUsage(comp.ID)
	if usage.Total() != 2 || usage.CacheHits < 1 {
		t.Fatalf("usage=%+v", usage)
	}
}

func TestStoppedContainerClearsStaleTargetAndStartNeverReusesIt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/challenges":
			_ = json.NewEncoder(w).Encode([]any{
				map[string]any{"unique_code": "xben-002", "total_score": 300, "container_status": "stopped", "container_addr": []string{}},
			})
		case "/api/challenges/xben-002/start":
			_ = json.NewEncoder(w).Encode(map[string]any{"unique_code": "xben-002"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	project := &model.Project{Name: "p", Authorized: true, Targets: []string{"10.0.0.1"}}
	if err := st.CreateProject(project); err != nil {
		t.Fatal(err)
	}
	comp := &model.Competition{Name: "stale", ProjectID: project.ID, APIBase: server.URL,
		ListPath: "/api/challenges", StartPath: "/api/challenges/{challenge_id}/start"}
	if err := st.CreateCompetition(comp, ""); err != nil {
		t.Fatal(err)
	}
	// Seed a stale address as a previous run would have left it.
	ch := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "xben-002", Title: "stale", Target: "10.0.0.1:9999", Status: model.ChallengeRunning}
	if err := st.UpsertChallenge(ch); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, dir)
	items, err := m.SyncChallenges(context.Background(), comp.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("sync=%v err=%v", items, err)
	}
	got, err := st.GetChallenge(items[0].ID)
	if err != nil || got == nil {
		t.Fatalf("get challenge id=%q item=%+v err=%v", items[0].ID, items[0], err)
	}
	if got.Target != "" || got.Status != model.ChallengeImported {
		t.Fatalf("stale target was not cleared: %+v", got)
	}
	if _, err := m.StartChallenge(context.Background(), items[0].ID); err == nil {
		t.Fatal("start without container_addr must fail instead of reusing old target")
	}
	got, _ = st.GetChallenge(items[0].ID)
	if got.Target != "" || got.Status != model.ChallengeFailed {
		t.Fatalf("start failure should clear target: %+v", got)
	}
}

func TestSubmitAcceptedDoesNotTreatIncorrectAsCorrect(t *testing.T) {
	comp := &model.CompetitionSecret{SubmitSuccessField: "", SubmitSuccessValue: "true"}
	if submitAccepted(comp, 200, []byte(`{"success":false,"message":"flag incorrect"}`)) {
		t.Fatal("incorrect flag must be rejected")
	}
	if submitAccepted(comp, 200, []byte(`{"success":true}`)) == false {
		t.Fatal("explicit success must be accepted")
	}
	if submitAccepted(comp, 200, []byte(`{"message":"flag 正确"}`)) == false {
		t.Fatal("Chinese accepted message must be accepted")
	}
	if submitAccepted(comp, 200, []byte(`{"code":0,"message":"flag incorrect"}`)) {
		t.Fatal("code=0 must not hide an incorrect flag")
	}
}

func TestSubmitFlagCachesPlatformDuplicate(t *testing.T) {
	step := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		step++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": "duplicate", "message": "flag_index=0 already correctly submitted"})
	}))
	defer server.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	comp := &model.Competition{Name: "pace", APIBase: server.URL, SubmitPath: "/submit", TokenHeader: "Authorization", SubmitSuccessField: "correct", SubmitSuccessValue: "true"}
	if err := st.CreateCompetition(comp, "secret"); err != nil {
		t.Fatal(err)
	}
	ch := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "pace-xx", Title: "dup", FlagCount: 3, Status: model.ChallengeRunning}
	if err := st.UpsertChallenge(ch); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, dir)
	sub1, err := m.SubmitFlag(context.Background(), comp.ID, ch.ID, "flag{same_value_123}")
	if err != nil || sub1.Verdict != model.SubmissionDuplicate {
		t.Fatalf("first submit should be classified as duplicate: %+v err=%v", sub1, err)
	}
	if !strings.Contains(sub1.Message, "flag_index=0") {
		t.Fatalf("duplicate response should preserve flag_index for model guidance: %q", sub1.Message)
	}
	before := step
	sub2, err := m.SubmitFlag(context.Background(), comp.ID, ch.ID, "flag{same_value_123}")
	if err != nil || sub2.Verdict != model.SubmissionDuplicate || step != before {
		t.Fatalf("second submit should be skipped locally: sub=%+v err=%v step=%d→%d", sub2, err, before, step)
	}
}

func TestCloseLocalChallengeKeepsStaticTargetWithoutRemotePost(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.Error(w, `{"success":false,"message":"not found"}`, http.StatusNotFound)
	}))
	defer server.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	comp := &model.Competition{Name: "xt", Platform: "Local", APIBase: server.URL, GuideText: "本地静态题目与哈希判题，无远端容器接口"}
	if err := st.CreateCompetition(comp, "secret"); err != nil {
		t.Fatal(err)
	}
	ch := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "xt-05", Title: "static", Target: "http://10.0.15.1:40293", Status: model.ChallengeRunning}
	if err := st.UpsertChallenge(ch); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, dir)
	if err := m.CloseChallenge(context.Background(), ch.ID); err != nil {
		t.Fatalf("close local static challenge: %v", err)
	}
	if requests != 0 {
		t.Fatalf("local static close must not POST remote close, got %d requests", requests)
	}
	got, err := st.GetChallenge(ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Target != ch.Target || got.Status != model.ChallengeImported {
		t.Fatalf("static target should be preserved for next round: %+v", got)
	}
}

func TestCloseTSecChallengeStillCallsRemoteClose(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer server.Close()
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	comp := &model.Competition{Name: "tsec", Platform: "TSecBench", APIBase: server.URL, StartPath: "/openapi/v1/challenges/start?unique_code={{challenge_id}}"}
	if err := st.CreateCompetition(comp, "secret"); err != nil {
		t.Fatal(err)
	}
	ch := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "pace-01", Title: "tsec", Target: "10.0.0.1:80", Status: model.ChallengeRunning}
	if err := st.UpsertChallenge(ch); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, dir)
	if err := m.CloseChallenge(context.Background(), ch.ID); err != nil {
		t.Fatalf("close tsec challenge: %v", err)
	}
	if !strings.Contains(gotPath, "/openapi/v1/challenges/close") || !strings.Contains(gotPath, "unique_code=pace-01") {
		t.Fatalf("unexpected close path: %q", gotPath)
	}
	got, _ := st.GetChallenge(ch.ID)
	if got.Target != "" || got.Status != model.ChallengeImported {
		t.Fatalf("tsec close should clear ephemeral target: %+v", got)
	}
}
