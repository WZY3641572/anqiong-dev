package scan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
)

type PathHit struct {
	Path        string `json:"path"`
	URL         string `json:"url"`
	Status      int    `json:"status"`
	Length      int    `json:"length"`
	ContentType string `json:"content_type"`
	Redirect    string `json:"redirect,omitempty"`
}

var discoveryPaths = []string{
	".git/config", ".git/HEAD", ".git/index", ".svn/entries", ".DS_Store",
	".env", ".env.bak", ".env.local", ".env.production", "config.json", "config.yml", "config.yaml",
	"robots.txt", "sitemap.xml", "crossdomain.xml", "security.txt", ".well-known/security.txt",
	"backup.zip", "www.zip", "web.zip", "site.zip", "html.zip", "wwwroot.zip", "website.zip",
	"backup.tar.gz", "www.tar.gz", "backup.rar", "backup.7z", "db.sql", "backup.sql", "dump.sql", "database.sql",
	"index.php.bak", "config.php.bak", "config.bak", "web.config", "web.config.bak", "application.yml",
	"phpinfo.php", "info.php", "test.php", "i.php", "admin.php", "shell.php",
	"admin/", "administrator/", "manager/html", "host-manager/html", "console", "jmx-console/", "web-console/",
	"login", "login.php", "admin/login.php", "user/login", "wp-admin/", "wp-login.php",
	"actuator", "actuator/env", "actuator/health", "actuator/mappings", "actuator/heapdump",
	"env", "heapdump", "trace", "metrics",
	"swagger-ui.html", "swagger-ui/", "swagger-resources", "v2/api-docs", "v3/api-docs", "api-docs", "openapi.json", "swagger.json",
	"druid/index.html", "druid/websession.html", "server-status", "server-info",
	"debug/pprof/", "debug/vars", "api/", "api/v1/", "graphql", "graphiql",
	"upload/", "uploads/", "files/", "backup/", "backups/", "data/", "logs/", "download/",
	"phpmyadmin/", "pma/", "adminer.php", "jenkins/", "grafana/", "kibana/", "zabbix/",
}

func DiscoveryWordlist() []string {
	out := make([]string, len(discoveryPaths))
	copy(out, discoveryPaths)
	return out
}

func DiscoverPaths(ctx context.Context, f *Fetcher, baseURL string, concurrency int, onHit func(PathHit)) []PathHit {
	if concurrency <= 0 || concurrency > 16 {
		concurrency = 8
	}
	baselineHash := ""
	baselineStatus := 0
	probe := JoinPath(baseURL, fmt.Sprintf("anqiong-soft404-%d", time.Now().UnixNano()))
	if resp, err := f.Get(ctx, probe); err == nil {
		baselineHash = bodyDigest(resp.Body)
		baselineStatus = resp.Status
	}
	jobs := make(chan string)
	var mu sync.Mutex
	var wg sync.WaitGroup
	out := []PathHit{}
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for path := range jobs {
				if ctx.Err() != nil {
					return
				}
				target := JoinPath(baseURL, path)
				resp, err := f.Get(ctx, target)
				if err != nil {
					continue
				}
				if resp.Status != 200 && resp.Status != 204 && resp.Status != 301 && resp.Status != 302 && resp.Status != 401 && resp.Status != 403 && resp.Status != 500 {
					continue
				}
				hit := PathHit{
					Path:        path,
					URL:         target,
					Status:      resp.Status,
					Length:      len(resp.Body),
					ContentType: resp.Headers.Get("Content-Type"),
					Redirect:    resp.Headers.Get("Location"),
				}
				if isSoftNotFound(resp, path, baselineHash, baselineStatus) {
					continue
				}
				mu.Lock()
				out = append(out, hit)
				mu.Unlock()
				if onHit != nil {
					onHit(hit)
				}
			}
		}()
	}
	for _, p := range discoveryPaths {
		select {
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return out
		case jobs <- p:
		}
	}
	close(jobs)
	wg.Wait()
	return out
}

func bodyDigest(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func isSoftNotFound(resp *Response, path, baselineHash string, baselineStatus int) bool {
	if baselineHash != "" && resp.Status == baselineStatus && bodyDigest(resp.Body) == baselineHash {
		return true
	}
	body := strings.ToLower(string(resp.Body))
	ct := strings.ToLower(resp.Headers.Get("Content-Type"))
	if resp.Status == 200 && strings.Contains(ct, "text/html") {
		markers := []string{"404 not found", "页面不存在", "not found", "does not exist", "无法找到"}
		for _, m := range markers {
			if strings.Contains(body, m) && len(resp.Body) < 4096 {
				return true
			}
		}
	}
	if path == ".env" && !strings.Contains(string(resp.Body), "=") {
		return true
	}
	return false
}

func PathsToURLs(base string, hits []PathHit) []string {
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		if u, err := url.Parse(h.URL); err == nil && u.Host != "" {
			out = append(out, h.URL)
		}
	}
	return out
}
