package scan

import (
	"fmt"
	"regexp"
	"strings"

	"anqiong/internal/model"
)

func init() {
	Register(Check{ID: "git_exposure", Name: "Git 源码泄露", Category: "信息泄露", Severity: "high",
		Description: "检测 .git 目录是否可公开访问，攻击者可还原完整源码与历史凭据。", Run: checkGitExposure})
	Register(Check{ID: "env_exposure", Name: "环境变量泄露", Category: "信息泄露", Severity: "high",
		Description: "检测 .env 配置文件泄露，其中通常包含数据库、云服务与第三方密钥。", Run: checkEnvExposure})
	Register(Check{ID: "backup_files", Name: "备份/源码文件暴露", Category: "信息泄露", Severity: "high",
		Description: "探测常见备份包、数据库导出与源码压缩包。", Run: checkBackupFiles})
	Register(Check{ID: "dir_listing", Name: "目录浏览", Category: "信息泄露", Severity: "medium",
		Description: "检测 Web 服务器目录索引是否开启。", Run: checkDirListing})
	Register(Check{ID: "actuator", Name: "Spring Actuator 暴露", Category: "未授权访问", Severity: "high",
		Description: "检测 Spring Boot Actuator 端点，env/heapdump 可导致凭据与内存数据泄露。", Run: checkActuator})
	Register(Check{ID: "swagger", Name: "API 文档暴露", Category: "信息泄露", Severity: "medium",
		Description: "检测 Swagger/OpenAPI 接口文档，为后续接口测试提供攻击面。", Run: checkSwagger})
	Register(Check{ID: "phpinfo", Name: "phpinfo 泄露", Category: "信息泄露", Severity: "medium",
		Description: "检测 phpinfo 页面，泄露绝对路径、扩展与配置信息。", Run: checkPHPInfo})
	Register(Check{ID: "server_status", Name: "Apache 状态页泄露", Category: "信息泄露", Severity: "medium",
		Description: "检测 server-status/server-info，泄露请求与服务器配置。", Run: checkServerStatus})
	Register(Check{ID: "druid", Name: "Druid 监控台暴露", Category: "未授权访问", Severity: "medium",
		Description: "检测 Druid 监控面板，可能泄露 SQL、Session 与 URI 信息。", Run: checkDruid})
	Register(Check{ID: "pprof", Name: "Go pprof 调试端点暴露", Category: "未授权访问", Severity: "medium",
		Description: "检测 /debug/pprof 与 /debug/vars 调试端点。", Run: checkPprof})
	Register(Check{ID: "docker_api", Name: "Docker API 未授权", Category: "未授权访问", Severity: "critical",
		Description: "检测开放的 Docker Engine API，可直接控制宿主机容器。", Run: checkDockerAPI})
	Register(Check{ID: "elasticsearch", Name: "Elasticsearch 未授权", Category: "未授权访问", Severity: "high",
		Description: "检测未开启认证的 Elasticsearch 集群。", Run: checkElasticsearch})
}

var envLine = regexp.MustCompile(`(?m)^\s*[A-Za-z_][A-Za-z0-9_]{2,}\s*=\s*.+$`)

func checkGitExposure(c *CheckContext) []*model.Finding {
	base := BaseURL(c.BaseURL)
	type target struct {
		path string
		sev  string
	}
	found := []*model.Finding{}
	for _, t := range []target{{"/.git/config", "high"}, {"/.git/HEAD", "medium"}} {
		url := JoinPath(base, t.path)
		resp, err := c.Fetch.Get(c.Ctx, url)
		if err != nil || resp.Status != 200 {
			continue
		}
		body := string(resp.Body)
		ok := (t.path == "/.git/config" && strings.Contains(body, "[core]") && strings.Contains(strings.ToLower(body), "repositoryformatversion")) ||
			(t.path == "/.git/HEAD" && strings.HasPrefix(strings.TrimSpace(body), "ref: refs/"))
		if !ok {
			continue
		}
		found = append(found, c.Finding("git_exposure", "Git 源码仓库泄露", t.sev, "信息泄露", url,
			"目标暴露 .git 目录，攻击者可还原完整源代码、提交历史与硬编码凭据，是渗透测试中价值极高的入口。",
			ResponseSummary(resp),
			"在生产环境禁用 .git 目录访问，发布包中移除版本库文件，并轮换历史提交中出现过的全部密钥。",
			"使用 git-dumper 还原仓库，检索 config/database/云密钥；从历史提交中寻找已删除的凭据与内网地址。", 7.5))
	}
	return found
}

func checkEnvExposure(c *CheckContext) []*model.Finding {
	base := BaseURL(c.BaseURL)
	for _, path := range []string{"/.env", "/.env.local", "/.env.production", "/.env.bak"} {
		url := JoinPath(base, path)
		resp, err := c.Fetch.Get(c.Ctx, url)
		if err != nil || resp.Status != 200 {
			continue
		}
		body := string(resp.Body)
		matches := envLine.FindAllString(body, -1)
		if len(matches) < 2 {
			continue
		}
		evidence := redactEnvConfig(truncate(body, 2500))
		return []*model.Finding{c.Finding("env_exposure", "环境变量配置文件泄露", "high", "信息泄露", url,
			"目标暴露 .env 配置文件，其中通常包含数据库口令、云平台 AK/SK、邮件与支付密钥。",
			evidence,
			"禁止 Web 根目录存放配置文件，使用环境变量注入并轮换已泄露的全部密钥。",
			"提取数据库连接串尝试直连；提取云 AK/SK 验证权限；使用泄露口令尝试同口令复用与横向。", 8.0)}
	}
	return nil
}

func checkBackupFiles(c *CheckContext) []*model.Finding {
	base := BaseURL(c.BaseURL)
	names := []string{"backup.zip", "www.zip", "web.zip", "site.zip", "html.zip", "wwwroot.zip", "website.zip",
		"backup.tar.gz", "www.tar.gz", "backup.rar", "backup.7z", "db.sql", "backup.sql", "dump.sql", "database.sql",
		"index.php.bak", "config.php.bak", "config.bak", "application.yml.bak", ".www.zip"}
	findings := []*model.Finding{}
	for _, name := range names {
		url := JoinPath(base, "/"+name)
		resp, err := c.Fetch.Get(c.Ctx, url)
		if err != nil || resp.Status != 200 || len(resp.Body) == 0 {
			continue
		}
		body := resp.Body
		ct := strings.ToLower(resp.Headers.Get("Content-Type"))
		sev := "medium"
		kind := "文件"
		switch {
		case len(body) >= 4 && body[0] == 'P' && body[1] == 'K' && body[2] == 3 && body[3] == 4:
			sev, kind = "high", "ZIP 压缩包"
		case len(body) >= 2 && body[0] == 0x1f && body[1] == 0x8b:
			sev, kind = "high", "GZIP 压缩包"
		case len(body) >= 4 && string(body[:4]) == "Rar!":
			sev, kind = "high", "RAR 压缩包"
		case strings.Contains(strings.ToLower(string(truncateBytes(body, 4096))), "create table") ||
			strings.Contains(strings.ToLower(string(truncateBytes(body, 4096))), "-- mysql dump") ||
			strings.Contains(strings.ToLower(string(truncateBytes(body, 4096))), "insert into"):
			sev, kind = "high", "数据库导出"
		case strings.Contains(ct, "text/html") && strings.Contains(strings.ToLower(string(truncateBytes(body, 2048))), "<html"):
			continue
		}
		evidence := fmt.Sprintf("HTTP %d\nContent-Type: %s\nSize: %d bytes\n\n%s", resp.Status, ct, len(body), truncate(string(body), 600))
		findings = append(findings, c.Finding("backup_files", "备份/源码文件暴露: "+name, sev, "信息泄露", url,
			"目标存在可下载的"+kind+"，可能导致源码、数据库或配置泄露。",
			redactSecret(evidence),
			"移除 Web 目录中的备份与导出文件，备份数据存放至独立受控位置并加密。",
			"下载并解包分析，检索数据库配置、硬编码口令、内网资产与 flag；数据库导出可直接提取用户凭据。", 7.0))
	}
	return findings
}

func checkDirListing(c *CheckContext) []*model.Finding {
	url := JoinPath(BaseURL(c.BaseURL), "/")
	resp, err := c.Fetch.Get(c.Ctx, url)
	if err != nil || resp.Status != 200 {
		return nil
	}
	body := strings.ToLower(string(resp.Body))
	if !strings.Contains(body, "index of /") && !strings.Contains(body, "directory listing for") && !strings.Contains(body, "parent directory") {
		return nil
	}
	return []*model.Finding{c.Finding("dir_listing", "目录浏览已开启", "medium", "信息泄露", url,
		"Web 服务器允许目录索引，可枚举目录结构与敏感文件。",
		ResponseSummary(resp),
		"关闭目录索引（如 Nginx autoindex off），删除无必要的静态目录。",
		"遍历目录寻找备份、上传文件、日志与源码，结合路径发现扩大攻击面。", 5.3)}
}

func checkActuator(c *CheckContext) []*model.Finding {
	base := BaseURL(c.BaseURL)
	paths := []struct {
		path string
		sev  string
		mark string
	}{
		{"/actuator/env", "high", "propertySources"},
		{"/actuator/heapdump", "high", ""},
		{"/actuator/configprops", "high", "contexts"},
		{"/actuator/mappings", "medium", "mappings"},
		{"/actuator", "medium", "_links"},
		{"/actuator/beans", "medium", "beans"},
	}
	out := []*model.Finding{}
	for _, p := range paths {
		url := JoinPath(base, p.path)
		resp, err := c.Fetch.Get(c.Ctx, url)
		if err != nil || resp.Status != 200 {
			continue
		}
		body := string(resp.Body)
		if p.path == "/actuator/heapdump" {
			ct := strings.ToLower(resp.Headers.Get("Content-Type"))
			if len(resp.Body) < 1024 || (!strings.Contains(ct, "octet-stream") && !strings.Contains(ct, "java")) {
				continue
			}
		} else if !strings.Contains(body, p.mark) {
			continue
		}
		out = append(out, c.Finding("actuator", "Spring Actuator 端点暴露: "+p.path, p.sev, "未授权访问", url,
			"Actuator 管理端点未授权可访问，env 可能泄露数据库/云密钥，heapdump 可提取内存中的会话与口令。",
			ResponseSummary(resp),
			"生产环境关闭或鉴权 Actuator 端点，设置 management.endpoints.web.exposure.include 最小集合。",
			"读取 /actuator/env 获取配置与密钥；下载 heapdump 后用 MAT/JVisualVM 检索 password/token；结合 /actuator/mappings 枚举接口。", 8.0))
	}
	return out
}

func checkSwagger(c *CheckContext) []*model.Finding {
	base := BaseURL(c.BaseURL)
	paths := []string{"/swagger-ui.html", "/swagger-ui/", "/v2/api-docs", "/v3/api-docs", "/api-docs", "/openapi.json", "/swagger.json"}
	for _, p := range paths {
		url := JoinPath(base, p)
		resp, err := c.Fetch.Get(c.Ctx, url)
		if err != nil || resp.Status != 200 {
			continue
		}
		body := strings.ToLower(string(resp.Body))
		if !strings.Contains(body, "swagger") && !strings.Contains(body, "\"openapi\"") && !strings.Contains(body, "swagger-ui") {
			continue
		}
		return []*model.Finding{c.Finding("swagger", "API 接口文档暴露", "medium", "信息泄露", url,
			"目标暴露 Swagger/OpenAPI 文档，可枚举全部接口、参数与鉴权方式，为接口漏洞测试提供直接入口。",
			ResponseSummary(resp),
			"生产环境关闭接口文档或增加鉴权。",
			"导出接口清单，重点测试未授权接口、越权（IDOR）、批量赋值、文件上传与命令执行参数。", 5.3)}
	}
	return nil
}

func checkPHPInfo(c *CheckContext) []*model.Finding {
	base := BaseURL(c.BaseURL)
	for _, p := range []string{"/phpinfo.php", "/info.php", "/i.php", "/test.php"} {
		url := JoinPath(base, p)
		resp, err := c.Fetch.Get(c.Ctx, url)
		if err != nil || resp.Status != 200 {
			continue
		}
		body := string(resp.Body)
		if !strings.Contains(body, "PHP Version") || !strings.Contains(body, "phpinfo()") {
			continue
		}
		return []*model.Finding{c.Finding("phpinfo", "phpinfo 信息泄露", "medium", "信息泄露", url,
			"phpinfo 页面泄露 PHP 版本、绝对路径、扩展、环境变量与部分配置。",
			ResponseSummary(resp),
			"删除 phpinfo 等调试文件，生产环境关闭 display_errors。",
			"记录绝对路径与 PHP 版本，寻找对应版本 EXP；查看环境变量中的数据库与第三方凭据。", 5.3)}
	}
	return nil
}

func checkServerStatus(c *CheckContext) []*model.Finding {
	base := BaseURL(c.BaseURL)
	for _, p := range []string{"/server-status", "/server-info"} {
		url := JoinPath(base, p)
		resp, err := c.Fetch.Get(c.Ctx, url)
		if err != nil || resp.Status != 200 {
			continue
		}
		body := string(resp.Body)
		if !strings.Contains(body, "Apache Server Status") && !strings.Contains(body, "Apache Server Information") {
			continue
		}
		return []*model.Finding{c.Finding("server_status", "Apache 状态页暴露", "medium", "信息泄露", url,
			"Apache server-status/server-info 可访问，泄露请求 URL、客户端地址、模块与配置。",
			ResponseSummary(resp),
			"限制 server-status 仅本机访问，关闭 server-info。",
			"从状态页提取内网访问路径与后台地址，结合其他资产继续探测。", 5.3)}
	}
	return nil
}

func checkDruid(c *CheckContext) []*model.Finding {
	base := BaseURL(c.BaseURL)
	for _, p := range []string{"/druid/index.html", "/druid/websession.html"} {
		url := JoinPath(base, p)
		resp, err := c.Fetch.Get(c.Ctx, url)
		if err != nil || resp.Status != 200 {
			continue
		}
		if !strings.Contains(strings.ToLower(string(resp.Body)), "druid") {
			continue
		}
		return []*model.Finding{c.Finding("druid", "Druid 监控台未授权访问", "medium", "未授权访问", url,
			"Druid 监控台可访问，可能泄露 SQL 语句、Session、URI 与数据库连接信息。",
			ResponseSummary(resp),
			"为 Druid 监控台配置登录鉴权并限制访问来源。",
			"查看 SQL 监控获取表结构与敏感查询，查看 Session 监控尝试会话劫持。", 5.3)}
	}
	return nil
}

func checkPprof(c *CheckContext) []*model.Finding {
	base := BaseURL(c.BaseURL)
	out := []*model.Finding{}
	for _, p := range []string{"/debug/pprof/", "/debug/vars"} {
		url := JoinPath(base, p)
		resp, err := c.Fetch.Get(c.Ctx, url)
		if err != nil || resp.Status != 200 {
			continue
		}
		body := string(resp.Body)
		if !strings.Contains(body, "Types of profiles") && !strings.Contains(body, "goroutine") && !strings.Contains(body, "memstats") {
			continue
		}
		out = append(out, c.Finding("pprof", "Go 调试端点暴露: "+p, "medium", "未授权访问", url,
			"Go pprof/debug 端点可访问，可能泄露内存、协程栈、环境变量与运行时信息。",
			ResponseSummary(resp),
			"生产环境不要注册 net/http/pprof，或通过独立管理端口与鉴权保护。",
			"访问 /debug/pprof/goroutine?debug=2 查看调用栈，访问 /debug/vars 获取环境变量与配置。", 5.3))
	}
	return out
}

func checkDockerAPI(c *CheckContext) []*model.Finding {
	url := JoinPath(BaseURL(c.BaseURL), "/version")
	resp, err := c.Fetch.Get(c.Ctx, url)
	if err != nil || resp.Status != 200 {
		return nil
	}
	body := string(resp.Body)
	if !strings.Contains(body, "\"ApiVersion\"") || !strings.Contains(body, "\"GitCommit\"") {
		return nil
	}
	return []*model.Finding{c.Finding("docker_api", "Docker Engine API 未授权访问", "critical", "未授权访问", url,
		"Docker API 未授权开放，攻击者可直接创建特权容器挂载宿主机根目录，等同于主机 root 权限。",
		ResponseSummary(resp),
		"关闭 Docker API 公网暴露，使用 TLS 客户端证书或仅监听 unix socket。",
		"立即人工复核；授权范围内可创建挂载 / 的容器读取宿主机文件，评估完整失陷影响。", 9.8)}
}

func checkElasticsearch(c *CheckContext) []*model.Finding {
	resp, err := c.Fetch.Get(c.Ctx, BaseURL(c.BaseURL))
	if err != nil || resp.Status != 200 {
		return nil
	}
	body := string(resp.Body)
	if !strings.Contains(body, "\"cluster_name\"") || (!strings.Contains(body, "you know, for search") && !strings.Contains(body, "\"tagline\"")) {
		return nil
	}
	return []*model.Finding{c.Finding("elasticsearch", "Elasticsearch 未授权访问", "high", "未授权访问", BaseURL(c.BaseURL),
		"Elasticsearch 集群未开启认证，可读取、修改或删除全部索引数据。",
		ResponseSummary(resp),
		"启用 X-Pack Security 或前置鉴权代理，限制 9200 端口访问来源。",
		"枚举索引并抽样读取数据（注意合规，不导出真实个人信息）；检查是否可写入导致数据篡改。", 7.5)}
}

func truncateBytes(b []byte, n int) []byte {
	if len(b) <= n {
		return b
	}
	return b[:n]
}
