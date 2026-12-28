package ai

import (
	"encoding/json"
	"regexp"
	"strings"

	"anqiong/internal/model"
)

var workerHandoffRefusalRE = regexp.MustCompile(`(?i)(涉嫌违反.{0,24}(规范|community_guidelines)|豆包使用规范|反馈与举报|content policy|violates? our (policy|guidelines)|cannot assist with that)`)

// isWorkerHandoffPlaceholder rejects moderation/refusal placeholders that some
// upstream gateways return as ordinary assistant text. They carry no CTF state
// and must never be injected into the next worker as if they were progress.
func isWorkerHandoffPlaceholder(text string) bool {
	return workerHandoffRefusalRE.MatchString(strings.TrimSpace(text))
}

// Long challenge runs reset the worker context every few turns. The brief is
// the model's own curated ledger, but models often forget to write it; worker
// conclude summaries are the only reliable handoff they do produce. Persisting
// the last few handoffs per task preserves concrete progress (already extracted
// database columns, working RCE path, failed branches) across resets instead of
// making each new worker restart the same enumeration from scratch.
const (
	handoffHistoryStoreLimit    = 4
	handoffHistoryPromptCount   = 2
	handoffHistoryClipRunes     = 600
	workerHandoffPromptMaxRunes = 1600
)

// clipHandoffForPrompt keeps both the concrete findings at the start and the
// prioritized next actions at the end. Worker conclude outputs frequently run
// longer than the prompt's 450-character target; head-only truncation at 1200
// runes discarded the final "next worker should do" section, which is the most
// actionable part of the handoff. Preserve the tail and elide only the middle.
func clipHandoffForPrompt(text string, maxRunes int) string {
	r := []rune(strings.TrimSpace(text))
	if maxRunes <= 0 || len(r) <= maxRunes {
		return string(r)
	}
	const sep = "\n…（中段省略）…\n"
	sepLen := len([]rune(sep))
	if maxRunes <= sepLen+20 {
		return clipRunes(string(r), maxRunes)
	}
	budget := maxRunes - sepLen
	head := budget * 3 / 5
	tail := budget - head
	return strings.TrimSpace(string(r[:head])) + sep + strings.TrimSpace(string(r[len(r)-tail:]))
}

func (r *Runner) loadHandoffHistory(taskID string) []string {
	if r == nil || r.st == nil || strings.TrimSpace(taskID) == "" {
		return nil
	}
	raw := strings.TrimSpace(r.st.GetSetting("task_handoffs:" + taskID))
	if raw == "" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	filtered := out[:0]
	for _, item := range out {
		if strings.TrimSpace(item) == "" || isWorkerHandoffPlaceholder(item) {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered
}

func (r *Runner) saveHandoffHistory(taskID string, items []string) {
	if r == nil || r.st == nil || strings.TrimSpace(taskID) == "" {
		return
	}
	if len(items) == 0 {
		return
	}
	if raw, err := json.Marshal(items); err == nil {
		_ = r.st.SetSetting("task_handoffs:"+taskID, string(raw))
	}
}

func (r *Runner) recordWorkerHandoff(taskID, text string) {
	text = strings.TrimSpace(text)
	if text == "" || isWorkerHandoffPlaceholder(text) {
		return
	}
	items := r.loadHandoffHistory(taskID)
	if n := len(items); n > 0 && strings.TrimSpace(items[n-1]) == text {
		return
	}
	items = append(items, text)
	if len(items) > handoffHistoryStoreLimit {
		items = items[len(items)-handoffHistoryStoreLimit:]
	}
	r.saveHandoffHistory(taskID, items)
}

// renderEarlierHandoffs returns older worker conclusions for injection into the
// next worker, excluding the current handoff (which is carried separately in a
// larger window). Only the last two older handoffs are shown to keep the prompt
// bounded.
func (r *Runner) renderEarlierHandoffs(taskID, current string) string {
	items := r.loadHandoffHistory(taskID)
	if len(items) == 0 {
		return ""
	}
	current = strings.TrimSpace(current)
	if current != "" && strings.TrimSpace(items[len(items)-1]) == current {
		items = items[:len(items)-1]
	}
	if len(items) > handoffHistoryPromptCount {
		items = items[len(items)-handoffHistoryPromptCount:]
	}
	var b strings.Builder
	for _, h := range items {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		if b.Len() == 0 {
			b.WriteString("【更早 Worker 交接（持续记忆，避免重学；以最新交接和 brief 为准）】\n")
		}
		b.WriteString("- ")
		b.WriteString(clipRunes(h, handoffHistoryClipRunes))
		b.WriteString("\n")
	}
	return b.String()
}

// inheritHandoffHistory copies recent worker handoffs from the latest previous
// task of the same competition challenge. This is used after a process restart
// or version deployment when a new task_id is created for an unfinished
// challenge; it does not copy any other challenge's data.
func (r *Runner) inheritHandoffHistory(task *model.Task) bool {
	if r == nil || task == nil || r.st == nil {
		return false
	}
	if task.Options.CompetitionID == "" || task.Options.ChallengeID == "" {
		return false
	}
	if len(r.loadHandoffHistory(task.ID)) > 0 {
		return false
	}
	tasks, err := r.st.ListTasks(task.ProjectID, 200)
	if err != nil {
		return false
	}
	for _, old := range tasks {
		if old == nil || old.ID == task.ID {
			continue
		}
		if old.Options.CompetitionID != task.Options.CompetitionID || old.Options.ChallengeID != task.Options.ChallengeID {
			continue
		}
		items := r.loadHandoffHistory(old.ID)
		if len(items) == 0 {
			continue
		}
		if len(items) > handoffHistoryStoreLimit {
			items = items[len(items)-handoffHistoryStoreLimit:]
		}
		r.saveHandoffHistory(task.ID, items)
		return true
	}
	return false
}
