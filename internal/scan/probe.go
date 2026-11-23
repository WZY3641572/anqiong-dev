package scan

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type WebTarget struct {
	URL         string           `json:"url"`
	FinalURL    string           `json:"final_url"`
	Status      int              `json:"status"`
	Title       string           `json:"title"`
	Server      string           `json:"server"`
	PoweredBy   string           `json:"powered_by"`
	Tech        []string         `json:"tech"`
	TechDetails []FingerprintHit `json:"tech_details,omitempty"`
	FaviconHash string           `json:"favicon_hash,omitempty"`
	Length      int              `json:"length"`
	TLS         *TLSSummary      `json:"tls,omitempty"`
}

type TLSSummary struct {
	Issuer     string   `json:"issuer"`
	Subject    string   `json:"subject"`
	NotAfter   string   `json:"not_after"`
	SelfSigned bool     `json:"self_signed"`
	Expired    bool     `json:"expired"`
	DNSNames   []string `json:"dns_names"`
}

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

func Probe(ctx context.Context, f *Fetcher, rawURL string) (*WebTarget, int, error) {
	resp, err := f.Get(ctx, rawURL)
	if err != nil {
		return nil, 0, err
	}
	t := &WebTarget{
		URL:       rawURL,
		FinalURL:  resp.URL,
		Status:    resp.Status,
		Server:    resp.Headers.Get("Server"),
		PoweredBy: resp.Headers.Get("X-Powered-By"),
		Length:    len(resp.Body),
	}
	body := string(resp.Body)
	if m := titleRe.FindStringSubmatch(body); len(m) > 1 {
		t.Title = strings.TrimSpace(regexp.MustCompile(`\s+`).ReplaceAllString(stripTags(m[1]), " "))
		if len(t.Title) > 200 {
			t.Title = t.Title[:200]
		}
	}
	if t.Status < 400 {
		if fav, err := f.Get(ctx, BaseURL(t.FinalURL)+"/favicon.ico"); err == nil && fav.Status == 200 && len(fav.Body) > 0 {
			if isImagePayload(fav.Headers.Get("Content-Type"), fav.Body) {
				t.FaviconHash = FaviconHash(fav.Body)
			}
		}
	}
	techSet := map[string]bool{}
	techBase := map[string]bool{}
	for _, hit := range DetectFingerprints(resp.Headers, body, t.Title, t.FaviconHash, t.Status) {
		t.TechDetails = append(t.TechDetails, hit)
		name := hit.Name
		if hit.Version != "" {
			name += " " + hit.Version
		}
		if !techSet[strings.ToLower(name)] {
			techSet[strings.ToLower(name)] = true
			techBase[strings.ToLower(hit.Name)] = true
			t.Tech = append(t.Tech, name)
		}
	}
	for _, name := range DetectTech(resp.Headers, body) {
		key := strings.ToLower(name)
		skip := techBase[key] || techSet[key]
		for base := range techBase {
			if strings.Contains(base, key) || strings.Contains(key, base) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		techSet[key] = true
		t.Tech = append(t.Tech, name)
	}
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		cert := resp.TLS.PeerCertificates[0]
		sum := &TLSSummary{
			Issuer:   cert.Issuer.String(),
			Subject:  cert.Subject.String(),
			NotAfter: cert.NotAfter.Format(time.RFC3339),
			DNSNames: cert.DNSNames,
		}
		sum.SelfSigned = cert.Issuer.String() == cert.Subject.String()
		sum.Expired = time.Now().After(cert.NotAfter)
		t.TLS = sum
	}
	return t, resp.Status, nil
}

func stripTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return b.String()
}

type techRule struct {
	name string
	hit  func(httpHeader, string) bool
}

type httpHeader map[string][]string

func (h httpHeader) get(k string) string {
	for key, v := range h {
		if strings.EqualFold(key, k) && len(v) > 0 {
			return strings.Join(v, " ")
		}
	}
	return ""
}

func DetectTech(headers map[string][]string, body string) []string {
	h := httpHeader(headers)
	lowerBody := strings.ToLower(body)
	pairs := map[string]bool{}
	add := func(name string, cond bool) {
		if cond {
			pairs[name] = true
		}
	}
	add("Nginx", strings.Contains(strings.ToLower(h.get("Server")), "nginx"))
	add("Apache", strings.Contains(strings.ToLower(h.get("Server")), "apache"))
	add("IIS", strings.Contains(strings.ToLower(h.get("Server")), "iis") || strings.Contains(strings.ToLower(h.get("Server")), "microsoft-httpapi"))
	add("Tomcat", strings.Contains(strings.ToLower(h.get("Server")), "tomcat") || strings.Contains(lowerBody, "apache tomcat"))
	add("Jetty", strings.Contains(strings.ToLower(h.get("Server")), "jetty"))
	add("OpenResty", strings.Contains(strings.ToLower(h.get("Server")), "openresty"))
	add("PHP", strings.Contains(strings.ToLower(h.get("X-Powered-By")), "php") || strings.Contains(lowerBody, "php version"))
	add("ASP.NET", strings.Contains(strings.ToLower(h.get("X-Powered-By")), "asp.net") || strings.Contains(strings.ToLower(h.get("X-AspNet-Version")), "asp.net"))
	add("Java", strings.Contains(strings.ToLower(h.get("X-Powered-By")), "jsp") || strings.Contains(h.get("Set-Cookie"), "JSESSIONID"))
	add("Spring Boot", strings.Contains(lowerBody, "whitelabel error page") || strings.Contains(lowerBody, "\"status\":500,\"error\":\"internal server error\"") || h.get("X-Application-Context") != "")
	add("WordPress", strings.Contains(lowerBody, "wp-content/") || strings.Contains(lowerBody, "wp-includes/"))
	add("ThinkPHP", strings.Contains(lowerBody, "thinkphp") || strings.Contains(strings.ToLower(h.get("X-Powered-By")), "thinkphp"))
	add("Shiro", strings.Contains(h.get("Set-Cookie"), "rememberMe="))
	add("Drupal", strings.Contains(lowerBody, "drupal") || strings.Contains(h.get("X-Generator"), "Drupal"))
	add("Joomla", strings.Contains(lowerBody, "/media/jui/") || strings.Contains(lowerBody, "joomla"))
	add("Jenkins", strings.Contains(lowerBody, "jenkins") || h.get("X-Jenkins") != "")
	add("GitLab", strings.Contains(lowerBody, "gitlab") || strings.Contains(h.get("Set-Cookie"), "_gitlab_session"))
	add("Grafana", strings.Contains(lowerBody, "grafana") || strings.Contains(h.get("Set-Cookie"), "grafana_sess"))
	add("Kibana", strings.Contains(lowerBody, "kibana") || strings.Contains(h.get("Set-Cookie"), "sid=") && strings.Contains(lowerBody, "kbn"))
	add("Confluence", strings.Contains(lowerBody, "confluence") || h.get("X-Confluence-Request-Time") != "")
	add("Jira", strings.Contains(lowerBody, "jira") && (strings.Contains(lowerBody, "dashboard") || strings.Contains(lowerBody, "jira-")))
	add("Swagger", strings.Contains(lowerBody, "swagger-ui") || strings.Contains(lowerBody, "swagger-resources") || strings.Contains(lowerBody, "\"openapi\":\"3"))
	add("Druid", strings.Contains(lowerBody, "druid") && (strings.Contains(lowerBody, "druid stat") || strings.Contains(lowerBody, "druid monitor")))
	add("Vue.js", strings.Contains(lowerBody, "vue.js") || strings.Contains(lowerBody, "__vue__") || strings.Contains(lowerBody, "data-v-"))
	add("React", strings.Contains(lowerBody, "react-dom") || strings.Contains(lowerBody, "__react") || strings.Contains(lowerBody, "id=\"root\""))
	add("jQuery", strings.Contains(lowerBody, "jquery"))
	add("Bootstrap", strings.Contains(lowerBody, "bootstrap.min.css") || strings.Contains(lowerBody, "bootstrap.css"))
	add("WebLogic", strings.Contains(strings.ToLower(h.get("Server")), "weblogic") || strings.Contains(lowerBody, "weblogic"))
	add("WebSphere", strings.Contains(strings.ToLower(h.get("Server")), "websphere"))
	add("Elasticsearch", strings.Contains(lowerBody, "\"cluster_name\"") || strings.Contains(lowerBody, "you know, for search"))
	out := make([]string, 0, len(pairs))
	for k := range pairs {
		out = append(out, k)
	}
	return out
}

func BaseURL(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	return fmt.Sprintf("%s://%s", p.Scheme, p.Host)
}

func JoinPath(base, path string) string {
	base = strings.TrimSuffix(base, "/")
	if path == "" {
		return base + "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return base + path
}

func TLSVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS10:
		return "TLS 1.0"
	case tls.VersionTLS11:
		return "TLS 1.1"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS13:
		return "TLS 1.3"
	}
	return "unknown"
}
