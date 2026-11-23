package scan

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"anqiong/internal/model"
)

func init() {
	Register(Check{ID: "security_headers", Name: "安全响应头缺失", Category: "配置缺陷", Severity: "low",
		Description: "检查 CSP、HSTS、X-Frame-Options 等浏览器安全响应头。", Run: checkSecurityHeaders})
	Register(Check{ID: "cors", Name: "CORS 配置缺陷", Category: "配置缺陷", Severity: "medium",
		Description: "检测跨域策略是否允许任意来源携带凭据访问。", Run: checkCORS})
	Register(Check{ID: "graphql", Name: "GraphQL 接口暴露", Category: "未授权访问", Severity: "medium",
		Description: "检测 GraphQL introspection 是否开放，可能泄露完整 Schema。", Run: checkGraphQL})
	Register(Check{ID: "weak_basic", Name: "Basic 认证弱口令", Category: "弱口令", Severity: "critical", Active: true,
		Description: "对 HTTP Basic 认证尝试少量常见弱口令。", Run: checkWeakBasic})
	Register(Check{ID: "weak_form_login", Name: "后台表单弱口令", Category: "弱口令", Severity: "high", Active: true,
		Description: "对识别出的登录表单尝试少量常见弱口令，结果需人工复核。", Run: checkWeakFormLogin})
	Register(Check{ID: "shiro", Name: "Shiro 框架识别", Category: "组件识别", Severity: "low",
		Description: "通过 rememberMe Cookie 识别 Apache Shiro，提示后续反序列化风险。", Run: checkShiro})
	Register(Check{ID: "thinkphp", Name: "ThinkPHP 指纹", Category: "组件识别", Severity: "low",
		Description: "识别 ThinkPHP 框架，提示历史 RCE 风险。", Run: checkThinkPHP})
	Register(Check{ID: "admin_panel", Name: "管理入口暴露", Category: "攻击面", Severity: "low",
		Description: "探测后台、中间件控制台与管理登录入口。", Run: checkAdminPanels})
	Register(Check{ID: "tls_issue", Name: "TLS 证书问题", Category: "配置缺陷", Severity: "low",
		Description: "检测自签名或已过期证书。", Run: checkTLS})
}

var (
	passwordInputRe = regexp.MustCompile(`(?i)<input[^>]+type=["']?password`)
	formActionRe    = regexp.MustCompile(`(?is)<form[^>]+action=["']([^"']*)["']`)
	hiddenInputRe   = regexp.MustCompile(`(?is)<input[^>]+type=["']hidden["'][^>]*>`)
	nameAttrRe      = regexp.MustCompile(`(?i)name=["']([^"']+)["']`)
	valueAttrRe     = regexp.MustCompile(`(?i)value=["']([^"']*)["']`)
)

func checkSecurityHeaders(c *CheckContext) []*model.Finding {
	resp, err := c.Fetch.Get(c.Ctx, c.BaseURL)
	if err != nil || resp.Status >= 500 {
		return nil
	}
	missing := []string{}
	checks := []struct{ header, label string }{
		{"Content-Security-Policy", "CSP"},
		{"X-Content-Type-Options", "X-Content-Type-Options"},
		{"X-Frame-Options", "X-Frame-Options"},
		{"Referrer-Policy", "Referrer-Policy"},
		{"Permissions-Policy", "Permissions-Policy"},
	}
	for _, h := range checks {
		if resp.Headers.Get(h.header) == "" {
			missing = append(missing, h.label)
		}
	}
	if c.BaseURL != "" && strings.HasPrefix(strings.ToLower(c.BaseURL), "https://") && resp.Headers.Get("Strict-Transport-Security") == "" {
		missing = append(missing, "HSTS")
	}
	if len(missing) < 3 {
		return nil
	}
	return []*model.Finding{c.Finding("security_headers", "浏览器安全响应头缺失", "low", "配置缺陷", c.BaseURL,
		"响应缺少多项安全头，可能增加点击劫持、XSS、MIME 嗅探与会话降级风险。",
		"缺失："+strings.Join(missing, "、"),
		"在反向代理或应用层统一添加 CSP、X-Frame-Options、X-Content-Type-Options、Referrer-Policy 与 HSTS。",
		"该问题通常为加固项；结合反射型 XSS 或点击劫持场景评估实际影响。", 3.1)}
}

func checkCORS(c *CheckContext) []*model.Finding {
	origin := "https://anqiong-probe.invalid"
	resp, err := c.Fetch.GetWithHeaders(c.Ctx, c.BaseURL, map[string]string{"Origin": origin})
	if err != nil {
		return nil
	}
	acao := resp.Headers.Get("Access-Control-Allow-Origin")
	acac := strings.EqualFold(resp.Headers.Get("Access-Control-Allow-Credentials"), "true")
	if acao == "" {
		return nil
	}
	sev := ""
	desc := ""
	if (acao == origin || acao == "*") && acac {
		sev = "high"
		desc = "服务端对任意来源返回 Access-Control-Allow-Origin 且允许携带凭据，攻击者可跨域读取已登录用户的敏感数据。"
	} else if acao == origin {
		sev = "medium"
		desc = "服务端反射任意 Origin，跨域资源共享策略过宽。"
	} else if acao == "*" {
		sev = "low"
		desc = "服务端允许任意来源读取公开资源，若接口含敏感数据则存在风险。"
	} else {
		return nil
	}
	return []*model.Finding{c.Finding("cors", "CORS 跨域策略配置不当", sev, "配置缺陷", c.BaseURL,
		desc,
		fmt.Sprintf("Origin: %s\nAccess-Control-Allow-Origin: %s\nAccess-Control-Allow-Credentials: %s", origin, acao, resp.Headers.Get("Access-Control-Allow-Credentials")),
		"使用固定白名单校验 Origin，禁止将任意 Origin 反射到响应头；携带凭据时不得使用通配符。",
		"构造恶意页面读取接口响应；结合已登录会话测试账户信息、Token 与业务数据泄露。", 6.5)}
}

func checkGraphQL(c *CheckContext) []*model.Finding {
	base := BaseURL(c.BaseURL)
	for _, path := range []string{"/graphql", "/graphiql", "/api/graphql", "/v1/graphql"} {
		u := JoinPath(base, path)
		resp, err := c.Fetch.PostJSON(c.Ctx, u, `{"query":"query{__schema{queryType{name}}}"}`)
		if err != nil || resp.Status != 200 {
			continue
		}
		body := string(resp.Body)
		if !strings.Contains(body, "__schema") && !strings.Contains(body, "queryType") {
			continue
		}
		return []*model.Finding{c.Finding("graphql", "GraphQL introspection 开放", "medium", "未授权访问", u,
			"GraphQL 接口开放 introspection，可获取完整 Schema、类型与字段，为接口攻击提供地图。",
			ResponseSummary(resp),
			"生产环境关闭 introspection，并对 GraphQL 端点实施鉴权、查询深度与复杂度限制。",
			"导出 Schema 后枚举查询与变更接口，测试未授权字段读取、IDOR 与批量查询。", 5.3)}
	}
	return nil
}

func checkWeakBasic(c *CheckContext) []*model.Finding {
	base := BaseURL(c.BaseURL)
	probeURLs := []string{base, JoinPath(base, "/admin/")}
	creds := [][2]string{{"admin", "admin"}, {"admin", "123456"}, {"admin", "password"}, {"admin", "admin123"}, {"test", "test"}}
	for _, target := range probeURLs {
		resp, err := c.Fetch.Get(c.Ctx, target)
		if err != nil || resp.Status != http.StatusUnauthorized {
			continue
		}
		if !strings.Contains(strings.ToLower(resp.Headers.Get("WWW-Authenticate")), "basic") {
			continue
		}
		for _, cred := range creds {
			if c.Ctx.Err() != nil {
				return nil
			}
			auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(cred[0]+":"+cred[1]))
			r, err := c.Fetch.GetWithHeaders(c.Ctx, target, map[string]string{"Authorization": auth})
			if err != nil {
				continue
			}
			if r.Status == http.StatusUnauthorized || r.Status == http.StatusForbidden {
				continue
			}
			evidence := fmt.Sprintf("目标: %s\n认证方式: HTTP Basic\n命中凭据: %s / %s\n响应状态: %d\n\n%s",
				target, cred[0], cred[1], r.Status, ResponseSummary(r))
			return []*model.Finding{c.Finding("weak_basic", "HTTP Basic 认证弱口令", "critical", "弱口令", target,
				"管理入口使用 HTTP Basic 认证且存在常见弱口令，攻击者可直接获得后台访问权限。",
				evidence,
				"立即修改口令，启用多因素认证，避免在公网暴露管理入口。",
				"登录后寻找文件上传、模板编辑、数据导出等能力，尝试获取服务器权限并横向。", 9.1)}
		}
	}
	return nil
}

func checkWeakFormLogin(c *CheckContext) []*model.Finding {
	resp, err := c.Fetch.Get(c.Ctx, c.BaseURL)
	if err != nil || resp.Status != 200 {
		return nil
	}
	body := string(resp.Body)
	if !passwordInputRe.MatchString(body) {
		return nil
	}
	hidden := map[string]string{}
	for _, tag := range hiddenInputRe.FindAllString(body, -1) {
		name := attr(nameAttrRe, tag)
		if name != "" {
			hidden[name] = attr(valueAttrRe, tag)
		}
	}
	userField, passField := detectLoginFields(body)
	if passField == "" {
		return nil
	}
	creds := [][2]string{{"admin", "admin"}, {"admin", "123456"}, {"admin", "password"}, {"test", "test"}}
	baseLen := len(resp.Body)
	loginURL := c.BaseURL
	if m := formActionRe.FindStringSubmatch(body); len(m) > 1 {
		if base, err := url.Parse(c.BaseURL); err == nil {
			if ref, err := url.Parse(m[1]); err == nil {
				loginURL = base.ResolveReference(ref).String()
			}
		}
	}
	for _, cred := range creds {
		if c.Ctx.Err() != nil {
			return nil
		}
		form := url.Values{}
		for k, v := range hidden {
			form.Set(k, v)
		}
		form.Set(userField, cred[0])
		form.Set(passField, cred[1])
		if !hasField(form, "submit") {
			form.Set("submit", "登录")
		}
		r, err := c.Fetch.PostForm(c.Ctx, loginURL, form, map[string]string{"Referer": c.BaseURL})
		if err != nil {
			continue
		}
		lower := strings.ToLower(string(r.Body))
		loggedIn := strings.Contains(lower, "logout") || strings.Contains(lower, "退出登录") ||
			strings.Contains(lower, "dashboard") || strings.Contains(lower, "控制台")
		redirected := r.URL != loginURL && !strings.Contains(strings.ToLower(r.URL), "login") && !strings.Contains(strings.ToLower(r.URL), "error")
		if !loggedIn && !(redirected && r.Status == 200 && len(r.Body) != baseLen) {
			continue
		}
		evidence := fmt.Sprintf("登录地址: %s\n字段: %s / %s\n命中凭据: %s / %s\n最终地址: %s\n响应状态: %d\n\n%s",
			c.BaseURL, userField, passField, cred[0], cred[1], r.URL, r.Status, truncate(string(r.Body), 1200))
		return []*model.Finding{c.Finding("weak_form_login", "后台登录弱口令（疑似）", "high", "弱口令", c.BaseURL,
			"登录表单存在常见弱口令，成功后可能获得后台管理权限。该结果基于响应特征判定，需人工复核。",
			evidence,
			"强制复杂口令与登录失败锁定，启用多因素认证与验证码，限制管理后台访问来源。",
			"登录后台后枚举上传点、富文本编辑、模板/插件安装与数据库备份功能，尝试获取 webshell 或敏感数据。", 8.1)}
	}
	return nil
}

func attr(re *regexp.Regexp, tag string) string {
	m := re.FindStringSubmatch(tag)
	if len(m) > 1 {
		return m[1]
	}
	return ""
}

func detectLoginFields(body string) (string, string) {
	lower := strings.ToLower(body)
	userField := ""
	for _, candidate := range []string{"username", "user", "uname", "account", "email", "loginname", "name"} {
		if strings.Contains(lower, "name=\""+candidate+"\"") || strings.Contains(lower, "name='"+candidate+"'") {
			userField = candidate
			break
		}
	}
	if userField == "" {
		userField = "username"
	}
	passField := ""
	for _, candidate := range []string{"password", "passwd", "pwd", "pass"} {
		if strings.Contains(lower, "name=\""+candidate+"\"") || strings.Contains(lower, "name='"+candidate+"'") {
			passField = candidate
			break
		}
	}
	return userField, passField
}

func hasField(v url.Values, key string) bool {
	_, ok := v[key]
	return ok
}

func checkShiro(c *CheckContext) []*model.Finding {
	resp, err := c.Fetch.Get(c.Ctx, c.BaseURL)
	if err != nil {
		return nil
	}
	cookies := strings.Join(resp.Headers.Values("Set-Cookie"), ";")
	if !strings.Contains(cookies, "rememberMe=") {
		return nil
	}
	return []*model.Finding{c.Finding("shiro", "Apache Shiro 框架识别", "low", "组件识别", c.BaseURL,
		"目标使用 Apache Shiro，且 rememberMe Cookie 可被服务端处理。历史版本存在 rememberMe 反序列化 RCE。",
		"Set-Cookie 包含 rememberMe=deleteMe，可作为 Shiro 指纹。",
		"升级 Shiro 至最新版本，禁用不必要的 rememberMe，配置硬编码密钥并使用白名单反序列化。",
		"在授权范围内确认 Shiro 版本与默认密钥，谨慎验证 rememberMe 反序列化风险，禁止使用破坏性 payload。", 3.0)}
}

func checkThinkPHP(c *CheckContext) []*model.Finding {
	resp, err := c.Fetch.Get(c.Ctx, c.BaseURL)
	if err != nil {
		return nil
	}
	body := string(resp.Body)
	if !strings.Contains(strings.ToLower(body), "thinkphp") && !strings.Contains(strings.ToLower(resp.Headers.Get("X-Powered-By")), "thinkphp") {
		return nil
	}
	return []*model.Finding{c.Finding("thinkphp", "ThinkPHP 框架识别", "low", "组件识别", c.BaseURL,
		"目标使用 ThinkPHP 框架，历史版本存在 invokefunction 远程代码执行漏洞。",
		ResponseSummary(resp),
		"升级至官方安全版本，关闭调试模式，限制 app_debug 与路由调试入口。",
		"确认版本后谨慎测试 TP5 invokefunction 与多语言本地包含风险，所有验证命令使用无破坏性回显。", 3.0)}
}

func checkAdminPanels(c *CheckContext) []*model.Finding {
	base := BaseURL(c.BaseURL)
	paths := []string{"/admin/", "/manager/html", "/wp-admin/", "/console", "/jenkins/", "/login"}
	out := []*model.Finding{}
	for _, p := range paths {
		u := JoinPath(base, p)
		resp, err := c.Fetch.Get(c.Ctx, u)
		if err != nil {
			continue
		}
		if resp.Status != 200 && resp.Status != 401 && resp.Status != 403 {
			continue
		}
		body := string(resp.Body)
		title := ""
		if m := titleRe.FindStringSubmatch(body); len(m) > 1 {
			title = strings.TrimSpace(stripTags(m[1]))
		}
		lower := strings.ToLower(title + " " + body[:minInt(len(body), 500)])
		if !strings.Contains(lower, "admin") && !strings.Contains(lower, "管理") && !strings.Contains(lower, "login") &&
			!strings.Contains(lower, "console") && !strings.Contains(lower, "dashboard") && !strings.Contains(lower, "manager") {
			continue
		}
		out = append(out, c.Finding("admin_panel", "管理入口暴露: "+p, "low", "攻击面", u,
			"发现可访问的管理/登录入口，为口令爆破与后台漏洞利用提供目标。",
			fmt.Sprintf("HTTP %d\n标题: %s", resp.Status, title),
			"限制管理入口访问来源，启用强认证与登录审计。",
			"优先尝试弱口令与默认口令；登录后寻找上传、模板编辑、数据导出与命令执行功能。", 3.7))
	}
	return out
}

func checkTLS(c *CheckContext) []*model.Finding {
	if !strings.HasPrefix(strings.ToLower(c.BaseURL), "https://") {
		return nil
	}
	resp, err := c.Fetch.Get(c.Ctx, c.BaseURL)
	if err != nil || resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
		return nil
	}
	cert := resp.TLS.PeerCertificates[0]
	if time.Now().After(cert.NotAfter) {
		return []*model.Finding{c.Finding("tls_issue", "TLS 证书已过期", "medium", "配置缺陷", c.BaseURL,
			"HTTPS 证书已过期，用户浏览器会显示安全警告，且可能被中间人利用。",
			fmt.Sprintf("Subject: %s\nIssuer: %s\nNotAfter: %s", cert.Subject.String(), cert.Issuer.String(), cert.NotAfter.Format(time.RFC3339)),
			"及时续期并自动化证书管理。",
			"评估中间人风险；证书过期本身通常不直接导致入侵。", 4.0)}
	}
	if cert.Issuer.String() == cert.Subject.String() {
		return []*model.Finding{c.Finding("tls_issue", "TLS 使用自签名证书", "low", "配置缺陷", c.BaseURL,
			"HTTPS 使用自签名证书，无法验证服务器身份。",
			fmt.Sprintf("Subject: %s\nIssuer: %s\nNotAfter: %s", cert.Subject.String(), cert.Issuer.String(), cert.NotAfter.Format(time.RFC3339)),
			"使用受信任 CA 签发的证书。",
			"结合内网中间人场景评估影响。", 3.0)}
	}
	return nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
