package screen

import (
	"strings"
	"testing"
	"time"

	"homeserver/internal/status"
)

// sample은 노트북과 비슷한 상태를 만든다. console이 보여 줄 수 없는 글자도 섞여 있다.
func sample() status.Status {
	const GB = 1 << 30
	return status.Status{
		Host:    status.Host{Name: "debianserver", OS: "Debian GNU/Linux 13 (trixie)", Uptime: 273600},
		CPU:     status.CPU{Model: "Intel(R) Core(TM) i5-10210U CPU @ 1.60GHz", Usage: 17, Threads: []float64{34, 3, 12, 9, 2, 0, 100, 0.4}, GHz: 1.8},
		Memory:  status.Memory{Total: 16 * GB, Used: 2 * GB, SwapTotal: 15 * GB, SwapUsed: GB},
		Disks:   []status.Disk{{Path: "/", Used: 2 * GB, Free: 427 * GB}, {Path: "/mnt/사진 백업", Used: GB, Free: GB}},
		Sensors: []status.Sensor{{Name: "CPU", Temp: 52}, {Name: "와이파이", Temp: 44}},
		Battery: &status.Battery{Percent: 80, Hours: 1.5},
		Network: []status.Interface{
			{Name: "wlo1", Kind: "wifi", Up: true, IPs: []string{"192.168.0.10"}, Gateway: "192.168.0.1", Signal: -52},
			{Name: "enp3s0", Kind: "lan"},
		},
		SSH: []status.SSH{{From: "192.168.0.8", Command: "/usr/bin/vim 한글.md"}, {From: "192.168.0.8"}},
		Tmux: []status.TmuxSession{{Name: "agent", Panes: []status.TmuxPane{
			{Command: "claude", Title: "✳ 터널 만들기"}, {Command: "bash"},
		}}},
		Processes: status.Processes{Total: 63, List: []status.Process{
			{PID: 1, User: "root", Command: "/sbin/init"}, {PID: 2431, User: "hyunseop", CPU: 100, Command: "make 한글"},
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

// 창이 아무리 작아도 멈추지 않고, 글자가 창 밖으로 나가지 않아야 한다.
func TestAnySize(t *testing.T) {
	for _, s := range []status.Status{sample(), {}} {
		for _, console := range []bool{true, false} {
			for w := range 130 {
				for h := range 45 {
					c := draw(s, time.Now(), w, h, console)
					if len(c.cells) != w*h {
						t.Fatalf("%dx%d: %d칸을 그림", w, h, len(c.cells))
					}
				}
			}
		}
	}
}

// 콘솔 글꼴에 없는 글자는 모양이 깨지므로 하나도 나가면 안 된다.
func TestConsoleLetters(t *testing.T) {
	text := strings.Join(drawText(sample(), 120, 33), "\n")
	for _, r := range text {
		if r != '\n' && !drawable(r) {
			t.Errorf("콘솔에 없는 글자: %c", r)
		}
	}
	for _, want := range []string{"i5-10210U", "192.168.0.10", "no cable", "port forwarding", "make ??", "100%", "1h 30m left"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q가 화면에 없음\n%s", want, text)
		}
	}
}

func TestState(t *testing.T) {
	online, broken, offline := sample(), sample(), sample()
	broken.Problems = []status.Problem{{Text: "전원이 빠져 있어요", English: "running on battery"}}
	offline.Problems, offline.Network = broken.Problems, []status.Interface{{Name: "wlo1", Kind: "wifi"}}
	for want, s := range map[string]status.Status{
		"debianserver   ONLINE ":                    online,
		"debianserver   ERROR  running on battery ": broken,
		"debianserver   OFFLINE ":                   offline,
	} {
		if line := drawText(s, 120, 33)[0]; !strings.Contains(line, want) {
			t.Errorf("%q가 있어야 함: %s", want, line)
		}
	}
}

// 명령에 ESC를 섞어서 터미널을 조종할 수 없어야 한다.
func TestEscape(t *testing.T) {
	s := sample()
	s.Processes.List[0].Command = "a\x1b]0;제목\a\x1b[2Jb\u009b"
	out := draw(s, time.Now(), 120, 33, false).encode()
	for _, bad := range []string{"\x1b]", "\a", "\x1b[2J", "\u009b"} {
		if strings.Contains(out, bad) {
			t.Errorf("%q가 그대로 나감", bad)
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
		{"한글이름", 6, "한글…"}, // 한글은 두 칸이다
		{"한글이름", 5, "한글…"},
		{"abc", 0, ""},
	} {
		if got := cut(c.text, c.n); got != c.want || width(got) > c.n {
			t.Errorf("cut(%q, %d) = %q, 기대한 것 %q", c.text, c.n, got, c.want)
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
			t.Errorf("shortCommand(%q) = %q, 기대한 것 %q", command, got, want)
		}
	}
}
