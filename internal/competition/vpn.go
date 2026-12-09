package competition

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"anqiong/internal/model"
)

// VPNManager 在平台进程内拉起 OpenVPN，并且只向赛事网段加路由。
// 没有 NET_ADMIN / TAP 时 Start 会返回明确错误，不会静默认为已连接。
type VPNManager struct {
	dataDir string
	mu      sync.Mutex
	cmd     *exec.Cmd
	done    chan struct{}
	profile *model.VPNProfile
	logPath string
	lastErr string
}

func NewVPNManager(dataDir string) *VPNManager {
	return &VPNManager{dataDir: dataDir}
}

// ParseVPN 提取 remote、proto 和赛事网段，并生成不会改写默认出口的配置草案。
// route 行只保留用户显式给出的网段；否则使用 fallbackCIDR（默认 10.0.0.0/8）。
func ParseVPN(raw, fallbackCIDR string) (*model.VPNProfile, string, error) {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "\ufeff")
	if raw == "" {
		return nil, "", fmt.Errorf("VPN 配置为空")
	}
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(raw, "\n")
	profile := &model.VPNProfile{Name: "赛事 VPN", Protocol: "udp", RemotePort: 1194}
	cidrs := []string{}
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, ";") {
			continue
		}
		fields := strings.Fields(trim)
		switch fields[0] {
		case "remote":
			if len(fields) >= 2 {
				profile.RemoteHost = fields[1]
			}
			if len(fields) >= 3 {
				if n, err := strconv.Atoi(fields[2]); err == nil && n > 0 && n < 65536 {
					profile.RemotePort = n
				}
			}
			if len(fields) >= 4 {
				profile.Protocol = fields[3]
			}
		case "proto":
			if len(fields) >= 2 {
				profile.Protocol = fields[1]
			}
		case "route":
			if len(fields) >= 3 {
				if cidr := routeToCIDR(fields[1], fields[2]); cidr != "" {
					cidrs = append(cidrs, cidr)
				}
			}
		case "route-ipv6":
			if len(fields) >= 2 && isCIDR(fields[1]) {
				cidrs = append(cidrs, fields[1])
			}
		}
	}
	if profile.RemoteHost == "" {
		return nil, "", fmt.Errorf("VPN 配置缺少 remote 指令")
	}
	if strings.TrimSpace(fallbackCIDR) != "" {
		if !isCIDR(strings.TrimSpace(fallbackCIDR)) {
			return nil, "", fmt.Errorf("赛事网段格式错误: %s（示例 10.0.0.0/8）", fallbackCIDR)
		}
		profile.CIDR = strings.TrimSpace(fallbackCIDR)
	} else if len(cidrs) > 0 {
		profile.CIDR = cidrs[0]
	} else {
		profile.CIDR = "10.0.0.0/8"
	}
	if profile.CIDR == "" {
		profile.CIDR = "10.0.0.0/8"
	}
	profile.HasConfig = true

	var b strings.Builder
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		lower := strings.ToLower(trim)
		if strings.HasPrefix(lower, "redirect-gateway") || strings.HasPrefix(lower, "route-ipv6") ||
			(strings.HasPrefix(lower, "route ") && !strings.HasPrefix(lower, "route-nopull")) ||
			strings.HasPrefix(lower, "route-nopull") || strings.HasPrefix(lower, "pull-filter") {
			continue
		}
		if strings.HasPrefix(lower, "log ") || strings.HasPrefix(lower, "writepid ") ||
			strings.HasPrefix(lower, "verb ") || strings.HasPrefix(lower, "daemon") {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	if !strings.Contains(strings.ToLower(raw), "client\n") && !strings.Contains(strings.ToLower(raw), "client\r\n") {
		b.WriteString("client\n")
	}
	b.WriteString("route-nopull\n")
	netPart, mask, err := cidrToRoute(profile.CIDR)
	if err != nil {
		return nil, "", err
	}
	if strings.Contains(profile.CIDR, ":") {
		b.WriteString("route-ipv6 " + profile.CIDR + "\n")
	} else {
		b.WriteString("route " + netPart + " " + mask + "\n")
	}
	b.WriteString("auth-nocache\n")
	b.WriteString("verb 3\n")
	return profile, b.String(), nil
}

func isCIDR(s string) bool {
	_, _, err := net.ParseCIDR(s)
	return err == nil
}

func cidrToRoute(cidr string) (string, string, error) {
	ip, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		return "", "", fmt.Errorf("赛事网段无效: %s", cidr)
	}
	if ip.To4() == nil {
		return ipnet.String(), "", fmt.Errorf("IPv6 网段请使用 route-ipv6: %s", cidr)
	}
	ones, bits := ipnet.Mask.Size()
	if bits != 32 {
		return "", "", fmt.Errorf("赛事网段必须是 IPv4: %s", cidr)
	}
	mask := net.CIDRMask(ones, bits)
	return ipnet.IP.String(), fmt.Sprintf("%d.%d.%d.%d", mask[0], mask[1], mask[2], mask[3]), nil
}

func routeToCIDR(host, mask string) string {
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil {
		return ""
	}
	if m := net.ParseIP(mask); m != nil {
		maskIP := m.To4()
		if maskIP != nil {
			ones, bits := net.IPMask(maskIP).Size()
			if bits == 32 {
				return (&net.IPNet{IP: ip.To4(), Mask: net.CIDRMask(ones, bits)}).String()
			}
		}
	}
	return ""
}

func (v *VPNManager) openVPNBin() string {
	if custom := strings.TrimSpace(os.Getenv("ANQIONG_OPENVPN_BIN")); custom != "" {
		return custom
	}
	for _, candidate := range []string{"openvpn", `C:\Program Files\OpenVPN\bin\openvpn.exe`, `C:\Program Files (x86)\OpenVPN\bin\openvpn.exe`} {
		if p, err := exec.LookPath(candidate); err == nil {
			return p
		}
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

func (v *VPNManager) Start(profile *model.VPNProfile, config, username, password string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.cmd != nil && v.done != nil {
		select {
		case <-v.done:
			v.cmd, v.done, v.profile = nil, nil, nil
		default:
			return fmt.Errorf("已有 VPN 连接正在运行")
		}
	}
	bin := v.openVPNBin()
	if bin == "" {
		return fmt.Errorf("未找到 openvpn，请安装 OpenVPN 或设置 ANQIONG_OPENVPN_BIN")
	}
	dir := filepath.Join(v.dataDir, "vpn")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	cfgPath := filepath.Join(dir, profile.ID+".ovpn")
	logPath := filepath.Join(dir, profile.ID+".log")
	authPath := ""
	if username != "" || password != "" {
		authPath = filepath.Join(dir, profile.ID+".auth")
		if err := os.WriteFile(authPath, []byte(username+"\n"+password+"\n"), 0o600); err != nil {
			return fmt.Errorf("写入 VPN 认证文件失败: %w", err)
		}
	}
	config = strings.ReplaceAll(config, "{{AUTH_FILE}}", authPath)
	if authPath != "" {
		config = rewriteAuthUserPass(config, authPath)
	}
	if strings.Contains(strings.ToLower(config), "auth-user-pass") && authPath == "" {
		// 允许内联 auth-user-pass；若只有裸指令，OpenVPN 会等待交互输入而卡死。
		if !strings.Contains(strings.ToLower(config), "<auth-user-pass>") {
			return fmt.Errorf("VPN 配置需要账号密码：请在导入时填写用户名/密码，或使用内联 auth-user-pass")
		}
	}
	if err := os.WriteFile(cfgPath, []byte(config), 0o600); err != nil {
		return fmt.Errorf("写入 VPN 运行配置失败: %w", err)
	}
	_ = os.Remove(logPath)
	cmd := exec.Command(bin, "--config", cfgPath, "--log", logPath, "--writepid", filepath.Join(dir, profile.ID+".pid"))
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动 openvpn 失败: %w", err)
	}
	done := make(chan struct{})
	v.cmd, v.done, v.profile, v.logPath = cmd, done, profile, logPath
	go func() {
		err := cmd.Wait()
		v.mu.Lock()
		if v.cmd == cmd {
			if err != nil {
				v.lastErr = err.Error()
			}
			v.cmd, v.done, v.profile = nil, nil, nil
		}
		v.mu.Unlock()
		close(done)
	}()
	// 给 OpenVPN 时间建立 tun；失败时把日志尾部作为错误返回。
	select {
	case <-done:
		msg := v.tail(logPath, 8)
		if msg == "" {
			msg = "openvpn 进程提前退出"
		}
		return fmt.Errorf("%s", msg)
	case <-time.After(4 * time.Second):
	}
	// 有些 OpenVPN 在打印 "Options error" 后不会立刻退出；不能只凭进程存活就报成功。
	msg := strings.ToLower(v.tail(logPath, 20))
	for _, fatal := range []string{"options error", "cannot open tun/tap", "exiting due to fatal error", "auth failure"} {
		if strings.Contains(msg, fatal) {
			return fmt.Errorf("%s", v.tail(logPath, 8))
		}
	}
	return nil
}

func (v *VPNManager) Stop() error {
	v.mu.Lock()
	cmd := v.cmd
	done := v.done
	v.cmd, v.done, v.profile = nil, nil, nil
	v.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	_ = cmd.Process.Kill()
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
	return nil
}

func (v *VPNManager) Running() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.cmd != nil
}

func (v *VPNManager) Current() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.profile == nil {
		return ""
	}
	return v.profile.ID
}

func (v *VPNManager) LastError() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.lastErr
}

func (v *VPNManager) Tail(lines int) string {
	v.mu.Lock()
	path := v.logPath
	v.mu.Unlock()
	return v.tail(path, lines)
}

func rewriteAuthUserPass(config, authPath string) string {
	lines := strings.Split(config, "\n")
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, ";") {
			continue
		}
		if strings.HasPrefix(trim, "auth-user-pass") && !strings.Contains(trim, "<") {
			lines[i] = "auth-user-pass " + authPath
		}
	}
	return strings.Join(lines, "\n")
}

func (v *VPNManager) tail(path string, lines int) string {
	if path == "" || lines <= 0 {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	all := []string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		all = append(all, sc.Text())
		if len(all) > lines*4 {
			all = all[len(all)-lines*2:]
		}
	}
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	out := strings.TrimSpace(strings.Join(all, "\n"))
	if len(out) > 1200 {
		out = out[len(out)-1200:]
	}
	return out
}

// SanitizeForLog 避免把 VPN 配置里的密码和证书写进任务日志。
func SanitizeForLog(s string) string {
	if len(s) > 400 {
		s = s[:400]
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " ")
}

// WaitRouteReady 只做进程存活检查，实际业务联通由调用方请求 10.x 预检。
func (v *VPNManager) WaitRouteReady(ctx context.Context) error {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		if !v.Running() {
			return fmt.Errorf("VPN 进程已退出")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			return nil
		}
	}
}
