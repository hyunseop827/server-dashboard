package screen

import (
	"strings"
	"testing"
	"time"

	"homeserver/internal/status"
)

// korean is two letters that the console cannot show. Each takes up two cells.
const korean = "\ud55c\uae00"

// sample is a state like the one of the laptop, with some letters that the console cannot show.
func sample() status.Status {
	const GB = 1 << 30
	return status.Status{
		Host:    status.Host{Name: "debianserver", OS: "Debian GNU/Linux 13 (trixie)", Uptime: 273600},
		CPU:     status.CPU{Model: "Intel(R) Core(TM) i5-10210U CPU @ 1.60GHz", Usage: 17, Threads: []float64{34, 3, 12, 9, 2, 0, 100, 0.4}, GHz: 1.8},
		Memory:  status.Memory{Total: 16 * GB, Used: 2 * GB, SwapTotal: 15 * GB, SwapUsed: GB},
		Disks:   []status.Disk{{Path: "/", Used: 2 * GB, Free: 427 * GB}, {Path: "/mnt/" + korean + " backup", Used: GB, Free: GB}},
		Sensors: []status.Sensor{{Name: "CPU", Temp: 52}, {Name: "Wi-Fi", Temp: 44}},
		Battery: &status.Battery{Percent: 80, Hours: 1.5},
		Network: []status.Interface{
			{Name: "wlo1", Kind: "wifi", Up: true, IPs: []string{"192.168.0.10"}, Gateway: "192.168.0.1", Signal: -52},
			{Name: "enp3s0", Kind: "lan"},
		},
		SSH: []status.SSH{{From: "192.168.0.8", Command: "/usr/bin/vim " + korean + ".md"}, {From: "192.168.0.8"}},
		Tmux: []status.TmuxSession{{Name: "agent", Panes: []status.TmuxPane{
			{Command: "claude", Title: "✳ Build the tunnel"}, {Command: "bash"},
		}}},
		Processes: status.Processes{Total: 63, List: []status.Process{
			{PID: 1, User: "root", Command: "/sbin/init"}, {PID: 2431, User: "hyunseop", CPU: 100, Command: "make " + korean},
		}},
	}
}

func drawText(s status.Status, width, height int) []string {
	c := draw(s, time.Unix(0, 0), width, height, true)
	var lines []string
	for y := range height {
		var line strings.Builder
		for _, cell := range c.cells[y*width : (y+1)*width] {
			if cell.char != 0 {
				line.WriteRune(cell.char)
			}
		}
		lines = append(lines, line.String())
	}
	return lines
}

// It must not crash in a small window, and no letter may go outside.
func TestAnySize(t *testing.T) {
	for _, s := range []status.Status{sample(), {}} {
		for _, console := range []bool{true, false} {
			for w := range 130 {
				for h := range 45 {
					c := draw(s, time.Now(), w, h, console)
					if len(c.cells) != w*h {
						t.Fatalf("%dx%d: drew %d cells", w, h, len(c.cells))
					}
				}
			}
		}
	}
}

// Letters that the console font does not have look broken, so none may get through.
func TestConsoleLetters(t *testing.T) {
	text := strings.Join(drawText(sample(), 120, 33), "\n")
	for _, r := range text {
		if r != '\n' && !drawable(r) {
			t.Errorf("the console does not have this letter: %c", r)
		}
	}
	for _, want := range []string{"i5-10210U", "192.168.0.10", "no cable", "port forwarding", "make ??", "100%", "1h 30m left"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not on the screen\n%s", want, text)
		}
	}
}

func TestState(t *testing.T) {
	online, broken, offline := sample(), sample(), sample()
	broken.Problems = []string{"running on battery"}
	offline.Problems, offline.Network = broken.Problems, []status.Interface{{Name: "wlo1", Kind: "wifi"}}
	for want, s := range map[string]status.Status{
		"debianserver   ONLINE ":                    online,
		"debianserver   ERROR  running on battery ": broken,
		"debianserver   OFFLINE ":                   offline,
	} {
		if line := drawText(s, 120, 33)[0]; !strings.Contains(line, want) {
			t.Errorf("want %q: %s", want, line)
		}
	}
}

// An ESC inside a command must not control the terminal.
func TestEscape(t *testing.T) {
	s := sample()
	s.Processes.List[0].Command = "a\x1b]0;title\a\x1b[2Jb\u009b"
	out := draw(s, time.Now(), 120, 33, false).encode()
	for _, bad := range []string{"\x1b]", "\a", "\x1b[2J", "\u009b"} {
		if strings.Contains(out, bad) {
			t.Errorf("%q gets through", bad)
		}
	}
}

func TestCut(t *testing.T) {
	for _, c := range []struct {
		text string
		n    int
		want string
	}{
		{"abcdef", 4, "abc…"},
		{korean + korean, 6, korean + "…"}, // each of these takes two cells
		{korean + korean, 5, korean + "…"},
		{"abc", 0, ""},
	} {
		if got := cut(c.text, c.n); got != c.want || width(got) > c.n {
			t.Errorf("cut(%q, %d) = %q, want %q", c.text, c.n, got, c.want)
		}
	}
}

func TestShortCommand(t *testing.T) {
	for command, want := range map[string]string{
		"/usr/bin/vim /tmp/notes.md": "vim /tmp/notes.md",
		"./bin/dashboard -screen":    "dashboard -screen",
		"sshd: /usr/sbin/sshd -D":    "sshd: /usr/sbin/sshd -D",
		"[kworker/0:1-events]":       "[kworker/0:1-events]",
	} {
		if got := shortCommand(command); got != want {
			t.Errorf("shortCommand(%q) = %q, want %q", command, got, want)
		}
	}
}
