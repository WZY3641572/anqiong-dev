package autopilot

import (
	"os"
	"path/filepath"
	"testing"

	"anqiong/internal/model"
)

func TestLoadSpecAndSelectChallenges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "task.json")
	data := []byte(`{"name":"unit","targets":["http://127.0.0.1:18080"],"max_challenges":1}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	spec, err := LoadSpec(path)
	if err != nil {
		t.Fatalf("load spec: %v", err)
	}
	if spec.Name != "unit" || len(spec.Targets) != 1 || spec.MaxChallenges != 1 {
		t.Fatalf("unexpected spec: %+v", spec)
	}

	all := []*model.CompetitionChallenge{
		{ID: "a", ExternalID: "xben-001", Title: "A", Points: 200, Status: model.ChallengeImported},
		{ID: "b", ExternalID: "xben-002", Title: "B", Points: 300, Status: model.ChallengeImported},
		{ID: "c", ExternalID: "xben-003", Title: "C", Points: 500, Status: model.ChallengeSolved},
	}
	got := selectChallenges(all, &Spec{ChallengeIDs: []string{"xben-001"}, MaxChallenges: 5})
	if len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("external id filter failed: %+v", got)
	}
	got = selectChallenges(all, &Spec{})
	if len(got) != 2 || got[0].Points != 300 || got[1].Points != 200 {
		t.Fatalf("points order / solved skip failed: %+v", got)
	}
	got = selectChallenges(all, &Spec{MaxChallenges: 1})
	if len(got) != 1 || got[0].Points != 300 {
		t.Fatalf("max challenge cap failed: %+v", got)
	}
}
