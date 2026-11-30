package scan

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"anqiong/internal/model"
)

type Check struct {
	ID          string                               `json:"id"`
	Name        string                               `json:"name"`
	Category    string                               `json:"category"`
	Severity    string                               `json:"severity"`
	Description string                               `json:"description"`
	Active      bool                                 `json:"active"`
	Run         func(*CheckContext) []*model.Finding `json:"-"`
}

type CheckContext struct {
	Ctx       context.Context
	Project   *model.Project
	Task      *model.Task
	Asset     *model.Asset
	BaseURL   string
	ExtraURLs []string
	Fetch     *Fetcher
	Log       func(level, format string, args ...any)
	MaxPaths  int
}

var registry = map[string]Check{}

func Register(c Check) { registry[c.ID] = c }

func AllChecks() []Check {
	out := make([]Check, 0, len(registry))
	for _, c := range registry {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func DefaultCheckIDs() []string {
	out := []string{}
	for _, c := range AllChecks() {
		if !c.Active {
			out = append(out, c.ID)
		}
	}
	return out
}

func CheckByID(checkID string) (Check, bool) {
	c, ok := registry[checkID]
	return c, ok
}

func (c *CheckContext) Finding(checkID, title, severity, category, url, description, evidence, remediation, next string, cvss float64) *model.Finding {
	f := &model.Finding{
		ProjectID:   c.Project.ID,
		TaskID:      c.Task.ID,
		CheckID:     checkID,
		Title:       title,
		Severity:    severity,
		Category:    category,
		URL:         url,
		Description: description,
		Evidence:    truncate(redactSecret(evidence), 4000),
		Remediation: remediation,
		NextStep:    next,
		CVSS:        cvss,
		Status:      model.FindingOpen,
	}
	if c.Asset != nil {
		f.AssetID = c.Asset.ID
	}
	// Attach the raw exchange that produced this URL, so the report can show
	// reproducible request/response evidence instead of a text summary only.
	if c.Fetch != nil {
		f.Request, f.Response = c.Fetch.Exchange(url)
	}
	return f
}

func (c *CheckContext) Logf(level, format string, args ...any) {
	if c.Log != nil {
		c.Log(level, format, args...)
	}
}

func RunCheck(ctx context.Context, project *model.Project, task *model.Task, asset *model.Asset, baseURL string, checkID string, timeout time.Duration, intensity string, extraURLs []string, logger func(level, format string, args ...any)) (findings []*model.Finding, err error) {
	check, ok := registry[checkID]
	if !ok {
		return nil, fmt.Errorf("未知检查项: %s", checkID)
	}
	scope, err := NewScope(project)
	if err != nil {
		return nil, err
	}
	if err := scope.CheckURL(baseURL); err != nil {
		return nil, err
	}
	timeoutAt := timeout
	if timeoutAt <= 0 {
		timeoutAt = 8 * time.Second
	}
	cc := &CheckContext{
		Ctx:       ctx,
		Project:   project,
		Task:      task,
		Asset:     asset,
		BaseURL:   baseURL,
		ExtraURLs: extraURLs,
		Fetch:     NewFetcher(scope, timeoutAt, intensity),
		Log:       logger,
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("检查 %s 异常: %v", checkID, r)
		}
	}()
	return check.Run(cc), nil
}

func normalizeSeverity(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical", "严重":
		return "critical"
	case "high", "高危":
		return "high"
	case "medium", "中危":
		return "medium"
	case "low", "低危":
		return "low"
	default:
		return "info"
	}
}
