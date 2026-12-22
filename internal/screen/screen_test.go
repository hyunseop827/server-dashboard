package screen

import (
	"os"
	"os/exec"
	"runtime"
	"slices"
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
		SSH: []status.SSH{{PID: 812, From: "192.168.0.8", Command: "/usr/bin/vim " + korean + ".md"}, {From: "192.168.0.8"}},
		Tmux: []status.TmuxSession{{Name: "agent", Attached: true, Panes: []status.TmuxPane{
			{Command: "claude", Title: "✳ Build the tunnel"}, {Command: "bash"},
		}}},
		Processes: []status.Process{
			{PID: 1, User: "root", Memory: 3, Command: "/sbin/init"},
			{PID: 812, User: "root", Memory: 9, Command: "/usr/sbin/sshd -D"},
			{PID: 2431, User: "hyunseop", CPU: 100, Command: "make " + korean},
			{PID: 2440, User: "hyunseop", CPU: 5, Command: "claude"},
		},
	}
}

// press returns the view after these keys.
func press(s status.Status, keys ...string) view {
	var v view
	for _, key := range keys {
		v.press(key, s)
	}
	return v
}

func drawText(v view, s status.Status, width, height int) []string {
	return rows(draw(v, s, time.Unix(0, 0), width, height, true))
}

func rows(c *canvas) []string {
	var lines []string
	for y := range c.height {
		var line strings.Builder
		for _, cell := range c.cells[y*c.width : (y+1)*c.width] {
			if cell.char != 0 {
				line.WriteRune(cell.char)
			}
		}
		lines = append(lines, line.String())
	}
	return lines
}

// Every tab, the question, the filter and the signal menu.
var screens = [][]string{{"1"}, {"2"}, {"2", "down", "k"}, {"3", "down"}, {"3", "/", "s", "s"}, {"3", "/", "?"}, {"3", "k", "down", "enter"}}

// It must not crash in a small window, and no letter may go outside.
func TestAnySize(t *testing.T) {
	for _, s := range []status.Status{sample(), {}} {
		for _, keys := range screens {
			v := press(s, keys...)
			for w := 0; w < 130; w += 1 + w/20 {
				for h := 0; h < 45; h += 1 + h/10 {
					c := draw(v, s, time.Now(), w, h, w%2 == 0)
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
	for i, want := range [][]string{
		{"i5-10210U", "192.168.0.10", "no cable", "100%", "1h 30m left"},
		{"SSH 2", "vim ??.md", "port forwarding", "TMUX 1", "attached", "k end"},
		{"make ??", "CPU%↓"},
	} {
		text := strings.Join(drawText(view{tab: i}, sample(), 120, 33), "\n")
		for _, r := range text {
			if r != '\n' && !drawable(r) {
				t.Errorf("the console does not have this letter: %c", r)
			}
		}
		for _, want := range want {
			if !strings.Contains(text, want) {
				t.Errorf("%q is not on the screen\n%s", want, text)
			}
		}
	}
}

func TestState(t *testing.T) {
	online, broken, offline := sample(), sample(), sample()
	online.Battery.PluggedIn = true
	broken.Problems = []string{"service failed: home_agent"}
	offline.Network = []status.Interface{{Name: "wlo1", Kind: "wifi"}}
	for want, s := range map[string]status.Status{
		"debianserver   ONLINE  (AC)  ":                                 online,
		"debianserver   ERROR  (battery)  service failed: home_agent  ": broken,
		"debianserver   OFFLINE  (battery)  ":                           offline,
	} {
		line := drawText(view{}, s, 120, 33)[0]
		if !strings.Contains(line, want) || !strings.Contains(line, "   uptime: 3d 4h   ") {
			t.Errorf("want %q: %s", want, line)
		}
	}
}

// An ESC inside a command must not control the terminal.
func TestEscape(t *testing.T) {
	s := sample()
	s.Processes[0].Command = "a\x1b]0;title\a\x1b[2Jb\u009b"
	out := draw(view{tab: processTab}, s, time.Now(), 120, 33, false).encode(nil)
	for _, bad := range []string{"\x1b]", "\a", "\x1b[2J", "\u009b"} {
		if strings.Contains(out, bad) {
			t.Errorf("%q gets through", bad)
		}
	}
}

// Only what is different from the last board may be sent.
func TestChanges(t *testing.T) {
	board := func(text string) *canvas {
		c := newCanvas(8, 2, true)
		c.all().put(0, 1, white, text)
		return c
	}
	for _, c := range []struct{ before, after, want string }{
		{"abcdef", "abcdef", ""},
		{"abcdef", "abXYef", "\x1b[2;3H\x1b[0;37mXY"},
		{"abcdef", "Xbcdef", "\x1b[2;1H\x1b[0;37mX"},
		{"abcdef", "abc", "\x1b[2;4H\x1b[0;30m   "}, // empty cells are black
	} {
		if got := board(c.after).encode(board(c.before)); got != c.want {
			t.Errorf("%q to %q: sent %q, want %q", c.before, c.after, got, c.want)
		}
	}
}

func TestKeys(t *testing.T) {
	// 3, up, page down, F1 (which does nothing), Esc, a letter of two bytes, Enter, backspace
	got := parseKeys("3\x1b[A\x1b[6~\x1b[[A\x1b\u00e9\n\x7f")
	want := []string{"3", "up", "pagedown", "esc", "\u00e9", "enter", "backspace"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestProcessList(t *testing.T) {
	s := sample()
	for _, c := range []struct {
		keys   string
		want   []int // PIDs
		chosen int   // the row
	}{
		{"3", []int{2431, 2440, 812, 1}, 0},                    // by CPU, then by memory
		{"3 s", []int{812, 1, 2431, 2440}, 0},                  // by memory
		{"3 s s", []int{1, 812, 2431, 2440}, 0},                // by PID
		{"3 s s s", []int{2431, 2440, 812, 1}, 0},              // by CPU again
		{"3 down s", []int{812, 1, 2431, 2440}, 3},             // the same process stays chosen
		{"3 down down up up up", []int{2431, 2440, 812, 1}, 0}, // stops at the ends
		{"3 pagedown", []int{2431, 2440, 812, 1}, 3},
		{"3 / S S H", []int{812}, 0},
		{"3 / 2 4 3", []int{2431}, 0},
		{"3 / r o SPACE i n", []int{1}, 0}, // both words must be there
		{"3 / x", nil, 0},
		{"3 / x backspace c l enter s", []int{2440}, 0}, // after Enter, s is a command again
		{"3 / x esc", []int{2431, 2440, 812, 1}, 0},
	} {
		keys := strings.Fields(c.keys)
		if i := slices.Index(keys, "SPACE"); i >= 0 {
			keys[i] = " "
		}
		v := press(s, keys...)
		var got []int
		list := v.list(s.Processes)
		for _, p := range list {
			got = append(got, p.PID)
		}
		if !slices.Equal(got, c.want) || v.position(list) != c.chosen {
			t.Errorf("%s: got %v and row %d, want %v and row %d", c.keys, got, v.position(list), c.want, c.chosen)
		}
	}
}

func TestChooseSession(t *testing.T) {
	s := status.Status{
		// The first two are programs on the same connection. For the third one it is not known what to end.
		SSH:       []status.SSH{{PID: 10}, {PID: 10}, {From: "192.168.0.8"}, {PID: 11}},
		Processes: []status.Process{{PID: 1}, {PID: 10}, {PID: 11}},
		Tmux:      []status.TmuxSession{{ID: "$0"}, {ID: "$1"}},
	}
	for _, c := range []struct{ keys, want string }{
		{"2", "10"},
		{"2 up", "10"},
		{"2 down", "11"},
		{"2 down down", "$0 0"},
		{"2 pagedown down", "$1 0"},
		{"2 pagedown up up up", "10"},
	} {
		v := press(s, strings.Fields(c.keys)...)
		if got := sessions(s)[v.currentSession(sessions(s))].id; got != c.want {
			t.Errorf("%s: chose %q, want %q", c.keys, got, c.want)
		}
	}
	press(status.Status{}, "2", "down", "k", "y") // nothing is there
}

// Ends a real program, as if it were sshd, and a real tmux session. This test starts both.
func TestEndSession(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil || runtime.GOOS != "linux" {
		t.Skip("needs /proc and tmux")
	}
	program := exec.Command("sleep", "60")
	if err := program.Start(); err != nil {
		t.Fatal(err)
	}
	defer program.Process.Kill()

	// Another folder means another tmux, so this cannot reach the sessions of the person who runs the test.
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_TMPDIR", t.TempDir())
	defer exec.Command("tmux", "kill-server").Run()
	for _, name := range []string{"one", "two", "three"} {
		if out, err := exec.Command("tmux", "new", "-d", "-s", name, "sleep 60").CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	read := func() (status.Status, string) {
		s := status.NewMonitor(22).Last()
		s.SSH = []status.SSH{{PID: program.Process.Pid, From: "192.168.0.8"}}
		var names []string
		for _, session := range s.Tmux {
			names = append(names, session.Name)
		}
		return s, strings.Join(names, " ")
	}

	s, names := read()
	if names != "one three two" {
		t.Fatalf("the tmux sessions are %q", names)
	}
	for _, keys := range []string{"2 k", "2 k n y", "2 k esc y", "2 k enter", "2 y"} {
		if v := press(s, strings.Fields(keys)...); v.message != "" {
			t.Errorf("%s must not end anything: %s", keys, v.message)
		}
	}
	if v := press(s, "2", "down", "down", "k", "y"); v.message != "Ended tmux session three" {
		t.Error(v.message)
	}
	if _, names := read(); names != "one two" {
		t.Errorf("then the tmux sessions are %q", names)
	}
	if v := press(s, "2", "k", "y"); !strings.HasPrefix(v.message, "Sent TERM to ") {
		t.Error(v.message)
	}
	if err := program.Wait(); err == nil || err.Error() != "signal: terminated" {
		t.Errorf("the program ended with: %v", err)
	}

	// When it ends while the question is open, nothing else may be ended.
	v := press(s, "2", "pagedown", "k")
	s.Tmux = s.Tmux[:1]
	if v.press("y", s); v.message != "It has already ended: tmux session two" {
		t.Error(v.message)
	}
}

// Sends real signals to a program that this test starts.
func TestSignals(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs /proc")
	}
	program := exec.Command("sleep", "60")
	if err := program.Start(); err != nil {
		t.Fatal(err)
	}
	defer program.Process.Kill()
	find := func() status.Process {
		list := status.NewMonitor(22).Last().Processes
		i := slices.IndexFunc(list, func(p status.Process) bool { return p.PID == program.Process.Pid })
		if i < 0 {
			t.Fatal("sleep is not in the list")
		}
		return list[i]
	}
	target := find()
	send := func(keys ...string) string {
		v := press(status.Status{Processes: []status.Process{target}}, append([]string{"3", "k"}, keys...)...)
		return v.message
	}

	for _, keys := range [][]string{{"enter"}, {"y"}, {"enter", "n"}, {"enter", "enter"}, {"enter", "esc", "y"}} {
		if message := send(keys...); message != "" {
			t.Errorf("%q must not send anything: %s", keys, message)
		}
	}
	if got, want := send("down", "down", "down", "down", "enter", "y"), "Sent STOP to "; !strings.HasPrefix(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	time.Sleep(50 * time.Millisecond)
	if state := find().State; state != "paused" {
		t.Errorf("after STOP it is %s", state)
	}
	send("down", "enter", "y") // KILL
	if err := program.Wait(); err == nil || err.Error() != "signal: killed" {
		t.Errorf("after KILL it ended with: %v", err)
	}
	if got, want := send("enter", "y"), "It has already ended: TERM to "; !strings.HasPrefix(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	// The number of an ended process can go to a new one, which must not get the signal.
	// Here the PID is the one of this test, and the start time is the one of sleep.
	target.PID = os.Getpid()
	if got, want := send("down", "enter", "y"), "It has already ended: KILL to "; !strings.HasPrefix(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// At the start of a turn a logo looks exactly as in its file. At any other time there is also something to see.
func TestLogo(t *testing.T) {
	for _, l := range logos {
		width, height := max(len(l.body[0]), len(l.name[0])), len(l.body)+1+len(l.name)
		if len(l.name[0]) > len(l.body[0])+8 || height > 29 {
			t.Errorf("%s does not fit on the laptop screen", l.id)
		}
		c := newCanvas(width, height, true)
		drawLogo(c.all(), l, time.UnixMilli(0))
		for y, row := range append(append(slices.Clone(l.body), nil), l.name...) {
			for x, want := range row {
				got := c.cells[y*width+(width-len(row))/2+x]
				if got.char != want.char || got.char != ' ' && got.color != want.color || !drawable(got.char) || got.color > white {
					t.Fatalf("%s, row %d, column %d: got %c in color %d, want %c in color %d", l.id, y, x, got.char, got.color, want.char, want.color)
				}
			}
		}
		for i := range 100 {
			c := newCanvas(width, len(l.body), true) // no room for the name
			drawLogo(c.all(), l, time.UnixMilli(int64(i)*137))
			for y, row := range rows(c) {
				if strings.TrimSpace(row) == "" {
					t.Errorf("%s: row %d of picture %d is empty", l.id, y, i)
				}
			}
		}
	}
}

func TestOwnLogo(t *testing.T) {
	for _, c := range []struct{ ids, want string }{
		{"debian", "debian"},
		{"neon ubuntu debian", "ubuntu"}, // the closest one that is there
		{"templeos", "linux"},
		{"", "linux"},
	} {
		if got := logos[ownLogo(strings.Fields(c.ids))].id; got != c.want {
			t.Errorf("%q: got %s, want %s", c.ids, got, c.want)
		}
	}
	s := sample()
	s.Host.IDs = []string{"debian"}
	if v := press(s, "down", "down", "up", "2", "down"); v.logo%len(logos) != 1 { // on the other tabs it stays
		t.Errorf("it went on by %d logos", v.logo%len(logos))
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
