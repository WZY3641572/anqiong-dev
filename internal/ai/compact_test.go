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
