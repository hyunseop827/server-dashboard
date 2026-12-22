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

// Interface는 와이파이 카드나 랜 포트 하나다.
type Interface struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"` // wifi, lan, virtual
	Up      bool     `json:"up"`
	IPs     []string `json:"ips"`
	MAC     string   `json:"mac"`     // 공유기에서 IP를 고정할 때 필요하다
	Gateway string   `json:"gateway"` // 이 카드로 닿는 공유기 주소
	Signal  float64  `json:"signal"`  // 와이파이 세기 (dBm). 0에 가까울수록 세다. 모르면 0
	Receive float64  `json:"receive"` // 1초에 받는 바이트
	Send    float64  `json:"send"`    // 1초에 보내는 바이트
}

type traffic struct {
	received, sent uint64
}

// readTraffic은 켜진 뒤로 주고받은 바이트를 읽는다.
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
		if card.Flags&net.FlagLoopback != 0 { // 자기 자신과 통신하는 가짜 카드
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
			// fe80으로 시작하는 주소는 어느 기기에나 있고 접속할 때 쓰지 않는다.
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
	// 연결된 것을 앞에 둔다.
	slices.SortStableFunc(list, func(a, b Interface) int {
		return min(1, len(b.IPs)) - min(1, len(a.IPs))
	})
	return list
}

func interfaceKind(dir, name string) string {
	if exists(dir, name, "wireless") {
		return "wifi"
	}
	if exists(dir, name, "device") { // 실제 장치가 있으면 랜 포트다
		return "lan"
	}
	return "virtual"
}

func exists(path ...string) bool {
	_, err := os.Stat(filepath.Join(path...))
	return err == nil
}

// readGateways는 목적지가 0인 줄(그 밖의 모든 주소)이 어디로 가는지 찾는다. 그곳이 공유기다.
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

// readSignals는 와이파이 카드마다 신호 세기를 읽는다.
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

// parseIP는 /proc/net에 적힌 주소를 읽는다. 192.168.0.1은 0100A8C0으로 적혀 있다.
// 커널이 4바이트씩 묶어서 거꾸로 적기 때문에, 읽을 때 다시 뒤집는다.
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
