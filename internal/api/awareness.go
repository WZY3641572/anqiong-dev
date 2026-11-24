package api

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"anqiong/internal/model"
)

var awarenessEmail = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)

type awarenessTargetInput struct {
	Email      string `json:"email"`
	Name       string `json:"name"`
	Department string `json:"department"`
}

func awarenessHash(value string) string {
	sum := sha256.Sum256([]byte("anqiong-awareness\x00" + value))
	return hex.EncodeToString(sum[:])
}

func (s *Server) handleListAwarenessCampaigns(w http.ResponseWriter, r *http.Request) {
	campaigns, err := s.st.ListAwarenessCampaigns(r.URL.Query().Get("project_id"))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, campaigns)
}

func (s *Server) handleCreateAwarenessCampaign(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProjectID  string                 `json:"project_id"`
		Name       string                 `json:"name"`
		Subject    string                 `json:"subject"`
		SenderName string                 `json:"sender_name"`
		Template   string                 `json:"template"`
		BaseURL    string                 `json:"base_url"`
		Targets    []awarenessTargetInput `json:"targets"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	project, err := s.st.GetProject(strings.TrimSpace(in.ProjectID))
	if err != nil {
		fail(w, http.StatusNotFound, "项目不存在")
		return
	}
	if !project.Authorized {
		fail(w, http.StatusForbidden, "项目未确认授权，禁止创建演练")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) < 2 {
		fail(w, http.StatusBadRequest, "演练名称至少 2 个字符")
		return
	}
	if len(in.Targets) == 0 || len(in.Targets) > 500 {
		fail(w, http.StatusBadRequest, "收件人数量需为 1-500")
		return
	}
	base := strings.TrimSpace(in.BaseURL)
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		fail(w, http.StatusBadRequest, "投递基址必须是有效的 http/https 地址")
		return
	}
	base = strings.TrimRight(u.String(), "/")
	template := strings.TrimSpace(in.Template)
	if template == "" {
		template = "notice"
	}
	switch template {
	case "notice", "training", "invoice":
	default:
		fail(w, http.StatusBadRequest, "无效的演练模板")
		return
	}
	subject := strings.TrimSpace(in.Subject)
	if subject == "" {
		subject = "【安全演练】请确认这条通知"
	}
	if len(subject) > 160 {
		fail(w, http.StatusBadRequest, "邮件主题过长")
		return
	}
	targets := make([]*model.AwarenessTarget, 0, len(in.Targets))
	seen := map[string]bool{}
	for _, item := range in.Targets {
		email := strings.ToLower(strings.TrimSpace(item.Email))
		if !awarenessEmail.MatchString(email) {
			fail(w, http.StatusBadRequest, "收件人邮箱格式无效: "+email)
			return
		}
		if seen[email] {
			continue
		}
		seen[email] = true
		targets = append(targets, &model.AwarenessTarget{
			Email: email, Name: strings.TrimSpace(item.Name), Department: strings.TrimSpace(item.Department),
		})
	}
	if len(targets) == 0 {
		fail(w, http.StatusBadRequest, "没有有效收件人")
		return
	}
	user := currentUser(r)
	campaign := &model.AwarenessCampaign{
		ProjectID: project.ID, Name: in.Name, Subject: subject,
		SenderName: strings.TrimSpace(in.SenderName), Template: template,
		BaseURL: base, Status: model.AwarenessReady,
	}
	if user != nil {
		campaign.CreatedBy = user.ID
	}
	if err := s.st.CreateAwarenessCampaign(campaign, targets); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "awareness.create", campaign.ID, campaign.Name)
	writeJSON(w, http.StatusCreated, campaign)
}

func (s *Server) handleGetAwarenessCampaign(w http.ResponseWriter, r *http.Request) {
	campaign, err := s.st.GetAwarenessCampaign(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "演练不存在")
		return
	}
	targets, err := s.st.ListAwarenessTargets(campaign.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"campaign": campaign, "targets": targets})
}

func (s *Server) handleDeleteAwarenessCampaign(w http.ResponseWriter, r *http.Request) {
	campaign, err := s.st.GetAwarenessCampaign(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "演练不存在")
		return
	}
	if err := s.st.DeleteAwarenessCampaign(campaign.ID); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "awareness.delete", campaign.ID, campaign.Name)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleAwarenessExport(w http.ResponseWriter, r *http.Request) {
	campaign, err := s.st.GetAwarenessCampaign(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "演练不存在")
		return
	}
	targets, err := s.st.ListAwarenessTargets(campaign.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="awareness-`+campaign.ID+`.csv"`)
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"email", "name", "department", "link", "clicked_at", "reported_at"})
	for _, t := range targets {
		clicked, reported := "", ""
		if t.ClickedAt != nil {
			clicked = t.ClickedAt.Format(time.RFC3339)
		}
		if t.ReportedAt != nil {
			reported = t.ReportedAt.Format(time.RFC3339)
		}
		_ = cw.Write([]string{csvSafe(t.Email), csvSafe(t.Name), csvSafe(t.Department), t.Link, clicked, reported})
	}
	cw.Flush()
	s.audit(r, "awareness.export", campaign.ID, campaign.Name)
}

func (s *Server) handleAwarenessReport(w http.ResponseWriter, r *http.Request) {
	campaign, err := s.st.GetAwarenessCampaign(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "演练不存在")
		return
	}
	targets, err := s.st.ListAwarenessTargets(campaign.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"campaign": campaign,
		"content":  awarenessReport(campaign, targets),
	})
}

func (s *Server) handleAwarenessLanding(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	target, campaign, err := s.st.GetAwarenessTargetByToken(token)
	if err != nil {
		http.Error(w, "演练链接不存在或已失效", http.StatusNotFound)
		return
	}
	ipHash := awarenessHash(s.clientIP(r))
	uaHash := awarenessHash(r.UserAgent())
	_, _ = s.st.AddAwarenessEvent(campaign.ID, target.ID, "clicked", ipHash, uaHash)
	reported := target.ReportedAt != nil || r.URL.Query().Get("reported") == "1"
	state := "点击已记录。请完成下面这一步，把它变成一次有效的安全反馈。"
	action := `<form method="post" action="/a/` + html.EscapeString(token) + `/report"><button type="submit">我已识别，并上报安全团队</button></form>`
	if reported {
		state = "已记录你的上报。感谢你帮助团队提升安全意识。"
		action = ""
	}
	page := strings.NewReplacer(
		"{{ORG}}", html.EscapeString(campaign.Name),
		"{{STATE}}", html.EscapeString(state),
		"{{ACTION}}", action,
	).Replace(awarenessLandingHTML)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(page))
}

func (s *Server) handleAwarenessReported(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	target, campaign, err := s.st.GetAwarenessTargetByToken(token)
	if err != nil {
		http.Error(w, "演练链接不存在或已失效", http.StatusNotFound)
		return
	}
	_, _ = s.st.AddAwarenessEvent(campaign.ID, target.ID, "reported", awarenessHash(s.clientIP(r)), awarenessHash(r.UserAgent()))
	http.Redirect(w, r, "/a/"+url.PathEscape(token)+"?reported=1", http.StatusSeeOther)
}

func awarenessReport(c *model.AwarenessCampaign, targets []*model.AwarenessTarget) string {
	clicked, reported := 0, 0
	type deptStat struct{ total, clicked, reported int }
	depts := map[string]*deptStat{}
	for _, t := range targets {
		d := strings.TrimSpace(t.Department)
		if d == "" {
			d = "未分组"
		}
		st := depts[d]
		if st == nil {
			st = &deptStat{}
			depts[d] = st
		}
		st.total++
		if t.ClickedAt != nil {
			clicked++
			st.clicked++
		}
		if t.ReportedAt != nil {
			reported++
			st.reported++
		}
	}
	rate := func(n int) string {
		if len(targets) == 0 {
			return "0%"
		}
		return fmt.Sprintf("%.1f%%", float64(n)*100/float64(len(targets)))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s — 安全意识演练报告\n\n", c.Name)
	fmt.Fprintf(&b, "> 项目：%s  \n> 生成时间：%s  \n> 演练模板：%s\n\n", awarenessFallback(c.ProjectName, c.ProjectID), time.Now().Format("2006-01-02 15:04:05"), c.Template)
	b.WriteString("## 一、说明\n\n")
	b.WriteString("本演练仅记录链接点击与主动上报事件，不采集账号、密码、终端信息或任何业务数据。\n\n")
	b.WriteString("## 二、总体结果\n\n")
	fmt.Fprintf(&b, "- 收件人：**%d**\n- 点击链接：**%d**（%s）\n- 主动上报：**%d**（%s）\n\n", len(targets), clicked, rate(clicked), reported, rate(reported))
	b.WriteString("## 三、部门统计\n\n| 部门 | 收件人 | 点击 | 上报 | 点击率 |\n| --- | --- | --- | --- | --- |\n")
	deptNames := make([]string, 0, len(depts))
	for d := range depts {
		deptNames = append(deptNames, d)
	}
	sort.Strings(deptNames)
	for _, d := range deptNames {
		st := depts[d]
		pct := "0%"
		if st.total > 0 {
			pct = fmt.Sprintf("%.1f%%", float64(st.clicked)*100/float64(st.total))
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %s |\n", awarenessCell(d), st.total, st.clicked, st.reported, pct)
	}
	b.WriteString("\n## 四、收件人明细\n\n| 邮箱 | 姓名 | 部门 | 点击 | 上报 |\n| --- | --- | --- | --- | --- |\n")
	for _, t := range targets {
		clickedAt, reportedAt := "—", "—"
		if t.ClickedAt != nil {
			clickedAt = t.ClickedAt.Format("2006-01-02 15:04")
		}
		if t.ReportedAt != nil {
			reportedAt = t.ReportedAt.Format("2006-01-02 15:04")
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", awarenessCell(t.Email), awarenessCell(t.Name), awarenessCell(t.Department), clickedAt, reportedAt)
	}
	b.WriteString("\n## 五、建议\n\n")
	b.WriteString("1. 对点击链接的同事安排一次 10 分钟的安全意识复盘，不点名、不羞辱。\n")
	b.WriteString("2. 对主动上报的同事给予正向反馈，强化“先上报、再处理”的习惯。\n")
	b.WriteString("3. 复盘邮件发件人仿冒、域名相似、紧急话术和链接检查四个识别点。\n")
	return b.String()
}

func awarenessFallback(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func awarenessCell(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 120 {
		return s[:120] + "..."
	}
	return s
}

func csvSafe(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@':
		return "'" + s
	}
	return s
}

const awarenessLandingHTML = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>安全意识演练</title>
<style>
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:grid;place-items:center;background:#07111c;color:#dbeafe;font:15px/1.7 "Microsoft YaHei",system-ui,sans-serif;padding:24px}
.card{max-width:680px;background:#0b1826;border:1px solid #1e3a52;border-radius:18px;padding:34px 34px 28px;box-shadow:0 24px 80px rgba(0,0,0,.4)}
.badge{display:inline-block;color:#67e8f9;border:1px solid #0e7490;background:#083344;border-radius:999px;padding:4px 12px;font-size:12px;letter-spacing:1px}
h1{font-size:26px;margin:18px 0 10px;line-height:1.35}p{color:#9fb3c8}.state{background:#082f49;border-left:3px solid #22d3ee;padding:12px 14px;border-radius:8px;color:#cffafe}
button{margin-top:20px;background:#0e7490;color:#fff;border:1px solid #22d3ee;border-radius:9px;padding:11px 18px;font-size:14px;cursor:pointer}
button:hover{background:#155e75}.hint{font-size:12px;color:#64748b;margin-top:22px;border-top:1px solid #1e293b;padding-top:14px}
.mono{font-family:Consolas,monospace;color:#67e8f9}
</style></head><body>
<div class="card">
<div class="badge">AUTHORIZED SECURITY AWARENESS DRILL</div>
<h1>你刚刚点击了一次演练链接</h1>
<p><b>{{ORG}}</b> 正在开展一次经授权的安全意识演练。这个页面不会采集账号、密码、Cookie、终端信息或任何业务数据。</p>
<div class="state">{{STATE}}</div>
{{ACTION}}
<p class="hint">如果你不是本次演练的预期收件人，请忽略本页并联系安全团队。<br>演练平台：黯穹 ANQIONG · 仅用于授权范围内的安全意识提升</p>
</div></body></html>`
