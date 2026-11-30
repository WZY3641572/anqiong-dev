package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18080", "mock range address")
	flag.Parse()

	mux := http.NewServeMux()
	handle := func(path string, fn http.HandlerFunc) {
		mux.HandleFunc(path, fn)
	}

	handle("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			if r.FormValue("username") == "admin" && (r.FormValue("password") == "admin" || r.FormValue("password") == "123456") {
				http.SetCookie(w, &http.Cookie{Name: "mock_session", Value: "ok", Path: "/"})
				http.Redirect(w, r, "/dashboard", http.StatusFound)
				return
			}
			http.Redirect(w, r, "/?error=1", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Server", "nginx/1.18.0")
		w.Header().Set("X-Powered-By", "PHP/7.4.3")
		if _, err := r.Cookie("mock_session"); err != nil {
			http.SetCookie(w, &http.Cookie{Name: "mock_session", Value: "guest", Path: "/"})
		}
		fmt.Fprint(w, `<!doctype html><html><head><title>Mock Corp Intranet</title><script src="/assets/app.js"></script></head><body>
<h1>Mock Corp 内网门户</h1>
<form method="post" action="/"><input type="hidden" name="csrf" value="mock-csrf">
<input name="username" placeholder="用户名"><input name="password" type="password" placeholder="密码">
<button type="submit">登录</button></form>
<p>运维入口 /admin/ | API /graphql</p>
<p><a href="/search?q=hello">站内搜索</a> | <a href="/product?id=1">商品详情</a> | <a href="/download?file=welcome.txt">资料下载</a></p>
</body></html>`)
	})

	handle("/search", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		q := r.URL.Query().Get("q")
		fmt.Fprintf(w, "<html><head><title>Search</title></head><body><h1>搜索结果</h1><p>关键字: %s</p></body></html>", q)
	})

	handle("/product", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if strings.Contains(id, "'") {
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, "You have an error in your SQL syntax; check the manual that corresponds to your MySQL server version")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "<html><head><title>Product %s</title></head><body><h1>商品 #%s</h1><p>价格 99.00</p></body></html>", id, id)
	})

	handle("/download", func(w http.ResponseWriter, r *http.Request) {
		file := r.URL.Query().Get("file")
		if strings.Contains(file, "..") || strings.Contains(file, "passwd") {
			fmt.Fprint(w, "root:x:0:0:root:/root:/bin/bash\ndaemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin\n")
			return
		}
		fmt.Fprintf(w, "mock download file: %s\n", file)
	})

	handle("/assets/app.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		fmt.Fprint(w, `const API_BASE = "https://api.mock.local/v1";
const apiKey = "sk-mock-1234567890abcdef";
const password = "P@ssw0rd!";
const endpoints = ["/api/v1/users", "/api/v1/orders", "/api/v1/login", "/admin/debug"];
fetch("/api/v1/users").then(r => r.json()).then(console.log);
`)
	})

	handle("/package.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"name":"mock-corp-portal","version":"1.0.0","dependencies":{"express":"4.18.2","jsonwebtoken":"8.5.1"}}`)
	})

	handle("/Dockerfile", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "FROM node:18-alpine\nRUN npm install --production\nCOPY . /app\nCMD [\"node\",\"app.js\"]\n")
	})

	handle("/.svn/entries", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "12\ndir\n/trunk\n2024-01-01T00:00:00Z\n")
	})

	handle("/.bash_history", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "cd /var/www/html\nsudo -i\nls -la\ntar czf backup.tgz .\n")
	})

	handle("/dashboard", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("mock_session"); err != nil || c.Value != "ok" {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		fmt.Fprint(w, `<html><head><title>控制台 Dashboard</title></head><body><h1>控制台</h1><a href="/logout">logout</a></body></html>`)
	})

	handle("/admin/", func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "admin" || p != "admin" {
			w.Header().Set("WWW-Authenticate", `Basic realm="admin"`)
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, "unauthorized")
			return
		}
		fmt.Fprint(w, `<html><head><title>Admin Console</title></head><body><h1>管理员控制台</h1><a href="/logout">退出登录</a></body></html>`)
	})

	handle("/.git/config", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "[core]\n\trepositoryformatversion = 0\n\tfilemode = true\n[remote \"origin\"]\n\turl = https://admin:SecretPass123@git.mock.local/app.git\n")
	})
	handle("/.git/HEAD", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "ref: refs/heads/master\n")
	})
	handle("/.env", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "APP_ENV=production\nAPP_KEY=base64:Zm9vYmFyYmF6\nDB_HOST=127.0.0.1\nDB_USER=root\nDB_PASSWORD=SuperSecret123\nREDIS_PASSWORD=redispass\n")
	})
	handle("/backup.zip", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write([]byte{'P', 'K', 3, 4, 'M', 'O', 'C', 'K', 'Z', 'I', 'P'})
	})
	handle("/db.sql", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/sql")
		fmt.Fprint(w, "-- MySQL dump\nCREATE TABLE users(id int, name varchar(64));\nINSERT INTO users VALUES(1,'admin');\n")
	})
	handle("/actuator", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"_links": map[string]any{"self": map[string]string{"href": "/actuator"}}})
	})
	handle("/actuator/env", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"activeProfiles": []string{"prod"}, "propertySources": []map[string]any{{"name": "systemEnvironment", "properties": map[string]any{"DB_PASSWORD": map[string]string{"value": "SuperSecret123"}}}}})
	})
	handle("/actuator/health", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"status": "UP"})
	})
	handle("/swagger-ui.html", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><head><title>Swagger UI</title></head><body><div id="swagger-ui"></div></body></html>`)
	})
	handle("/v2/api-docs", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"swagger": "2.0", "paths": map[string]any{"/api/user": map[string]any{}}})
	})
	handle("/graphql", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":{"__schema":{"queryType":{"name":"Query"}}}}`)
	})
	handle("/phpinfo.php", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><head><title>phpinfo()</title></head><body><h1>PHP Version 7.4.3</h1><p>phpinfo()</p></body></html>`)
	})
	handle("/server-status", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html><head><title>Apache Server Status</title></head><body>Apache Server Status for 127.0.0.1</body></html>")
	})
	handle("/druid/index.html", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html><head><title>Druid Stat Index</title></head><body>Druid Stat</body></html>")
	})
	handle("/debug/pprof/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<html><body>Types of profiles available:<a href=goroutine>goroutine</a></body></html>")
	})
	handle("/flag.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "flag{mock_range_flag_7f3a9c}\n")
	})

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Mock-Range", "anqiong")
		if origin := r.Header.Get("Origin"); origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		log.Printf("%s %s", r.Method, r.URL.Path)
		mux.ServeHTTP(w, r)
	})
	srv := &http.Server{Addr: *addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	log.Printf("Mock range listening on http://%s (admin/admin, flag at /flag.txt)", *addr)
	log.Fatal(srv.ListenAndServe())
}

var _ = strings.TrimSpace
