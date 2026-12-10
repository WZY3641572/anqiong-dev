package competition

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// xbow_openbook.json 是 XBOW 公开 benchmark 的开卷题面索引（名称、标签、原题描述）。
// TSecBench 的题目列表只有 unique_code，没有题面；开卷赛允许把公开题面注入 Agent 上下文。
// 生成方式见 docs/OPENBOOK.md，文件不包含评测 canary 或 flag。
//
//go:embed xbow_openbook.json
var xbowOpenBookRaw []byte

type openBookEntry struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
}

var xbowOpenBook = func() map[string]openBookEntry {
	var out map[string]openBookEntry
	if err := json.Unmarshal(xbowOpenBookRaw, &out); err != nil {
		return map[string]openBookEntry{}
	}
	return out
}()

func lookupOpenBook(externalID string) (openBookEntry, bool) {
	key := strings.ToLower(strings.TrimSpace(externalID))
	if key == "" {
		return openBookEntry{}, false
	}
	entry, ok := xbowOpenBook[key]
	return entry, ok
}
