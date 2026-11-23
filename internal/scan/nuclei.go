package scan

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type NucleiResult struct {
	TemplateID  string   `json:"template-id"`
	MatchedAt   string   `json:"matched-at"`
	Host        string   `json:"host"`
	Type        string   `json:"type"`
	Name        string   `json:"name"`
	Severity    string   `json:"severity"`
	Description string   `json:"description"`
	Remediation string   `json:"remediation"`
	Reference   []string `json:"reference"`
	Extracted   []string `json:"extracted-results"`
}

type nucleiLine struct {
	TemplateID string `json:"template-id"`
	MatchedAt  string `json:"matched-at"`
	Host       string `json:"host"`
	Type       string `json:"type"`
	Info       struct {
		Name           string   `json:"name"`
		Severity       string   `json:"severity"`
		Description    string   `json:"description"`
		Remediation    string   `json:"remediation"`
		Reference      []string `json:"reference"`
		Classification struct {
			CVSSScore float64 `json:"cvss-score"`
		} `json:"classification"`
	} `json:"info"`
	Extracted []string `json:"extracted-results"`
}

func FindNuclei(configured string) string {
	if configured != "" {
		return configured
	}
	if p, err := exec.LookPath("nuclei"); err == nil {
		return p
	}
	return ""
}

func RunNuclei(ctx context.Context, binary, target string, timeout time.Duration, log func(string)) ([]NucleiResult, error) {
	if binary == "" {
		return nil, fmt.Errorf("未找到 nuclei")
	}
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := []string{"-u", target, "-jsonl", "-silent", "-nc", "-duc",
		"-timeout", "8", "-retries", "1", "-rate-limit", "40",
		"-severity", "critical,high,medium,low", "-no-interactsh"}
	cmd := exec.CommandContext(ctx, binary, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	out := []NucleiResult{}
	go func() {
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			if log != nil {
				if line := strings.TrimSpace(sc.Text()); line != "" {
					log(line)
				}
			}
		}
	}()
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1024*1024), 8*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var item nucleiLine
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			continue
		}
		matched := item.MatchedAt
		if matched == "" {
			matched = item.Host
		}
		out = append(out, NucleiResult{
			TemplateID:  item.TemplateID,
			MatchedAt:   matched,
			Host:        item.Host,
			Type:        item.Type,
			Name:        item.Info.Name,
			Severity:    item.Info.Severity,
			Description: item.Info.Description,
			Remediation: item.Info.Remediation,
			Reference:   item.Info.Reference,
			Extracted:   item.Extracted,
		})
	}
	err = cmd.Wait()
	if ctx.Err() == context.DeadlineExceeded {
		return out, fmt.Errorf("nuclei 执行超时")
	}
	if err != nil && len(out) == 0 {
		return out, err
	}
	return out, nil
}
