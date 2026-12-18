package ai

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompactToolHistory(t *testing.T) {
	if got := compactToolHistory("small"); got != "small" {
		t.Fatalf("small result changed: %q", got)
	}
	var b strings.Builder
	for i := 0; i < 3000; i++ {
		b.WriteString("中文响应")
	}
	in := b.String()
	got := compactToolHistory(in)
	if len([]rune(got)) >= len([]rune(in)) {
		t.Fatal("large result was not compacted")
	}
	if !utf8.ValidString(got) {
		t.Fatal("compacted result is not valid UTF-8")
	}
	if !strings.Contains(got, "中间省略") {
		t.Fatalf("missing compaction marker: %q", got[:80])
	}
	if !strings.HasPrefix(got, "中文") || !strings.HasSuffix(got, "响应") {
		t.Fatal("head/tail not preserved")
	}
	if len([]rune(got)) > 6000 {
		t.Fatalf("compacted runes = %d, want <= 6000", len([]rune(got)))
	}
}

func TestCompactToolHistoryStripsHTMLNoise(t *testing.T) {
	page := "<!doctype html><html><head><style>" + strings.Repeat("body{color:red}", 800) +
		"</style><script>" + strings.Repeat("var x=1;", 1200) +
		"</script></head><body><!-- " + strings.Repeat("comment ", 300) + " --><h1>登录</h1><p>flag{html_kept_body_1}</p></body></html>"
	got := compactToolHistory(page)
	if strings.Contains(got, "var x=1") || strings.Contains(got, "comment") || strings.Contains(got, "color:red") {
		t.Fatalf("html noise was not stripped: %s", got[:120])
	}
	if !strings.Contains(got, "flag{html_kept_body_1}") || !strings.Contains(got, "登录") {
		t.Fatalf("body evidence lost: %s", got)
	}
	if len([]rune(got)) > 6000 {
		t.Fatalf("compacted runes = %d, want <= 6000", len([]rune(got)))
	}
}
