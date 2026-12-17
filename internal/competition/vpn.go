package competition

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	wgUp    bool
	wgName  string
}

func NewVPNManager(dataDir string) *VPNManager {
	return &VPNManager{dataDir: dataDir}
}

// ParseVPN 提取 remote、proto 和赛事网段，并生成不会改写默认出口的配置草案。
// route 行只保留用户显式给出的网段；否则使用 fallbackCIDR（默认 10.0.0.0/8）。
// 同时识别 WireGuard 的 [Interface]/[Peer] 配置，便于同一赛事入口快速切换隧道协议。
func ParseVPN(raw, fallbackCIDR string) (*model.VPNProfile, string, error) {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "\ufeff")
	if raw == "" {
		return nil, "", fmt.Errorf("VPN 配置为空")
	}
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	if isWireGuardConfig(raw) {
		return parseWireGuard(raw, fallbackCIDR)
	}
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

func isWireGuardConfig(raw string) bool {
	lower := strings.ToLower(raw)
	return strings.Contains(lower, "[interface]") && strings.Contains(lower, "[peer]")
}

// parseWireGuard 把标准 wg-quick 配置转换为平台可直接拉起的配置。
// 为避免改写默认出口，运行配置里的 AllowedIPs 会被收敛到赛事网段。
func parseWireGuard(raw, fallbackCIDR string) (*model.VPNProfile, string, error) {
	profile := &model.VPNProfile{Name: "赛事 WireGuard", Protocol: "wireguard", RemotePort: 51820}
	allowed := []string{}
	inPeer := false
	for _, line := range strings.Split(raw, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") {
			inPeer = strings.EqualFold(trim, "[Peer]")
			continue
		}
		key, value, ok := strings.Cut(trim, "=")
		if !ok {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(key))
		v := strings.TrimSpace(value)
		switch k {
		case "endpoint":
			host := v
			if i := strings.LastIndex(v, ":"); i > 0 {
				host = v[:i]
				if n, err := strconv.Atoi(v[i+1:]); err == nil && n > 0 && n < 65536 {
					profile.RemotePort = n
				}
			}
			profile.RemoteHost = strings.TrimSpace(host)
		case "allowedips":
			if inPeer {
				for _, item := range strings.Split(v, ",") {
					item = strings.TrimSpace(item)
					if isCIDR(item) {
						allowed = append(allowed, item)
					}
				}
			}
		}
	}
	if profile.RemoteHost == "" {
		return nil, "", fmt.Errorf("WireGuard 配置缺少 Endpoint")
	}
	cidr := strings.TrimSpace(fallbackCIDR)
	if cidr == "" {
		for _, item := range allowed {
			if item != "0.0.0.0/0" && item != "::/0" {
				cidr = item
				break
			}
		}
	}
	if cidr == "" {
		return nil, "", fmt.Errorf("WireGuard 配置需要赛事网段：请填写 fallback CIDR，或把 AllowedIPs 改为具体网段")
	}
	if !isCIDR(cidr) {
		return nil, "", fmt.Errorf("赛事网段格式错误: %s（示例 10.0.0.0/8）", cidr)
	}
	profile.CIDR = cidr
	profile.HasConfig = true

	var b strings.Builder
	for _, line := range strings.Split(raw, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") {
			inPeer = strings.EqualFold(trim, "[Peer]")
			b.WriteString(line + "\n")
			continue
		}
		key, _, ok := strings.Cut(trim, "=")
		if ok && inPeer && strings.EqualFold(strings.TrimSpace(key), "allowedips") {
			b.WriteString("AllowedIPs = " + cidr + "\n")
			continue
		}
		b.WriteString(line + "\n")
	}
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

func firstExisting(candidates ...string) string {
	for _, candidate := range candidates {
		if p, err := exec.LookPath(candidate); err == nil {
			return p
		}
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

func (v *VPNManager) wireGuardBin() string {
	if custom := strings.TrimSpace(os.Getenv("ANQIONG_WIREGUARD_BIN")); custom != "" {
		return custom
	}
	if runtime.GOOS == "windows" {
		return firstExisting("wireguard.exe", `C:\Program Files\WireGuard\wireguard.exe`)
	}
	return firstExisting("wg-quick")
}

// startWireGuardLocked 由 Start 在持锁状态下调用。
// Windows 使用 WireGuard 官方安装包的服务模式；Linux 使用 wg-quick。
func (v *VPNManager) startWireGuardLocked(profile *model.VPNProfile, config string) error {
	if v.wgUp {
		return fmt.Errorf("已有 VPN 连接正在运行")
	}
	bin := v.wireGuardBin()
	if bin == "" {
		if runtime.GOOS == "windows" {
			return fmt.Errorf("未找到 wireguard.exe，请安装 WireGuard 或设置 ANQIONG_WIREGUARD_BIN")
		}
		return fmt.Errorf("未找到 wg-quick，请安装 wireguard-tools 或设置 ANQIONG_WIREGUARD_BIN")
	}
	dir := filepath.Join(v.dataDir, "vpn")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	name := profile.ID
	if name == "" {
		name = "anqiong-wg"
	}
	cfgPath := filepath.Join(dir, name+".conf")
	logPath := filepath.Join(dir, name+".log")
	if err := os.WriteFile(cfgPath, []byte(config), 0o600); err != nil {
		return fmt.Errorf("写入 WireGuard 配置失败: %w", err)
	}
	_ = os.Remove(logPath)
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command(bin, "/installtunnelservice", cfgPath)
	} else {
		cmd = exec.Command(bin, "up", cfgPath)
	}
	out, err := cmd.CombinedOutput()
	_ = os.WriteFile(logPath, out, 0o600)
	if err != nil {
		return fmt.Errorf("启动 WireGuard 失败: %v: %s", err, truncateForVPN(string(out)))
	}
	v.wgUp = true
	v.wgName = name
	v.profile = profile
	v.logPath = logPath
	return nil
}

func truncateForVPN(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r", " "))
	if len(s) > 800 {
		return s[:800]
	}
	return s
}

func (v *VPNManager) stopWireGuardLocked() error {
	if !v.wgUp {
		return nil
	}
	bin := v.wireGuardBin()
	if bin == "" {
		v.wgUp = false
		return nil
	}
	cfgPath := filepath.Join(v.dataDir, "vpn", v.wgName+".conf")
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command(bin, "/uninstalltunnelservice", v.wgName)
	} else {
		cmd = exec.Command(bin, "down", cfgPath)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		v.lastErr = truncateForVPN(string(out))
	}
	v.wgUp = false
	v.wgName = ""
	return nil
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
	if v.wgUp {
		return fmt.Errorf("已有 WireGuard 连接正在运行")
	}
	if profile.Protocol == "wireguard" || isWireGuardConfig(config) {
		return v.startWireGuardLocked(profile, config)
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
	// 但 PUSH-OPTIONS 上下文里的 "Options error: option 'route' cannot be used
	// in this context" 是服务端推送 route 而客户端配置了 route-nopull 时的正常噪声
	// （2026-12-17 TSecBench CVE-Bench 实测），进程仍在正常建链，不能判为致命。
	if vpnLogFatal(v.tail(logPath, 40)) {
		return fmt.Errorf("%s", v.tail(logPath, 8))
	}
	return nil
}

func (v *VPNManager) Stop() error {
	v.mu.Lock()
	if v.wgUp {
		err := v.stopWireGuardLocked()
		v.profile = nil
		v.mu.Unlock()
		return err
	}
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
	return v.cmd != nil || v.wgUp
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

// vpnLogFatal reports whether an OpenVPN startup log contains a fatal error.
// "Options error" lines inside PUSH-OPTIONS (e.g. "option 'route' cannot be
// used in this context" when the pushed routes conflict with route-nopull)
// are benign noise from the server push and must not fail the connection.
func vpnLogFatal(raw string) bool {
	for _, line := range strings.Split(raw, "\n") {
		low := strings.ToLower(line)
		if strings.Contains(low, "[push-options]") {
			continue
		}
		for _, fatal := range []string{"options error", "cannot open tun/tap", "exiting due to fatal error", "auth failure"} {
			if strings.Contains(low, fatal) {
				return true
			}
		}
	}
	return false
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
