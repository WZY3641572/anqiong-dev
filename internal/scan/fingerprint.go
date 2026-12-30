package scan

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

//go:embed fingerprints.json
var fingerprintJSON []byte

type FingerprintRule struct {
	Name       string               `json:"name"`
	Category   string               `json:"category,omitempty"`
	Vendor     string               `json:"vendor,omitempty"`
	Product    string               `json:"product,omitempty"`
	CPE        string               `json:"cpe,omitempty"`
	Confidence int                  `json:"confidence,omitempty"`
	All        bool                 `json:"all,omitempty"`
	Match      []FingerprintMatcher `json:"match"`
}

type FingerprintMatcher struct {
	Type         string `json:"type"`
	Key          string `json:"key,omitempty"`
	Pattern      string `json:"pattern,omitempty"`
	VersionGroup int    `json:"version_group,omitempty"`
	Weight       int    `json:"weight,omitempty"`
}

type FingerprintHit struct {
	Name       string `json:"name"`
	Version    string `json:"version,omitempty"`
	Category   string `json:"category,omitempty"`
	Vendor     string `json:"vendor,omitempty"`
	Product    string `json:"product,omitempty"`
	CPE        string `json:"cpe,omitempty"`
	Confidence int    `json:"confidence"`
}

type fpMatcherKind uint8

const (
	fpKindUnknown fpMatcherKind = iota
	fpKindHeader
	fpKindCookie
	fpKindBody
	fpKindTitle
	fpKindFavicon
	fpKindStatus
)

type compiledMatcher struct {
	spec      FingerprintMatcher
	re        *regexp.Regexp
	kind      fpMatcherKind
	key       string
	prefilter *fpPrefilter
}
type compiledFingerprint struct {
	rule     FingerprintRule
	matchers []compiledMatcher
}

func compileFingerprintMatcher(m FingerprintMatcher) compiledMatcher {
	cm := compiledMatcher{spec: m}
	t := strings.ToLower(strings.TrimSpace(m.Type))
	switch t {
	case "header", "headers", "server":
		cm.kind = fpKindHeader
		cm.key = m.Key
		if t == "server" && cm.key == "" {
			cm.key = "Server"
		}
	case "cookie", "cookies":
		cm.kind = fpKindCookie
		cm.key = m.Key
		if cm.key == "" {
			cm.key = "Set-Cookie"
		}
	case "body", "html":
		cm.kind = fpKindBody
	case "title":
		cm.kind = fpKindTitle
	case "favicon":
		cm.kind = fpKindFavicon
	case "status":
		cm.kind = fpKindStatus
	}
	return cm
}

var (
	fingerprintOnce   sync.Once
	fingerprintRules  []compiledFingerprint
	bodyPreFilterAuto *prefilterAutomaton
)

func loadFingerprints() {
	fingerprintOnce.Do(func() {
		var rules []FingerprintRule
		if err := json.Unmarshal(fingerprintJSON, &rules); err != nil {
			return
		}
		for _, r := range rules {
			if strings.TrimSpace(r.Name) == "" || len(r.Match) == 0 {
				continue
			}
			cr := compiledFingerprint{rule: r}
			ok := true
			for _, m := range r.Match {
				cm := compileFingerprintMatcher(m)
				if m.Pattern != "" {
					re, err := regexp.Compile(m.Pattern)
					if err != nil {
						ok = false
						break
					}
					cm.re = re
					cm.prefilter = buildPrefilter(m.Pattern)
				}
				cr.matchers = append(cr.matchers, cm)
			}
			if ok {
				fingerprintRules = append(fingerprintRules, cr)
			}
		}
		bodyPreFilterAuto = attachBodyPrefilters(fingerprintRules)
	})
}

func allHeaderValue(h http.Header) string {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		li, lj := strings.ToLower(keys[i]), strings.ToLower(keys[j])
		if li == lj {
			return keys[i] < keys[j]
		}
		return li < lj
	})
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(k)
		b.WriteString(": ")
		b.WriteString(strings.Join(h[k], " "))
	}
	return b.String()
}

type fingerprintContext struct {
	headers        http.Header
	body           string
	title          string
	favicon        string
	statusText     string
	allHeaders     string
	allHeadersDone bool
	needleHits     []bool
	needleHitsDone bool
}

func newFingerprintContext(headers http.Header, body, title, favicon string, status int) *fingerprintContext {
	return &fingerprintContext{
		headers: headers, body: body, title: title, favicon: favicon, statusText: strconv.Itoa(status),
	}
}

// bodyNeedleHits scans the response body once for every required literal
// across all body matchers (ASCII case folding happens inside scan without an
// allocation). Any real regexp match implies one of its required literals is in
// this hit set, so matchers without a hit can be rejected without running their
// regexp over the whole body.
func (c *fingerprintContext) bodyNeedleHits() []bool {
	if !c.needleHitsDone {
		if bodyPreFilterAuto != nil && bodyPreFilterAuto.count > 0 {
			c.needleHits = make([]bool, bodyPreFilterAuto.count)
			bodyPreFilterAuto.scan(c.body, c.needleHits)
		}
		c.needleHitsDone = true
	}
	return c.needleHits
}

func (c *fingerprintContext) target(m compiledMatcher) string {
	switch m.kind {
	case fpKindHeader, fpKindCookie:
		if m.key == "" {
			if !c.allHeadersDone {
				c.allHeaders = allHeaderValue(c.headers)
				c.allHeadersDone = true
			}
			return c.allHeaders
		}
		return strings.Join(c.headers.Values(m.key), " ")
	case fpKindBody:
		return c.body
	case fpKindTitle:
		return c.title
	case fpKindFavicon:
		return c.favicon
	case fpKindStatus:
		return c.statusText
	default:
		return ""
	}
}

func matchFingerprintMatcher(m compiledMatcher, c *fingerprintContext) (bool, string) {
	target := c.target(m)
	if target == "" {
		return false, ""
	}
	if m.kind == fpKindBody && m.prefilter != nil && len(m.prefilter.ids) > 0 {
		hits := c.bodyNeedleHits()
		ok := false
		for _, id := range m.prefilter.ids {
			if int(id) < len(hits) && hits[id] {
				ok = true
				break
			}
		}
		if !ok {
			return false, ""
		}
	}
	if m.re == nil {
		return true, ""
	}
	loc := m.re.FindStringSubmatch(target)
	if loc == nil {
		return false, ""
	}
	version := ""
	if m.spec.VersionGroup > 0 && len(loc) > m.spec.VersionGroup {
		version = strings.TrimSpace(loc[m.spec.VersionGroup])
	}
	return true, version
}

// DetectFingerprints runs the embedded, data-driven fingerprint rules.
// It returns scored hits; callers keep the names/versions for assets and the
// full detail for evidence metadata.
func DetectFingerprints(headers http.Header, body, title, favicon string, status int) []FingerprintHit {
	loadFingerprints()
	ctx := newFingerprintContext(headers, body, title, favicon, status)
	byName := map[string]FingerprintHit{}
	for _, rule := range fingerprintRules {
		matched := 0
		score := rule.rule.Confidence
		if score <= 0 {
			score = 60
		}
		version := ""
		for _, m := range rule.matchers {
			ok, v := matchFingerprintMatcher(m, ctx)
			if !ok {
				if rule.rule.All {
					matched = -1
					break
				}
				continue
			}
			matched++
			w := m.spec.Weight
			if w <= 0 {
				w = 10
			}
			score += w
			if version == "" && v != "" {
				version = v
			}
		}
		if matched <= 0 {
			continue
		}
		if score > 99 {
			score = 99
		}
		cpe := rule.rule.CPE
		if version != "" {
			cpe = strings.ReplaceAll(cpe, "{version}", version)
		} else {
			cpe = strings.ReplaceAll(cpe, ":{version}", "")
			cpe = strings.ReplaceAll(cpe, "{version}", "")
		}
		hit := FingerprintHit{
			Name: rule.rule.Name, Version: version, Category: rule.rule.Category,
			Vendor: rule.rule.Vendor, Product: rule.rule.Product, CPE: strings.TrimSuffix(cpe, ":"),
			Confidence: score,
		}
		if old, ok := byName[hit.Name]; !ok || hit.Confidence > old.Confidence || (old.Version == "" && hit.Version != "") {
			if ok && old.Version != "" && hit.Version == "" {
				hit.Version = old.Version
			}
			byName[hit.Name] = hit
		}
	}
	out := make([]FingerprintHit, 0, len(byName))
	for _, h := range byName {
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Confidence != out[j].Confidence {
			return out[i].Confidence > out[j].Confidence
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// MMH3 is MurmurHash3 x86_32 with seed 0, matching the favicon hash family
// commonly used by asset mapping tools.
func MMH3(data []byte) int32 {
	const (
		c1 = uint32(0xcc9e2d51)
		c2 = uint32(0x1b873593)
	)
	h := uint32(0)
	n := len(data)
	for i := 0; i+4 <= n; i += 4 {
		k := uint32(data[i]) | uint32(data[i+1])<<8 | uint32(data[i+2])<<16 | uint32(data[i+3])<<24
		k *= c1
		k = (k << 15) | (k >> 17)
		k *= c2
		h ^= k
		h = (h << 13) | (h >> 19)
		h = h*5 + 0xe6546b64
	}
	if tail := n & 3; tail != 0 {
		k := uint32(0)
		rest := data[n-tail:]
		switch tail {
		case 3:
			k ^= uint32(rest[2]) << 16
			fallthrough
		case 2:
			k ^= uint32(rest[1]) << 8
			fallthrough
		case 1:
			k ^= uint32(rest[0])
			k *= c1
			k = (k << 15) | (k >> 17)
			k *= c2
			h ^= k
		}
	}
	h ^= uint32(n)
	h ^= h >> 16
	h *= 0x85ebca6b
	h ^= h >> 13
	h *= 0xc2b2ae35
	h ^= h >> 16
	return int32(h)
}

func FaviconHash(data []byte) string {
	return strconv.FormatInt(int64(MMH3(data)), 10)
}

func isImagePayload(contentType string, body []byte) bool {
	ct := strings.ToLower(contentType)
	if strings.HasPrefix(ct, "image/") {
		return true
	}
	if len(body) >= 8 && string(body[:8]) == "\x89PNG\r\n\x1a\n" {
		return true
	}
	if len(body) >= 3 && body[0] == 0xff && body[1] == 0xd8 && body[2] == 0xff {
		return true
	}
	if len(body) >= 6 && (string(body[:6]) == "GIF87a" || string(body[:6]) == "GIF89a") {
		return true
	}
	if len(body) >= 4 && body[0] == 0 && body[1] == 0 && body[2] == 1 && body[3] == 0 {
		return true
	}
	return false
}
