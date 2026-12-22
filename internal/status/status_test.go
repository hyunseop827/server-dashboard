package status

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// makeFiles makes a folder that looks like /proc or /sys, so the tests also run on a Mac.
func makeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func check(t *testing.T, name string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s\ngot  %+v\nwant %+v", name, got, want)
	}
}

func TestCPUUsage(t *testing.T) {
	// In 1 second thread 0 worked half of the time. Thread 1 was idle or waited for the disk.
	dir := makeFiles(t, map[string]string{
		"before": "cpu  100 0 100 800 0 0 0 0 0 0\ncpu0 50 0 50 400 0 0 0 0 0 0\ncpu1 50 0 50 400 0 0 0 0 0 0\nintr 1 2 3\n",
		"now":    "cpu  130 0 120 920 30 0 0 0 0 0\ncpu0 80 0 70 450 0 0 0 0 0 0\ncpu1 50 0 50 470 30 0 0 0 0 0\nintr 1 2 3\n",
	})
	before := counters{cpu: readCPUTimes(filepath.Join(dir, "before"))}
	now := counters{cpu: readCPUTimes(filepath.Join(dir, "now"))}
	c := readCPU(before, now)
	check(t, "whole CPU", c.Usage, 25.0)
	check(t, "threads", c.Threads, []float64{50, 0})
}

func TestMemory(t *testing.T) {
	dir := makeFiles(t, map[string]string{"meminfo": `MemTotal:       16000000 kB
MemFree:         1000000 kB
MemAvailable:   14000000 kB
SwapTotal:       8000000 kB
SwapFree:        7000000 kB
`})
	// It must use what is available (MemAvailable), not what is completely empty (MemFree).
	check(t, "memory", readMemory(filepath.Join(dir, "meminfo")), Memory{
		Total: 16000000 * 1024, Used: 2000000 * 1024, SwapTotal: 8000000 * 1024, SwapUsed: 1000000 * 1024,
	})
	check(t, "no file", readMemory(filepath.Join(dir, "none")), Memory{})
}

func TestSensors(t *testing.T) {
	dir := makeFiles(t, map[string]string{
		"hwmon0/name":        "acpitz\n",
		"hwmon0/temp1_input": "27800\n",
		"hwmon1/name":        "nvme\n",
		"hwmon1/temp1_input": "38850\n",
		"hwmon1/temp1_label": "Composite\n",
		"hwmon1/temp2_input": "45850\n",
		"hwmon1/temp2_label": "Sensor 1\n",
		"hwmon2/name":        "coretemp\n",
		"hwmon2/temp1_input": "52000\n",
		"hwmon2/temp1_label": "Package id 0\n",
		"hwmon2/temp2_input": "51000\n",
		"hwmon2/temp2_label": "Core 0\n",
		"hwmon3/name":        "iwlwifi_1\n",
		"hwmon3/temp1_input": "", // cannot be read while it is off
		"hwmon4/name":        "BAT0\n",
	})
	check(t, "temperature", readSensors(dir), []Sensor{{"CPU", 52}, {"SSD", 38.85}, {"Board", 27.8}})
}

func TestBattery(t *testing.T) {
	plugged := makeFiles(t, map[string]string{
		"AC/type":                 "Mains\n",
		"AC/online":               "1\n",
		"BAT0/type":               "Battery\n",
		"BAT0/capacity":           "80\n",
		"BAT0/status":             "Not charging\n",
		"BAT0/energy_full":        "40000000\n",
		"BAT0/energy_full_design": "50000000\n",
		"BAT0/energy_now":         "32000000\n",
		"BAT0/power_now":          "0\n",
		"mouse/type":              "Battery\n",
		"mouse/scope":             "Device\n",
		"mouse/capacity":          "5\n",
	})
	check(t, "plugged in", readBattery(plugged), &Battery{Percent: 80, Status: "Not charging", PluggedIn: true, Health: 80})

	unplugged := makeFiles(t, map[string]string{
		"ADP1/type":               "Mains\n",
		"ADP1/online":             "0\n",
		"BAT1/type":               "Battery\n",
		"BAT1/capacity":           "50\n",
		"BAT1/status":             "Discharging\n",
		"BAT1/charge_full":        "4000000\n",
		"BAT1/charge_full_design": "4000000\n",
		"BAT1/charge_now":         "2000000\n",
		"BAT1/current_now":        "1000000\n",
	})
	check(t, "unplugged", readBattery(unplugged), &Battery{Percent: 50, Status: "Discharging", Health: 100, Hours: 2})

	if b := readBattery(t.TempDir()); b != nil {
		t.Errorf("without a battery this must be nil: %+v", b)
	}
}

func TestNetworkFiles(t *testing.T) {
	dir := makeFiles(t, map[string]string{
		"route": "Iface\tDestination\tGateway \tFlags\n" +
			"wlo1\t0000A8C0\t00000000\t0001\n" +
			"wlo1\t00000000\t0100A8C0\t0003\n",
		"wireless": "Inter-| sta-|   Quality        |   Discarded packets\n" +
			" face | tus | link level noise |  nwid  crypt   frag\n" +
			" wlo1: 0000   58.  -52.  -256        0      0      0\n",
		"net/wlo1/wireless/status":     "",
		"net/enp3s0/device/vendor":     "",
		"net/docker0/bridge/bridge_id": "",
	})
	check(t, "router", readGateways(filepath.Join(dir, "route")), map[string]string{"wlo1": "192.168.0.1"})
	check(t, "Wi-Fi strength", readSignals(filepath.Join(dir, "wireless")), map[string]float64{"wlo1": -52})
	for name, want := range map[string]string{"wlo1": "wifi", "enp3s0": "lan", "docker0": "virtual"} {
		check(t, name, interfaceKind(filepath.Join(dir, "net"), name), want)
	}
}

func TestPeers(t *testing.T) {
	head := "  sl  local_address rem_address   st tx_queue rx_queue\n"
	dir := makeFiles(t, map[string]string{
		"tcp": head +
			"   0: 00000000:0016 00000000:0000 0A 00000000:00000000\n" + // waiting for connections
			"   1: 0A00A8C0:0016 0500A8C0:CFDB 01 00000000:00000000\n" + // connected
			"   2: 0A00A8C0:0016 0600A8C0:CFDC 06 00000000:00000000\n" + // already ended
			"   3: 0A00A8C0:9C40 0101A8C0:0016 01 00000000:00000000\n", // this computer connected to another one
		"tcp6": head +
			"   0: 0000000000000000FFFF00000A00A8C0:0016 0000000000000000FFFF00000700A8C0:0001 01\n" +
			"   1: B80D0120000000000000000001000000:0016 B80D0120000000000000000002000000:0002 01\n",
	})
	check(t, "peers", readPeers(22, filepath.Join(dir, "tcp"), filepath.Join(dir, "tcp6")), []netip.AddrPort{
		netip.MustParseAddrPort("192.168.0.5:53211"),
		netip.MustParseAddrPort("192.168.0.7:1"),
		netip.MustParseAddrPort("[2001:db8::2]:2"),
	})
}

// stat makes a line that looks like /proc/PID/stat.
func stat(pid int, name string, parent, group, foreground int, ticks, started uint64) string {
	return fmt.Sprintf("%d (%s) S %d %d %d 34816 %d 4194304 1 2 3 4 %d 0 0 0 20 0 1 0 %d 9999 100 0 0 0\n",
		pid, name, parent, group, group, foreground, ticks, started)
}

func TestParseProcess(t *testing.T) {
	// Names with brackets and spaces must work too.
	p, ok := parseProcess(stat(7, "a) S 1 (b", 1, 7, 70, 250, 5000))
	page := uint64(os.Getpagesize())
	check(t, "process", p, process{parent: 1, group: 7, foreground: 70, name: "a) S 1 (b", state: "S", ticks: 250, started: 5000, memory: 100 * page})
	check(t, "ok", ok, true)
	check(t, "age", p.age(60), 10.0)
	for _, bad := range []string{"", "7 (bash", "7 (bash) S 1", ")("} {
		if _, ok := parseProcess(bad); ok {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestFindSSH(t *testing.T) {
	env := func(port int, tty string) string {
		s := fmt.Sprintf("USER=hyunseop\x00SSH_CONNECTION=192.168.0.5 %d 192.168.0.10 22\x00", port)
		if tty != "" {
			s += "SSH_TTY=/dev/" + tty + "\x00"
		}
		return s
	}
	dir := makeFiles(t, map[string]string{
		"100/stat": stat(100, "sshd", 1, 100, -1, 0, 0),
		// a terminal that waits for a command
		"200/stat": stat(200, "sshd-session", 100, 200, -1, 0, 0),
		"201/stat": stat(201, "bash", 200, 201, 201, 0, 1000), "201/cmdline": "-bash\x00", "201/environ": env(1001, "pts/0"),
		// a terminal with vim open
		"300/stat": stat(300, "sshd-session", 100, 300, -1, 0, 0),
		"301/stat": stat(301, "bash", 300, 301, 302, 0, 2000), "301/cmdline": "-bash\x00", "301/environ": env(1002, "pts/1"),
		"302/stat": stat(302, "vim", 301, 302, 302, 0, 2500), "302/cmdline": "vim\x00notes.md\x00",
		// a terminal with "cat file | less" where cat (402) has ended first
		"400/stat": stat(400, "sshd-session", 100, 400, -1, 0, 0),
		"401/stat": stat(401, "bash", 400, 401, 402, 0, 3000), "401/cmdline": "-bash\x00", "401/environ": env(1003, "pts/2"),
		"403/stat": stat(403, "less", 401, 402, 402, 0, 3500), "403/cmdline": "less\x00",
		// scp. Its variables cannot be read
		"500/stat": stat(500, "sshd-session", 100, 500, -1, 0, 0),
		"501/stat": stat(501, "sftp-server", 500, 501, -1, 0, 4000), "501/cmdline": "/usr/lib/openssh/sftp-server\x00",
		// someone who is logging in. This does not count yet
		"600/stat": stat(600, "sshd-session", 100, 600, -1, 0, 0), "600/cmdline": "sshd-session: me [priv]\x00",
		"601/stat": stat(601, "sshd-auth", 600, 601, -1, 0, 0), "601/cmdline": "sshd-auth: me [net]\x00",
		// port forwarding with ssh -N, which starts no program
		"700/stat": stat(700, "sshd-session", 100, 700, -1, 0, 0), "700/cmdline": "sshd-session: me [priv]\x00",
		"701/stat": stat(701, "sshd-session", 700, 701, -1, 0, 5000), "701/cmdline": "sshd-session: me\x00",
	})
	if err := os.Symlink("/home/me", filepath.Join(dir, "201/cwd")); err != nil {
		t.Fatal(err)
	}
	var peers []netip.AddrPort
	for port := range uint16(5) {
		peers = append(peers, netip.AddrPortFrom(netip.MustParseAddr("192.168.0.5"), 1001+port))
	}
	me := owner(dir, 201)
	want := []SSH{
		{PID: 200, From: "192.168.0.5", User: me, TTY: "pts/0", Command: "-bash", Waiting: true, Seconds: 90, Path: "/home/me"},
		{PID: 300, From: "192.168.0.5", User: me, TTY: "pts/1", Command: "vim notes.md", Seconds: 80},
		{PID: 400, From: "192.168.0.5", User: me, TTY: "pts/2", Command: "less", Seconds: 70},
		{PID: 500, From: "192.168.0.5", User: me, Command: "/usr/lib/openssh/sftp-server", Seconds: 60},
		{PID: 701, From: "192.168.0.5", User: me, Seconds: 50},
	}
	check(t, "one device", findSSH(dir, peers, readProcesses(dir), 100), want)

	// If the connections that are left come from different devices, nobody knows which is scp.
	// It must not guess.
	peers[4] = netip.MustParseAddrPort("192.168.0.6:1005")
	want = append(want[:3:3], SSH{From: "192.168.0.5"}, SSH{From: "192.168.0.6"})
	check(t, "two devices", findSSH(dir, peers, readProcesses(dir), 100), want)
}

func TestListProcesses(t *testing.T) {
	dir := makeFiles(t, map[string]string{
		"2/stat":  stat(2, "kthreadd", 0, 0, -1, 0, 0),
		"3/stat":  stat(3, "kworker/0:1", 2, 0, -1, 0, 0),
		"4/stat":  stat(4, "kworker/1:1", 2, 0, -1, 20, 0),
		"10/stat": stat(10, "busy", 1, 10, -1, 500, 0), "10/cmdline": "/usr/bin/busy\x00--all\x00",
		"11/stat": stat(11, "new", 1, 11, -1, 100, 0), "11/cmdline": "new\x00",
	})
	start := time.Now()
	before := counters{time: start, process: map[int]uint64{10: 300}}
	now := counters{time: start.Add(2 * time.Second)}
	processes := readProcesses(dir)
	processes[12] = process{pid: 12, name: "ended"} // its files are gone already
	usage := make(map[string]float64)
	for _, p := range listProcesses(dir, before, now, processes, 100) {
		check(t, "state", p.State, "sleeping")
		check(t, "parent", p.Parent, processes[p.PID].parent)
		usage[p.Command] = p.CPU
	}
	// In 2 seconds busy used 2 seconds of CPU, and new, which just started, used 1.
	// Kernel workers are only there while they do something.
	check(t, "CPU", usage, map[string]float64{"/usr/bin/busy --all": 100, "new": 50, "[kworker/1:1]": 10})
}

func TestParseTmux(t *testing.T) {
	out := "agent\t1\t100\t0:claude\tclaude\t✳ Build the tunnel\t/home/me/a b\t200\t$2\t41\n" +
		"agent\t1\t100\t0:claude\tbash\tserver\t/home/me\t200\t$2\t41\n" + // the name of the computer means that nobody set a title
		"build\t0\t150\t0:make\tmake\t\t/tmp\t160\t$0\t43\n" +
		"a strange line\n"
	check(t, "tmux", parseTmux(out, "server"), []TmuxSession{
		{ID: "$2", Name: "agent", Attached: true, Created: 100, Panes: []TmuxPane{
			{PID: 41, Window: "0:claude", Command: "claude", Title: "✳ Build the tunnel", Path: "/home/me/a b", Active: 200},
			{PID: 41, Window: "0:claude", Command: "bash", Path: "/home/me", Active: 200},
		}},
		{ID: "$0", Name: "build", Created: 150, Panes: []TmuxPane{
			{PID: 43, Window: "0:make", Command: "make", Path: "/tmp", Active: 160},
		}},
	})
}

func TestRate(t *testing.T) {
	check(t, "normal", rate(100, 300, 2*time.Second), 100.0)
	check(t, "counting from 0 again", rate(300, 100, 2*time.Second), 0.0)
	check(t, "no time passed", rate(100, 300, 0), 0.0)
}

func TestAddPoint(t *testing.T) {
	var history []Point
	for i := range historySize + 5 {
		history = addPoint(history, Point{CPU: float64(i)})
	}
	check(t, "points kept", len(history), historySize)
	check(t, "oldest", history[0].CPU, 5.0)
	check(t, "newest", history[historySize-1].CPU, float64(historySize+4))
}

func TestProblems(t *testing.T) {
	good := func() *Status {
		return &Status{
			Memory:  Memory{Total: 100, Used: 90},
			Disks:   []Disk{{Path: "/", Used: 90, Free: 10}},
			Sensors: []Sensor{{cpuSensor, 94}, {ssdSensor, 79}, {"Wi-Fi", 95}},
			Battery: &Battery{Percent: 5, PluggedIn: true},
		}
	}
	check(t, "all is well", findProblems(good(), nil), []string{})
	unplugged := good()
	unplugged.Battery.PluggedIn = false // shown next to the state, but not as an error
	check(t, "on battery", findProblems(unplugged, nil), []string{})
	check(t, "computer without a battery", findProblems(&Status{}, nil), []string{})

	for want, change := range map[string]func(*Status){
		"CPU is hot: 95°C":       func(s *Status) { s.Sensors[0].Temp = 95 },
		"SSD is hot: 80°C":       func(s *Status) { s.Sensors[1].Temp = 80 },
		"memory is almost full":  func(s *Status) { s.Memory.Used = 91 },
		"disk is almost full: /": func(s *Status) { s.Disks[0].Used = 91 },
	} {
		s := good()
		change(s)
		got := findProblems(s, nil)
		if len(got) != 1 || got[0] != want {
			t.Errorf("%s: got %q", want, got)
		}
	}
}

func TestFailedServices(t *testing.T) {
	out := "home_agent.service loaded failed failed Home agent\nuser@1000.service loaded failed failed User Manager\n"
	names := parseFailedServices(out)
	check(t, "names", names, []string{"home_agent", "user@1000"})
	check(t, "none", len(parseFailedServices("")), 0)
	check(t, "message", findProblems(&Status{}, names[:1]), []string{"service failed: home_agent"})
}

// Empty lists must be sent as []. With null, the web page would stop drawing.
func TestNoNull(t *testing.T) {
	data, err := json.Marshal(NewMonitor(22).Last()) // the state right after the start
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	for name, value := range fields {
		if value == nil && name != "battery" { // there may be no battery
			t.Errorf("%s is null", name)
		}
	}
}
