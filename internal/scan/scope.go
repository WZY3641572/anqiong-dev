package scan

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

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
	// port is non-zero when the project target names an explicit port
	// (e.g. https://host:8443). Such a rule constrains every URL/port scan
	// to that port, so an authorised 443-only engagement cannot drift into
	// 9000/8443 because the AI agent felt curious.
	port int
}

type Scope struct {
	Authorized bool
	Rules      []rule
	Raw        []string
}

func NewScope(project *model.Project) (*Scope, error) {
	s := &Scope{Authorized: project.Authorized, Raw: project.Targets}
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
	}
	if len(s.Rules) == 0 {
		return nil, fmt.Errorf("项目没有有效目标范围")
	}
	if !s.Authorized {
		return nil, fmt.Errorf("项目未确认书面授权，禁止启动测试")
	}
	return s, nil
}

func parseRule(raw string) (rule, error) {
	value := strings.TrimSpace(raw)
	port := 0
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
		value = u.Hostname()
	}
	value = strings.Trim(value, "[]")
	value = strings.TrimPrefix(value, "*.")
	if ip := net.ParseIP(value); ip != nil {
		return rule{kind: ruleHost, value: ip.String(), port: port}, nil
	}
	if _, ipnet, err := net.ParseCIDR(value); err == nil {
		return rule{kind: ruleCIDR, value: ipnet.String(), ipnet: ipnet}, nil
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
	if strings.ContainsAny(value, " /\\") {
		return rule{}, fmt.Errorf("无效目标: %s", raw)
	}
	value = strings.ToLower(strings.TrimSuffix(value, "."))
	if value == "" {
		return rule{}, fmt.Errorf("无效目标: %s", raw)
	}
	return rule{kind: ruleDomain, value: value, port: port}, nil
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

func (s *Scope) RuleList() []string {
	out := make([]string, 0, len(s.Rules))
	for _, r := range s.Rules {
		out = append(out, r.value)
	}
	return out
}
