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

	if err := st.DeleteFact(f.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetFact(f.ID); err != ErrNotFound {
		t.Fatalf("expected not found, got %v", err)
	}
}
