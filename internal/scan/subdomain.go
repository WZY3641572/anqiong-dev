package scan

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

var subdomainWords = []string{
	"www", "mail", "webmail", "smtp", "pop", "imap", "mx", "ns1", "ns2",
	"api", "gateway", "gw", "proxy", "vpn", "vpn2", "remote", "rdp", "ssh", "ftp",
	"admin", "manager", "console", "portal", "oa", "erp", "crm", "hr", "finance",
	"git", "gitlab", "github", "jenkins", "ci", "cd", "build", "nexus", "harbor",
	"test", "dev", "staging", "uat", "beta", "demo", "sandbox", "pre", "prod",
	"app", "m", "mobile", "static", "cdn", "img", "images", "assets", "files",
	"docs", "wiki", "confluence", "jira", "sonar", "sentry", "grafana", "kibana",
	"prometheus", "zabbix", "monitor", "nagios", "log", "logs", "elk", "k8s",
	"registry", "docker", "kube", "db", "mysql", "redis", "mongo", "pg", "sql",
	"backup", "old", "new", "shop", "pay", "sso", "auth", "cas", "ldap", "ad",
	"dc", "dc1", "dc2", "exchange", "mail2", "support", "help", "status", "waf",
	"firewall", "upload", "download", "res", "img2", "video", "meeting", "mailgw",
}

func EnumerateSubdomains(ctx context.Context, domain string, limit int) []string {
	domain = strings.TrimPrefix(strings.TrimSpace(strings.ToLower(domain)), "*.")
	if domain == "" || net.ParseIP(domain) != nil || !strings.Contains(domain, ".") {
		return nil
	}
	if limit <= 0 || limit > 200 {
		limit = 80
	}
	wildcard := fmt.Sprintf("anqiong-wc-%d.%s", time.Now().UnixNano(), domain)
	if _, err := net.LookupHost(wildcard); err == nil {
		return nil
	}
	results := []string{}
	seen := map[string]bool{domain: true}
	var mu sync.Mutex
	var wg sync.WaitGroup
	jobs := make(chan string)
	workers := 20
	if len(subdomainWords) < workers {
		workers = len(subdomainWords)
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for word := range jobs {
				if ctx.Err() != nil {
					return
				}
				host := word + "." + domain
				addrs, err := net.DefaultResolver.LookupHost(ctx, host)
				if err != nil || len(addrs) == 0 {
					continue
				}
				mu.Lock()
				if !seen[host] && len(results) < limit {
					seen[host] = true
					results = append(results, host)
				}
				mu.Unlock()
			}
		}()
	}
	for _, word := range subdomainWords {
		select {
		case <-ctx.Done():
			break
		case jobs <- word:
		}
		if ctx.Err() != nil {
			break
		}
	}
	close(jobs)
	wg.Wait()
	sort.Strings(results)
	return results
}

var passiveHTTPClient = &http.Client{Timeout: 8 * time.Second}

func passiveFetch(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Anqiong/2.2 (authorized-asset-discovery)")
	req.Header.Set("Accept", "application/json,text/plain,*/*")
	resp, err := passiveHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("passive source HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func parseCRTSH(data []byte) []string {
	var rows []struct {
		NameValue string `json:"name_value"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil
	}
	var out []string
	for _, row := range rows {
		out = append(out, strings.Split(row.NameValue, "\n")...)
	}
	return out
}

func parseHackerTarget(data []byte) []string {
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(strings.ToLower(line), "error") {
			continue
		}
		if host := strings.TrimSpace(strings.SplitN(line, ",", 2)[0]); host != "" {
			out = append(out, host)
		}
	}
	return out
}

func parseOTX(data []byte) []string {
	var payload struct {
		PassiveDNS []struct {
			Hostname string `json:"hostname"`
		} `json:"passive_dns"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil
	}
	out := make([]string, 0, len(payload.PassiveDNS))
	for _, row := range payload.PassiveDNS {
		if row.Hostname != "" {
			out = append(out, row.Hostname)
		}
	}
	return out
}

func passiveHost(domain, raw string) string {
	host := strings.ToLower(strings.TrimSpace(raw))
	host = strings.TrimPrefix(host, "*.")
	host = strings.TrimSuffix(host, ".")
	if host == "" || net.ParseIP(host) != nil || strings.ContainsAny(host, " /\\:@") {
		return ""
	}
	domain = strings.ToLower(domain)
	if host == domain || strings.HasSuffix(host, "."+domain) {
		return host
	}
	return ""
}

// EnumerateSubdomainsPassive queries public certificate/DNS data sources.
// It is intentionally opt-in because this sends the target domain to third
// parties; callers must require passive_subdomain=true explicitly.
func EnumerateSubdomainsPassive(ctx context.Context, domain string, limit int) []string {
	domain = strings.TrimPrefix(strings.TrimSpace(strings.ToLower(domain)), "*.")
	if domain == "" || net.ParseIP(domain) != nil || !strings.Contains(domain, ".") {
		return nil
	}
	if limit <= 0 || limit > 200 {
		limit = 80
	}
	sources := []func(context.Context) ([]byte, error){
		func(c context.Context) ([]byte, error) {
			return passiveFetch(c, "https://crt.sh/?q=%25."+url.QueryEscape(domain)+"&output=json")
		},
		func(c context.Context) ([]byte, error) {
			return passiveFetch(c, "https://api.hackertarget.com/hostsearch/?q="+url.QueryEscape(domain))
		},
		func(c context.Context) ([]byte, error) {
			return passiveFetch(c, "https://otx.alienvault.com/api/v1/indicators/domain/"+url.QueryEscape(domain)+"/passive_dns")
		},
	}
	type result struct {
		idx  int
		data []byte
	}
	ch := make(chan result, len(sources))
	for i, fn := range sources {
		go func(idx int, fetch func(context.Context) ([]byte, error)) {
			data, _ := fetch(ctx)
			ch <- result{idx: idx, data: data}
		}(i, fn)
	}
	seen := map[string]bool{}
	var out []string
	for range sources {
		r := <-ch
		if len(r.data) == 0 {
			continue
		}
		var hosts []string
		switch r.idx {
		case 0:
			hosts = parseCRTSH(r.data)
		case 1:
			hosts = parseHackerTarget(r.data)
		case 2:
			hosts = parseOTX(r.data)
		}
		for _, raw := range hosts {
			host := passiveHost(domain, raw)
			if host == "" || seen[host] {
				continue
			}
			seen[host] = true
			out = append(out, host)
			if len(out) >= limit {
				break
			}
		}
		if len(out) >= limit {
			break
		}
	}
	sort.Strings(out)
	return out
}

func ExtractDomains(targets []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, raw := range targets {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		host := raw
		if strings.Contains(raw, "://") {
			if u, err := url.Parse(raw); err == nil {
				host = u.Hostname()
			}
		} else if strings.Contains(raw, ":") {
			if h, _, err := net.SplitHostPort(raw); err == nil {
				host = h
			}
		}
		host = strings.Trim(strings.ToLower(host), "[]")
		if host == "" || net.ParseIP(host) != nil || !strings.Contains(host, ".") || strings.Contains(host, "/") {
			continue
		}
		if !seen[host] {
			seen[host] = true
			out = append(out, host)
		}
	}
	return out
}
