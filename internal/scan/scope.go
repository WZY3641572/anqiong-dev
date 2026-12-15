package scan

import (
	"fmt"
	"net"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"anqiong/internal/model"
)

type ruleKind int

const (
	ruleHost ruleKind = iota
	ruleDomain
	ruleCIDR
)

type rule struct {
	kind  ruleKind
	value string
	ipnet *net.IPNet
	port  int
	// path is the non-root path prefix named by the project target, e.g.
	// https://host/auth/login -> /auth/login.
	path string
}

type Scope struct {
	Authorized bool
	Rules      []rule
	Raw        []string
	Strength   string
	ExpiresAt  *time.Time
	PathScoped bool
	Paths      []string
	// Deny is called for every request refused by the contract. It is
	// optional so tests and CLI helpers can run without a store.
	Deny   func(method, url, reason string)
	denyMu sync.Mutex
	denied map[string]bool
}

const (
	StrengthRead    = "read"
	StrengthActive  = "active"
	StrengthExploit = "exploit"
)

func normalizeStrength(v string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", StrengthActive:
		return StrengthActive, nil
	case StrengthRead:
		return StrengthRead, nil
	case StrengthExploit:
		return StrengthExploit, nil
	default:
		return "", fmt.Errorf("无效授权强度: %s（可选 read / active / exploit）", v)
	}
}

func NewScope(project *model.Project) (*Scope, error) {
	strength, err := normalizeStrength(project.MandateStrength)
	if err != nil {
		return nil, err
	}
	if project.MandateExpiresAt != nil && !project.MandateExpiresAt.IsZero() && time.Now().After(*project.MandateExpiresAt) {
		return nil, fmt.Errorf("授权已于 %s 到期，禁止继续测试", project.MandateExpiresAt.Local().Format("2006-01-02 15:04"))
	}
	s := &Scope{Authorized: project.Authorized, Raw: project.Targets, Strength: strength, ExpiresAt: project.MandateExpiresAt}
	for _, raw := range project.Targets {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.HasPrefix(raw, "#") {
			continue
		}
		r, err := parseRule(raw)
		if err != nil {
			return nil, err
		}
		s.Rules = append(s.Rules, r)
		if r.path != "" {
			dup := false
			for _, p := range s.Paths {
				if p == r.path {
					dup = true
				}
			}
			if !dup {
				s.Paths = append(s.Paths, r.path)
			}
		}
	}
	if len(s.Rules) == 0 {
		return nil, fmt.Errorf("项目没有有效目标范围")
	}
	if !s.Authorized {
		return nil, fmt.Errorf("项目未确认书面授权，禁止启动测试")
	}
	if project.PathScoped {
		if len(s.Paths) == 0 {
			return nil, fmt.Errorf("已启用路径约束，但目标中没有可用的路径前缀（示例：https://host/auth/login）")
		}
		s.PathScoped = true
	}
	return s, nil
}

func parseRule(raw string) (rule, error) {
	value := strings.TrimSpace(raw)
	port := 0
	pathValue := ""
	if strings.Contains(value, "://") {
		u, err := url.Parse(value)
		if err != nil || u.Hostname() == "" {
			return rule{}, fmt.Errorf("无效目标: %s", raw)
		}
		if p := u.Port(); p != "" {
			if n, err := strconv.Atoi(p); err == nil {
				port = n
			}
		}
		if p := strings.TrimSpace(u.Path); p != "" && p != "/" {
			pathValue = p
		}
		value = u.Hostname()
	}
	value = strings.Trim(value, "[]")
	value = strings.TrimPrefix(value, "*.")
	if ip := net.ParseIP(value); ip != nil {
		return rule{kind: ruleHost, value: ip.String(), port: port, path: pathValue}, nil
	}
	if _, ipnet, err := net.ParseCIDR(value); err == nil {
		return rule{kind: ruleCIDR, value: ipnet.String(), ipnet: ipnet, path: pathValue}, nil
	}
	if strings.Contains(value, ":") && !strings.Contains(value, "::") {
		host, p, err := net.SplitHostPort(value)
		if err == nil {
			value = host
			if n, err := strconv.Atoi(p); err == nil {
				port = n
			}
		}
	}
	// IP:port is the normal shape of a competition container address. The
	// SplitHostPort step above turns it into a bare IP, so classify it again;
	// otherwise the rule is stored as a domain and CheckHost rejects every
	// numeric target with "不在授权范围".
	if ip := net.ParseIP(value); ip != nil {
		return rule{kind: ruleHost, value: ip.String(), port: port, path: pathValue}, nil
	}
	if strings.ContainsAny(value, " /\\") {
		return rule{}, fmt.Errorf("无效目标: %s", raw)
	}
	value = strings.ToLower(strings.TrimSuffix(value, "."))
	if value == "" {
		return rule{}, fmt.Errorf("无效目标: %s", raw)
	}
	return rule{kind: ruleDomain, value: value, port: port, path: pathValue}, nil
}

func blockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 169 && ip4[1] == 254 {
			return true
		}
		if ip4[0] == 0 {
			return true
		}
		if ip4[0] == 255 && ip4[1] == 255 && ip4[2] == 255 && ip4[3] == 255 {
			return true
		}
	}
	return false
}

func IsBlockedIP(ip net.IP) bool { return blockedIP(ip) }

func IsBlockedHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	switch h {
	case "localhost", "metadata.google.internal", "metadata.azure.com", "instance-data", "metadata":
		return true
	}
	return false
}

// ValidateProjectTargets validates the declared target list without requiring
// every entry to be a concrete host (CIDRs are allowed). It rejects explicit
// metadata/link-local/unspecified targets before they can be saved.
func ValidateProjectTargets(project *model.Project) (*Scope, error) {
	s, err := NewScope(project)
	if err != nil {
		return nil, err
	}
	for _, raw := range project.Targets {
		value := strings.TrimSpace(raw)
		if value == "" || strings.HasPrefix(value, "#") {
			continue
		}
		if strings.Contains(value, "://") {
			u, err := url.Parse(value)
			if err != nil || u.Hostname() == "" {
				return nil, fmt.Errorf("无效目标: %s", raw)
			}
			if IsBlockedHost(u.Hostname()) {
				return nil, fmt.Errorf("目标 %s 属于禁止访问的地址", raw)
			}
			if ip := net.ParseIP(strings.Trim(u.Hostname(), "[]")); ip != nil && blockedIP(ip) {
				return nil, fmt.Errorf("目标 %s 属于禁止访问的地址", raw)
			}
			continue
		}
		if _, ipnet, err := net.ParseCIDR(value); err == nil {
			if blockedIP(ipnet.IP) {
				return nil, fmt.Errorf("目标 %s 属于禁止访问的地址", raw)
			}
			continue
		}
		host := value
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.Trim(host, "[]")
		if IsBlockedHost(host) {
			return nil, fmt.Errorf("目标 %s 属于禁止访问的地址", raw)
		}
		if ip := net.ParseIP(host); ip != nil && blockedIP(ip) {
			return nil, fmt.Errorf("目标 %s 属于禁止访问的地址", raw)
		}
	}
	return s, nil
}

func (s *Scope) CheckHost(host string) error {
	host = strings.Trim(host, "[]")
	host = strings.TrimSuffix(host, ".")
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if IsBlockedHost(host) {
		return fmt.Errorf("目标 %s 属于禁止访问的地址", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if blockedIP(ip) {
			return fmt.Errorf("目标 %s 属于禁止访问的地址", host)
		}
		for _, r := range s.Rules {
			switch r.kind {
			case ruleHost:
				if r.value == ip.String() {
					return nil
				}
			case ruleCIDR:
				if r.ipnet.Contains(ip) {
					return nil
				}
			}
		}
		return fmt.Errorf("目标 %s 不在授权范围内", host)
	}
	lower := strings.ToLower(host)
	for _, r := range s.Rules {
		switch r.kind {
		case ruleDomain:
			if lower == r.value || strings.HasSuffix(lower, "."+r.value) {
				return nil
			}
		case ruleHost:
			if lower == r.value {
				return nil
			}
		}
	}
	ips, err := net.LookupIP(host)
	if err == nil {
		for _, ip := range ips {
			if blockedIP(ip) {
				return fmt.Errorf("目标 %s 解析到禁止访问的地址", host)
			}
			for _, r := range s.Rules {
				if r.kind == ruleCIDR && r.ipnet.Contains(ip) {
					return nil
				}
				if r.kind == ruleHost && r.value == ip.String() {
					return nil
				}
			}
		}
	}
	return fmt.Errorf("目标 %s 不在授权范围内", host)
}

// portPolicy returns whether this host is bound to explicit port(s) by the
// project targets, and which ports are allowed. Unconstrained targets (host
// without a port) keep the historic "any port on an authorised host" model.
func (s *Scope) portPolicy(host string) (bool, []int) {
	lower := strings.ToLower(strings.TrimSuffix(strings.Trim(strings.TrimSpace(host), "[]"), "."))
	var ports []int
	for _, r := range s.Rules {
		if r.port == 0 {
			continue
		}
		switch r.kind {
		case ruleHost:
			if lower == r.value {
				ports = append(ports, r.port)
			}
		case ruleDomain:
			if lower == r.value || strings.HasSuffix(lower, "."+r.value) {
				ports = append(ports, r.port)
			}
		}
	}
	return len(ports) > 0, ports
}

func portListText(ports []int) string {
	parts := make([]string, 0, len(ports))
	for _, p := range ports {
		parts = append(parts, strconv.Itoa(p))
	}
	return strings.Join(parts, "/")
}

// CheckHostPort enforces both host scope and the explicit-port constraint that
// comes from project targets.
func (s *Scope) CheckHostPort(host string, port int) error {
	if err := s.CheckHost(host); err != nil {
		return err
	}
	if constrained, ports := s.portPolicy(host); constrained {
		for _, p := range ports {
			if p == port {
				return nil
			}
		}
		return fmt.Errorf("端口 %d 不在授权范围（项目目标限定 %s）", port, portListText(ports))
	}
	return nil
}

func (s *Scope) CheckURL(raw string) error {
	if s.ExpiresAt != nil && !s.ExpiresAt.IsZero() && time.Now().After(*s.ExpiresAt) {
		return fmt.Errorf("授权已于 %s 到期，禁止继续测试", s.ExpiresAt.Local().Format("2006-01-02 15:04"))
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("无效 URL: %s", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("仅允许 http/https: %s", raw)
	}
	if err := s.CheckHost(u.Hostname()); err != nil {
		return err
	}
	port := 0
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			port = n
		}
	} else if u.Scheme == "https" {
		port = 443
	} else {
		port = 80
	}
	if constrained, ports := s.portPolicy(u.Hostname()); constrained {
		allowed := false
		for _, p := range ports {
			if p == port {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("端口 %d 不在授权范围（项目目标限定 %s）", port, portListText(ports))
		}
	}
	return nil
}

// CheckRequest is the single gate every outbound HTTP request must pass:
// host/port scope, optional path prefix scope, and the authorisation strength
// (which HTTP methods are permitted). Refusals are reported through Deny.
func (s *Scope) CheckRequest(method, raw string) error {
	m := strings.ToUpper(strings.TrimSpace(method))
	if m == "" {
		m = "GET"
	}
	err := s.CheckURL(raw)
	if err == nil && s.PathScoped {
		err = s.pathAllowed(raw)
	}
	if err == nil {
		err = s.methodAllowed(m)
	}
	if err != nil {
		s.deny(m, raw, err.Error())
	}
	return err
}

func (s *Scope) methodAllowed(method string) error {
	switch s.Strength {
	case StrengthRead:
		switch method {
		case "GET", "HEAD", "OPTIONS":
			return nil
		}
		return fmt.Errorf("授权强度为 read，只允许只读请求（GET/HEAD/OPTIONS），已拒绝 %s", method)
	case StrengthActive:
		switch method {
		case "DELETE", "TRACE", "CONNECT":
			return fmt.Errorf("授权强度为 active，禁止 %s（删除/隧道类请求需 exploit 强度）", method)
		}
		return nil
	default: // exploit
		if method == "TRACE" || method == "CONNECT" {
			return fmt.Errorf("禁止 %s 请求", method)
		}
		return nil
	}
}

func (s *Scope) pathAllowed(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("无效 URL: %s", raw)
	}
	p := path.Clean("/" + u.Path)
	for _, pre := range s.Paths {
		cp := path.Clean("/" + strings.TrimPrefix(pre, "/"))
		if p == cp || strings.HasPrefix(p, strings.TrimSuffix(cp, "/")+"/") {
			return nil
		}
	}
	return fmt.Errorf("路径 %s 不在授权范围（仅允许 %s）", u.Path, strings.Join(s.Paths, " , "))
}

func (s *Scope) deny(method, raw, reason string) {
	if s.Deny == nil {
		return
	}
	key := method + " " + raw + " " + reason
	s.denyMu.Lock()
	if s.denied == nil {
		s.denied = map[string]bool{}
	}
	if s.denied[key] || len(s.denied) >= 300 {
		s.denyMu.Unlock()
		return
	}
	s.denied[key] = true
	s.denyMu.Unlock()
	s.Deny(method, raw, reason)
}

func (s *Scope) RuleList() []string {
	out := make([]string, 0, len(s.Rules))
	for _, r := range s.Rules {
		out = append(out, r.value)
	}
	return out
}
