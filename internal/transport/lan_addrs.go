package transport

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// HostAddrKind classifies a discovered local host IPv4 address for zero-config
// LAN and WireGuard/Tailscale QR pairing.
type HostAddrKind int

const (
	AddrKindLAN HostAddrKind = iota
	AddrKindVPN
	AddrKindPublic
	AddrKindVirtual
)

// InterfaceAddr represents one candidate IPv4 address attached to a host network
// interface, decoupled from net.Interfaces() for deterministic unit testing.
type InterfaceAddr struct {
	InterfaceName string
	IP            netip.Addr
}

// HostAddrCandidate is a ranked, phone-reachable IPv4 candidate on this host.
type HostAddrCandidate struct {
	IP        string
	Interface string
	Kind      HostAddrKind
}

var (
	prefixBenchmarkTUN = netip.MustParsePrefix("198.18.0.0/15") // Clash / Mihomo / sing-box / Surge Fake-IP TUN
	prefixCGNAT        = netip.MustParsePrefix("100.64.0.0/10") // Tailscale / WireGuard CGNAT space
	prefixLAN192       = netip.MustParsePrefix("192.168.0.0/16")
	prefixLAN10        = netip.MustParsePrefix("10.0.0.0/8")
	prefixLAN172       = netip.MustParsePrefix("172.16.0.0/12")
)

// DiscoverReachableHostIPs enumerates active non-loopback IPv4 interfaces on
// this host and returns them ranked with primary LAN and WireGuard/Tailscale
// addresses first, filtering out loopback, link-local, Clash/Mihomo 198.18/15
// fake-IP TUN, and virtual hypervisor/container bridge noise (WSL/Hyper-V/Docker).
func DiscoverReachableHostIPs() []HostAddrCandidate {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var raw []InterfaceAddr
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, addrErr := iface.Addrs()
		if addrErr != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil {
				continue
			}
			parsed, ok := netip.AddrFromSlice(ip4)
			if !ok {
				continue
			}
			raw = append(raw, InterfaceAddr{
				InterfaceName: iface.Name,
				IP:            parsed,
			})
		}
	}
	return RankHostAddressCandidates(raw, probeDefaultRouteIPv4())
}

// probeDefaultRouteIPv4 asks the OS routing table which local IPv4 address owns
// the default route without sending any network packet (UDP dial only resolves
// the local socket binding). Used strictly as a tie-breaker among valid LAN IPs.
func probeDefaultRouteIPv4() string {
	conn, err := net.Dial("udp4", "1.1.1.1:80")
	if err != nil {
		return ""
	}
	defer func() { _ = conn.Close() }()
	udpAddr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || udpAddr == nil || udpAddr.IP == nil {
		return ""
	}
	ip4 := udpAddr.IP.To4()
	if ip4 == nil {
		return ""
	}
	return ip4.String()
}

// RankHostAddressCandidates filters and sorts candidate IPv4 interface addresses
// for zero-config LAN/VPN pairing. Virtual hypervisor/proxy adapters (WSL,
// Hyper-V, Docker, Clash/Mihomo 198.18.0.0/15) are excluded unless no real LAN,
// VPN, or public IPv4 exists at all.
func RankHostAddressCandidates(ifaces []InterfaceAddr, preferredLANIP string) []HostAddrCandidate {
	preferredLANIP = strings.TrimSpace(preferredLANIP)
	seen := make(map[string]struct{}, len(ifaces))
	var usable []HostAddrCandidate
	var virtualFallback []HostAddrCandidate

	for _, item := range ifaces {
		addr := item.IP.Unmap()
		if !addr.Is4() || !addr.IsValid() {
			continue
		}
		if addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
			addr.IsMulticast() || addr.IsUnspecified() || prefixBenchmarkTUN.Contains(addr) {
			continue
		}
		ipStr := addr.String()
		if _, dup := seen[ipStr]; dup {
			continue
		}
		seen[ipStr] = struct{}{}

		kind := classifyInterfaceAddr(item.InterfaceName, addr)
		cand := HostAddrCandidate{
			IP:        ipStr,
			Interface: item.InterfaceName,
			Kind:      kind,
		}
		if kind == AddrKindVirtual {
			virtualFallback = append(virtualFallback, cand)
			continue
		}
		usable = append(usable, cand)
	}

	sortCandidates := func(list []HostAddrCandidate) {
		sort.SliceStable(list, func(i, j int) bool {
			ri := rankScore(list[i], preferredLANIP)
			rj := rankScore(list[j], preferredLANIP)
			if ri != rj {
				return ri < rj
			}
			if list[i].IP != list[j].IP {
				return list[i].IP < list[j].IP
			}
			return list[i].Interface < list[j].Interface
		})
	}

	if len(usable) > 0 {
		sortCandidates(usable)
		return usable
	}
	if len(virtualFallback) > 0 {
		sortCandidates(virtualFallback)
		return virtualFallback
	}
	return nil
}

func rankScore(c HostAddrCandidate, preferredLANIP string) int {
	addr, _ := netip.ParseAddr(c.IP)
	switch c.Kind {
	case AddrKindLAN:
		if preferredLANIP != "" && c.IP == preferredLANIP {
			return 0
		}
		if prefixLAN192.Contains(addr) {
			return 10
		}
		if prefixLAN10.Contains(addr) {
			return 12
		}
		return 14
	case AddrKindVPN:
		if preferredLANIP != "" && c.IP == preferredLANIP {
			return 20
		}
		return 25
	case AddrKindPublic:
		return 40
	default:
		return 80
	}
}

func classifyInterfaceAddr(ifaceName string, addr netip.Addr) HostAddrKind {
	name := strings.ToLower(strings.TrimSpace(ifaceName))

	// Explicitly recognize WireGuard / Tailscale VPN adapters first (even when
	// backed by Wintun on Windows or utun on macOS).
	if isVPNInterfaceName(name) || prefixCGNAT.Contains(addr) {
		return AddrKindVPN
	}

	// Exclude/demote local virtual hypervisor, container, and proxy TUN adapters
	// that phones on the LAN/VPN cannot route to.
	if isVirtualNoiseInterfaceName(name) {
		return AddrKindVirtual
	}

	if prefixLAN192.Contains(addr) || prefixLAN10.Contains(addr) || prefixLAN172.Contains(addr) {
		return AddrKindLAN
	}
	return AddrKindPublic
}

func isVPNInterfaceName(lowerName string) bool {
	if lowerName == "" {
		return false
	}
	if strings.Contains(lowerName, "wireguard") ||
		strings.Contains(lowerName, "tailscale") ||
		strings.Contains(lowerName, "zerotier") ||
		strings.Contains(lowerName, "headscale") {
		return true
	}
	// Unix WireGuard interface naming: wg0, wg1, wg-home, etc.
	if strings.HasPrefix(lowerName, "wg") && (len(lowerName) == 2 || (lowerName[2] >= '0' && lowerName[2] <= '9') || lowerName[2] == '-' || lowerName[2] == '_') {
		return true
	}
	return false
}

func isVirtualNoiseInterfaceName(lowerName string) bool {
	if lowerName == "" {
		return false
	}
	noiseTokens := []string{
		"wsl",
		"hyper-v",
		"default switch",
		"vethernet",
		"docker",
		"virbr",
		"vboxnet",
		"virtualbox",
		"vmnet",
		"vmware",
		"mihomo",
		"clash",
		"flclash",
		"sing-box",
		"singbox",
		"nekobox",
		"v2ray",
		"metacube",
		"wintun",
		"npcap",
		"teredo",
		"isatap",
		"bluetooth",
		"podman",
		"cni",
		"kube",
	}
	for _, tok := range noiseTokens {
		if strings.Contains(lowerName, tok) {
			return true
		}
	}
	if strings.HasPrefix(lowerName, "br-") || strings.HasPrefix(lowerName, "veth") {
		return true
	}
	return false
}

// BuildWSSAdvertiseURLs constructs the primary advertised wss:// URL and optional
// multi-interface candidate URLs for PairingBundle QR generation.
//
// Resolution order:
//  1. Explicit publicOverride (e.g. daemon.wss_public_url / -wss-public-url for DDNS).
//  2. Explicit non-wildcard boundIP (e.g. -wss-listen 100.84.12.9:49280 or 127.0.0.1:0 in tests).
//  3. Auto-discovered LAN / WireGuard IPv4 candidates when bound on 0.0.0.0 / [::].
func BuildWSSAdvertiseURLs(port int, publicOverride string, boundIP net.IP, candidates []HostAddrCandidate) (primary string, all []string) {
	if port <= 0 {
		return "", nil
	}
	portStr := strconv.Itoa(port)

	addUnique := func(u string) {
		if u == "" {
			return
		}
		for _, existing := range all {
			if existing == u {
				return
			}
		}
		all = append(all, u)
	}

	if normOverride, err := NormalizeWSSPublicURL(publicOverride, port); err == nil && normOverride != "" {
		primary = normOverride
		addUnique(normOverride)
		for _, c := range candidates {
			addUnique("wss://" + net.JoinHostPort(c.IP, portStr) + "/ws")
		}
		if len(all) <= 1 {
			return primary, nil
		}
		return primary, all
	}

	// Explicit non-wildcard bind address (including 127.0.0.1 in automated tests).
	if boundIP != nil && !boundIP.IsUnspecified() {
		primary = "wss://" + net.JoinHostPort(boundIP.String(), portStr) + "/ws"
		return primary, nil
	}

	// Wildcard bind (0.0.0.0 / [::]): prefer auto-discovered LAN / WireGuard IPs.
	for _, c := range candidates {
		u := "wss://" + net.JoinHostPort(c.IP, portStr) + "/ws"
		if primary == "" {
			primary = u
		}
		addUnique(u)
	}
	if primary == "" {
		primary = "wss://" + net.JoinHostPort("127.0.0.1", portStr) + "/ws"
		return primary, nil
	}
	if len(all) <= 1 {
		return primary, nil
	}
	return primary, all
}

// NormalizeWSSPublicURL normalizes an optional user-configured public/DDNS WSS
// address (accepting "home.example.com", "home.example.com:49280",
// "https://home.example.com:49280", or "wss://home.example.com:49280/ws") into
// canonical "wss://<host>:<port>/ws" form, defaulting the port to fallbackPort.
func NormalizeWSSPublicURL(raw string, fallbackPort int) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "wss://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil || strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("transport: invalid wss_public_url %q", raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "wss", "https":
		u.Scheme = "wss"
	default:
		return "", fmt.Errorf("transport: wss_public_url requires wss:// or https:// scheme, got %q", u.Scheme)
	}
	if u.Port() == "" && fallbackPort > 0 {
		u.Host = net.JoinHostPort(u.Hostname(), strconv.Itoa(fallbackPort))
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/ws"
	}
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}
