package transport_test

import (
	"net"
	"net/netip"
	"testing"

	"github.com/xinghe98/skein/internal/transport"
)

func TestRankHostAddressCandidatesPrefersLANAndVPNOverWSLAndClashTUN(t *testing.T) {
	ifaces := []transport.InterfaceAddr{
		{InterfaceName: "vEthernet (WSL (Hyper-V firewall))", IP: netip.MustParseAddr("172.25.112.1")},
		{InterfaceName: "Meta", IP: netip.MustParseAddr("198.18.0.1")},
		{InterfaceName: "Clash", IP: netip.MustParseAddr("198.18.0.2")},
		{InterfaceName: "docker0", IP: netip.MustParseAddr("172.17.0.1")},
		{InterfaceName: "wg0", IP: netip.MustParseAddr("10.66.66.2")},
		{InterfaceName: "Wi-Fi", IP: netip.MustParseAddr("192.168.1.88")},
		{InterfaceName: "以太网", IP: netip.MustParseAddr("192.168.1.50")},
		{InterfaceName: "Local Area Connection", IP: netip.MustParseAddr("169.254.12.34")},
		{InterfaceName: "lo", IP: netip.MustParseAddr("127.0.0.1")},
	}

	// Simulate Clash TUN hijacking default route to 198.18.0.1 -> must be ignored,
	// real LAN IPs win first, WireGuard follows, WSL/Docker/Clash/LinkLocal excluded!
	ranked := transport.RankHostAddressCandidates(ifaces, "198.18.0.1")
	if len(ranked) != 3 {
		t.Fatalf("expected 3 reachable LAN/VPN candidates, got %+v", ranked)
	}
	if ranked[0].IP != "192.168.1.50" || ranked[0].Kind != transport.AddrKindLAN {
		t.Fatalf("expected 192.168.1.50 LAN first, got %+v", ranked[0])
	}
	if ranked[1].IP != "192.168.1.88" || ranked[1].Kind != transport.AddrKindLAN {
		t.Fatalf("expected 192.168.1.88 LAN second, got %+v", ranked[1])
	}
	if ranked[2].IP != "10.66.66.2" || ranked[2].Kind != transport.AddrKindVPN {
		t.Fatalf("expected 10.66.66.2 WireGuard third, got %+v", ranked[2])
	}

	// When default-route tie-breaker points to Wi-Fi (192.168.1.88), Wi-Fi wins #1!
	rankedWifi := transport.RankHostAddressCandidates(ifaces, "192.168.1.88")
	if len(rankedWifi) != 3 || rankedWifi[0].IP != "192.168.1.88" {
		t.Fatalf("expected default-route LAN 192.168.1.88 first, got %+v", rankedWifi)
	}
}

func TestBuildWSSAdvertiseURLsWildcardExplicitAndDDNSOverride(t *testing.T) {
	candidates := []transport.HostAddrCandidate{
		{IP: "192.168.1.50", Interface: "Ethernet", Kind: transport.AddrKindLAN},
		{IP: "10.66.66.2", Interface: "wg0", Kind: transport.AddrKindVPN},
	}

	// 1. Wildcard 0.0.0.0 -> auto-advertises LAN IP primary + all LAN/VPN candidates.
	primary, all := transport.BuildWSSAdvertiseURLs(49280, "", net.IPv4zero, candidates)
	if primary != "wss://192.168.1.50:49280/ws" {
		t.Fatalf("wildcard primary = %q, want wss://192.168.1.50:49280/ws", primary)
	}
	if len(all) != 2 || all[0] != "wss://192.168.1.50:49280/ws" || all[1] != "wss://10.66.66.2:49280/ws" {
		t.Fatalf("wildcard candidates = %+v", all)
	}

	// 2. Explicit loopback bind (automated tests) -> stays strictly on 127.0.0.1 with nil candidates.
	loopPrimary, loopAll := transport.BuildWSSAdvertiseURLs(54321, "", net.ParseIP("127.0.0.1"), candidates)
	if loopPrimary != "wss://127.0.0.1:54321/ws" || loopAll != nil {
		t.Fatalf("loopback advertise = (%q, %+v)", loopPrimary, loopAll)
	}

	// 3. Explicit DDNS override (bare hostname without port) -> inherits bound port & appends /ws.
	ddnsPrimary, ddnsAll := transport.BuildWSSAdvertiseURLs(49280, "home.example.com", net.IPv4zero, candidates)
	if ddnsPrimary != "wss://home.example.com:49280/ws" {
		t.Fatalf("ddns primary = %q, want wss://home.example.com:49280/ws", ddnsPrimary)
	}
	if len(ddnsAll) != 3 || ddnsAll[0] != "wss://home.example.com:49280/ws" {
		t.Fatalf("ddns candidates = %+v", ddnsAll)
	}
}

func TestRankHostAddressCandidatesIntranetVPNsAndProxyExclusions(t *testing.T) {
	ifaces := []transport.InterfaceAddr{
		// Real LAN baseline
		{InterfaceName: "Ethernet", IP: netip.MustParseAddr("192.168.10.20")},

		// Intranet / mesh / corporate VPN adapters (including Wintun & TAP-Windows)
		{InterfaceName: "OpenVPN Wintun", IP: netip.MustParseAddr("10.8.0.2")},
		{InterfaceName: "Local Area Connection (TAP-Windows Adapter V9)", IP: netip.MustParseAddr("10.8.1.2")},
		{InterfaceName: "EasyTier Wintun", IP: netip.MustParseAddr("10.144.144.10")},
		{InterfaceName: "NetBird", IP: netip.MustParseAddr("100.88.0.10")},
		{InterfaceName: "wt0", IP: netip.MustParseAddr("10.99.0.10")},
		{InterfaceName: "ZeroTier One [a84ac5c10a123456]", IP: netip.MustParseAddr("10.147.17.5")},
		{InterfaceName: "zt0", IP: netip.MustParseAddr("10.147.18.5")},
		{InterfaceName: "ztkl4abc12", IP: netip.MustParseAddr("10.147.19.5")},
		{InterfaceName: "Cisco AnyConnect Secure Mobility Client Virtual Miniport Adapter", IP: netip.MustParseAddr("10.200.1.5")},
		{InterfaceName: "GlobalProtect", IP: netip.MustParseAddr("10.201.1.5")},
		{InterfaceName: "PANGP Virtual Ethernet Adapter", IP: netip.MustParseAddr("10.202.1.5")},
		{InterfaceName: "SoftEther VPN Client", IP: netip.MustParseAddr("10.203.1.5")},
		{InterfaceName: "FortiSSL", IP: netip.MustParseAddr("10.204.1.5")},
		{InterfaceName: "Sangfor SSL VPN", IP: netip.MustParseAddr("10.205.1.5")},
		{InterfaceName: "Ivanti Secure Access", IP: netip.MustParseAddr("10.206.1.5")},
		{InterfaceName: "Pulse Secure Virtual Adapter", IP: netip.MustParseAddr("10.207.1.5")},
		{InterfaceName: "Nebula", IP: netip.MustParseAddr("10.208.1.5")},
		{InterfaceName: "Pritunl", IP: netip.MustParseAddr("10.209.1.5")},
		{InterfaceName: "Mullvad", IP: netip.MustParseAddr("10.210.1.5")},
		{InterfaceName: "NordLynx", IP: netip.MustParseAddr("10.211.1.5")},
		{InterfaceName: "tun0", IP: netip.MustParseAddr("10.212.1.5")},
		{InterfaceName: "tap0", IP: netip.MustParseAddr("10.213.1.5")},
		// Generic unnamed Wintun with CGNAT 100.64/10 is still recognized as VPN via CGNAT.
		{InterfaceName: "wintun", IP: netip.MustParseAddr("100.64.5.1")},

		// Proxy TUN adapters MUST ALWAYS be excluded (never promoted to VPN, even if named VPN/Wintun/tun0 or CGNAT!)
		{InterfaceName: "Clash VPN", IP: netip.MustParseAddr("10.0.0.2")},
		{InterfaceName: "Clash VPN CGNAT", IP: netip.MustParseAddr("100.64.0.99")},
		{InterfaceName: "Mihomo Wintun", IP: netip.MustParseAddr("10.0.0.3")},
		{InterfaceName: "Mihomo FakeIP", IP: netip.MustParseAddr("198.18.0.1")},
		{InterfaceName: "FlClash", IP: netip.MustParseAddr("10.0.0.4")},
		{InterfaceName: "sing-box tun0", IP: netip.MustParseAddr("172.19.0.1")},
		{InterfaceName: "singbox", IP: netip.MustParseAddr("172.19.0.2")},
		{InterfaceName: "nekobox", IP: netip.MustParseAddr("172.19.0.3")},
		{InterfaceName: "v2ray", IP: netip.MustParseAddr("172.19.0.4")},
		{InterfaceName: "MetaCube Wintun", IP: netip.MustParseAddr("172.19.0.5")},
		{InterfaceName: "Surge VIF", IP: netip.MustParseAddr("172.19.0.6")},

		// Generic unnamed Wintun with non-CGNAT RFC1918 IP MUST still be excluded as virtual noise.
		{InterfaceName: "wintun", IP: netip.MustParseAddr("10.0.0.99")},
		{InterfaceName: "Wintun Userspace Tunnel", IP: netip.MustParseAddr("10.0.0.100")},
	}

	ranked := transport.RankHostAddressCandidates(ifaces, "192.168.10.20")
	byIP := make(map[string]transport.HostAddrCandidate, len(ranked))
	for _, c := range ranked {
		byIP[c.IP] = c
	}

	// Primary LAN must still rank #1.
	if len(ranked) == 0 || ranked[0].IP != "192.168.10.20" || ranked[0].Kind != transport.AddrKindLAN {
		t.Fatalf("expected Ethernet LAN 192.168.10.20 first, got %+v", ranked)
	}

	wantVPNIPs := []string{
		"10.8.0.2",
		"10.8.1.2",
		"10.144.144.10",
		"100.88.0.10",
		"10.99.0.10",
		"10.147.17.5",
		"10.147.18.5",
		"10.147.19.5",
		"10.200.1.5",
		"10.201.1.5",
		"10.202.1.5",
		"10.203.1.5",
		"10.204.1.5",
		"10.205.1.5",
		"10.206.1.5",
		"10.207.1.5",
		"10.208.1.5",
		"10.209.1.5",
		"10.210.1.5",
		"10.211.1.5",
		"10.212.1.5",
		"10.213.1.5",
		"100.64.5.1",
	}
	for _, ip := range wantVPNIPs {
		cand, ok := byIP[ip]
		if !ok {
			t.Errorf("expected VPN candidate %s to be included, got %+v", ip, ranked)
			continue
		}
		if cand.Kind != transport.AddrKindVPN {
			t.Errorf("candidate %s (%q) kind = %v, want AddrKindVPN", ip, cand.Interface, cand.Kind)
		}
	}

	excludedIPs := []string{
		"10.0.0.2",   // Clash VPN
		"100.64.0.99", // Clash VPN CGNAT
		"10.0.0.3",   // Mihomo Wintun
		"198.18.0.1", // Mihomo FakeIP
		"10.0.0.4",   // FlClash
		"172.19.0.1", // sing-box tun0
		"172.19.0.2", // singbox
		"172.19.0.3", // nekobox
		"172.19.0.4", // v2ray
		"172.19.0.5", // MetaCube Wintun
		"172.19.0.6", // Surge VIF
		"10.0.0.99",  // generic unnamed wintun
		"10.0.0.100", // generic unnamed Wintun Userspace Tunnel
	}
	for _, ip := range excludedIPs {
		if cand, ok := byIP[ip]; ok {
			t.Errorf("expected proxy/unnamed-wintun adapter %s (%q) to be excluded, got %+v", ip, cand.Interface, cand)
		}
	}
}
