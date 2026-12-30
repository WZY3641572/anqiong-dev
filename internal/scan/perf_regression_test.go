package scan

import (
	"net/http"
	"regexp"
	resyntax "regexp/syntax"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalizeTitleUTF8Truncation(t *testing.T) {
	raw := "<b>" + strings.Repeat("中文标题", 60) + "</b>"
	got := normalizeTitle(raw)
	if !utf8.ValidString(got) {
		t.Fatalf("normalizeTitle returned invalid UTF-8")
	}
	if n := utf8.RuneCountInString(got); n != 200 {
		t.Fatalf("normalizeTitle rune count=%d, want 200", n)
	}
}

func TestTruncateUTF8Safe(t *testing.T) {
	input := strings.Repeat("中", 10) + "tail"
	got := truncate(input, 8)
	if !utf8.ValidString(got) {
		t.Fatalf("truncate returned invalid UTF-8: %q", got)
	}
	if !strings.HasSuffix(got, "...[truncated]") || strings.ContainsRune(got, utf8.RuneError) {
		t.Fatalf("unexpected truncation result: %q", got)
	}
	if got := truncate("abc", 0); got != "" {
		t.Fatalf("truncate n=0 = %q, want empty", got)
	}
	if got := truncate("abc", -1); got != "" {
		t.Fatalf("truncate n<0 = %q, want empty", got)
	}
}

func TestRedactEnvConfig(t *testing.T) {
	got := redactEnvConfig("SECRET=abc\nEMPTY=\nURL=https://example.test\nnormal text")
	for _, want := range []string{"SECRET=<redacted>", "EMPTY=", "URL=<redacted>", "normal text"} {
		if !strings.Contains(got, want) {
			t.Fatalf("redactEnvConfig missing %q in %q", want, got)
		}
	}
}

func TestFingerprintPrefilterSound(t *testing.T) {
	cases := []struct {
		pattern string
		yes     string
		no      string
	}{
		{`(?i)nginx(?:/([0-9.]+))?`, "Nginx/1.25.3", "apache/2.4"},
		{`(?i)drupal-settings-json|/sites/default/files/`, "/sites/default/files/x", "unrelated body"},
		{`(?i)(?:foo)?bar`, "xxBARyy", "baz"},
		{`(?i)foo|.*`, "anything", "anything"},
	}
	for _, tc := range cases {
		pf := buildPrefilter(tc.pattern)
		if tc.pattern == `(?i)foo|.*` {
			if pf != nil {
				t.Fatalf("pattern %q should not have a required-literal prefilter", tc.pattern)
			}
			continue
		}
		if pf == nil {
			t.Fatalf("pattern %q unexpectedly has no prefilter", tc.pattern)
		}
		if !pf.matches(tc.yes, strings.ToLower(tc.yes)) {
			t.Fatalf("prefilter for %q rejected matching sample %q", tc.pattern, tc.yes)
		}
		if pf.matches(tc.no, strings.ToLower(tc.no)) {
			t.Fatalf("prefilter for %q accepted non-matching sample %q", tc.pattern, tc.no)
		}
	}
}

func sampleRegexpMatch(re *resyntax.Regexp) string {
	if re == nil {
		return ""
	}
	switch re.Op {
	case resyntax.OpLiteral:
		return string(re.Rune)
	case resyntax.OpCharClass:
		if len(re.Rune) >= 2 {
			return string(re.Rune[0])
		}
		return "a"
	case resyntax.OpAnyChar, resyntax.OpAnyCharNotNL:
		return "a"
	case resyntax.OpCapture, resyntax.OpPlus:
		if len(re.Sub) > 0 {
			return sampleRegexpMatch(re.Sub[0])
		}
	case resyntax.OpConcat:
		var b strings.Builder
		for _, sub := range re.Sub {
			b.WriteString(sampleRegexpMatch(sub))
		}
		return b.String()
	case resyntax.OpAlternate:
		if len(re.Sub) > 0 {
			return sampleRegexpMatch(re.Sub[0])
		}
	case resyntax.OpRepeat:
		if len(re.Sub) > 0 {
			return strings.Repeat(sampleRegexpMatch(re.Sub[0]), re.Min)
		}
	}
	return ""
}

func TestAllFingerprintPrefiltersAcceptSampleMatches(t *testing.T) {
	loadFingerprints()
	for _, rule := range fingerprintRules {
		for _, m := range rule.matchers {
			if m.re == nil || m.prefilter == nil {
				continue
			}
			parsed, err := resyntax.Parse(m.spec.Pattern, resyntax.Perl)
			if err != nil {
				continue
			}
			sample := sampleRegexpMatch(parsed)
			if !m.re.MatchString(sample) {
				continue
			}
			if !m.prefilter.matches(sample, strings.ToLower(sample)) {
				t.Fatalf("prefilter rejected regex match for rule %q pattern %q sample %q", rule.rule.Name, m.spec.Pattern, sample)
			}
		}
	}
}

func TestBodyPrefilterAutomatonFindsAllRequiredLiterals(t *testing.T) {
	loadFingerprints()
	if bodyPreFilterAuto == nil || bodyPreFilterAuto.count == 0 {
		t.Fatal("body prefilter automaton was not built")
	}
	emptyHits := make([]bool, bodyPreFilterAuto.count)
	bodyPreFilterAuto.scan("zzzz-no-fingerprint-token-zzzz", emptyHits)
	for i, hit := range emptyHits {
		if hit {
			t.Fatalf("unexpected hit %d for body without any required literal", i)
		}
	}
	for _, rule := range fingerprintRules {
		for _, m := range rule.matchers {
			if m.kind != fpKindBody || m.prefilter == nil {
				continue
			}
			for _, lit := range m.prefilter.anyOf {
				for _, sample := range []string{"prefix-" + lit + "-suffix", "PREFIX-" + strings.ToUpper(lit) + "-SUFFIX"} {
					hits := make([]bool, bodyPreFilterAuto.count)
					bodyPreFilterAuto.scan(sample, hits)
					any := false
					for _, id := range m.prefilter.ids {
						if int(id) < len(hits) && hits[id] {
							any = true
							break
						}
					}
					if !any {
						t.Fatalf("automaton missed required literal %q in sample %q for rule %q pattern %q", lit, sample, rule.rule.Name, m.spec.Pattern)
					}
				}
			}
		}
	}
}

func TestDetectTechDeterministicAndCaseInsensitive(t *testing.T) {
	headers := map[string][]string{
		"server":     {"nginx/1.20.2"},
		"set-cookie": {"rememberMe=deleteMe; Path=/"},
	}
	body := "<html>wp-content/themes/x jquery.min.js</html>"
	first := strings.Join(DetectTech(headers, body), ",")
	for i := 0; i < 20; i++ {
		if got := strings.Join(DetectTech(headers, body), ","); got != first {
			t.Fatalf("DetectTech order changed: %q vs %q", got, first)
		}
	}
	for _, want := range []string{"Nginx", "Shiro", "WordPress", "jQuery"} {
		if !strings.Contains(","+first+",", ","+want+",") {
			t.Fatalf("DetectTech missing %q in %q", want, first)
		}
	}
}

var benchTitleRaw = "<title>  Anqiong   Demo  \t 中文  页面  <b>Test</b> </title>"

func normalizeTitleLegacy(raw string) string {
	title := strings.TrimSpace(regexp.MustCompile(`\s+`).ReplaceAllString(stripTags(raw), " "))
	if runes := []rune(title); len(runes) > 200 {
		title = string(runes[:200])
	}
	return title
}

func BenchmarkNormalizeTitleCurrent(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = normalizeTitle(benchTitleRaw)
	}
}

func BenchmarkNormalizeTitleLegacyCompilePerCall(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = normalizeTitleLegacy(benchTitleRaw)
	}
}

func redactEnvConfigLegacy(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		assign := regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)$`)
		if m := assign.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			if m[2] == "" {
				out = append(out, m[1]+"=")
			} else {
				out = append(out, m[1]+"=<redacted>")
			}
			continue
		}
		out = append(out, redactSecret(line))
	}
	return strings.Join(out, "\n")
}

func BenchmarkRedactEnvConfigCurrent(b *testing.B) {
	input := "SECRET=abc\nTOKEN=xyz\nEMPTY=\nPATH=/usr/bin:/bin\nURL=https://example.test/a?x=1\n"
	for i := 0; i < b.N; i++ {
		_ = redactEnvConfig(input)
	}
}

func BenchmarkRedactEnvConfigLegacyCompilePerCall(b *testing.B) {
	input := "SECRET=abc\nTOKEN=xyz\nEMPTY=\nPATH=/usr/bin:/bin\nURL=https://example.test/a?x=1\n"
	for i := 0; i < b.N; i++ {
		_ = redactEnvConfigLegacy(input)
	}
}

func BenchmarkFingerprintLegacyRegexScan(b *testing.B) {
	loadFingerprints()
	h := http.Header{
		"Content-Type": {"text/html; charset=utf-8"},
		"Server":       {"nginx/1.20.2"},
		"Set-Cookie":   {"JSESSIONID=abc; Path=/"},
	}
	body := strings.Repeat("<html><body><div>hello world</div></body></html>", 64)
	ctx := newFingerprintContext(h, body, "Anqiong demo page", "", 200)
	for i := 0; i < b.N; i++ {
		for _, rule := range fingerprintRules {
			for _, m := range rule.matchers {
				target := ctx.target(m)
				if target == "" || m.re == nil {
					continue
				}
				_ = m.re.FindStringSubmatch(target)
			}
		}
	}
}

func BenchmarkDetectFingerprints(b *testing.B) {
	h := http.Header{
		"Content-Type": {"text/html; charset=utf-8"},
		"Server":       {"nginx/1.20.2"},
		"Set-Cookie":   {"JSESSIONID=abc; Path=/"},
	}
	body := strings.Repeat("<html><body><div>hello world</div></body></html>", 64)
	title := "Anqiong demo page"
	for i := 0; i < b.N; i++ {
		_ = DetectFingerprints(h, body, title, "", 200)
	}
}
