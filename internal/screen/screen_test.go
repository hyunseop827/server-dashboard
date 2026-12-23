package screen

import (
	"errors"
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

// Every tab, the windows, the filter and the signal menu.
var screens = [][]string{
	{"0"}, {"0", "down", "right"}, {"0", "down", "enter", "right"},
	{"1"}, {"2"}, {"2", "down", "enter"}, {"2", "pagedown", "k", "right"},
	{"3", "down"}, {"3", "pagedown", "enter"}, {"3", "/", "s", "s"}, {"3", "/", "?"}, {"3", "down", "k", "down", "enter"},
}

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
					for y := 2; y < h && w >= 8 && h >= 4; y++ { // below the tabs there are always borders
						if left, right := c.cells[y*w].char, c.cells[y*w+w-1].char; !strings.ContainsRune("│┌└", left) || !strings.ContainsRune("│┐┘", right) {
							t.Fatalf("%v in %dx%d: %c and %c are on the borders of row %d", keys, w, h, left, right, y)
						}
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
		{"SSH 2", "vim ??.md", "port forwarding", "TMUX 1", "attached", "↓ choose"},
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
		chosen int   // the row, -1 for none
	}{
		{"3", []int{2431, 2440, 812, 1}, -1},             // by CPU, then by memory
		{"3 s", []int{812, 1, 2431, 2440}, -1},           // by memory
		{"3 s s", []int{1, 812, 2431, 2440}, -1},         // by PID
		{"3 s s s", []int{2431, 2440, 812, 1}, -1},       // by CPU again
		{"3 down down s", []int{812, 1, 2431, 2440}, 3},  // the same process stays chosen
		{"3 down down up", []int{2431, 2440, 812, 1}, 0}, // up from the first one lets go of it
		{"3 down down up up up", []int{2431, 2440, 812, 1}, -1},
		{"3 pagedown down", []int{2431, 2440, 812, 1}, 3},
		{"3 pagedown pageup", []int{2431, 2440, 812, 1}, 0},
		{"3 down 1 3", []int{2431, 2440, 812, 1}, -1},
		{"3 / S S H", []int{812}, -1},
		{"3 / 2 4 3 down", []int{2431}, 0},
		{"3 / r o SPACE i n", []int{1}, -1}, // both words must be there
		{"3 / x down", nil, -1},
		{"3 / x backspace c l enter s", []int{2440}, -1}, // after Enter, s is a command again
		{"3 / x esc", []int{2431, 2440, 812, 1}, -1},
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
		if !slices.Equal(got, c.want) || v.processAt(list) != c.chosen {
			t.Errorf("%s: got %v and row %d, want %v and row %d", c.keys, got, v.processAt(list), c.want, c.chosen)
		}
	}
	// When the chosen process ends, no other one may be chosen in its place.
	v := press(s, "3", "down", "enter", "right")
	s.Processes = s.Processes[:2]
	if v.update(s); v.message != "It has ended" || v.open || v.chosen != 0 {
		t.Errorf("%+v", v)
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
		{"2", ""},
		{"2 up", ""},
		{"2 down", "10"},
		{"2 down down", "11"},
		{"2 down down down", "$0 0"},
		{"2 pagedown down", "$1 0"},
		{"2 pagedown pageup", "10"},
		{"2 down up", ""},
		{"2 down esc", ""},
		{"2 down right", "$0 0"},
		{"2 down down right right", "$1 0"},
		{"2 down down right left left", "11"},
		{"2 down tab left", ""}, // it opens another tab and comes back
		{"2 down 2", ""},
	} {
		if v := press(s, strings.Fields(c.keys)...); v.session != c.want || v.tab != sessionTab {
			t.Errorf("%s: chose %q on tab %d, want %q", c.keys, v.session, v.tab+1, c.want)
		}
	}
	if v := press(s, "2", "right"); v.tab != processTab {
		t.Errorf("tab %d is open", v.tab+1)
	}
	s.Tmux = nil
	if v := press(s, "2", "down", "right"); v.session != "10" || v.tab != sessionTab {
		t.Errorf("without tmux it went to %q on tab %d", v.session, v.tab+1)
	}
	press(status.Status{}, "2", "down", "k", "right", "enter") // nothing is there
}

func TestAboutSession(t *testing.T) {
	now := time.Date(2026, 12, 22, 13, 0, 0, 0, time.Local)
	s := status.Status{
		Time: now,
		SSH:  []status.SSH{{PID: 20, From: "192.168.0.8", User: "me", TTY: "pts/0", Seconds: 3600, Path: "/home/me"}, {PID: 30, From: "192.168.0.9"}},
		Tmux: []status.TmuxSession{{Name: "agent", Created: now.Unix() - 60, Panes: []status.TmuxPane{{PID: 40, Window: "0:make", Path: "/tmp"}, {PID: 50, Window: "1:bash", Path: "/"}}}},
		Processes: []status.Process{
			{PID: 20, Command: "sshd-session: me@pts/0"}, {PID: 22, Parent: 21, Command: "vim notes.md"}, {PID: 21, Parent: 20, Command: "-bash"},
			{PID: 30, Command: "sshd-session: me"}, {PID: 40, Command: "-bash"}, {PID: 41, Parent: 40, Command: "/usr/bin/make all"}, {PID: 50, Command: "-bash"},
		},
	}
	want := [][]fact{
		{{"User", "me"}, {"Since", "2026-12-22 12:00, 1h 0m ago"}, {"TTY", "pts/0"}, {"Directory", "/home/me"}, {"Processes", "sshd-session: me@pts/0"}, {"", "  bash"}, {"", "    vim notes.md"}},
		{{"Since", "2026-12-22 13:00, 0s ago"}, {"Processes", "sshd-session: me"}},
		{{"State", "detached, it runs but nobody has it open"}, {"Since", "2026-12-22 12:59, 1m ago"}, {"0:make", "/tmp"}, {"", "bash"}, {"", "  make all"}, {"1:bash", "/"}, {"", "bash"}},
	}
	for i, session := range sessions(s) {
		if !slices.Equal(session.facts, want[i]) {
			t.Errorf("%s\ngot  %q\nwant %q", session.title, session.facts, want[i])
		}
	}
	text := strings.Join(drawText(press(s, "2", "down", "enter"), s, 120, 33), "\n")
	for _, want := range []string{"┌─ SSH FROM 192.168.0.8 ─", "│ Directory  /home/me  ", "│                vim notes.md  ", "  back      kill  "} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not on the screen\n%s", want, text)
		}
	}
}

func TestAboutProcess(t *testing.T) {
	s := status.Status{ // there is no process -5, so its directory is not known
		Time:      time.Date(2026, 12, 22, 13, 0, 0, 0, time.Local),
		Processes: []status.Process{{PID: 1, Command: "/sbin/init"}, {PID: -5, Parent: 1, User: "me", State: "paused", CPU: 12.34, Memory: 5 << 20, Seconds: 90, Command: "/bin/x " + strings.Repeat("a", infoWidth)}},
	}
	want := []fact{
		{"Command", "/bin/x " + strings.Repeat("a", infoWidth-7)}, {"", "aaaaaaa"}, {"User", "me"}, {"Parent", "1 init"}, {"State", "paused, it goes on after the signal CONT"},
		{"Since", "2026-12-22 12:58, 1m ago"}, {"CPU", "12.3% of one thread"}, {"Memory", "5.0M"},
	}
	if got := aboutProcess(s.Processes[1], s); !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}

	s = sample()
	for keys, want := range map[string]string{
		"3 enter":                  "PROCESSES 4",
		"3 down enter":             "PROCESS 2431",
		"3 down enter enter":       "PROCESSES 4",
		"3 down enter right esc":   "PROCESSES 4",
		"3 down enter k":           "SEND A SIGNAL",
		"3 down k enter esc":       "PROCESSES 4",
		"3 down k enter esc enter": "PROCESS 2431",
	} {
		text := strings.Join(drawText(press(s, strings.Fields(keys)...), s, 120, 33), "\n")
		if !strings.Contains(text, "─ "+want+" ─") || strings.Contains(text, "  back      kill  ") != strings.HasPrefix(want, "PROCESS ") {
			t.Errorf("%s: %s is not open\n%s", keys, want, text)
		}
	}
}

// Instead of running a command as root, the tests write it down here. So they never turn a computer off.
var asked string

func init() {
	asRoot = func(command string) (string, error) {
		asked = command
		return "", nil
	}
}

func TestPower(t *testing.T) {
	s := sample()
	for _, c := range []struct{ keys, want string }{
		{"0 enter right enter", ""}, // nothing is chosen
		{"0 down enter enter", ""},  // no is the first button
		{"0 down enter right left enter", ""},
		{"0 down enter right esc enter", ""},
		{"0 down enter right esc enter enter", ""},
		{"0 down up enter right enter", ""},
		{"0 down 0 enter right enter", ""},
		{"0 down right 3 0 enter right enter", ""},
		{"0 down enter k y", ""},
		{"0 down enter right enter", "/usr/sbin/poweroff"},
		{"0 down right enter right enter", "/usr/sbin/reboot"},
		{"0 down right right left enter tab enter", "/usr/sbin/poweroff"},
		{"3 right down right enter right enter", "/usr/sbin/reboot"}, // it is the tab after 3 and before 1
		{"1 left down enter right enter", "/usr/sbin/poweroff"},
	} {
		asked = ""
		v := press(s, strings.Fields(c.keys)...)
		if v.update(s); asked != c.want || (v.message != "") != (c.want != "") {
			t.Errorf("%s: ran %q and says %q, want %q", c.keys, asked, v.message, c.want)
		}
	}

	defer func(old func(string) (string, error)) { asRoot = old }(asRoot)
	asRoot = func(string) (string, error) { return "sudo: a password is required", errors.New("exit status 1") }
	v := press(s, "0", "down", "enter", "right", "enter")
	if row := drawText(v, s, 120, 33)[1]; !strings.Contains(row, " sudo: a password is required. See README.md   0 Power ") {
		t.Error(row)
	}
}

func TestAboutPower(t *testing.T) {
	s := sample()
	s.Time = time.Date(2026, 12, 22, 13, 0, 0, 0, time.Local)
	since := fact{"Since", "2026-12-19 09:00, 3d 4h ago"}
	if got, want := aboutPower(s), []fact{since, {"SSH", "192.168.0.8  vim " + korean + ".md"}, {"", "192.168.0.8  port forwarding"}, {"tmux", "agent  claude, bash"}}; !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	s.SSH, s.Tmux = nil, nil
	if got, want := aboutPower(s), []fact{since, {"SSH", "nobody is connected"}, {"tmux", "no sessions"}}; !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	text := strings.Join(drawText(press(s, "0", "down", "right", "enter"), s, 120, 33), "\n")
	for _, want := range []string{"─ POWEROFF ─", "─ REBOOT ─", "│ tmux       no sessions ", "Run sudo reboot? All of this ends.", "  no      yes  "} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not on the screen\n%s", want, text)
		}
	}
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
	for _, keys := range []string{
		"2 k right enter", "2 down k enter", "2 down k right left enter", "2 down k tab tab enter", "2 down k right esc enter",
		"2 down enter enter", "2 down enter right enter enter", "2 down enter right enter", "2 down enter right k enter", "2 down k y",
	} {
		if v := press(s, strings.Fields(keys)...); v.message != "" {
			t.Errorf("%s must not end anything: %s", keys, v.message)
		}
	}
	if v := press(s, "2", "down", "down", "down", "enter", "right", "enter", "right", "enter"); v.message != "Killed tmux session three" {
		t.Error(v.message)
	}
	if _, names := read(); names != "one two" {
		t.Errorf("then the tmux sessions are %q", names)
	}
	if v := press(s, "2", "down", "K", "right", "enter"); !strings.HasPrefix(v.message, "Sent TERM to ") {
		t.Error(v.message)
	}
	if err := program.Wait(); err == nil || err.Error() != "signal: terminated" {
		t.Errorf("the program ended with: %v", err)
	}

	// When it ends while the window is open, the window closes and nothing else is chosen.
	v := press(s, "2", "pagedown", "k", "right")
	s.Tmux = s.Tmux[:1]
	if v.update(s); v.message != "It has ended" || v.open || v.session != "" {
		t.Errorf("%+v", v)
	}
	if v.press("enter", s); v.message != "" {
		t.Error(v.message)
	}
}

// Sends real signals to a program that this test starts.
func TestSignals(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs /proc")
	}
	program := exec.Command("sleep", "60")
	program.Dir = "/usr"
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
	if got := target.Directory(); got != "/usr" {
		t.Errorf("sleep is in %q", got)
	}
	send := func(keys ...string) string {
		v := press(status.Status{Processes: []status.Process{target}}, append([]string{"3", "down", "k"}, keys...)...)
		return v.message
	}

	for _, keys := range [][]string{{"right", "enter"}, {"enter", "enter"}, {"enter", "right", "left", "enter"}, {"enter", "right", "esc", "enter"}, {"enter", "y"}} {
		if message := send(keys...); message != "" {
			t.Errorf("%q must not send anything: %s", keys, message)
		}
	}
	if got, want := send("down", "down", "down", "down", "enter", "right", "enter"), "Sent STOP to "; !strings.HasPrefix(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	time.Sleep(50 * time.Millisecond)
	if state := find().State; state != "paused" {
		t.Errorf("after STOP it is %s", state)
	}
	send("esc", "enter", "right", "enter", "down", "enter", "right", "enter") // from the window: kill, then KILL
	if err := program.Wait(); err == nil || err.Error() != "signal: killed" {
		t.Errorf("after KILL it ended with: %v", err)
	}
	if got, want := send("enter", "right", "enter"), "It has already ended: TERM to "; !strings.HasPrefix(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	// The number of an ended process can go to a new one, which must not get the signal.
	// Here the PID is the one of this test, and the start time is the one of sleep.
	target.PID = os.Getpid()
	if got, want := send("down", "enter", "right", "enter"), "It has already ended: KILL to "; !strings.HasPrefix(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Every logo is made of ASCII letters, and has a second color in it and in its name.
// At the start of a turn it looks exactly as in its file. At any other time there is also something to see.
func TestLogo(t *testing.T) {
	list := slices.Clone(logos)
	for _, p := range powers {
		if p.sign.id != p.name {
			t.Errorf("%s has the sign of %s", p.name, p.sign.id)
		}
		list = append(list, p.sign)
	}
	for _, l := range list {
		height := len(l.body)
		c := newCanvas(logoWidth, height+1+nameHeight, true)
		drawLogo(c.all(), l, height, time.UnixMilli(0))
		used := map[bool]map[color]bool{false: {}, true: {}} // the colors of the logo and of the name
		for y, row := range append(append(slices.Clone(l.body), nil), l.name...) {
			for x, want := range row {
				if got := c.cells[y*c.width+(c.width-len(row))/2+x]; got.char != want.char || got.char != ' ' && got.color != want.color {
					t.Fatalf("%s, row %d, column %d: got %c in color %d, want %c in color %d", l.id, y, x, got.char, got.color, want.char, want.color)
				}
				if want.char < ' ' || want.char > '~' || int(want.color) >= len(palette) {
					t.Fatalf("%s, row %d, column %d: %c in color %d", l.id, y, x, want.char, want.color)
				}
				if want.char != ' ' {
					used[y > height][want.color] = true
				}
			}
		}
		if logo, name := len(used[false]), len(used[true]); logo < 2 || name < 2 {
			t.Errorf("%s has %d colors, and its name %d", l.id, logo, name)
		}
		for i := range 100 {
			c := newCanvas(logoWidth, height, true) // no room for the name
			drawLogo(c.all(), l, height, time.UnixMilli(int64(i)*137))
			for y, row := range rows(c) {
				if strings.TrimSpace(row) == "" {
					t.Errorf("%s: row %d of picture %d is empty", l.id, y, i)
				}
			}
		}
	}
}

// When another logo is chosen, only its own place changes, and every name starts in the same row.
func TestLogoPlace(t *testing.T) {
	first := draw(view{}, sample(), time.UnixMilli(0), 120, 33, true)
	for n, l := range logos {
		c := draw(view{logo: n}, sample(), time.UnixMilli(0), 120, 33, true)
		for i, cell := range c.cells {
			if inside := i%120 >= 2 && i%120 < 2+logoWidth+8 && i/120 >= 3 && i/120 < 32; !inside && cell != first.cells[i] {
				t.Fatalf("%s changes row %d, column %d", l.id, i/120, i%120)
			}
		}
		if row := string([]rune(rows(c)[2+1+1+logoHeight+1+1])[2 : 2+logoWidth+8]); strings.TrimSpace(row) == "" {
			t.Errorf("the name of %s is not in its place", l.id)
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
		{"abcd", 4, "abcd"},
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
