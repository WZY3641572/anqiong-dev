package api

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"anqiong/internal/model"
	"anqiong/internal/scan"
)

func (s *Server) handleListProviders(w http.ResponseWriter, r *http.Request) {
	providers, err := s.st.ListProviders()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, providers)
}

func (s *Server) handleCreateProvider(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string  `json:"name"`
		Kind        string  `json:"kind"`
		BaseURL     string  `json:"base_url"`
		Model       string  `json:"model"`
		APIKey      string  `json:"api_key"`
		Temperature float64 `json:"temperature"`
		Enabled     bool    `json:"enabled"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.BaseURL = strings.TrimSpace(in.BaseURL)
	in.Model = strings.TrimSpace(in.Model)
	in.Kind = normalizeProviderKind(in.Kind)
	if in.Name == "" || in.BaseURL == "" || in.Model == "" {
		fail(w, http.StatusBadRequest, "名称、Base URL、模型 ID 不能为空")
		return
	}
	if err := validateProviderURL(in.BaseURL); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.Temperature <= 0 || in.Temperature > 2 {
		in.Temperature = 0.2
	}
	p := &model.Provider{Name: in.Name, Kind: in.Kind, BaseURL: in.BaseURL, Model: in.Model, Temperature: in.Temperature, Enabled: in.Enabled}
	if err := s.st.CreateProvider(p, strings.TrimSpace(in.APIKey)); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "provider.create", p.ID, p.Name)
	p.HasKey = in.APIKey != ""
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleUpdateProvider(w http.ResponseWriter, r *http.Request) {
	old, err := s.st.GetProvider(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "模型配置不存在")
		return
	}
	var in struct {
		Name        string  `json:"name"`
		Kind        string  `json:"kind"`
		BaseURL     string  `json:"base_url"`
		Model       string  `json:"model"`
		APIKey      string  `json:"api_key"`
		Temperature float64 `json:"temperature"`
		Enabled     bool    `json:"enabled"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.BaseURL = strings.TrimSpace(in.BaseURL)
	in.Model = strings.TrimSpace(in.Model)
	in.Kind = normalizeProviderKind(in.Kind)
	if in.Name == "" || in.BaseURL == "" || in.Model == "" {
		fail(w, http.StatusBadRequest, "名称、Base URL、模型 ID 不能为空")
		return
	}
	if err := validateProviderURL(in.BaseURL); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.Temperature <= 0 || in.Temperature > 2 {
		in.Temperature = 0.2
	}
	p := &model.Provider{ID: old.ID, Name: in.Name, Kind: in.Kind, BaseURL: in.BaseURL, Model: in.Model, Temperature: in.Temperature, Enabled: in.Enabled}
	if err := s.st.UpdateProvider(p, strings.TrimSpace(in.APIKey)); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "provider.update", p.ID, p.Name)
	p.HasKey = old.HasKey || strings.TrimSpace(in.APIKey) != ""
	writeJSON(w, http.StatusOK, p)
}

func validateProviderURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return fmt.Errorf("Base URL 必须是有效的 http/https 地址")
	}
	host := strings.Trim(strings.ToLower(u.Hostname()), "[]")
	if scan.IsBlockedHost(host) {
		return fmt.Errorf("Base URL 不允许指向本机或云元数据地址")
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || scan.IsBlockedIP(ip)) {
		return fmt.Errorf("Base URL 指向禁止访问的地址")
	}
	return nil
}

func normalizeProviderKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "anthropic", "claude":
		return "anthropic"
	case "gemini", "google":
		return "gemini"
	default:
		return "openai"
	}
}

func (s *Server) handleDeleteProvider(w http.ResponseWriter, r *http.Request) {
	if err := s.st.DeleteProvider(r.PathValue("id")); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "provider.delete", r.PathValue("id"), "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleTestProvider(w http.ResponseWriter, r *http.Request) {
	provider, err := s.st.GetProvider(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "模型配置不存在")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	if err := s.ai.TestProvider(ctx, provider); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

var settingKeys = map[string]bool{
	"nuclei_path": true, "nmap_path": true, "httpx_path": true, "ffuf_path": true,
	"default_intensity": true, "default_ports": true, "ai_note": true,
	"ai.role.planner": true, "ai.role.executor": true, "ai.role.summarizer": true,
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings := map[string]string{}
	for k := range settingKeys {
		settings[k] = s.st.GetSetting(k)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": settings,
		"version":  s.cfg.Version,
		"data_dir": s.cfg.DataDir,
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	for k, v := range in {
		if !settingKeys[k] {
			continue
		}
		if err := s.st.SetSetting(k, strings.TrimSpace(v)); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	s.audit(r, "settings.update", "", "更新平台设置")
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleTools(w http.ResponseWriter, r *http.Request) {
	type toolInfo struct {
		Key       string `json:"key"`
		Name      string `json:"name"`
		Path      string `json:"path"`
		Available bool   `json:"available"`
		Source    string `json:"source"`
	}
	defs := []struct{ key, name, setting string }{
		{"nmap", "Nmap", "nmap_path"},
		{"nuclei", "Nuclei", "nuclei_path"},
		{"httpx", "httpx", "httpx_path"},
		{"ffuf", "ffuf", "ffuf_path"},
		{"masscan", "masscan", "masscan_path"},
		{"subfinder", "subfinder", "subfinder_path"},
	}
	tools := []toolInfo{}
	for _, d := range defs {
		info := toolInfo{Key: d.key, Name: d.name}
		if configured := s.st.GetSetting(d.setting); configured != "" {
			info.Path = configured
			info.Source = "配置"
			info.Available = true
		} else if p, err := exec.LookPath(d.key); err == nil {
			info.Path = p
			info.Source = "PATH"
			info.Available = true
		}
		tools = append(tools, info)
	}
	ok, version, msg := s.lab.DockerInfo()
	writeJSON(w, http.StatusOK, map[string]any{
		"tools": tools,
		"docker": map[string]any{
			"available": ok, "version": version, "error": msg,
		},
	})
}

func (s *Server) handleListLab(w http.ResponseWriter, r *http.Request) {
	scenarios, err := s.st.ListLabScenarios()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok, version, msg := s.lab.DockerInfo()
	writeJSON(w, http.StatusOK, map[string]any{
		"scenarios": scenarios,
		"docker":    map[string]any{"available": ok, "version": version, "error": msg},
	})
}

func (s *Server) handleStartLab(w http.ResponseWriter, r *http.Request) {
	output, err := s.lab.Start(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "output": output, "error": err.Error()})
		return
	}
	s.audit(r, "lab.start", r.PathValue("id"), "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": output})
}

func (s *Server) handleStopLab(w http.ResponseWriter, r *http.Request) {
	output, err := s.lab.Stop(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "output": output, "error": err.Error()})
		return
	}
	s.audit(r, "lab.stop", r.PathValue("id"), "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": output})
}

func (s *Server) handleImportLab(w http.ResponseWriter, r *http.Request) {
	scenario, err := s.st.GetLabScenario(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "靶场不存在")
		return
	}
	var in struct {
		Name    string   `json:"name"`
		Targets []string `json:"targets"`
	}
	_ = decode(r, &in)
	targets := normalizeTargets(in.Targets)
	if len(targets) == 0 {
		for _, svc := range scenario.Services {
			targets = append(targets, svc.Targets...)
		}
		targets = normalizeTargets(targets)
	}
	valid := []string{}
	for _, t := range targets {
		if strings.Contains(t, "<") || strings.Contains(t, ">") {
			continue
		}
		valid = append(valid, t)
	}
	targets = valid
	if len(targets) == 0 {
		fail(w, http.StatusBadRequest, "该靶场没有可用目标，请手动填写 VM 的 IP 列表")
		return
	}
	if err := validateTargetList(targets); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = scenario.Name + " 靶场"
	}
	user := currentUser(r)
	project := &model.Project{
		Name: name, Client: "内部靶场", Description: scenario.Description,
		AuthorizationBasis: "平台内置靶场 / 自有测试环境，已由管理员确认授权",
		Authorized:         true, Targets: targets, CreatedBy: user.ID,
	}
	if err := s.st.CreateProject(project); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "lab.import", project.ID, scenario.Name)
	writeJSON(w, http.StatusCreated, project)
}
