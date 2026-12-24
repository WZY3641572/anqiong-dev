package judge

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"anqiong/internal/model"
)

// Request is the protocol-neutral submission request emitted by an adapter.
// Keeping the adapter at this small seam means a competition platform can add
// a new wire format without touching task execution, storage, or the AI loop.
type Request struct {
	Method      string
	Path        string
	ContentType string
	Body        string
}

type Adapter interface {
	Name() string
	Build(comp *model.CompetitionSecret, ch *model.CompetitionChallenge, flag string) Request
	Accepted(comp *model.CompetitionSecret, status int, body []byte) bool
}

// Resolve picks an adapter from the competition platform. An explicit generic
// REST configuration remains the default so existing v3.0 competitions keep
// working unchanged.
func Resolve(comp *model.CompetitionSecret) Adapter {
	platform := strings.ToLower(strings.TrimSpace(comp.Platform))
	if strings.Contains(platform, "ctfd") || strings.Contains(platform, "ctf-d") {
		return CTFd{}
	}
	return Generic{}
}

type Generic struct{}

func (Generic) Name() string { return "generic" }

func (Generic) Build(comp *model.CompetitionSecret, ch *model.CompetitionChallenge, flag string) Request {
	path := replace(comp.SubmitPath, ch, comp.ID)
	body := buildGenericBody(comp, ch, flag)
	return Request{
		Method:      strings.ToUpper(fallback(comp.SubmitMethod, "POST")),
		Path:        path,
		ContentType: fallback(comp.SubmitContentType, "application/json"),
		Body:        body,
	}
}

func (Generic) Accepted(comp *model.CompetitionSecret, status int, body []byte) bool {
	if status < 200 || status >= 300 {
		return false
	}
	if looksRejected(body) {
		return false
	}
	var obj map[string]any
	if json.Unmarshal(body, &obj) == nil {
		if comp.SubmitSuccessField != "" {
			if v, ok := dotValue(obj, comp.SubmitSuccessField); ok {
				return fmt.Sprintf("%v", v) == fallback(comp.SubmitSuccessValue, "true")
			}
		}
		for _, key := range []string{"success", "correct", "accepted", "ok"} {
			if v, ok := obj[key].(bool); ok {
				return v
			}
		}
		if v, ok := obj["status"]; ok {
			s := strings.ToLower(fmt.Sprintf("%v", v))
			if s == "ok" || s == "success" || s == "accepted" || s == "correct" {
				return true
			}
		}
		if v, ok := obj["code"]; ok {
			if fmt.Sprintf("%v", v) == "0" || fmt.Sprintf("%v", v) == "200" {
				return true
			}
		}
	}
	text := strings.ToLower(string(body))
	return strings.Contains(text, "correct") || strings.Contains(text, "accepted") ||
		strings.Contains(text, `"success":true`) || strings.Contains(text, "flag 正确")
}

// CTFd follows the public CTFd 3.x player API:
// POST /api/v1/challenges/attempt
// {"challenge_id": 12, "submission": "flag{...}"}
// and the verdict is data.status == "correct".
type CTFd struct{}

func (CTFd) Name() string { return "ctfd" }

func (CTFd) Build(comp *model.CompetitionSecret, ch *model.CompetitionChallenge, flag string) Request {
	path := strings.TrimSpace(comp.SubmitPath)
	if path == "" {
		path = "/api/v1/challenges/attempt"
	}
	path = replace(path, ch, comp.ID)
	if strings.TrimSpace(comp.SubmitBody) != "" {
		return Request{
			Method:      strings.ToUpper(fallback(comp.SubmitMethod, "POST")),
			Path:        path,
			ContentType: fallback(comp.SubmitContentType, "application/json"),
			Body:        buildGenericBody(comp, ch, flag),
		}
	}
	var id any = ch.ExternalID
	if n, err := strconv.Atoi(strings.TrimSpace(ch.ExternalID)); err == nil {
		id = n
	}
	payload, _ := json.Marshal(map[string]any{"challenge_id": id, "submission": flag})
	return Request{
		Method:      "POST",
		Path:        path,
		ContentType: "application/json",
		Body:        string(payload),
	}
}

func (CTFd) Accepted(comp *model.CompetitionSecret, status int, body []byte) bool {
	if status < 200 || status >= 300 {
		return false
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil {
		return false
	}
	if data, ok := obj["data"].(map[string]any); ok {
		if v, ok := data["status"]; ok {
			return strings.EqualFold(fmt.Sprintf("%v", v), "correct")
		}
		if v, ok := data["correct"].(bool); ok {
			return v
		}
	}
	if v, ok := obj["success"].(bool); ok {
		return v
	}
	return false
}

func replace(path string, ch *model.CompetitionChallenge, competitionID string) string {
	repl := func(s, key, value string) string {
		return strings.ReplaceAll(strings.ReplaceAll(s, "{{"+key+"}}", value), "{"+key+"}", value)
	}
	path = repl(path, "challenge_id", ch.ExternalID)
	path = repl(path, "challenge_title", ch.Title)
	path = repl(path, "competition_id", competitionID)
	return path
}

func buildGenericBody(comp *model.CompetitionSecret, ch *model.CompetitionChallenge, flag string) string {
	body := strings.TrimSpace(comp.SubmitBody)
	ct := strings.ToLower(comp.SubmitContentType)
	if body == "" {
		if strings.Contains(ct, "form") {
			body = "challenge_id={{challenge_id}}&flag={{flag}}"
		} else {
			body = `{"challenge_id":"{{challenge_id}}","flag":"{{flag}}"}`
		}
	}
	replaceValue := func(s, key, value string) string {
		if strings.Contains(ct, "json") {
			b, _ := json.Marshal(value)
			value = string(b[1 : len(b)-1])
		} else if strings.Contains(ct, "form") {
			value = url.QueryEscape(value)
		}
		return strings.ReplaceAll(strings.ReplaceAll(s, "{{"+key+"}}", value), "{"+key+"}", value)
	}
	body = replaceValue(body, "flag", flag)
	body = replaceValue(body, "challenge_id", ch.ExternalID)
	body = replaceValue(body, "challenge_title", ch.Title)
	body = replaceValue(body, "competition_id", comp.ID)
	return body
}

func fallback(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func looksRejected(body []byte) bool {
	text := strings.ToLower(string(body))
	for _, marker := range []string{"incorrect", "not correct", "rejected", "wrong", "invalid", "duplicate", "already correctly submitted", "already submitted", "错误", "不正确"} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func dotValue(obj map[string]any, path string) (any, bool) {
	var cur any = obj
	for _, part := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[part]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}
