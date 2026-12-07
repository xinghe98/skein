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
