// Package status reads the state of the home server.
//
// Linux shows its state as files: /proc has processes and kernel numbers, /sys has devices.
// This package only reads those files. It does not need root.
//
//	status.go   read everything every 2 seconds and keep it
//	system.go   CPU, memory, disks, temperature, battery
//	network.go  IP addresses and speed
//	ssh.go      SSH connections
//	work.go     tmux and processes
//	problem.go  things that need attention (failed services, high temperature and so on)
package status

import (
	"math"
	"slices"
	"sync"
	"time"
)

const (
	Interval    = 2 * time.Second // time between two reads
	historySize = 300             // points kept for the graphs. One every 2 seconds, so 300 is 10 minutes
)

// Status is everything the dashboard shows. The browser gets it as JSON.
type Status struct {
	Time      time.Time     `json:"time"`
	Host      Host          `json:"host"`
	CPU       CPU           `json:"cpu"`
	Memory    Memory        `json:"memory"`
	Disks     []Disk        `json:"disks"`
	Sensors   []Sensor      `json:"sensors"`
	Battery   *Battery      `json:"battery"` // null without a battery
	Network   []Interface   `json:"network"`
	SSH       []SSH         `json:"ssh"`
	Tmux      []TmuxSession `json:"tmux"`
	Processes []Process     `json:"processes"`
	Problems  []string      `json:"problems"` // empty when all is well
	History   []Point       `json:"history"`  // oldest first
}

// Point is one point of a graph.
type Point struct {
	CPU    float64 `json:"cpu"`    // %
	Memory float64 `json:"memory"` // %
	Temp   float64 `json:"temp"`   // CPU temperature, 0 if unknown
}

// counters are values that only grow after boot.
// Linux does not say "the CPU is at 30% now". Read a counter twice and use the difference.
type counters struct {
	time    time.Time
	cpu     []cpuTime
	network map[string]traffic
	process map[int]uint64 // CPU time used by each PID
}

// Monitor reads the state every 2 seconds and returns the last one when asked.
type Monitor struct {
	sshPort  uint16
	again    chan struct{} // see Refresh
	before   counters      // the values from last time, used only by Run
	failed   []string      // failed services
	failedAt time.Time

	mu   sync.Mutex // Run writes last while the web server reads it
	last Status
}

func NewMonitor(sshPort uint16) *Monitor {
	m := &Monitor{sshPort: sshPort, again: make(chan struct{})}
	m.read() // the first values to compare with
	return m
}

// Run reads the state every 2 seconds. It never ends, so start it as a goroutine.
func (m *Monitor) Run() {
	for {
		select {
		case <-time.After(Interval):
		case <-m.again:
			time.Sleep(200 * time.Millisecond) // a process needs a moment to end
		}
		m.read()
	}
}

// Refresh does not wait for the 2 seconds. It is for changes that someone wants to see at once.
func (m *Monitor) Refresh() {
	select {
	case m.again <- struct{}{}:
	default: // it is reading right now
	}
}

// Last returns the state that was read last.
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
		Processes: listProcesses("/proc", m.before, now, processes, uptime),
	}
	s.Problems = findProblems(&s, m.failed)
	first := m.before.time.IsZero()
	m.before = now

	m.mu.Lock()
	defer m.mu.Unlock()
	s.History = []Point{}
	if !first { // the first time there is nothing to compare with and the CPU usage is 0, so leave it out
		s.History = addPoint(m.last.History, s.point())
	}
	m.last = s
}

// addPoint adds a point and drops the oldest ones when there are too many.
// It makes a new slice, because the web server may still be reading the old one.
func addPoint(history []Point, p Point) []Point {
	history = history[max(0, len(history)-historySize+1):]
	return append(slices.Clone(history), p)
}

func (s *Status) point() Point {
	round := func(n float64) float64 { return math.Round(n*10) / 10 } // 300 points are sent, so keep them short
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

// rate turns two readings of a counter into the growth per second.
func rate(before, now uint64, elapsed time.Duration) float64 {
	if now < before || elapsed <= 0 { // a device that restarts counts from 0 again
		return 0
	}
	return float64(now-before) / elapsed.Seconds()
}
