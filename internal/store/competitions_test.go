package store

import (
	"testing"

	"anqiong/internal/model"
)

func TestCompetitionStoreLifecycle(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	project := &model.Project{Name: "赛事项目", Authorized: true, Targets: []string{"10.0.100.58"}, MandateStrength: "exploit", AuthorizationBasis: "LAB"}
	if err := st.CreateProject(project); err != nil {
		t.Fatal(err)
	}
	comp := &model.Competition{Name: "TSecBench", Platform: "TSecBench", ProjectID: project.ID, APIBase: "http://127.0.0.1:18888", SubmitPath: "/submit", SubmitBody: `{"challenge_id":"{{challenge_id}}","flag":"{{flag}}"}`}
	if err := st.CreateCompetition(comp, "secret-token"); err != nil {
		t.Fatal(err)
	}
	if comp.ID == "" || !comp.APITokenSet {
		t.Fatalf("competition not initialised: %+v", comp)
	}
	secret, err := st.GetCompetitionSecret(comp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if secret.APIToken != "secret-token" {
		t.Fatalf("token = %q", secret.APIToken)
	}
	if err := st.SetCompetitionToken(comp.ID, ""); err != nil {
		t.Fatal(err)
	}
	secret, _ = st.GetCompetitionSecret(comp.ID)
	if secret.APITokenSet || secret.APIToken != "" {
		t.Fatalf("token clear failed: %+v", secret)
	}

	ch := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "xben-001", Title: "默认口令", Points: 200, Target: "http://10.0.100.58"}
	if err := st.UpsertChallenge(ch); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertChallenge(ch); err != nil {
		t.Fatal(err)
	}
	items, err := st.ListChallenges(comp.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("challenges = %d err=%v", len(items), err)
	}
	if items[0].ID == "" || items[0].Status != model.ChallengeImported {
		t.Fatalf("challenge = %+v", items[0])
	}
	_ = st.SetChallengeSolved(items[0].ID, "flag{****}")
	ch2 := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "xben-001", Title: "默认口令（更新）", Points: 200}
	_ = st.UpsertChallenge(ch2)
	got, _ := st.GetChallenge(items[0].ID)
	if got.Status != model.ChallengeSolved || got.FlagPreview != "flag{****}" {
		t.Fatalf("solved state not preserved: %+v", got)
	}
	c, _ := st.GetCompetition(comp.ID)
	if c.ChallengeCount != 1 || c.SolvedCount != 1 || c.Score != 200 {
		t.Fatalf("counts = %d/%d/%d", c.ChallengeCount, c.SolvedCount, c.Score)
	}
	syncBase := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "xben-sync", Title: "同步题", Points: 100}
	if err := st.UpsertChallenge(syncBase); err != nil {
		t.Fatal(err)
	}
	syncSolved := &model.CompetitionChallenge{CompetitionID: comp.ID, ExternalID: "xben-sync", Title: "同步题", Points: 100, Status: model.ChallengeSolved}
	if err := st.UpsertChallenge(syncSolved); err != nil {
		t.Fatal(err)
	}
	gotSync, _ := st.GetChallenge(syncBase.ID)
	if gotSync.Status != model.ChallengeSolved {
		t.Fatalf("sync solved state not applied: %+v", gotSync)
	}

	vpn := &model.VPNProfile{CompetitionID: comp.ID, Name: "赛事 VPN", RemoteHost: "127.0.0.1", RemotePort: 1194, Protocol: "udp", CIDR: "10.0.0.0/8", Status: model.VPNRunning}
	if err := st.CreateVPNProfile(vpn, "client\nremote 127.0.0.1 1194\n", "u", "p"); err != nil {
		t.Fatal(err)
	}
	_ = st.UpdateVPNStatus(vpn.ID, model.VPNRunning, "", nil)
	raw, user, pass := st.GetVPNConfig(vpn.ID)
	if raw == "" || user != "u" || pass != "p" {
		t.Fatalf("vpn config = %q/%q/%q", raw, user, pass)
	}
	st.ResetRunningVPNStatuses()
	gotVPN, _ := st.GetVPNProfile(vpn.ID)
	if gotVPN.Status != model.VPNStopped {
		t.Fatalf("vpn status = %s", gotVPN.Status)
	}

	sub := &model.CompetitionSubmission{CompetitionID: comp.ID, ChallengeID: items[0].ID, FlagPreview: "flag{****}", FlagHash: "hash", Verdict: model.SubmissionAccepted, HTTPStatus: 200}
	if err := st.CreateSubmission(sub); err != nil {
		t.Fatal(err)
	}
	subs, _ := st.ListSubmissions(items[0].ID, 10)
	if len(subs) != 1 || subs[0].Verdict != model.SubmissionAccepted {
		t.Fatalf("submissions = %+v", subs)
	}

	att := &model.ChatAttachment{ConversationID: "c1", Name: "a.ovpn", Kind: "vpn", Content: "remote x"}
	if err := st.CreateChatAttachment(att); err != nil {
		t.Fatal(err)
	}
	if a, err := st.GetChatAttachment(att.ID); err != nil || a.Name != "a.ovpn" {
		t.Fatalf("attachment = %+v err=%v", a, err)
	}
}
