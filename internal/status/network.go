package status

import (
	"encoding/binary"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Interface is one Wi-Fi card or LAN port.
type Interface struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"` // wifi, lan, virtual
	Up      bool     `json:"up"`
	IPs     []string `json:"ips"`
	MAC     string   `json:"mac"`     // needed to give it a fixed IP in the router
	Gateway string   `json:"gateway"` // address of the router behind this card
	Signal  float64  `json:"signal"`  // Wi-Fi strength (dBm). Closer to 0 is stronger, 0 if unknown
	Receive float64  `json:"receive"` // bytes received in a second
	Send    float64  `json:"send"`    // bytes sent in a second
}

type traffic struct {
	received, sent uint64
}

// readTraffic reads the bytes received and sent since boot.
func readTraffic(dir string) map[string]traffic {
	list := make(map[string]traffic)
	paths, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, path := range paths {
		list[filepath.Base(path)] = traffic{
			received: toUint(readText(path, "statistics", "rx_bytes")),
			sent:     toUint(readText(path, "statistics", "tx_bytes")),
		}
	}
	return list
}

func readNetwork(before, now counters) []Interface {
	list := []Interface{}
	gateways := readGateways("/proc/net/route")
	signals := readSignals("/proc/net/wireless")
	interfaces, _ := net.Interfaces()
	for _, card := range interfaces {
		if card.Flags&net.FlagLoopback != 0 { // not a real card, only for talking to itself
			continue
		}
		i := Interface{
			Name:    card.Name,
			Kind:    interfaceKind("/sys/class/net", card.Name),
			Up:      card.Flags&net.FlagRunning != 0,
			IPs:     []string{},
			MAC:     card.HardwareAddr.String(),
			Gateway: gateways[card.Name],
			Signal:  signals[card.Name],
		}
		addrs, _ := card.Addrs()
		for _, addr := range addrs {
			// Every device has an address that starts with fe80. It is not used to connect.
			if ip, ok := addr.(*net.IPNet); ok && !ip.IP.IsLinkLocalUnicast() {
				i.IPs = append(i.IPs, ip.IP.String())
			}
		}
		if i.Kind == "virtual" && len(i.IPs) == 0 {
			continue
		}
		if old, ok := before.network[card.Name]; ok {
			elapsed := now.time.Sub(before.time)
			i.Receive = rate(old.received, now.network[card.Name].received, elapsed)
			i.Send = rate(old.sent, now.network[card.Name].sent, elapsed)
		}
		list = append(list, i)
	}
	// Connected ones come first.
	slices.SortStableFunc(list, func(a, b Interface) int {
		return min(1, len(b.IPs)) - min(1, len(a.IPs))
	})
	return list
}

func interfaceKind(dir, name string) string {
	if exists(dir, name, "wireless") {
		return "wifi"
	}
	if exists(dir, name, "device") { // with a real device behind it, it is a LAN port
		return "lan"
	}
	return "virtual"
}

func exists(path ...string) bool {
	_, err := os.Stat(filepath.Join(path...))
	return err == nil
}

// readGateways finds where destination 0 (all other addresses) goes. That is the router.
//
//	Iface  Destination  Gateway   ...
//	wlo1   00000000     0100A8C0  ...
func readGateways(path string) map[string]string {
	gateways := make(map[string]string)
	for line := range strings.Lines(readText(path)) {
		f := strings.Fields(line)
		if len(f) < 3 || f[1] != "00000000" {
			continue
		}
		if addr, err := parseIP(f[2]); err == nil {
			gateways[f[0]] = addr.String()
		}
	}
	return gateways
}

// readSignals reads the signal strength of each Wi-Fi card.
//
//	wlo1: 0000   58.  -52.  -256 ...
func readSignals(path string) map[string]float64 {
	signals := make(map[string]float64)
	for line := range strings.Lines(readText(path)) {
		if f := strings.Fields(line); len(f) > 3 && strings.HasSuffix(f[0], ":") {
			signals[strings.TrimSuffix(f[0], ":")] = toFloat(strings.TrimSuffix(f[3], "."))
		}
	}
	return signals
}

// parseIP reads an address from /proc/net. 192.168.0.1 is written as 0100A8C0 there.
// The kernel writes every 4 bytes backwards, so this turns them around again.
func parseIP(s string) (netip.Addr, error) {
	var b []byte
	for ; len(s) >= 8; s = s[8:] {
		n, err := strconv.ParseUint(s[:8], 16, 32)
		if err != nil {
			return netip.Addr{}, err
		}
		b = binary.LittleEndian.AppendUint32(b, uint32(n))
	}
	addr, ok := netip.AddrFromSlice(b)
	if !ok {
		return netip.Addr{}, strconv.ErrSyntax
	}
	return addr.Unmap(), nil
}
