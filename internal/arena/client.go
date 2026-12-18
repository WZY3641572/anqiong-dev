package arena

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ClientConfig 是调度网关 HTTP 客户端的配置。官方接入文档公布前所有路径
// 与鉴权头都可配置（JSON 配置或环境变量），公布后只需对齐默认值/字段映射。
type ClientConfig struct {
	BaseURL     string        `json:"base_url"`
	Token       string        `json:"token,omitempty"`
	TokenHeader string        `json:"token_header,omitempty"` // 默认 Authorization
	TokenPrefix string        `json:"token_prefix,omitempty"` // 默认 "Bearer "
	StatePath   string        `json:"state_path,omitempty"`   // 默认 /api/agent/state
	SubmitPath  string        `json:"submit_path,omitempty"`  // 默认 /api/agent/challenges/{challenge}/submit
	HintPath    string        `json:"hint_path,omitempty"`    // 默认 /api/agent/challenges/{challenge}/hints/{hint}
	ResetPath   string        `json:"reset_path,omitempty"`   // 默认 /api/agent/challenges/{challenge}/reset
	Timeout     time.Duration `json:"timeout,omitempty"`
}

func (c *ClientConfig) normalize() {
	if c.TokenHeader == "" {
		c.TokenHeader = "Authorization"
	}
	if c.TokenPrefix == "" && strings.EqualFold(c.TokenHeader, "Authorization") {
		c.TokenPrefix = "Bearer "
	}
	if c.StatePath == "" {
		c.StatePath = "/api/agent/state"
	}
	if c.SubmitPath == "" {
		c.SubmitPath = "/api/agent/challenges/{challenge}/submit"
	}
	if c.HintPath == "" {
		c.HintPath = "/api/agent/challenges/{challenge}/hints/{hint}"
	}
	if c.ResetPath == "" {
		c.ResetPath = "/api/agent/challenges/{challenge}/reset"
	}
	if c.Timeout <= 0 {
		c.Timeout = 20 * time.Second
	}
}

// HTTPClient 是 Scheduler 的默认 HTTP 实现（面向官方赛事调度网关）。
type HTTPClient struct {
	cfg  ClientConfig
	http *http.Client
}

func NewHTTPClient(cfg ClientConfig) *HTTPClient {
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	cfg.normalize()
	return &HTTPClient{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}}
}

func (c *HTTPClient) endpoint(path, challengeID, hintID string) string {
	if len(path) > 0 && path[0] != '/' {
		path = "/" + path
	}
	path = strings.ReplaceAll(path, "{challenge}", url.PathEscape(challengeID))
	path = strings.ReplaceAll(path, "{hint}", url.PathEscape(hintID))
	return c.cfg.BaseURL + path
}

func (c *HTTPClient) doJSON(ctx context.Context, method, endpoint string, body any, out any) (int, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if c.cfg.Token != "" {
		req.Header.Set(c.cfg.TokenHeader, c.cfg.TokenPrefix+c.cfg.Token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("调度网关返回 HTTP %d: %s", resp.StatusCode, clip(string(raw), 400))
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, fmt.Errorf("解析调度响应失败: %w (%s)", err, clip(string(raw), 200))
		}
	}
	return resp.StatusCode, nil
}

type stateEnvelope struct {
	Data *TeamState `json:"data"`
	TeamState
}

// State 拉取当前轮次状态。兼容顶层字段或 {"data": {...}} 两种包装。
func (c *HTTPClient) State(ctx context.Context) (*TeamState, error) {
	var env stateEnvelope
	if _, err := c.doJSON(ctx, http.MethodGet, c.endpoint(c.cfg.StatePath, "", ""), nil, &env); err != nil {
		return nil, err
	}
	st := &env.TeamState
	if st.Status == "" && st.Challenge == nil && env.Data != nil {
		st = env.Data
	}
	if st.Status == "" {
		st.Status = "idle"
	}
	for i := range st.Hints {
		// 平台若只给报价未显式标 available，视为开放购买。
		if !st.Hints[i].Available && st.Hints[i].Price >= 0 && st.Hints[i].ID != "" {
			st.Hints[i].Available = true
		}
	}
	return st, nil
}

type submitResponse struct {
	Accepted   *bool           `json:"accepted"`
	Correct    *bool           `json:"correct"`
	Duplicate  bool            `json:"duplicate"`
	Awarded    int             `json:"awarded"`
	Score      int             `json:"score"`
	Cumulative int             `json:"cumulative_score"`
	Message    string          `json:"message"`
	Data       *submitResponse `json:"data"`
}

func decodeSubmitResult(r submitResponse) *SubmitResult {
	if r.Accepted == nil && r.Correct == nil && r.Data != nil {
		return decodeSubmitResult(*r.Data)
	}
	res := &SubmitResult{Duplicate: r.Duplicate, Awarded: r.Awarded, Message: r.Message}
	if r.Score != 0 {
		res.Score = r.Score
	} else {
		res.Score = r.Cumulative
	}
	if r.Accepted != nil {
		res.Accepted = *r.Accepted
	} else if r.Correct != nil {
		res.Accepted = *r.Correct
	}
	return res
}

// SubmitFlag 提交单个 flag（多 flag 题每次提交一个，平台逐旗判定/给分）。
func (c *HTTPClient) SubmitFlag(ctx context.Context, challengeID, flag string) (*SubmitResult, error) {
	var raw submitResponse
	body := map[string]any{"challenge_id": challengeID, "flag": flag}
	_, err := c.doJSON(ctx, http.MethodPost, c.endpoint(c.cfg.SubmitPath, challengeID, ""), body, &raw)
	if err != nil {
		// flag 提交失败不吞错：调用方需要知道是否因网络/网关失败。
		return nil, err
	}
	res := decodeSubmitResult(raw)
	if !res.Accepted && strings.Contains(strings.ToLower(res.Message), "duplicate") {
		res.Duplicate = true
	}
	return res, nil
}

type hintResponse struct {
	Content string `json:"content"`
	Text    string `json:"text"`
	Message string `json:"message"`
	Data    *struct {
		Content string `json:"content"`
		Text    string `json:"text"`
	} `json:"data"`
}

// BuyHint 购买某档提示并返回提示正文。
func (c *HTTPClient) BuyHint(ctx context.Context, challengeID, hintID string) (string, error) {
	var raw hintResponse
	body := map[string]any{"challenge_id": challengeID, "hint_id": hintID}
	if _, err := c.doJSON(ctx, http.MethodPost, c.endpoint(c.cfg.HintPath, challengeID, hintID), body, &raw); err != nil {
		return "", err
	}
	for _, s := range []string{raw.Content, raw.Text} {
		if strings.TrimSpace(s) != "" {
			return s, nil
		}
	}
	if raw.Data != nil {
		if raw.Data.Content != "" {
			return raw.Data.Content, nil
		}
		if raw.Data.Text != "" {
			return raw.Data.Text, nil
		}
	}
	if raw.Message != "" {
		return raw.Message, nil
	}
	return "", fmt.Errorf("提示购买成功但响应中没有提示正文")
}

type resetResponse struct {
	OK      *bool  `json:"ok"`
	Success *bool  `json:"success"`
	Message string `json:"message"`
	Penalty int    `json:"penalty"`
}

// ResetChallenge 请求平台重建赛题环境（一题仅一次、立即扣分）。
func (c *HTTPClient) ResetChallenge(ctx context.Context, challengeID string) (*ResetResult, error) {
	var raw resetResponse
	body := map[string]any{"challenge_id": challengeID}
	if _, err := c.doJSON(ctx, http.MethodPost, c.endpoint(c.cfg.ResetPath, challengeID, ""), body, &raw); err != nil {
		return nil, err
	}
	res := &ResetResult{Message: raw.Message, Penalty: raw.Penalty}
	if raw.OK != nil {
		res.OK = *raw.OK
	} else if raw.Success != nil {
		res.OK = *raw.Success
	} else {
		res.OK = true
	}
	return res, nil
}

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "..."
}
