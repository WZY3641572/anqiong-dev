package scan

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"anqiong/internal/model"
)

func init() {
	Register(Check{ID: "security_cookies", Name: "Cookie 安全属性缺失", Category: "配置缺陷", Severity: "low",
		Description: "检查会话 Cookie 是否缺少 HttpOnly、Secure、SameSite 属性。", Run: checkSecurityCookies})
	Register(Check{ID: "waf_detect", Name: "WAF / 防护设备识别", Category: "防护识别", Severity: "info",
		Description: "根据响应头与 Cookie 识别 WAF、CDN 或安全防护设备。", Run: checkWAF})
	Register(Check{ID: "sensitive_files", Name: "敏感文件暴露", Category: "信息泄露", Severity: "medium",
		Description: "探测 SVN、npm/composer 清单、Dockerfile、CI 配置、云凭据等敏感文件。", Run: checkSensitiveFiles})
	Register(Check{ID: "reflected_xss", Name: "反射型 XSS", Category: "注入漏洞", Severity: "medium", Active: true,
		Description: "对 URL 参数注入无害标记，检测响应中的未编码反射。", Run: checkReflectedXSS})
	Register(Check{ID: "sqli_error", Name: "报错型 SQL 注入", Category: "注入漏洞", Severity: "high", Active: true,
		Description: "对 URL 参数追加单引号，基于数据库报错特征判断疑似 SQL 注入。", Run: checkSQLiError})
	Register(Check{ID: "path_traversal", Name: "路径穿越 / 任意文件读取", Category: "文件读取", Severity: "high", Active: true,
		Description: "对文件类参数尝试读取 /etc/passwd 与 win.ini（只读、无破坏）。", Run: checkPathTraversal})
	Register(Check{ID: "open_redirect", Name: "开放重定向", Category: "配置缺陷", Severity: "medium", Active: true,
		Description: "检测 redirect/url/next 等参数是否允许跳转到任意外部域名。", Run: checkOpenRedirect})
}

var (
	sessionCookieRe = regexp.MustCompile(`(?i)(session|sess|token|auth|jwt|sid|remember|ticket)`)
	sqlErrorSigs    = []string{
		"you have an error in your sql syntax",
		"warning: mysql",
		"unclosed quotation mark after the character string",
		"quoted string not properly terminated",
		"pg_query()",
		"postgresql query failed",
		"ora-01756",
		"ora-00933",
		"microsoft ole db provider for sql server",
		"sqlstate[",
		"syntax error at or near",
		"sqlite error",
		"mysql_fetch",
		"mysqli_sql_exception",
	}
	traversalParamRe = regexp.MustCompile(`(?i)^(file|filename|path|page|template|download|doc|document|url|img|image|include|load|read|src|attachment|folder)$`)
	redirectParamRe  = regexp.MustCompile(`(?i)^(redirect|redirect_uri|redirecturl|url|next|return|returnurl|return_url|to|continue|target|dest|destination)$`)
	sensitiveFiles   = []struct {
		path    string
		label   string
		markers []string
	}{
		{"/.svn/entries", "SVN 元数据", []string{"dir\n", "12\n"}},
		{"/.hg/requires", "Mercurial 元数据", []string{"revlog", "dotencode"}},
		{"/package.json", "npm 清单", []string{`"name"`, `"version"`}},
		{"/composer.json", "Composer 清单", []string{`"require"`, `"name"`}},
		{"/yarn.lock", "Yarn 锁文件", []string{"yarn lockfile", "resolved"}},
		{"/requirements.txt", "Python 依赖清单", []string{"=="}},
		{"/Dockerfile", "Dockerfile", []string{"FROM ", "RUN "}},
		{"/docker-compose.yml", "Docker Compose 配置", []string{"services:", "image:"}},
		{"/WEB-INF/web.xml", "Java Web 配置", []string{"<web-app", "<servlet"}},
		{"/META-INF/MANIFEST.MF", "Java Manifest", []string{"Manifest-Version"}},
		{"/appsettings.json", ".NET 配置", []string{`"ConnectionStrings"`, `"Logging"`}},
		{"/.bash_history", "Bash 历史", []string{"cd ", "sudo ", "ls -"}},
		{"/.aws/credentials", "AWS 凭据文件", []string{"[default]", "aws_access_key_id"}},
		{"/config.js", "前端配置文件", []string{"apiKey", "baseURL", "endpoint"}},
	}
)

func queryURLs(c *CheckContext, limit int) []string {
	if limit <= 0 || limit > 20 {
		limit = 10
	}
	seen := map[string]bool{}
	out := []string{}
	add := func(raw string) {
		if raw == "" || seen[raw] || len(out) >= limit {
			return
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || u.RawQuery == "" {
			return
		}
		seen[raw] = true
		out = append(out, raw)
	}
	add(c.BaseURL)
	for _, u := range c.ExtraURLs {
		add(u)
	}
	return out
}

func paramKeys(raw string, limit int) []string {
	u, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	keys := make([]string, 0, len(u.Query()))
	for k := range u.Query() {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > limit {
		keys = keys[:limit]
	}
	return keys
}

func withParam(raw, key, value string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}

func snippetAround(body, needle string, size int) string {
	idx := strings.Index(body, needle)
	if idx < 0 {
		return truncate(body, size)
	}
	start := idx - size
	if start < 0 {
		start = 0
	}
	end := idx + len(needle) + size
	if end > len(body) {
		end = len(body)
	}
	return body[start:end]
}

func checkSecurityCookies(c *CheckContext) []*model.Finding {
	resp, err := c.Fetch.Get(c.Ctx, c.BaseURL)
	if err != nil {
		return nil
	}
	cookies := resp.Headers.Values("Set-Cookie")
	if len(cookies) == 0 {
		return nil
	}
	isHTTPS := strings.HasPrefix(strings.ToLower(c.BaseURL), "https://")
	var problems []string
	for _, raw := range cookies {
		name := raw
		if idx := strings.Index(raw, "="); idx > 0 {
			name = raw[:idx]
		}
		if !sessionCookieRe.MatchString(name) {
			continue
		}
		lower := strings.ToLower(raw)
		var missing []string
		if !strings.Contains(lower, "httponly") {
			missing = append(missing, "HttpOnly")
		}
		if isHTTPS && !strings.Contains(lower, "secure") {
			missing = append(missing, "Secure")
		}
		if !strings.Contains(lower, "samesite") {
			missing = append(missing, "SameSite")
		}
		if len(missing) > 0 {
			problems = append(problems, name+" 缺少 "+strings.Join(missing, "/"))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return []*model.Finding{c.Finding("security_cookies", "会话 Cookie 安全属性缺失", "low", "配置缺陷", c.BaseURL,
		"会话 Cookie 未设置完整的安全属性，可能增加 XSS 窃取、CSRF 与明文传输风险。",
		strings.Join(problems, "\n"),
		"为会话 Cookie 设置 HttpOnly、Secure 与 SameSite=Lax/Strict，并启用 HTTPS。",
		"结合 XSS 或中间人场景评估会话窃取风险；该问题通常为加固项。", 3.1)}
}

func checkWAF(c *CheckContext) []*model.Finding {
	resp, err := c.Fetch.Get(c.Ctx, c.BaseURL)
	if err != nil {
		return nil
	}
	headers := strings.ToLower(HeaderBlock(resp.Headers))
	body := strings.ToLower(string(resp.Body))
	cookies := strings.ToLower(strings.Join(resp.Headers.Values("Set-Cookie"), ";"))
	all := headers + "\n" + body + "\n" + cookies
	signatures := []struct {
		name string
		hits []string
	}{
		{"Cloudflare", []string{"cf-ray", "__cf_bm", "cloudflare"}},
		{"Akamai", []string{"akamai", "x-akamai"}},
		{"Imperva", []string{"incap_ses", "visid_incap", "imperva"}},
		{"F5 BIG-IP", []string{"bigipserver", "x-wa-info", "big-ip"}},
		{"ModSecurity", []string{"mod_security", "modsecurity"}},
		{"安全狗 SafeDog", []string{"safedog"}},
		{"宝塔 WAF", []string{"btwaf"}},
		{"长亭雷池", []string{"chaitin", "safeline"}},
		{"阿里云盾", []string{"aliyun_waf", "yundun"}},
		{"腾讯云 WAF", []string{"tencent-waf", "tsec"}},
	}
	matched := []string{}
	for _, sig := range signatures {
		for _, hit := range sig.hits {
			if strings.Contains(all, hit) {
				matched = append(matched, sig.name)
				break
			}
		}
	}
	if len(matched) == 0 {
		return nil
	}
	return []*model.Finding{c.Finding("waf_detect", "WAF / 防护设备识别", "info", "防护识别", c.BaseURL,
		"目标疑似部署了 Web 防护设备，后续测试需注意速率、编码与拦截策略。",
		"匹配特征："+strings.Join(uniqueStrings(matched), "、"),
		"无需修复；这是防护能力的体现。",
		"降低扫描速率、使用合法编码与分块传输，优先验证业务逻辑与授权缺陷，避免触发 WAF。", 0)}
}

func checkSensitiveFiles(c *CheckContext) []*model.Finding {
	base := BaseURL(c.BaseURL)
	out := []*model.Finding{}
	for _, item := range sensitiveFiles {
		if c.Ctx.Err() != nil {
			break
		}
		u := JoinPath(base, item.path)
		resp, err := c.Fetch.Get(c.Ctx, u)
		if err != nil || resp.Status != 200 || len(resp.Body) == 0 {
			continue
		}
		body := string(resp.Body)
		lower := strings.ToLower(body)
		contentType := strings.ToLower(resp.Headers.Get("Content-Type"))
		if strings.Contains(contentType, "text/html") || strings.Contains(lower, "<html") {
			continue
		}
		matched := false
		for _, marker := range item.markers {
			if strings.Contains(body, marker) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		out = append(out, c.Finding("sensitive_files", "敏感文件暴露: "+item.path, "medium", "信息泄露", u,
			"目标暴露"+item.label+"，可能泄露依赖版本、构建配置、源码路径或云凭据。",
			ResponseSummary(resp),
			"禁止 Web 根目录存放构建与版本控制文件，发布时使用白名单打包。",
			"提取依赖与版本信息匹配历史 CVE；检查配置中的密钥、内网地址与调试开关。", 5.3))
	}
	return out
}

func checkReflectedXSS(c *CheckContext) []*model.Finding {
	marker := fmt.Sprintf("%d", time.Now().UnixNano())
	payload := `"><anqiong` + marker + `>`
	out := []*model.Finding{}
	for _, target := range queryURLs(c, 8) {
		if c.Ctx.Err() != nil {
			break
		}
		baseResp, err := c.Fetch.Get(c.Ctx, target)
		if err != nil {
			continue
		}
		baseBody := string(baseResp.Body)
		for _, key := range paramKeys(target, 4) {
			mutated := withParam(target, key, payload)
			if mutated == "" {
				continue
			}
			resp, err := c.Fetch.Get(c.Ctx, mutated)
			if err != nil {
				continue
			}
			body := string(resp.Body)
			contentType := strings.ToLower(resp.Headers.Get("Content-Type"))
			if strings.Contains(contentType, "application/json") || strings.Contains(contentType, "text/plain") {
				continue
			}
			if strings.Contains(body, payload) && !strings.Contains(baseBody, payload) {
				out = append(out, c.Finding("reflected_xss", "反射型 XSS: 参数 "+key, "medium", "注入漏洞", mutated,
					"参数值被原样反射到 HTML 响应中，未做 HTML 编码，攻击者可构造脚本链接诱导受害者执行。",
					fmt.Sprintf("参数: %s\nPayload: %s\n响应片段:\n%s", key, payload, snippetAround(body, payload, 160)),
					"对所有输出到 HTML 的输入进行上下文相关编码，并部署 CSP。",
					"使用 \"><script>alert(1)</script> 在浏览器中人工复核；评估 Cookie HttpOnly 与 CSP 的实际防护。", 6.1))
				break
			}
		}
	}
	return out
}

func checkSQLiError(c *CheckContext) []*model.Finding {
	out := []*model.Finding{}
	for _, target := range queryURLs(c, 8) {
		if c.Ctx.Err() != nil {
			break
		}
		baseResp, err := c.Fetch.Get(c.Ctx, target)
		if err != nil {
			continue
		}
		baseBody := strings.ToLower(string(baseResp.Body))
		for _, key := range paramKeys(target, 4) {
			mutated := withParam(target, key, "1'")
			if mutated == "" {
				continue
			}
			resp, err := c.Fetch.Get(c.Ctx, mutated)
			if err != nil {
				continue
			}
			body := strings.ToLower(string(resp.Body))
			hit := ""
			for _, sig := range sqlErrorSigs {
				if strings.Contains(body, sig) && !strings.Contains(baseBody, sig) {
					hit = sig
					break
				}
			}
			if hit == "" {
				continue
			}
			out = append(out, c.Finding("sqli_error", "报错型 SQL 注入（疑似）: 参数 "+key, "high", "注入漏洞", mutated,
				"参数追加单引号后触发了数据库错误特征，目标可能存在 SQL 注入。该结论为自动判定，需人工复核。",
				fmt.Sprintf("参数: %s\n错误特征: %s\n响应片段:\n%s", key, hit, snippetAround(string(resp.Body), hit, 180)),
				"使用参数化查询/预编译语句，统一错误页面，关闭生产环境数据库报错。",
				"使用 sqlmap -u \"<URL>\" --batch --level 2 验证；确认注入类型后评估数据读取范围，禁止破坏性操作。", 8.1))
			break
		}
	}
	return out
}

func checkPathTraversal(c *CheckContext) []*model.Finding {
	payloads := []string{"../../../../etc/passwd", `..\..\..\..\windows\win.ini`, "....//....//....//etc/passwd"}
	markers := []string{"root:x:0:0", "[extensions]", "[fonts]"}
	out := []*model.Finding{}
	for _, target := range queryURLs(c, 6) {
		if c.Ctx.Err() != nil {
			break
		}
		for _, key := range paramKeys(target, 4) {
			if !traversalParamRe.MatchString(key) {
				continue
			}
			for _, payload := range payloads {
				mutated := withParam(target, key, payload)
				if mutated == "" {
					continue
				}
				resp, err := c.Fetch.Get(c.Ctx, mutated)
				if err != nil {
					continue
				}
				body := string(resp.Body)
				hit := ""
				for _, marker := range markers {
					if strings.Contains(body, marker) {
						hit = marker
						break
					}
				}
				if hit == "" {
					continue
				}
				out = append(out, c.Finding("path_traversal", "路径穿越 / 任意文件读取: 参数 "+key, "high", "文件读取", mutated,
					"文件类参数可被路径穿越序列控制，读取服务器本地文件。",
					fmt.Sprintf("参数: %s\nPayload: %s\n命中特征: %s\n响应片段:\n%s", key, payload, hit, snippetAround(body, hit, 180)),
					"对文件路径参数使用白名单与规范化校验，禁止拼接用户输入，文件访问限制在固定目录。",
					"确认读取范围，评估是否可读取配置、密钥与源码；禁止读取或外传真实业务数据。", 7.5))
				break
			}
		}
	}
	return out
}

func checkOpenRedirect(c *CheckContext) []*model.Finding {
	payload := "https://anqiong.invalid/open-redirect"
	out := []*model.Finding{}
	for _, target := range queryURLs(c, 5) {
		if c.Ctx.Err() != nil {
			break
		}
		for _, key := range paramKeys(target, 4) {
			if !redirectParamRe.MatchString(key) {
				continue
			}
			mutated := withParam(target, key, payload)
			if mutated == "" {
				continue
			}
			resp, err := c.Fetch.GetNoRedirect(c.Ctx, mutated)
			if err != nil {
				continue
			}
			if resp.Status < 300 || resp.Status >= 400 {
				continue
			}
			location := resp.Headers.Get("Location")
			if !strings.Contains(location, "anqiong.invalid") {
				continue
			}
			out = append(out, c.Finding("open_redirect", "开放重定向: 参数 "+key, "medium", "配置缺陷", mutated,
				"跳转参数允许被控制为任意外部域名，可用于钓鱼与 OAuth Token 窃取。",
				fmt.Sprintf("参数: %s\nPayload: %s\nHTTP %d\nLocation: %s", key, payload, resp.Status, location),
				"对跳转目标使用固定白名单或仅允许相对路径。",
				"结合登录/OAuth 流程评估 Token 窃取与钓鱼风险。", 4.3))
			break
		}
	}
	return out
}

func uniqueStrings(items []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, item := range items {
		if !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	return out
}
