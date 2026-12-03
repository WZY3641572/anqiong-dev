package store

import (
	"testing"
	"time"

	"anqiong/internal/model"
)

func TestResearchFactsAndCapabilities(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	f := &model.Fact{ProjectID: "p1", TaskID: "t1", Statement: "登录页存在默认口令", Source: "http_request", Confidence: "high", Evidence: "GET /login 200"}
	if err := st.InsertFact(f); err != nil {
		t.Fatal(err)
	}
	facts, err := st.ListFacts("p1", "", 50)
	if err != nil || len(facts) != 1 {
		t.Fatalf("facts=%d err=%v", len(facts), err)
	}
	if facts[0].Status != model.FactObserved || facts[0].Version != 1 {
		t.Fatalf("unexpected fact: %+v", facts[0])
	}

	f.Status = model.FactVerified
	if err := st.UpdateFact(f); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetFact(f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.FactVerified || got.Version != 2 {
		t.Fatalf("update not applied: %+v", got)
	}

	expired := time.Now().Add(-time.Hour).UTC()
	c1 := &model.Capability{ProjectID: "p1", TaskID: "t1", Name: "后台管理员会话", Kind: model.CapabilityKindSession, Identity: "admin", Entry: "Cookie SESSION", ExpiresAt: &expired}
	if err := st.InsertCapability(c1); err != nil {
		t.Fatal(err)
	}
	c2 := &model.Capability{ProjectID: "p1", Name: "普通用户身份", Kind: model.CapabilityKindIdentity, Status: model.CapabilityActive}
	if err := st.InsertCapability(c2); err != nil {
		t.Fatal(err)
	}
	caps, err := st.ListCapabilities("p1", "", 50)
	if err != nil || len(caps) != 2 {
		t.Fatalf("caps=%d err=%v", len(caps), err)
	}
	if !c2.Active() {
		t.Fatal("capability should be active")
	}

	state, err := st.GetResearch("p1", "")
	if err != nil {
		t.Fatal(err)
	}
	if state.FactStatus[model.FactVerified] != 1 || state.CapStatus[model.CapabilityExpired] != 1 || state.Blocked != 1 {
		t.Fatalf("unexpected research counts: %+v", state)
	}

	in := &model.Intent{ProjectID: "p1", TaskID: "t1", Title: "验证越权", Action: "读取 /admin", Requires: []string{"后台管理员会话"}, Status: model.IntentBlocked, BlockedReason: "能力已过期"}
	if err := st.InsertIntent(in); err != nil {
		t.Fatal(err)
	}
	intents, err := st.ListIntents("p1", "t1", 20)
	if err != nil || len(intents) != 1 || len(intents[0].Requires) != 1 {
		t.Fatalf("intents=%d err=%v", len(intents), err)
	}
	in.Status = model.IntentRunning
	if err := st.UpdateIntent(in); err != nil {
		t.Fatal(err)
	}
	gotIntent, err := st.GetIntent(in.ID)
	if err != nil || gotIntent.Status != model.IntentRunning {
		t.Fatalf("intent update failed: %+v err=%v", gotIntent, err)
	}
	state, err = st.GetResearch("p1", "t1")
	if err != nil {
		t.Fatal(err)
	}
	if state.IntentStatus[model.IntentRunning] != 1 {
		t.Fatalf("unexpected intent counts: %+v", state.IntentStatus)
	}

	if err := st.DeleteIntentsByTask("t1"); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.ListIntents("p1", "t1", 20); len(list) != 0 {
		t.Fatalf("intents not deleted: %d", len(list))
	}

	if err := st.DeleteFact(f.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetFact(f.ID); err != ErrNotFound {
		t.Fatalf("expected not found, got %v", err)
	}
}
