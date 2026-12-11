package ai

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
)

// knowledgeCorpus is compiled into the binary so retrieval works with no
// external files, no network and no vector index. Both reference frameworks in
// this space (Ncode, llmnor) converge on the same finding: a plain lexical
// retriever over a curated corpus beats no retrieval by a wide margin, and a
// vector database is not what makes it work.
//
//go:embed knowledge_corpus.md
var knowledgeCorpus string

type knowledgeCard struct {
	Title string
	Body  string
	Terms map[string]int
	Len   int
}

var knowledgeCards []knowledgeCard

func init() {
	knowledgeCards = buildKnowledgeCards(knowledgeCorpus)
}

// buildKnowledgeCards splits the corpus on level-2 headings. A card is the unit
// of recall: small enough to inject without flooding the context, large enough
// to carry a full probe→verify→exploit chain.
func buildKnowledgeCards(src string) []knowledgeCard {
	var cards []knowledgeCard
	var title, buf strings.Builder
	flush := func() {
		body := strings.TrimSpace(buf.String())
		if title.Len() == 0 || body == "" {
			return
		}
		t := strings.TrimSpace(title.String())
		cards = append(cards, knowledgeCard{
			Title: t, Body: body, Terms: termFreq(t + "\n" + body), Len: len([]rune(body)),
		})
		buf.Reset()
	}
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(line, "## ") {
			flush()
			title.Reset()
			title.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "## ")))
			continue
		}
		if title.Len() > 0 {
			buf.WriteString(line)
			buf.WriteString("\n")
		}
	}
	flush()
	return cards
}

// termFreq tokenises mixed Chinese/English text. Latin runs become words; Han
// runs become overlapping bigrams, which is the cheapest segmentation that
// still matches "反序列化" or "越权" inside longer phrases.
func termFreq(s string) map[string]int {
	out := map[string]int{}
	var latin, han []rune
	flushLatin := func() {
		if len(latin) >= 2 {
			out[strings.ToLower(string(latin))]++
		}
		latin = latin[:0]
	}
	flushHan := func() {
		if len(han) == 1 {
			out[string(han)]++
		}
		for i := 0; i+1 < len(han); i++ {
			out[string(han[i:i+2])]++
		}
		han = han[:0]
	}
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Han, r):
			flushLatin()
			han = append(han, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '.':
			flushHan()
			latin = append(latin, r)
		default:
			flushLatin()
			flushHan()
		}
	}
	flushLatin()
	flushHan()
	return out
}

func queryTerms(q string) []string {
	freq := termFreq(q)
	terms := make([]string, 0, len(freq))
	for t := range freq {
		terms = append(terms, t)
	}
	return terms
}

// searchKnowledge ranks cards with a small tf-idf variant plus a title boost.
// Deterministic and dependency-free: a wrong ranking costs a wasted turn, not a
// wrong exploit, so the bar is "good enough to surface the right card".
func searchKnowledge(query string, topK int) []knowledgeCard {
	if topK <= 0 || topK > 5 {
		topK = 3
	}
	terms := queryTerms(query)
	if len(terms) == 0 {
		return nil
	}
	n := float64(len(knowledgeCards))
	idf := make(map[string]float64, len(terms))
	for _, t := range terms {
		df := 0.0
		for _, c := range knowledgeCards {
			if c.Terms[t] > 0 {
				df++
			}
		}
		if df == 0 {
			continue
		}
		idf[t] = 1 + log2(1+n/(1+df))
	}
	type scored struct {
		card  knowledgeCard
		score float64
	}
	var ranked []scored
	for _, c := range knowledgeCards {
		score := 0.0
		for _, t := range terms {
			w, ok := idf[t]
			if !ok {
				continue
			}
			tf := float64(c.Terms[t])
			if tf == 0 {
				continue
			}
			score += w * (1 + log2(1+tf))
		}
		if score == 0 {
			continue
		}
		// Normalise by card length so a long catch-all card does not always win.
		score = score / (1 + 0.35*log2(1+float64(c.Len)/260))
		if strings.Contains(c.Title, strings.TrimSpace(query)) {
			score *= 2
		}
		ranked = append(ranked, scored{c, score})
	}
	sort.Slice(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	if len(ranked) > topK {
		ranked = ranked[:topK]
	}
	out := make([]knowledgeCard, 0, len(ranked))
	for _, r := range ranked {
		out = append(out, r.card)
	}
	return out
}

func log2(x float64) float64 {
	if x <= 0 {
		return 0
	}
	return math.Log(x) / math.Ln2
}

func (r *Runner) registerKnowledge(reg *Registry) {
	reg.defs = append(reg.defs, toolDef("search_knowledge",
		"检索内置实战知识库（SQLi/SSTI/SSRF/JWT/上传/反序列化/穿越/命令注入/NoSQL/越权/认证/逻辑/XSS/信息泄露）。用于确认某类漏洞的探测手法、可用 payload 与取 flag 路径；撞墙或不确定下一步时优先调用，不要凭记忆硬猜。",
		map[string]any{
			"query": map[string]any{"type": "string", "description": "要查的技术点，如「SSTI Jinja2 读文件」「Redis 未授权 gopher」"},
			"top_k": map[string]any{"type": "integer", "description": "返回卡片数，默认 3，最大 5"},
		}, []string{"query"}))
	reg.handlers["search_knowledge"] = func(ctx context.Context, args json.RawMessage) (string, bool, string) {
		var in struct {
			Query string `json:"query"`
			TopK  int    `json:"top_k"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "ERROR: 参数解析失败: " + err.Error(), false, ""
		}
		cards := searchKnowledge(in.Query, in.TopK)
		if len(cards) == 0 {
			return fmt.Sprintf("知识库没有命中的卡片（query=%q）。换更具体的词，如「JWT none 绕过」「上传 竞争」；或直接用 http_request 探测。", in.Query), false, ""
		}
		var b strings.Builder
		for i, c := range cards {
			if i > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString("### ")
			b.WriteString(c.Title)
			b.WriteString("\n")
			body := c.Body
			if len([]rune(body)) > 1400 {
				body = string([]rune(body)[:1400]) + "…"
			}
			b.WriteString(body)
		}
		return b.String(), false, ""
	}
}
