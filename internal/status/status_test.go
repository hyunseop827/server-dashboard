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

// makeFiles는 /proc이나 /sys처럼 생긴 가짜 폴더를 만든다. 그래서 맥북에서도 시험할 수 있다.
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
		t.Errorf("%s\n받은 것   %+v\n기대한 것 %+v", name, got, want)
	}
}

func TestCPUUsage(t *testing.T) {
	// 1초 동안 0번 스레드는 절반을 일했고, 1번 스레드는 쉬거나 디스크를 기다렸다.
	dir := makeFiles(t, map[string]string{
		"before": "cpu  100 0 100 800 0 0 0 0 0 0\ncpu0 50 0 50 400 0 0 0 0 0 0\ncpu1 50 0 50 400 0 0 0 0 0 0\nintr 1 2 3\n",
		"now":    "cpu  130 0 120 920 30 0 0 0 0 0\ncpu0 80 0 70 450 0 0 0 0 0 0\ncpu1 50 0 50 470 30 0 0 0 0 0\nintr 1 2 3\n",
	})
	before := counters{cpu: readCPUTimes(filepath.Join(dir, "before"))}
	now := counters{cpu: readCPUTimes(filepath.Join(dir, "now"))}
	c := readCPU(before, now)
	check(t, "전체", c.Usage, 25.0)
	check(t, "스레드", c.Threads, []float64{50, 0})
}

func TestMemory(t *testing.T) {
	dir := makeFiles(t, map[string]string{"meminfo": `MemTotal:       16000000 kB
MemFree:         1000000 kB
MemAvailable:   14000000 kB
SwapTotal:       8000000 kB
SwapFree:        7000000 kB
`})
	// 완전히 빈 것(MemFree)이 아니라 쓸 수 있는 것(MemAvailable)으로 계산해야 한다.
	check(t, "메모리", readMemory(filepath.Join(dir, "meminfo")), Memory{
		Total: 16000000 * 1024, Used: 2000000 * 1024, SwapTotal: 8000000 * 1024, SwapUsed: 1000000 * 1024,
	})
	check(t, "파일이 없을 때", readMemory(filepath.Join(dir, "none")), Memory{})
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
		"hwmon3/temp1_input": "", // 꺼져 있으면 읽을 수 없다
		"hwmon4/name":        "BAT0\n",
	})
	check(t, "온도", readSensors(dir), []Sensor{{"CPU", 52}, {"SSD", 38.85}, {"메인보드", 27.8}})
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
	check(t, "전원이 꽂힘", readBattery(plugged), &Battery{Percent: 80, Status: "Not charging", PluggedIn: true, Health: 80})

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
	check(t, "전원이 빠짐", readBattery(unplugged), &Battery{Percent: 50, Status: "Discharging", Health: 100, Hours: 2})

	if b := readBattery(t.TempDir()); b != nil {
		t.Errorf("배터리가 없으면 nil이어야 함: %+v", b)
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
	check(t, "공유기", readGateways(filepath.Join(dir, "route")), map[string]string{"wlo1": "192.168.0.1"})
	check(t, "와이파이 세기", readSignals(filepath.Join(dir, "wireless")), map[string]float64{"wlo1": -52})
	for name, want := range map[string]string{"wlo1": "wifi", "enp3s0": "lan", "docker0": "virtual"} {
		check(t, name, interfaceKind(filepath.Join(dir, "net"), name), want)
	}
}

func TestPeers(t *testing.T) {
	head := "  sl  local_address rem_address   st tx_queue rx_queue\n"
	dir := makeFiles(t, map[string]string{
		"tcp": head +
			"   0: 00000000:0016 00000000:0000 0A 00000000:00000000\n" + // 접속을 기다리는 중
			"   1: 0A00A8C0:0016 0500A8C0:CFDB 01 00000000:00000000\n" + // 연결됨
			"   2: 0A00A8C0:0016 0600A8C0:CFDC 06 00000000:00000000\n" + // 끝난 연결
			"   3: 0A00A8C0:9C40 0101A8C0:0016 01 00000000:00000000\n", // 내가 다른 곳에 접속
		"tcp6": head +
			"   0: 0000000000000000FFFF00000A00A8C0:0016 0000000000000000FFFF00000700A8C0:0001 01\n" +
			"   1: B80D0120000000000000000001000000:0016 B80D0120000000000000000002000000:0002 01\n",
	})
	check(t, "연결된 상대", readPeers(22, filepath.Join(dir, "tcp"), filepath.Join(dir, "tcp6")), []netip.AddrPort{
		netip.MustParseAddrPort("192.168.0.5:53211"),
		netip.MustParseAddrPort("192.168.0.7:1"),
		netip.MustParseAddrPort("[2001:db8::2]:2"),
	})
}

// stat은 /proc/PID/stat처럼 생긴 한 줄을 만든다.
func stat(pid int, name string, parent, group, foreground int, ticks, started uint64) string {
	return fmt.Sprintf("%d (%s) S %d %d %d 34816 %d 4194304 1 2 3 4 %d 0 0 0 20 0 1 0 %d 9999 100 0 0 0\n",
		pid, name, parent, group, group, foreground, ticks, started)
}

func TestParseProcess(t *testing.T) {
	// 이름에 괄호와 공백이 있어도 읽어야 한다.
	p, ok := parseProcess(stat(7, "a) S 1 (b", 1, 7, 70, 250, 5000))
	page := uint64(os.Getpagesize())
	check(t, "프로세스", p, process{parent: 1, group: 7, foreground: 70, name: "a) S 1 (b", ticks: 250, started: 5000, memory: 100 * page})
	check(t, "읽었는지", ok, true)
	check(t, "켜진 지", p.age(60), 10.0)
	for _, bad := range []string{"", "7 (bash", "7 (bash) S 1", ")("} {
		if _, ok := parseProcess(bad); ok {
			t.Errorf("%q를 읽으면 안 됨", bad)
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
		// 명령을 기다리는 터미널
		"200/stat": stat(200, "sshd-session", 100, 200, -1, 0, 0),
		"201/stat": stat(201, "bash", 200, 201, 201, 0, 1000), "201/cmdline": "-bash\x00", "201/environ": env(1001, "pts/0"),
		// vim을 켜 둔 터미널
		"300/stat": stat(300, "sshd-session", 100, 300, -1, 0, 0),
		"301/stat": stat(301, "bash", 300, 301, 302, 0, 2000), "301/cmdline": "-bash\x00", "301/environ": env(1002, "pts/1"),
		"302/stat": stat(302, "vim", 301, 302, 302, 0, 2500), "302/cmdline": "vim\x00notes.md\x00",
		// "cat 파일 | less"에서 cat(402)이 먼저 끝난 터미널
		"400/stat": stat(400, "sshd-session", 100, 400, -1, 0, 0),
		"401/stat": stat(401, "bash", 400, 401, 402, 0, 3000), "401/cmdline": "-bash\x00", "401/environ": env(1003, "pts/2"),
		"403/stat": stat(403, "less", 401, 402, 402, 0, 3500), "403/cmdline": "less\x00",
		// scp. 환경 변수를 읽을 수 없다
		"500/stat": stat(500, "sshd-session", 100, 500, -1, 0, 0),
		"501/stat": stat(501, "sftp-server", 500, 501, -1, 0, 4000), "501/cmdline": "/usr/lib/openssh/sftp-server\x00",
		// 로그인하는 중. sshd가 켠 sshd는 세지 않는다
		"600/stat": stat(600, "sshd-session", 100, 600, -1, 0, 0),
		"601/stat": stat(601, "sshd-auth", 600, 601, -1, 0, 0),
	})
	var peers []netip.AddrPort
	for port := range uint16(5) { // 마지막 1005번은 포트 연결만 한다
		peers = append(peers, netip.AddrPortFrom(netip.MustParseAddr("192.168.0.5"), 1001+port))
	}
	me := owner(dir, 201)
	want := []SSH{
		{From: "192.168.0.5", User: me, TTY: "pts/0", Command: "-bash", Waiting: true, Seconds: 90},
		{From: "192.168.0.5", User: me, TTY: "pts/1", Command: "vim notes.md", Seconds: 80},
		{From: "192.168.0.5", User: me, TTY: "pts/2", Command: "less", Seconds: 70},
		{From: "192.168.0.5", User: me, Command: "/usr/lib/openssh/sftp-server", Seconds: 60},
		{From: "192.168.0.5"},
	}
	check(t, "기기 하나", findSSH(dir, peers, readProcesses(dir), 100), want)

	// 남은 연결이 서로 다른 기기에서 왔으면 어느 것이 scp인지 알 수 없다. 추측하지 않는다.
	peers[4] = netip.MustParseAddrPort("192.168.0.6:1005")
	want = append(want[:3:3], SSH{From: "192.168.0.5"}, SSH{From: "192.168.0.6"})
	check(t, "기기 둘", findSSH(dir, peers, readProcesses(dir), 100), want)
}

func TestTopProcesses(t *testing.T) {
	dir := makeFiles(t, map[string]string{
		"2/stat":  stat(2, "kthreadd", 0, 0, -1, 0, 0),
		"3/stat":  stat(3, "kworker/0:1", 2, 0, -1, 0, 0),
		"10/stat": stat(10, "busy", 1, 10, -1, 500, 0), "10/cmdline": "/usr/bin/busy\x00--all\x00",
		"11/stat": stat(11, "new", 1, 11, -1, 100, 0), "11/cmdline": "new\x00",
	})
	start := time.Now()
	before := counters{time: start, process: map[int]uint64{2: 0, 3: 0, 10: 300}}
	now := counters{time: start.Add(2 * time.Second)}
	got := topProcesses(dir, before, now, readProcesses(dir), 100)
	check(t, "커널 일꾼을 뺀 개수", got.Total, 2)
	usage := make(map[string]float64)
	for _, p := range got.List {
		usage[p.Command] = p.CPU
	}
	// 2초 동안 busy는 2초를, 새로 켜진 new는 1초를 썼다.
	check(t, "CPU", usage, map[string]float64{"/usr/bin/busy --all": 100, "new": 50, "[kthreadd]": 0, "[kworker/0:1]": 0})
}

func TestParseTmux(t *testing.T) {
	out := "agent\t1\t100\t0:claude\tclaude\t✳ 터널 2단계\t/home/me/a b\t200\n" +
		"agent\t1\t100\t0:claude\tbash\tserver\t/home/me\t200\n" + // 제목이 컴퓨터 이름이면 아무도 정하지 않은 것
		"build\t0\t150\t0:make\tmake\t\t/tmp\t160\n" +
		"이상한 줄\n"
	check(t, "tmux", parseTmux(out, "server"), []TmuxSession{
		{Name: "agent", Attached: true, Created: 100, Panes: []TmuxPane{
			{Window: "0:claude", Command: "claude", Title: "✳ 터널 2단계", Path: "/home/me/a b", Active: 200},
			{Window: "0:claude", Command: "bash", Path: "/home/me", Active: 200},
		}},
		{Name: "build", Created: 150, Panes: []TmuxPane{
			{Window: "0:make", Command: "make", Path: "/tmp", Active: 160},
		}},
	})
}

func TestRate(t *testing.T) {
	check(t, "보통", rate(100, 300, 2*time.Second), 100.0)
	check(t, "0부터 다시 셀 때", rate(300, 100, 2*time.Second), 0.0)
	check(t, "시간이 안 지났을 때", rate(100, 300, 0), 0.0)
}

func TestAddPoint(t *testing.T) {
	var history []Point
	for i := range historySize + 5 {
		history = addPoint(history, Point{CPU: float64(i)})
	}
	check(t, "보관하는 개수", len(history), historySize)
	check(t, "가장 오래된 것", history[0].CPU, 5.0)
	check(t, "가장 최근 것", history[historySize-1].CPU, float64(historySize+4))
}

func TestProblems(t *testing.T) {
	good := func() *Status {
		return &Status{
			Memory:  Memory{Total: 100, Used: 90},
			Disks:   []Disk{{Path: "/", Used: 90, Free: 10}},
			Sensors: []Sensor{{cpuSensor, 94}, {ssdSensor, 79}, {"와이파이", 95}},
			Battery: &Battery{Percent: 5, PluggedIn: true},
		}
	}
	check(t, "이상이 없을 때", findProblems(good(), nil), []Problem{})
	check(t, "배터리가 없는 컴퓨터", findProblems(&Status{}, nil), []Problem{})

	for want, change := range map[string]func(*Status){
		"CPU가 뜨거워요 (95°C)": func(s *Status) { s.Sensors[0].Temp = 95 },
		"SSD가 뜨거워요 (80°C)": func(s *Status) { s.Sensors[1].Temp = 80 },
		"메모리가 거의 찼어요":      func(s *Status) { s.Memory.Used = 91 },
		"디스크가 거의 찼어요 (/)":  func(s *Status) { s.Disks[0].Used = 91 },
		"전원이 빠져 있어요":       func(s *Status) { s.Battery.PluggedIn = false },
	} {
		s := good()
		change(s)
		got := findProblems(s, nil)
		if len(got) != 1 || got[0].Text != want || got[0].English == "" {
			t.Errorf("%s: 받은 것 %+v", want, got)
		}
	}
}

func TestFailedServices(t *testing.T) {
	out := "home_agent.service loaded failed failed 홈서버 에이전트\nuser@1000.service loaded failed failed User Manager\n"
	names := parseFailedServices(out)
	check(t, "이름", names, []string{"home_agent", "user@1000"})
	check(t, "없을 때", len(parseFailedServices("")), 0)
	check(t, "알림", findProblems(&Status{}, names[:1]), []Problem{{"home_agent 서비스가 실패했어요", "service failed: home_agent"}})
}

// 비어 있는 목록은 []로 나가야 한다. null이면 웹 화면이 그리다가 멈춘다.
func TestNoNull(t *testing.T) {
	data, err := json.Marshal(NewMonitor(22).Last()) // 막 켰을 때의 상태
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	for name, value := range fields {
		if value == nil && name != "battery" { // 배터리는 없을 수 있다
			t.Errorf("%s가 null임", name)
		}
	}
}
