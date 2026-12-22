// Package status는 홈서버의 상태를 읽는다.
//
// 리눅스는 상태를 파일처럼 보여 준다. /proc에는 프로세스와 커널의 정보가,
// /sys에는 장치의 정보가 있다. 여기서는 그 파일들을 읽기만 한다. root 권한은 필요 없다.
//
//	status.go   2초마다 읽어서 보관하기
//	system.go   CPU, 메모리, 디스크, 온도, 배터리
//	network.go  IP 주소와 전송 속도
//	ssh.go      SSH 접속
//	work.go     tmux와 프로세스
//	problem.go  사람이 확인해야 할 일 (실패한 서비스, 높은 온도 등)
package status

import (
	"math"
	"slices"
	"sync"
	"time"
)

const (
	Interval    = 2 * time.Second // 읽는 간격
	historySize = 300             // 그래프용으로 보관하는 개수. 2초마다 300개면 10분이다
)

// Status는 화면에 보여 줄 내용 전체다. 그대로 JSON이 되어 브라우저로 간다.
type Status struct {
	Time      time.Time     `json:"time"`
	Host      Host          `json:"host"`
	CPU       CPU           `json:"cpu"`
	Memory    Memory        `json:"memory"`
	Disks     []Disk        `json:"disks"`
	Sensors   []Sensor      `json:"sensors"`
	Battery   *Battery      `json:"battery"` // 배터리가 없으면 null
	Network   []Interface   `json:"network"`
	SSH       []SSH         `json:"ssh"`
	Tmux      []TmuxSession `json:"tmux"`
	Processes Processes     `json:"processes"`
	Problems  []Problem     `json:"problems"` // 비어 있으면 이상이 없다
	History   []Point       `json:"history"`  // 오래된 것부터
}

// Point는 그래프의 점 하나다.
type Point struct {
	CPU    float64 `json:"cpu"`    // %
	Memory float64 `json:"memory"` // %
	Temp   float64 `json:"temp"`   // CPU 온도. 모르면 0
}

// counters는 켜진 뒤로 계속 쌓이기만 하는 값이다.
// 리눅스는 "지금 CPU 몇 %"를 알려 주지 않는다. 쌓인 값을 두 번 읽고 그 차이로 계산한다.
type counters struct {
	time    time.Time
	cpu     []cpuTime
	network map[string]traffic
	process map[int]uint64 // PID마다 쓴 CPU 시간
}

// Monitor는 상태를 2초마다 읽어 두었다가, 물어보면 마지막으로 읽은 것을 준다.
type Monitor struct {
	sshPort  uint16
	before   counters // 지난번에 읽은 값. Run만 쓴다
	failed   []string // 실패한 서비스
	failedAt time.Time

	mu   sync.Mutex // last는 Run이 쓰고 웹 서버가 읽으므로 잠근다
	last Status
}

func NewMonitor(sshPort uint16) *Monitor {
	m := &Monitor{sshPort: sshPort}
	m.read() // 비교할 첫 값
	return m
}

// Run은 2초마다 상태를 읽는다. 끝나지 않으므로 고루틴으로 켠다.
func (m *Monitor) Run() {
	for {
		time.Sleep(Interval)
		m.read()
	}
}

// Last는 마지막으로 읽은 상태를 준다.
func (m *Monitor) Last() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.last
}

func (m *Monitor) read() {
	processes := readProcesses("/proc")
	now := counters{
		time:    time.Now(),
		cpu:     readCPUTimes("/proc/stat"),
		network: readTraffic("/sys/class/net"),
		process: cpuTicks(processes),
	}
	if now.time.Sub(m.failedAt) > failedInterval {
		m.failed, m.failedAt = readFailedServices(), now.time
	}
	uptime := readUptime("/proc/uptime")
	peers := readPeers(m.sshPort, "/proc/net/tcp", "/proc/net/tcp6")

	s := Status{
		Time:      now.time,
		Host:      readHost(uptime),
		CPU:       readCPU(m.before, now),
		Memory:    readMemory("/proc/meminfo"),
		Disks:     readDisks("/proc/mounts"),
		Sensors:   readSensors("/sys/class/hwmon"),
		Battery:   readBattery("/sys/class/power_supply"),
		Network:   readNetwork(m.before, now),
		SSH:       findSSH("/proc", peers, processes, uptime),
		Tmux:      readTmux(),
		Processes: topProcesses("/proc", m.before, now, processes, uptime),
	}
	s.Problems = findProblems(&s, m.failed)
	first := m.before.time.IsZero()
	m.before = now

	m.mu.Lock()
	defer m.mu.Unlock()
	s.History = []Point{}
	if !first { // 첫 번째는 비교할 값이 없어서 CPU 사용률이 0이다. 그래프에 넣지 않는다
		s.History = addPoint(m.last.History, s.point())
	}
	m.last = s
}

// addPoint는 점을 하나 더하고, 너무 많으면 오래된 것을 버린다.
// 웹 서버가 history를 아직 읽고 있을 수 있으므로, 고치지 않고 새로 만든다.
func addPoint(history []Point, p Point) []Point {
	history = history[max(0, len(history)-historySize+1):]
	return append(slices.Clone(history), p)
}

func (s *Status) point() Point {
	round := func(n float64) float64 { return math.Round(n*10) / 10 } // 300개를 보내므로 짧게 줄인다
	p := Point{CPU: round(s.CPU.Usage)}
	if s.Memory.Total > 0 {
		p.Memory = round(float64(s.Memory.Used) / float64(s.Memory.Total) * 100)
	}
	for _, sensor := range s.Sensors {
		if sensor.Name == cpuSensor {
			p.Temp = round(sensor.Temp)
		}
	}
	return p
}

// rate는 쌓인 값 두 개로 1초에 얼마나 늘었는지 계산한다.
func rate(before, now uint64, elapsed time.Duration) float64 {
	if now < before || elapsed <= 0 { // 장치가 다시 켜지면 0부터 다시 쌓인다
		return 0
	}
	return float64(now-before) / elapsed.Seconds()
}
