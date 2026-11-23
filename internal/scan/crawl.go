package scan

import (
	"context"
	"net/url"
	"regexp"
	"strings"
)

type SecretHit struct {
	Source   string `json:"source"`
	Kind     string `json:"kind"`
	Redacted string `json:"redacted"`
}

type CrawlResult struct {
	Pages     []string    `json:"pages"`
	Endpoints []string    `json:"endpoints"`
	JSFiles   []string    `json:"js_files"`
	Secrets   []SecretHit `json:"secrets"`
}

var (
	attrLinkRe  = regexp.MustCompile(`(?i)(?:href|src|action)\s*=\s*["']([^"'#]+)["']`)
	jsURLRe     = regexp.MustCompile(`["']((?:https?://|/)[^"'\s<>]{2,300})["']`)
	secretRules = []struct {
		kind string
		re   *regexp.Regexp
	}{
		{"AWS Access Key", regexp.MustCompile(`AKIA[0-9A-Z]{16}`)},
		{"OpenAI/通用 sk 密钥", regexp.MustCompile(`sk-[A-Za-z0-9]{20,}`)},
		{"Google API Key", regexp.MustCompile(`AIza[0-9A-Za-z\-_]{35}`)},
		{"GitHub Token", regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`)},
		{"JWT Token", regexp.MustCompile(`eyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}`)},
		{"硬编码凭据", regexp.MustCompile(`(?i)(?:api[_-]?key|secret|token|password|passwd|access[_-]?key)\s*[:=]\s*["']([A-Za-z0-9_\-./+=]{12,})["']`)},
	}
	staticExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".ico": true, ".css": true, ".woff": true, ".woff2": true, ".ttf": true, ".eot": true, ".svg": true, ".mp4": true, ".mp3": true, ".pdf": true, ".zip": true}
)

func Crawl(ctx context.Context, f *Fetcher, baseURL string, maxPages, maxDepth, maxJS int) CrawlResult {
	if maxPages <= 0 || maxPages > 40 {
		maxPages = 12
	}
	if maxDepth <= 0 || maxDepth > 2 {
		maxDepth = 1
	}
	if maxJS <= 0 || maxJS > 30 {
		maxJS = 12
	}
	result := CrawlResult{Pages: []string{}, Endpoints: []string{}, JSFiles: []string{}, Secrets: []SecretHit{}}
	baseParsed, err := url.Parse(baseURL)
	if err != nil {
		return result
	}
	origin := baseParsed.Scheme + "://" + baseParsed.Host
	seenPages := map[string]bool{}
	seenEndpoints := map[string]bool{origin + "/": true}
	jsSet := map[string]bool{}
	secretSet := map[string]bool{}
	queue := []struct {
		url   string
		depth int
	}{{origin + "/", 0}}
	addEndpoint := func(raw string) {
		if len(result.Endpoints) >= 240 || raw == "" || seenEndpoints[raw] {
			return
		}
		seenEndpoints[raw] = true
		result.Endpoints = append(result.Endpoints, raw)
	}
	for len(queue) > 0 && len(seenPages) < maxPages {
		if ctx.Err() != nil {
			break
		}
		item := queue[0]
		queue = queue[1:]
		if seenPages[item.url] {
			continue
		}
		seenPages[item.url] = true
		resp, err := f.Get(ctx, item.url)
		if err != nil {
			continue
		}
		result.Pages = append(result.Pages, item.url)
		ct := strings.ToLower(resp.Headers.Get("Content-Type"))
		if strings.Contains(ct, "javascript") {
			jsSet[item.url] = true
			continue
		}
		body := string(resp.Body)
		for _, m := range attrLinkRe.FindAllStringSubmatch(body, -1) {
			ref := strings.TrimSpace(m[1])
			abs := resolveCrawlURL(item.url, ref)
			if abs == "" {
				continue
			}
			if !sameCrawlOrigin(origin, abs) {
				continue
			}
			u, err := url.Parse(abs)
			if err != nil {
				continue
			}
			if strings.HasSuffix(strings.ToLower(u.Path), ".js") {
				jsSet[abs] = true
				continue
			}
			if staticExt[strings.ToLower(pathExt(u.Path))] {
				continue
			}
			addEndpoint(abs)
			if item.depth < maxDepth {
				queue = append(queue, struct {
					url   string
					depth int
				}{abs, item.depth + 1})
			}
		}
	}
	jsList := make([]string, 0, len(jsSet))
	for u := range jsSet {
		jsList = append(jsList, u)
		if len(jsList) >= maxJS {
			break
		}
	}
	for _, jsURL := range jsList {
		if ctx.Err() != nil {
			break
		}
		resp, err := f.Get(ctx, jsURL)
		if err != nil {
			continue
		}
		result.JSFiles = append(result.JSFiles, jsURL)
		body := string(resp.Body)
		for _, m := range jsURLRe.FindAllStringSubmatch(body, -1) {
			raw := strings.TrimSpace(m[1])
			abs := resolveCrawlURL(jsURL, raw)
			if abs == "" || !sameCrawlOrigin(origin, abs) {
				continue
			}
			u, err := url.Parse(abs)
			if err != nil || staticExt[strings.ToLower(pathExt(u.Path))] {
				continue
			}
			addEndpoint(abs)
		}
		for _, rule := range secretRules {
			for _, m := range rule.re.FindAllStringSubmatch(body, -1) {
				value := m[0]
				if len(m) > 1 && m[1] != "" {
					value = m[1]
				}
				key := rule.kind + "|" + value
				if secretSet[key] {
					continue
				}
				secretSet[key] = true
				result.Secrets = append(result.Secrets, SecretHit{
					Source: jsURL, Kind: rule.kind, Redacted: redactSecretValue(value),
				})
				if len(result.Secrets) >= 20 {
					break
				}
			}
		}
	}
	return result
}

func resolveCrawlURL(base, ref string) string {
	ref = strings.TrimSpace(ref)
	lower := strings.ToLower(ref)
	if ref == "" || strings.HasPrefix(ref, "#") || strings.HasPrefix(lower, "javascript:") ||
		strings.HasPrefix(lower, "mailto:") || strings.HasPrefix(lower, "tel:") || strings.HasPrefix(lower, "data:") {
		return ""
	}
	b, err := url.Parse(base)
	if err != nil {
		return ""
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	abs := b.ResolveReference(r)
	abs.Fragment = ""
	if abs.Scheme != "http" && abs.Scheme != "https" {
		return ""
	}
	return abs.String()
}

func sameCrawlOrigin(origin, raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Scheme+"://"+u.Host, origin)
}

func pathExt(p string) string {
	idx := strings.LastIndex(p, ".")
	if idx < 0 {
		return ""
	}
	return p[idx:]
}

func redactSecretValue(v string) string {
	v = strings.TrimSpace(v)
	if len(v) <= 10 {
		return "******"
	}
	return v[:4] + "******" + v[len(v)-4:]
}
