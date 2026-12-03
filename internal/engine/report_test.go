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
		{Title: "Git 泄露", Severity: "high", CheckID: "git_exposure", Category: "信息泄露", URL: "http://127.0.0.1:18080/.git/config", Evidence: "line1\nline2", ReviewStatus: model.FindingReviewVerified, ReviewNote: "独立请求重新复现，返回 200", ReviewRequest: "GET /.git/config HTTP/1.1", ReviewResponse: "HTTP/1.1 200 OK", ReviewNegativeControl: "GET /.git/nonexistent 返回 404", ReviewedBy: "admin", ReviewedAt: "2026-12-03T01:00:00Z", CreatedAt: time.Now()},
		{Title: "弱口令", Severity: "critical", CheckID: "weak_basic", Category: "弱口令", URL: "http://127.0.0.1:18080/admin/", CreatedAt: time.Now()},
	}
	report := BuildReport(project, task, assets, findings)
	need := []string{"演示项目", "全链扫描", "18080", "全量模式", "Git 泄露", "弱口令", "严重", "攻击链研判", "独立复核", "已独立验证", "复核说明", "复核证据副本", "负对照"}
	for _, needle := range need {
		if !strings.Contains(report, needle) {
			t.Errorf("report missing %q", needle)
		}
	}
}

func TestReportResearchAppendix(t *testing.T) {
	exp := time.Now().Add(-time.Hour)
	project := &model.Project{Name: "研究项目", AuthorizationBasis: "LAB-2026", Authorized: true, Targets: []string{"http://127.0.0.1:18080"}}
	task := &model.Task{ID: "task-3", Name: "AI 研判", Mode: "ai"}
	state := &model.ResearchState{
		Facts:        []*model.Fact{{Statement: "后台使用默认口令", Source: "manual", Confidence: "high", Status: model.FactVerified, Version: 2}},
		Capabilities: []*model.Capability{{Name: "后台管理员会话", Kind: model.CapabilityKindSession, Identity: "admin", Status: model.CapabilityActive, ExpiresAt: &exp}},
		Intents:      []*model.Intent{{Title: "验证越权", Action: "读取 /admin", Requires: []string{"后台管理员会话"}, Status: model.IntentBlocked, BlockedReason: "能力已过期"}},
		Blocked:      1,
		BlockedPlans: 1,
	}
	report := BuildReportDocument(project, task, "rep-3", nil, nil, nil, model.DeliveryGate{Deliverable: true}, nil, state)
	for _, needle := range []string{"研究状态与能力", "后台使用默认口令", "已复核", "后台管理员会话", "已过期", "Planner 意图", "验证越权", "已阻断", "blocked/expired"} {
		if !strings.Contains(report, needle) {
			t.Errorf("research appendix missing %q", needle)
		}
	}
}

func TestReportMandateAndDenials(t *testing.T) {
	exp := time.Now().Add(24 * time.Hour)
	project := &model.Project{
		Name: "授权边界", Client: "实验室", AuthorizationBasis: "MANDATE-2026",
		Authorized: true, Targets: []string{"https://example.com:443/auth/login"},
		MandateStrength: "read", MandateExpiresAt: &exp, PathScoped: true,
	}
	task := &model.Task{ID: "task-2", Name: "只读侦察", Mode: "recon", Options: model.TaskOptions{Ports: "web"}}
	audit := &model.ScopeAudit{Total: 2, Recent: []model.ScopeDenial{
		{Method: "POST", URL: "https://example.com/auth/login", Reason: "授权强度为 read，只允许只读请求"},
		{Method: "GET", URL: "https://example.com/admin/", Reason: "路径 /admin/ 不在授权范围"},
	}}
	report := BuildReportDocument(project, task, "rep-1", nil, nil, nil, model.DeliveryGate{Deliverable: true}, audit)
	for _, needle := range []string{"授权强度：read", "授权有效期", "路径约束：已启用", "边界拦截：本次任务共拒绝 **2** 次", "越界拦截记录", "POST"} {
		if !strings.Contains(report, needle) {
			t.Errorf("report missing %q", needle)
		}
	}
}
