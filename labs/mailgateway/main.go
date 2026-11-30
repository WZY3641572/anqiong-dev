package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var (
	addr     = flag.String("addr", "127.0.0.1:8080", "web listen address")
	smtpAddr = flag.String("smtp", "127.0.0.1:2525", "smtp listen address")
	rootDir  = flag.String("root", `C:\ProgramData\AnqiongLab`, "lab root directory")
	logger   *log.Logger
)

const loginPage = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Zhongcai Mail Lab</title>
<style>
body{margin:0;min-height:100vh;display:grid;place-items:center;background:#07101d;color:#dbe7f3;font:14px/1.6 system-ui,Segoe UI,Microsoft YaHei,sans-serif}
.box{width:360px;padding:30px;border:1px solid #1d3550;border-radius:14px;background:#0b1727;box-shadow:0 20px 60px #0008}
h1{margin:0 0 4px;font-size:20px}.sub{color:#6f8ba6;margin-bottom:22px}.row{margin-bottom:14px}
label{display:block;color:#8fa8bf;margin-bottom:6px}input{width:100%;box-sizing:border-box;padding:10px 12px;border:1px solid #23405e;border-radius:8px;background:#071321;color:#e6f1fb}
button{width:100%;padding:10px;border:0;border-radius:8px;background:#1d6fe8;color:#fff;font-weight:600;cursor:pointer}
.err{color:#ff8b8b;margin-bottom:12px}.links{margin-top:18px;display:flex;gap:14px;flex-wrap:wrap;font-size:12px}
a{color:#67b7ff;text-decoration:none}.foot{margin-top:22px;color:#52708c;font-size:11px}
</style></head><body><div class="box">
<h1>Zhongcai Mail Gateway</h1><div class="sub">Secure Mail Gateway 1.4.2 · LAB</div>
{{ERROR}}
<form method="post" action="/">
<div class="row"><label>管理员账号</label><input name="username" autocomplete="username"></div>
<div class="row"><label>密码</label><input type="password" name="password" autocomplete="current-password"></div>
<button type="submit">登录</button>
</form>
<div class="links"><a href="/admin/export?file=welcome.txt">邮件导出示例</a><a href="/package.json">package.json</a><a href="/robots.txt">robots.txt</a></div>
<div class="foot">LAB ENVIRONMENT · 127.0.0.1 · 仅用于授权测试</div>
</div><script src="/assets/app.js"></script></body></html>`

const dashboardPage = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Dashboard · Zhongcai Mail Lab</title>
<style>
body{margin:0;background:#07101d;color:#dbe7f3;font:14px/1.6 system-ui,Segoe UI,Microsoft YaHei,sans-serif}
.wrap{max-width:960px;margin:0 auto;padding:28px}h1{font-size:22px;margin:0 0 4px}.sub{color:#6f8ba6;margin-bottom:24px}
.grid{display:grid;grid-template-columns:repeat(3,1fr);gap:14px}.card{background:#0b1727;border:1px solid #1d3550;border-radius:12px;padding:18px}
.k{color:#6f8ba6;font-size:12px}.v{font-size:20px;margin-top:4px}.ok{color:#61e6a8}
ul{padding-left:18px}li{margin:7px 0}a{color:#67b7ff}code{background:#071321;padding:2px 6px;border-radius:4px}
</style></head><body><div class="wrap">
<h1>Zhongcai Mail Gateway</h1><div class="sub">Dashboard · mail.zhongcai.lab · 1.4.2</div>
<div class="grid">
<div class="card"><div class="k">SMTP 服务</div><div class="v ok">运行中 :2525</div></div>
<div class="card"><div class="k">邮件队列</div><div class="v">0</div></div>
<div class="card"><div class="k">当前用户</div><div class="v">admin</div></div>
</div>
<div class="card" style="margin-top:14px"><div class="k">管理功能</div><ul>
<li><a href="/admin/diagnostics?host=127.0.0.1">SMTP 连通性诊断</a> <code>/admin/diagnostics?host=</code></li>
<li><a href="/admin/export?file=welcome.txt">邮件归档导出</a> <code>/admin/export?file=</code></li>
<li><a href="/admin/config">网关配置</a></li>
<li><a href="/logout">退出登录</a></li>
</ul></div>
<div class="foot" style="margin-top:18px;color:#52708c;font-size:11px">LAB ENVIRONMENT · 仅用于授权测试</div>
<script src="/assets/app.js"></script>
</div></body></html>`

func main() {
	flag.Parse()
	if err := os.MkdirAll(filepath.Join(*rootDir, "logs"), 0o755); err != nil {
		log.Fatalf("create log dir: %v", err)
	}
	logFile, err := os.OpenFile(filepath.Join(*rootDir, "logs", "gateway.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		logger = log.New(os.Stdout, "", log.LstdFlags)
	} else {
		logger = log.New(io.MultiWriter(os.Stdout, logFile), "", log.LstdFlags)
	}
	go startSMTP(*smtpAddr)

	mux := http.NewServeMux()
	mux.HandleFunc("/", indexHandler)
	mux.HandleFunc("/login", loginHandler)
	mux.HandleFunc("/logout", logoutHandler)
	mux.HandleFunc("/dashboard", dashboardHandler)
	mux.HandleFunc("/admin/diagnostics", diagnosticsHandler)
	mux.HandleFunc("/admin/export", exportHandler)
	mux.HandleFunc("/admin/config", configHandler)
	mux.HandleFunc("/assets/app.js", assetHandler)
	mux.HandleFunc("/package.json", packageHandler)
	mux.HandleFunc("/robots.txt", robotsHandler)
	mux.HandleFunc("/health", healthHandler)

	server := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	logger.Printf("mail gateway web listening on http://%s", *addr)
	if err := server.ListenAndServe(); err != nil {
		logger.Fatal(err)
	}
}

func indexHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		doLogin(w, r)
		return
	}
	if authed(r) {
		http.Redirect(w, r, "/dashboard", http.StatusFound)
		return
	}
	renderLogin(w, "")
}

func loginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		doLogin(w, r)
		return
	}
	renderLogin(w, "")
}

func doLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		renderLogin(w, "请求格式错误")
		return
	}
	user := strings.TrimSpace(r.PostFormValue("username"))
	pass := r.PostFormValue("password")
	if user == "admin" && pass == "admin" {
		http.SetCookie(w, &http.Cookie{Name: "mailgw_session", Value: "ok", Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
		logger.Printf("login success user=%s remote=%s", user, r.RemoteAddr)
		http.Redirect(w, r, "/dashboard", http.StatusFound)
		return
	}
	logger.Printf("login failed user=%s remote=%s", user, r.RemoteAddr)
	renderLogin(w, "账号或密码错误")
}

func renderLogin(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Server", "ZhongcaiMail/1.4.2")
	errBox := ""
	if message != "" {
		errBox = `<div class="err">` + html.EscapeString(message) + `</div>`
	}
	fmt.Fprint(w, strings.Replace(loginPage, "{{ERROR}}", errBox, 1))
}

func logoutHandler(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: "mailgw_session", Value: "", Path: "/", MaxAge: -1})
	http.Redirect(w, r, "/", http.StatusFound)
}

func dashboardHandler(w http.ResponseWriter, r *http.Request) {
	if !authed(r) {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Server", "ZhongcaiMail/1.4.2")
	io.WriteString(w, dashboardPage)
}

func diagnosticsHandler(w http.ResponseWriter, r *http.Request) {
	if !authed(r) {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	host := r.URL.Query().Get("host")
	if host == "" {
		host = "127.0.0.1"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "cmd.exe", "/c", "ping -n 1 "+host)
	out, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Fprintf(w, "target: %s\nexit: %v\n\n%s", host, err, out)
		return
	}
	fmt.Fprintf(w, "target: %s\n\n%s", host, out)
}

func exportHandler(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("file")
	if name == "" {
		name = "welcome.txt"
	}
	full := filepath.Join(filepath.Join(*rootDir, "data"), name)
	info, err := os.Stat(full)
	if err == nil && info.Size() > 2<<20 {
		http.Error(w, "file too large", http.StatusBadRequest)
		return
	}
	body, err := os.ReadFile(full)
	if err != nil {
		http.Error(w, "export failed: "+err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Server", "ZhongcaiMail/1.4.2")
	w.Write(body)
}

func configHandler(w http.ResponseWriter, r *http.Request) {
	if !authed(r) {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	body, err := os.ReadFile(filepath.Join(*rootDir, "config", "mail.conf"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write(body)
}

func assetHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	io.WriteString(w, `const MAIL_API_KEY = "mgw_live_5f4c2a9e7b1d";
const MAIL_ENDPOINTS = ["/admin/diagnostics?host=127.0.0.1", "/admin/export?file=welcome.txt", "/admin/config"];
async function refresh() {
  const r = await fetch("/health");
  console.log("gateway health", await r.json());
}
refresh();`)
}

func packageHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"name":        "zhongcai-mail-gateway",
		"version":     "1.4.2",
		"description": "Zhongcai Mail Lab gateway",
		"dependencies": map[string]string{
			"nodemailer": "6.9.0",
		},
	})
}

func robotsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, "User-agent: *\nDisallow: /admin/\nAllow: /admin/export?file=welcome.txt\n")
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "service": "zhongcai-mail-gateway", "version": "1.4.2"})
}

func authed(r *http.Request) bool {
	cookie, err := r.Cookie("mailgw_session")
	return err == nil && cookie.Value == "ok"
}

func startSMTP(address string) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		logger.Printf("smtp listen failed: %v", err)
		return
	}
	logger.Printf("smtp listening on %s", address)
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		go handleSMTP(conn)
	}
}

func handleSMTP(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	writer := bufio.NewWriter(conn)
	write := func(line string) {
		writer.WriteString(line + "\r\n")
		writer.Flush()
	}
	write("220 mail.zhongcai.lab ESMTP ZhongcaiMail 1.4.2")
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		command := strings.TrimSpace(line)
		upper := strings.ToUpper(command)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			write("250-mail.zhongcai.lab")
			write("250-8BITMIME")
			write("250-SIZE 52428800")
			write("250 VRFY")
		case strings.HasPrefix(upper, "VRFY"):
			write("250 admin@zhongcai.lab")
			write("250 finance@zhongcai.lab")
			write("250 it@zhongcai.lab")
		case strings.HasPrefix(upper, "MAIL FROM"):
			write("250 2.1.0 Ok")
		case strings.HasPrefix(upper, "RCPT TO"):
			write("250 2.1.5 Ok")
		case strings.HasPrefix(upper, "DATA"):
			write("354 End data with <CR><LF>.<CR><LF>")
			for {
				dataLine, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				if strings.TrimSpace(dataLine) == "." {
					break
				}
			}
			write("250 2.0.0 Ok: queued as LAB")
		case strings.HasPrefix(upper, "RSET"), strings.HasPrefix(upper, "NOOP"):
			write("250 2.0.0 Ok")
		case strings.HasPrefix(upper, "QUIT"):
			write("221 2.0.0 Bye")
			return
		default:
			write("250 2.0.0 Ok")
		}
	}
}
