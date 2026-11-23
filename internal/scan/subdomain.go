package scan

import (
	"context"
	"fmt"
	"net"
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
