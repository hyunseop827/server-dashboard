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
	"sync"
	"time"
)

const interval = 2 * time.Second // time between two reads

// Status is everything the dashboard shows.
type Status struct {
	Time      time.Time
	Host      Host
	CPU       CPU
	Memory    Memory
	Disks     []Disk
	Sensors   []Sensor
	Battery   *Battery // nil without a battery
	Network   []Interface
	SSH       []SSH
	Tmux      []TmuxSession
	Processes []Process
	Problems  []string // empty when all is well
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
	again    chan struct{} // see Refresh
	before   counters      // the values from last time, used only by Run
	failed   []string      // failed services
	failedAt time.Time

	mu   sync.Mutex // Run writes last while the screen reads it
	last Status
}

func NewMonitor() *Monitor {
	m := &Monitor{again: make(chan struct{})}
	m.read() // the first values to compare with
	return m
}

// Run reads the state every 2 seconds. It never ends, so start it as a goroutine.
func (m *Monitor) Run() {
	for {
		select {
		case <-time.After(interval):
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
	peers := readPeers(sshPort, "/proc/net/tcp", "/proc/net/tcp6")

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
	m.before = now

	m.mu.Lock()
	defer m.mu.Unlock()
	m.last = s
}

// rate turns two readings of a counter into the growth per second.
func rate(before, now uint64, elapsed time.Duration) float64 {
	if now < before || elapsed <= 0 { // a device that restarts counts from 0 again
		return 0
	}
	return float64(now-before) / elapsed.Seconds()
}
