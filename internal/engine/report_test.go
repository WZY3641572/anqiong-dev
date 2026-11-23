package engine

import (
	"strings"
	"testing"
	"time"

	"anqiong/internal/model"
)

func TestBuildReport(t *testing.T) {
	project := &model.Project{
		Name: "演示项目", Client: "实验室", AuthorizationBasis: "LAB-2026",
		Authorized: true, Targets: []string{"http://127.0.0.1:18080"},
	}
	task := &model.Task{
		ID: "task-1", Name: "全链扫描", Mode: "full",
		Options: model.TaskOptions{Ports: "custom", CustomPorts: "18080"},
	}
	assets := []*model.Asset{{Kind: "url", Value: "http://127.0.0.1:18080", URL: "http://127.0.0.1:18080", Title: "Mock", Tech: []string{"Nginx"}}}
	findings := []*model.Finding{
		{Title: "Git 泄露", Severity: "high", CheckID: "git_exposure", Category: "信息泄露", URL: "http://127.0.0.1:18080/.git/config", Evidence: "line1\nline2", CreatedAt: time.Now()},
		{Title: "弱口令", Severity: "critical", CheckID: "weak_basic", Category: "弱口令", URL: "http://127.0.0.1:18080/admin/", CreatedAt: time.Now()},
	}
	report := BuildReport(project, task, assets, findings)
	need := []string{"演示项目", "全链扫描", "18080", "全量模式", "Git 泄露", "弱口令", "严重", "攻击链研判"}
	for _, needle := range need {
		if !strings.Contains(report, needle) {
			t.Errorf("report missing %q", needle)
		}
	}
}
