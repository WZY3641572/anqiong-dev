package judge

import (
	"strings"
	"testing"

	"anqiong/internal/model"
)

func comp(platform string) *model.CompetitionSecret {
	c := &model.CompetitionSecret{Competition: model.Competition{
		ID: "c1", Platform: platform,
	}}
	c.APIToken = "token"
	return c
}

func ch() *model.CompetitionChallenge {
	return &model.CompetitionChallenge{ID: "ch1", ExternalID: "42", Title: "Jobs API"}
}

func TestCTFdBuildAndVerdict(t *testing.T) {
	c := comp("CTFd")
	req := CTFd{}.Build(c, ch(), "flag{test}")
	if req.Path != "/api/v1/challenges/attempt" {
		t.Fatalf("path = %q", req.Path)
	}
	if !strings.Contains(req.Body, `"challenge_id":42`) || !strings.Contains(req.Body, `"submission":"flag{test}"`) {
		t.Fatalf("body = %s", req.Body)
	}
	if !(CTFd{}).Accepted(c, 200, []byte(`{"data":{"status":"correct"}}`)) {
		t.Fatal("correct verdict rejected")
	}
	if (CTFd{}).Accepted(c, 200, []byte(`{"data":{"status":"incorrect"}}`)) {
		t.Fatal("incorrect verdict accepted")
	}
}

func TestGenericRejectsIncorrectMessage(t *testing.T) {
	c := comp("generic")
	if (Generic{}).Accepted(c, 200, []byte(`{"code":0,"message":"flag incorrect"}`)) {
		t.Fatal("generic adapter treated incorrect as accepted")
	}
	if !(Generic{}).Accepted(c, 200, []byte(`{"success":true}`)) {
		t.Fatal("generic adapter rejected success")
	}
}

func TestGenericBuildEscapesFlag(t *testing.T) {
	c := comp("generic")
	c.SubmitBody = `{"challenge_id":"{{challenge_id}}","flag":"{{flag}}"}`
	c.SubmitContentType = "application/json"
	req := Generic{}.Build(c, ch(), "a\"b")
	if strings.Contains(req.Body, `a"b`) {
		t.Fatalf("flag was not JSON escaped: %s", req.Body)
	}
}
