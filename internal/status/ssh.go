package status

import (
	"cmp"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// SSH는 지금 연결된 SSH 접속 하나다.
type SSH struct {
	From    string  `json:"from"`    // 접속한 기기의 IP
	User    string  `json:"user"`    // 로그인한 계정. 모르면 빈 문자열
	TTY     string  `json:"tty"`     // 터미널 이름. scp처럼 화면이 없는 접속은 빈 문자열
	Command string  `json:"command"` // 지금 돌고 있는 프로그램. 포트 연결만 하면 빈 문자열
	Waiting bool    `json:"waiting"` // 셸이 명령을 기다리는 중인지
	Seconds float64 `json:"seconds"` // 접속한 지 몇 초
}

// readPeers는 이 컴퓨터의 port에 지금 연결된 상대를 모두 찾는다.
// /proc/net/tcp에는 TCP 연결이 한 줄에 하나씩 있다.
//
//	sl  local_address  rem_address    st ...
//	 0: 0A00A8C0:0016  0500A8C0:CFDB  01 ...   (0016은 22번 포트, 01은 연결됨)
func readPeers(port uint16, paths ...string) []netip.AddrPort {
	var peers []netip.AddrPort
	for _, path := range paths {
		for line := range strings.Lines(readText(path)) {
			f := strings.Fields(line)
			if len(f) < 4 || f[3] != "01" {
				continue
			}
			local, err1 := parseAddrPort(f[1])
			remote, err2 := parseAddrPort(f[2])
			if err1 == nil && err2 == nil && local.Port() == port {
				peers = append(peers, remote)
			}
		}
	}
	return peers
}

func parseAddrPort(s string) (netip.AddrPort, error) {
	host, port, _ := strings.Cut(s, ":")
	addr, err := parseIP(host)
	if err != nil {
		return netip.AddrPort{}, err
	}
	n, err := strconv.ParseUint(port, 16, 16)
	return netip.AddrPortFrom(addr, uint16(n)), err
}

// findSSH는 연결마다 누가 무엇을 하는지 찾는다.
//
// sshd는 접속마다 프로그램을 하나 켜고(보통 bash), 상대의 주소를 SSH_CONNECTION이라는
// 환경 변수로 알려 준다. 그래서 sshd가 켠 프로그램의 환경 변수를 읽으면 연결과 짝지을 수 있다.
func findSSH(proc string, peers []netip.AddrPort, processes map[int]process, uptime float64) []SSH {
	list := []SSH{}
	rest := slices.Clone(peers) // 아직 짝짓지 못한 연결
	var hidden []SSH            // 아직 짝짓지 못한 프로그램
	for _, p := range processes {
		if !isSSHD(processes[p.parent]) || isSSHD(p) {
			continue
		}
		c := SSH{User: owner(proc, p.pid), Command: commandLine(proc, frontOf(p, processes)), Seconds: p.age(uptime)}
		c.Waiting = strings.HasPrefix(c.Command, "-") // 로그인한 셸은 "-bash"처럼 -로 시작한다

		env := readEnv(proc, p.pid)
		c.TTY = strings.TrimPrefix(env["SSH_TTY"], "/dev/")
		// "192.168.0.5 53211 192.168.0.10 22": 상대 주소와 포트, 내 주소와 포트
		if f := strings.Fields(env["SSH_CONNECTION"]); len(f) == 4 {
			peer, _ := netip.ParseAddrPort(net.JoinHostPort(f[0], f[1]))
			c.From = peer.Addr().String()
			rest = slices.DeleteFunc(rest, func(r netip.AddrPort) bool { return r == peer })
			list = append(list, c)
		} else {
			hidden = append(hidden, c)
		}
	}

	// scp와 SFTP를 맡는 sftp-server는 환경 변수를 숨긴다. 다른 계정의 프로그램도 읽을 수 없다.
	// 이런 것은 남은 연결과 짝짓는다. 남은 연결이 모두 같은 기기에서 왔을 때만 확실하다.
	sameDevice := !slices.ContainsFunc(rest, func(r netip.AddrPort) bool { return r.Addr() != rest[0].Addr() })
	for i, peer := range rest {
		var c SSH
		if sameDevice && i < len(hidden) {
			c = hidden[i]
		}
		c.From = peer.Addr().String()
		list = append(list, c)
	}
	slices.SortFunc(list, func(a, b SSH) int {
		return cmp.Or(cmp.Compare(b.Seconds, a.Seconds), cmp.Compare(a.From, b.From))
	})
	return list
}

// 접속을 맡는 프로그램들이다. OpenSSH 9.8부터는 sshd-session처럼 이름이 나뉘었다.
func isSSHD(p process) bool { return strings.HasPrefix(p.name, "sshd") }

// frontOf는 p의 터미널 맨 앞에서 돌고 있는 프로그램을 찾는다. 그것이 지금 하는 일이다.
func frontOf(p process, processes map[int]process) process {
	if front, ok := processes[p.foreground]; ok {
		return front
	}
	// "cat 파일 | less"에서 cat이 먼저 끝난 경우다. 같은 묶음에 남아 있는 less를 찾는다.
	front := p
	for _, other := range processes {
		if other.group == p.foreground && (front.pid == p.pid || other.pid < front.pid) {
			front = other
		}
	}
	return front
}

// readEnv는 프로그램의 환경 변수를 읽는다. "이름=값"이 0바이트로 구분되어 있다.
func readEnv(proc string, pid int) map[string]string {
	env := make(map[string]string)
	for _, line := range strings.Split(readText(proc, strconv.Itoa(pid), "environ"), "\x00") {
		if key, value, ok := strings.Cut(line, "="); ok {
			env[key] = value
		}
	}
	return env
}
