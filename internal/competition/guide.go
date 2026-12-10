package competition

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"anqiong/internal/model"
)

// GuideSpec is the executable part of a competition ticket/guide. The full
// guide remains in Competition.GuideText for audit; this structure is the
// small contract the solver and the API client actually use.
type GuideSpec struct {
	Platform           string `json:"platform"`
	Name               string `json:"name"`
	APIBase            string `json:"api_base"`
	APIToken           string `json:"-"` // never serialize a bearer secret
	TokenHeader        string `json:"token_header"`
	TokenPrefix        string `json:"token_prefix"`
	ListPath           string `json:"list_path"`
	StartPath          string `json:"start_path"`
	SubmitPath         string `json:"submit_path"`
	ClosePath          string `json:"close_path"`
	SubmitMethod       string `json:"submit_method"`
	SubmitContentType  string `json:"submit_content_type"`
	SubmitBody         string `json:"submit_body"`
	SubmitSuccessField string `json:"submit_success_field"`
	SubmitSuccessValue string `json:"submit_success_value"`
	FlagFormat         string `json:"flag_format"`
	CIDR               string `json:"cidr"`
	VPNCheckURL        string `json:"vpn_check_url"`
	MaxConcurrent      int    `json:"max_concurrent"`
	Rules              string `json:"rules"`
	GuideHash          string `json:"guide_hash"`
}

var (
	guideBaseRE         = regexp.MustCompile(`(?im)^\s*(?:[-*|]\s*)?(?:BENCHMARK_BASE_URL|API[ _-]?BASE(?:[ _-]?URL)?|BASE[ _-]?URL|平台地址)\s*[:=]\s*["'` + "`" + `]?([^"'\s` + "`" + `]+)`)
	guideTokenRE        = regexp.MustCompile(`(?im)^\s*(?:[-*|]\s*)?(?:BENCHMARK_TOKEN|API[ _-]?TOKEN|TOKEN|ACCESS[ _-]?TOKEN)\s*[:=]\s*["'` + "`" + `]?([A-Za-z0-9._\-]{12,})`)
	guideTokenAnyRE     = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9])([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\b`)
	guideHeaderRE       = regexp.MustCompile(`(?im)(?:请求头|Header)\s*[：:]\s*([A-Za-z0-9_-]+)`)
	guidePathRE         = regexp.MustCompile("`?/(?:openapi|api|challenges)/[A-Za-z0-9_./{}?=&<>:\\-]+")
	guideFlagRE         = regexp.MustCompile(`(?i)(FLAG|CTF|ACTF)\{[^}\s]{0,80}\}`)
	guideCIDRRE         = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}/\d{1,2}\b`)
	guideMaxRE          = regexp.MustCompile(`最多(?:\s*只能)?(?:\s*同时)?(?:\s*启动)?\s*(\d+)\s*(?:道|个|路|题|道题)`)
	guideHealthRE       = regexp.MustCompile(`(?:GET|访问|请求|执行请求)\s+(http://\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?)`)
	guideTaskRE         = regexp.MustCompile(`task_[A-Za-z0-9]+`)
	guideUselessTokenRE = regexp.MustCompile(`(?i)(请替换|placeholder|your[_-]?token|example|真实|环境变量)`)
)

// normalizePlaceholderPath rewrites angle-bracket placeholders commonly used
// in ticket text (e.g. "unique_code=<unique_code>") into the {{name}} form the
// request layer understands; a truncated path once produced a start URL with
// an empty unique_code (run 62387).
func normalizePlaceholderPath(p string) string {
	for _, name := range []string{"unique_code", "challenge_id", "task_id", "code", "id"} {
		p = strings.ReplaceAll(p, "<"+name+">", "{{"+name+"}}")
	}
	return p
}

// ParseGuide is a deterministic, offline parser. It is deliberately more
// conservative than the LLM intake path: an unknown value stays empty rather
// than being guessed. The LLM may propose extra values, but these fields win.
func ParseGuide(text string) *GuideSpec {
	spec := &GuideSpec{
		Platform: "TSecBench", Name: "TSecBench 评测任务", SubmitMethod: "POST",
		SubmitContentType: "application/json", MaxConcurrent: 3,
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if strings.TrimSpace(text) == "" {
		return spec
	}
	sum := sha256.Sum256([]byte(text))
	spec.GuideHash = hex.EncodeToString(sum[:])[:12]
	if strings.Contains(strings.ToLower(text), "ctfd") {
		spec.Platform = "CTFd"
	}
	if m := guideTaskRE.FindString(text); m != "" {
		spec.Name = "TSecBench " + m
	}

	if m := guideBaseRE.FindStringSubmatch(text); len(m) > 1 {
		if u := cleanURL(m[1]); u != "" && !guideUselessTokenRE.MatchString(u) {
			spec.APIBase = u
		}
	}
	if spec.APIBase == "" {
		for _, u := range urlRE.FindAllString(text, -1) {
			u = cleanURL(u)
			if strings.HasPrefix(u, "https://") && !strings.Contains(u, "10.0.") {
				spec.APIBase = u
				break
			}
		}
	}
	if m := guideTokenRE.FindStringSubmatch(text); len(m) > 1 {
		s := strings.TrimSpace(m[1])
		if !guideUselessTokenRE.MatchString(s) {
			spec.APIToken = s
		}
	}
	if spec.APIToken == "" {
		if m := guideTokenAnyRE.FindStringSubmatch(text); len(m) > 1 && !guideUselessTokenRE.MatchString(m[1]) {
			spec.APIToken = m[1]
		}
	}
	// normalizePlaceholderPath rewrites angle-bracket placeholders commonly used
	// in ticket text (e.g. "unique_code=<unique_code>") into the {{name}} form
	// the request layer understands; a truncated path here once produced a
	// start URL with an empty unique_code (run 62387).
	// TSecBench uses a bare UUID in BENCHMARK_TOKEN; Authorization uses a prefix.
	if strings.Contains(text, "BENCHMARK_TOKEN") {
		spec.TokenHeader = "BENCHMARK_TOKEN"
		spec.TokenPrefix = ""
	} else {
		spec.TokenHeader = "Authorization"
		spec.TokenPrefix = "Bearer"
	}
	if m := guideHeaderRE.FindStringSubmatch(text); len(m) > 1 {
		spec.TokenHeader = strings.TrimSpace(m[1])
		if strings.EqualFold(spec.TokenHeader, "BENCHMARK_TOKEN") {
			spec.TokenPrefix = ""
		}
	}
	if strings.Contains(strings.ToLower(text), "authorization: bearer") {
		spec.TokenPrefix = "Bearer"
	}

	paths := guidePathRE.FindAllString(text, -1)
	sort.SliceStable(paths, func(i, j int) bool { return len(paths[i]) > len(paths[j]) })
	seen := map[string]bool{}
	for _, p := range paths {
		p = normalizePlaceholderPath(strings.Trim(p, "`[],; "))
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		low := strings.ToLower(p)
		switch {
		case strings.Contains(low, "/challenges/hint"):
			continue
		case strings.Contains(low, "/challenges/submit"):
			if spec.SubmitPath == "" {
				spec.SubmitPath = p
			}
		case strings.Contains(low, "/challenges/close"):
			if spec.ClosePath == "" {
				spec.ClosePath = p
			}
		case strings.Contains(low, "/challenges/start"):
			if spec.StartPath == "" {
				spec.StartPath = p
			}
		case strings.HasSuffix(low, "/challenges"):
			if spec.ListPath == "" {
				spec.ListPath = p
			}
		}
	}
	if spec.APIBase == "" && spec.Platform == "TSecBench" {
		spec.APIBase = "https://tsecbench.zc.tencent.com"
	}
	if spec.Platform == "TSecBench" {
		if spec.ListPath == "" {
			spec.ListPath = "/openapi/v1/challenges"
		}
		// The parsed path must keep a placeholder; a truncated one (e.g.
		// "...?unique_code=") would send empty codes to every start/close.
		if spec.StartPath == "" || !strings.Contains(spec.StartPath, "{{") {
			spec.StartPath = "/openapi/v1/challenges/start?unique_code={{challenge_id}}"
		}
		if spec.SubmitPath == "" {
			spec.SubmitPath = "/openapi/v1/challenges/submit"
		}
		if spec.ClosePath == "" || !strings.Contains(spec.ClosePath, "{{") {
			spec.ClosePath = "/openapi/v1/challenges/close?unique_code={{challenge_id}}"
		}
	}
	if spec.SubmitPath != "" {
		spec.SubmitSuccessField = "correct"
		spec.SubmitSuccessValue = "true"
		spec.SubmitMethod = "POST"
		spec.SubmitContentType = "application/json"
		spec.SubmitBody = `{"unique_code":"{{challenge_id}}","flag":"{{flag}}"}`
	}
	if m := guideFlagRE.FindString(text); m != "" {
		prefix := strings.ToUpper(m[:strings.Index(m, "{")])
		if prefix == "FLAG" || prefix == "CTF" || prefix == "ACTF" {
			spec.FlagFormat = prefix + "{...}"
		}
	}
	if spec.FlagFormat == "" {
		spec.FlagFormat = "FLAG{...}"
	}
	if m := guideMaxRE.FindStringSubmatch(text); len(m) > 1 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 && n <= 16 {
			spec.MaxConcurrent = n
		}
	}
	if m := guideHealthRE.FindStringSubmatch(text); len(m) > 1 {
		spec.VPNCheckURL = m[1]
	}
	for _, c := range guideCIDRRE.FindAllString(text, -1) {
		if strings.HasSuffix(c, "/32") {
			continue
		}
		if strings.HasPrefix(c, "10.") || strings.HasPrefix(c, "172.") || strings.HasPrefix(c, "192.") {
			spec.CIDR = c
			break
		}
	}
	spec.Rules = extractRules(text)
	return spec
}

func cleanURL(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "\"'`<>[]()，。；;")
	s = strings.TrimRight(s, ".,;")
	return s
}

func extractRules(text string) string {
	var lines []string
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || len(line) > 300 {
			continue
		}
		low := strings.ToLower(line)
		if strings.Contains(low, "禁止") || strings.Contains(low, "不得") ||
			strings.Contains(low, "必须") || strings.Contains(low, "只能") ||
			strings.Contains(low, "不要") || strings.Contains(low, "最多") ||
			strings.Contains(low, "超时") || strings.Contains(low, "幂等") ||
			strings.Contains(low, "地址") && strings.Contains(low, "复用") {
			lines = append(lines, "- "+strings.TrimLeft(line, "-• "))
			if len(strings.Join(lines, "\n")) > 1600 {
				break
			}
		}
	}
	return strings.Join(lines, "\n")
}

// ApplyGuide copies deterministic fields into a draft. Empty values do not
// erase values supplied by the user/AI.
func ApplyGuide(d *model.CompetitionDraft, spec *GuideSpec) {
	if d == nil || spec == nil {
		return
	}
	if spec.Platform != "" {
		d.Platform = spec.Platform
	}
	if spec.Name != "" && strings.TrimSpace(d.Name) == "" {
		d.Name = spec.Name
	}
	if spec.APIBase != "" {
		d.APIBase = spec.APIBase
	}
	if spec.APIToken != "" {
		d.APIToken = spec.APIToken
	}
	if spec.TokenHeader != "" {
		d.TokenHeader = spec.TokenHeader
	}
	if spec.TokenPrefix != "" || strings.EqualFold(spec.TokenHeader, "BENCHMARK_TOKEN") {
		d.TokenPrefix = spec.TokenPrefix
	}
	if spec.ListPath != "" {
		d.ListPath = spec.ListPath
	}
	if spec.StartPath != "" {
		d.StartPath = spec.StartPath
	}
	if spec.SubmitPath != "" {
		d.SubmitPath = spec.SubmitPath
	}
	if spec.SubmitMethod != "" {
		d.SubmitMethod = spec.SubmitMethod
	}
	if spec.SubmitContentType != "" {
		d.SubmitContentType = spec.SubmitContentType
	}
	if spec.SubmitBody != "" {
		d.SubmitBody = spec.SubmitBody
	}
	if spec.SubmitSuccessField != "" {
		d.SubmitSuccessField = spec.SubmitSuccessField
	}
	if spec.SubmitSuccessValue != "" {
		d.SubmitSuccessValue = spec.SubmitSuccessValue
	}
	if spec.FlagFormat != "" {
		d.FlagFormat = spec.FlagFormat
	}
	if spec.CIDR != "" {
		d.CIDR = spec.CIDR
	}
}

// RedactGuide removes the actual ticket token before the guide is sent to an
// external model or shown in a tool result. The platform still owns the secret
// in the database and injects it only into competition API requests.
func RedactGuide(text string) string {
	spec := ParseGuide(text)
	out := text
	if spec.APIToken != "" {
		out = strings.ReplaceAll(out, spec.APIToken, "***")
	}
	return out
}

// GuideContract is the safe, compact contract included in every solver prompt.
// It intentionally never contains the token; the platform owns API credentials.
func GuideContract(text string) string {
	spec := ParseGuide(text)
	var b strings.Builder
	b.WriteString("【参赛指南执行契约】\n")
	if spec.APIBase != "" {
		b.WriteString("- API 基址：" + spec.APIBase + "（凭证由平台注入，不要把 token 放进题目请求）\n")
	}
	if spec.MaxConcurrent > 0 {
		b.WriteString("- 同时最多 " + strconv.Itoa(spec.MaxConcurrent) + " 个活动容器；平台已按此限制排队。\n")
	}
	b.WriteString("- 启动返回的地址只在本次 start/close 之间有效；关闭后不得复用旧地址。\n")
	if spec.VPNCheckURL != "" {
		b.WriteString("- VPN 健康检查：" + spec.VPNCheckURL + "；status=ok 才能开始。\n")
	}
	if spec.FlagFormat != "" {
		b.WriteString("- flag 格式：" + spec.FlagFormat + "；只提交从目标响应/文件/回显取得的真实 flag。\n")
	}
	if spec.Rules != "" {
		b.WriteString("- 指南规则摘录：\n" + spec.Rules + "\n")
	}
	b.WriteString("- API 调用纪律：平台负责 start/close/submit；解题过程中不要重复拉取题目列表，不要为了“刷新状态”反复请求赛事 API。\n")
	return b.String()
}
