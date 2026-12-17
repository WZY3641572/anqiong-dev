package competition

import (
	"strings"
	"testing"
)

func TestParseVPNKeepsOnlyCompetitionRoute(t *testing.T) {
	raw := `client
dev tun
proto udp
remote 10.0.100.1 1194
redirect-gateway def1
route 10.0.0.0 255.0.0.0
auth-user-pass
`
	profile, cfg, err := ParseVPN(raw, "10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	if profile.RemoteHost != "10.0.100.1" || profile.RemotePort != 1194 || profile.Protocol != "udp" {
		t.Fatalf("profile = %+v", profile)
	}
	if profile.CIDR != "10.0.0.0/8" {
		t.Fatalf("cidr = %s", profile.CIDR)
	}
	if strings.Contains(cfg, "redirect-gateway") {
		t.Fatalf("default route was preserved:\n%s", cfg)
	}
	if !strings.Contains(cfg, "route-nopull") || !strings.Contains(cfg, "route 10.0.0.0 255.0.0.0") {
		t.Fatalf("competition route missing:\n%s", cfg)
	}
	if strings.Contains(cfg, "route 10.0.0.0 255.0.0.0\nroute 10.0.0.0") {
		t.Fatalf("duplicate route:\n%s", cfg)
	}
}

func TestParseVPNRejectsMissingRemote(t *testing.T) {
	if _, _, err := ParseVPN("client\ndev tun\n", "10.0.0.0/8"); err == nil {
		t.Fatal("expected missing remote error")
	}
}

func TestRewriteAuthUserPass(t *testing.T) {
	cfg := "client\nauth-user-pass\nauth-user-pass /old/path\n"
	out := rewriteAuthUserPass(cfg, "/tmp/new.auth")
	if strings.Count(out, "auth-user-pass /tmp/new.auth") != 2 {
		t.Fatalf("auth rewrite failed:\n%s", out)
	}
}

func TestParseVPNWireGuardScopesAllowedIPs(t *testing.T) {
	raw := `[Interface]
PrivateKey = aaa
Address = 10.8.0.2/32
[Peer]
PublicKey = bbb
Endpoint = vpn.example.com:51820
AllowedIPs = 0.0.0.0/0, ::/0
`
	profile, cfg, err := ParseVPN(raw, "10.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	if profile.Protocol != "wireguard" || profile.RemoteHost != "vpn.example.com" || profile.RemotePort != 51820 {
		t.Fatalf("profile = %+v", profile)
	}
	if strings.Contains(cfg, "AllowedIPs = 0.0.0.0/0") || !strings.Contains(cfg, "AllowedIPs = 10.0.0.0/8") {
		t.Fatalf("wireguard default route was not scoped:\n%s", cfg)
	}
}

func TestParseVPNWireGuardRejectsDefaultRouteWithoutFallback(t *testing.T) {
	raw := `[Interface]
PrivateKey = aaa
[Peer]
PublicKey = bbb
Endpoint = vpn.example.com:51820
AllowedIPs = 0.0.0.0/0
`
	if _, _, err := ParseVPN(raw, ""); err == nil {
		t.Fatal("expected error for default-route-only wireguard config")
	}
}

func TestVPNRuntimeProfileNotStarted(t *testing.T) {
	v := NewVPNManager(t.TempDir())
	if v.Running() {
		t.Fatal("new manager should be stopped")
	}
	if v.Current() != "" {
		t.Fatal("new manager should have no profile")
	}
}

func TestVPNLogFatalIgnoresPushOptionsNoise(t *testing.T) {
	log := `2026-12-17 10:27:02 PUSH: Received control message: 'PUSH_REPLY,route 10.254.1.0 255.255.255.0'
2026-12-17 10:27:02 Options error: option 'route' cannot be used in this context ([PUSH-OPTIONS])
2026-12-17 10:27:02 Options error: option 'route' cannot be used in this context ([PUSH-OPTIONS])
2026-12-17 10:27:02 Initialization Sequence Completed
`
	if vpnLogFatal(log) {
		t.Fatal("PUSH-OPTIONS route noise must not be treated as fatal")
	}
	if !vpnLogFatal("Options error: --remote is missing\n") {
		t.Fatal("real options error must be fatal")
	}
	if !vpnLogFatal("2026-12-17 Exiting due to fatal error\n") {
		t.Fatal("fatal exit must be detected")
	}
	if !vpnLogFatal("AUTH_FAILED: auth failure\n") {
		t.Fatal("auth failure must be fatal")
	}
}
