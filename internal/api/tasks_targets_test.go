package api

import (
	"testing"

	"anqiong/internal/model"
)

func TestValidateTaskTargetsAcceptsScopedSSHURL(t *testing.T) {
	project := &model.Project{
		Authorized:      true,
		MandateStrength: "active",
		Targets: []string{
			"http://10.30.15.1:44515",
			"ssh://ctf@10.30.15.1:38573",
		},
	}
	if err := validateTaskTargets(project, []string{"ssh://ctf@10.30.15.1:38573"}); err != nil {
		t.Fatalf("in-scope SSH target rejected: %v", err)
	}
	if err := validateTaskTargets(project, []string{"ssh://ctf@10.30.15.1:38574"}); err == nil {
		t.Fatal("out-of-scope SSH port should be rejected")
	}
	if err := validateTaskTargets(project, []string{"ssh://ctf@10.30.15.2:38573"}); err == nil {
		t.Fatal("out-of-scope SSH host should be rejected")
	}
}
