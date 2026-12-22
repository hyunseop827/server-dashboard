package status

import (
	"cmp"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// SSH is one SSH connection that is open now.
type SSH struct {
	PID     int     `json:"-"`       // process of sshd that keeps the connection open, 0 if unknown
	From    string  `json:"from"`    // IP of the device that connected
	User    string  `json:"user"`    // account, "" if unknown
	TTY     string  `json:"tty"`     // name of the terminal, "" for connections without a screen such as scp
	Command string  `json:"command"` // program running now, "" if it only forwards a port
	Waiting bool    `json:"waiting"` // the shell is waiting for a command
	Seconds float64 `json:"seconds"` // seconds since it connected
	Path    string  `json:"-"`       // folder of its shell, "" if unknown
}

// readPeers finds everyone who is connected to a port of this computer.
// /proc/net/tcp has one TCP connection on each line.
//
//	sl  local_address  rem_address    st ...
//	 0: 0A00A8C0:0016  0500A8C0:CFDB  01 ...   (0016 is port 22, 01 is connected)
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

// findSSH finds who is doing what on each connection.
//
// sshd starts one program for each connection (usually bash) and tells it the other address in
// the environment variable SSH_CONNECTION. Reading that variable shows which belongs to which.
func findSSH(proc string, peers []netip.AddrPort, processes map[int]process, uptime float64) []SSH {
	list := []SSH{}
	rest := slices.Clone(peers) // connections without a program so far
	var hidden []SSH            // programs without a connection so far
	parents := map[int]bool{}
	for _, p := range processes {
		parents[p.parent] = true
	}
	for _, p := range processes {
		if !isSSHD(processes[p.parent]) {
			continue
		}
		c := SSH{PID: p.parent, User: owner(proc, p.pid), Command: commandLine(proc, frontOf(p, processes)), Seconds: p.age(uptime)}
		c.Waiting = strings.HasPrefix(c.Command, "-") // a login shell starts with -, like "-bash"
		if isSSHD(p) {
			// ssh -N starts no program, so there is only sshd itself. While someone is logging in it says
			// something like "sshd-session: me [priv]".
			if !parents[p.pid] && !strings.HasSuffix(c.Command, "]") {
				hidden = append(hidden, SSH{PID: p.pid, User: c.User, Seconds: c.Seconds})
			}
			continue
		}

		env := readEnv(proc, p.pid)
		c.TTY = strings.TrimPrefix(env["SSH_TTY"], "/dev/")
		c.Path, _ = os.Readlink(filepath.Join(proc, strconv.Itoa(p.pid), "cwd"))
		// "192.168.0.5 53211 192.168.0.10 22": their address and port, my address and port
		if f := strings.Fields(env["SSH_CONNECTION"]); len(f) == 4 {
			peer, _ := netip.ParseAddrPort(net.JoinHostPort(f[0], f[1]))
			c.From = peer.Addr().String()
			rest = slices.DeleteFunc(rest, func(r netip.AddrPort) bool { return r == peer })
			list = append(list, c)
		} else {
			hidden = append(hidden, c)
		}
	}

	// sftp-server, which handles scp and SFTP, hides its variables. Those of sshd and of other accounts
	// cannot be read either. They get the connections that are left, if those all come from one device.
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

// These programs handle connections. Since OpenSSH 9.8 there are several, such as sshd-session.
func isSSHD(p process) bool { return strings.HasPrefix(p.name, "sshd") }

// frontOf finds the program in the foreground of p's terminal. That is what is being done now.
func frontOf(p process, processes map[int]process) process {
	if front, ok := processes[p.foreground]; ok {
		return front
	}
	// In "cat file | less", cat ends first. Find less, which is still there in the same group.
	front := p
	for _, other := range processes {
		if other.group == p.foreground && (front.pid == p.pid || other.pid < front.pid) {
			front = other
		}
	}
	return front
}

// readEnv reads the environment variables of a program: "name=value" with zero bytes in between.
func readEnv(proc string, pid int) map[string]string {
	env := make(map[string]string)
	for _, line := range strings.Split(readText(proc, strconv.Itoa(pid), "environ"), "\x00") {
		if key, value, ok := strings.Cut(line, "="); ok {
			env[key] = value
		}
	}
	return env
}
