package status

import (
	"context"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	hertz     = 100 // Linux counts CPU time in 1/100 seconds
	maxLength = 300 // very long commands are cut
)

// process is one process, read from /proc.
type process struct {
	pid        int
	parent     int    // the process that started it
	group      int    // processes started together, like "cat file | less"
	foreground int    // the group in the foreground of its terminal, -1 without a terminal
	name       string // name of the program (up to 15 letters)
	state      string // what it is doing now, one letter
	ticks      uint64 // CPU time used so far
	started    uint64 // when it started, counted from boot
	memory     uint64 // bytes
}

func (p process) age(uptime float64) float64 {
	return max(0, uptime-float64(p.started)/hertz)
}

// Workers that the kernel runs itself. Process 2 (kthreadd) starts them all.
func (p process) isKernel() bool { return p.pid == 2 || p.parent == 2 }

func readProcesses(proc string) map[int]process {
	list := make(map[int]process)
	entries, _ := os.ReadDir(proc)
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name()) // a folder named with a number is a process
		if err != nil {
			continue
		}
		if p, ok := parseProcess(readText(proc, entry.Name(), "stat")); ok {
			p.pid = pid
			list[pid] = p
		}
	}
	return list
}

// parseProcess reads one line of /proc/PID/stat. It has about 50 values, see man proc_pid_stat.
//
//	1234 (bash) S 1200 1234 1234 34816 1300 ...
func parseProcess(stat string) (process, bool) {
	// The name can have spaces and brackets in it, so split after the last bracket.
	begin, end := strings.IndexByte(stat, '('), strings.LastIndexByte(stat, ')')
	if begin < 0 || end < begin {
		return process{}, false
	}
	f := strings.Fields(stat[end+1:]) // f[0] is the 3rd value
	if len(f) < 22 {
		return process{}, false
	}
	parent, _ := strconv.Atoi(f[1])
	group, _ := strconv.Atoi(f[2])
	foreground, _ := strconv.Atoi(f[5])
	return process{
		parent:     parent,
		group:      group,
		foreground: foreground,
		name:       stat[begin+1 : end],
		state:      f[0],
		ticks:      toUint(f[11]) + toUint(f[12]), // time spent by the program + by the kernel for it
		started:    toUint(f[19]),
		memory:     toUint(f[21]) * uint64(os.Getpagesize()),
	}, true
}

func cpuTicks(processes map[int]process) map[int]uint64 {
	ticks := make(map[int]uint64, len(processes))
	for pid, p := range processes {
		ticks[pid] = p.ticks
	}
	return ticks
}

// commandLine returns the command that was typed, like "vim notes.md".
func commandLine(proc string, p process) string {
	command := strings.ReplaceAll(readText(proc, strconv.Itoa(p.pid), "cmdline"), "\x00", " ")
	command = strings.TrimSpace(command)
	if command == "" { // kernel workers have no command
		return "[" + p.name + "]"
	}
	if len(command) > maxLength {
		command = strings.ToValidUTF8(command[:maxLength], "") + "…"
	}
	return command
}

// Process is one running program.
type Process struct {
	PID     int     `json:"pid"`
	User    string  `json:"user"`
	State   string  `json:"state"` // see states
	CPU     float64 `json:"cpu"`   // 100 is one full thread. It can go over 100 with several
	Memory  uint64  `json:"memory"`
	Seconds float64 `json:"seconds"` // seconds since it started
	Command string  `json:"command"`
	Parent  int     `json:"-"` // PID of the process that started it

	started uint64
}

// states says what the letters in /proc/PID/stat mean. The full list is in man proc_pid_stat.
var states = map[string]string{
	"R": "running",
	"S": "sleeping", // waits for something, such as a key or the network
	"D": "disk",     // waits for the disk and cannot be ended now
	"T": "paused",
	"t": "paused",
	"Z": "ended", // the process that started it has not looked at the result yet
	"I": "idle",
}

// listProcesses lists all processes, without the workers of the kernel that have nothing to do.
func listProcesses(proc string, before, now counters, processes map[int]process, uptime float64) []Process {
	elapsed := now.time.Sub(before.time)
	list := []Process{}
	for pid, p := range processes {
		// A process that was not there last time started after that, so counting from 0 is right.
		usage := rate(before.process[pid], p.ticks, elapsed) / hertz * 100
		if p.isKernel() && usage < 1 {
			continue
		}
		command, user := commandLine(proc, p), owner(proc, pid)
		if user == "" { // it ended just now
			continue
		}
		list = append(list, Process{
			PID:     pid,
			User:    user,
			State:   states[p.state],
			CPU:     usage,
			Memory:  p.memory,
			Seconds: p.age(uptime),
			Command: command,
			Parent:  p.parent,
			started: p.started,
		})
	}
	slices.SortFunc(list, func(a, b Process) int { return a.PID - b.PID })
	return list
}

// Running tells if the process is still there. The PID alone is not enough, because Linux gives the
// number of an ended process to a new one. The time when it started is different then.
func (p Process) Running() bool {
	now, ok := parseProcess(readText("/proc", strconv.Itoa(p.PID), "stat"))
	return ok && now.started == p.started
}

// Directory returns the folder that the process works in, "" if it runs under another account.
func (p Process) Directory() string {
	path, _ := os.Readlink(filepath.Join("/proc", strconv.Itoa(p.PID), "cwd"))
	return path
}

// owner returns the name of the account that runs the process.
func owner(proc string, pid int) string {
	info, err := os.Stat(filepath.Join(proc, strconv.Itoa(pid)))
	if err != nil {
		return ""
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	uid := strconv.Itoa(int(stat.Uid))
	if u, err := user.LookupId(uid); err == nil {
		return u.Username
	}
	return uid
}

// TmuxSession is one tmux session. It keeps running when SSH disconnects.
type TmuxSession struct {
	ID       string     `json:"-"` // "$3". It stays the same when the session gets another name
	Name     string     `json:"name"`
	Attached bool       `json:"attached"` // someone is looking at it now
	Created  int64      `json:"created"`  // Unix time (seconds)
	Panes    []TmuxPane `json:"panes"`
}

// TmuxPane is one part of the screen inside a session.
type TmuxPane struct {
	PID     int    `json:"-"`       // the shell or program that it was opened with
	Window  string `json:"window"`  // "0:bash"
	Command string `json:"command"` // program running now
	Title   string `json:"title"`   // title set by the program. Claude Code writes what it is doing here
	Path    string `json:"path"`
	Active  int64  `json:"active"` // when the screen last changed (Unix time, seconds)
}

var tmuxFormat = strings.Join([]string{
	"#{session_name}", "#{session_attached}", "#{session_created}",
	"#{window_index}:#{window_name}", "#{pane_current_command}", "#{pane_title}",
	"#{pane_current_path}", "#{window_activity}", "#{session_id}", "#{pane_pid}",
}, "\t")

// readTmux asks tmux which screens are open. It is empty without tmux or without a session.
func readTmux() []TmuxSession {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	// Without -u, tabs and letters other than English can turn into _.
	out, err := exec.CommandContext(ctx, "tmux", "-u", "list-panes", "-a", "-F", tmuxFormat).Output()
	if err != nil {
		return []TmuxSession{}
	}
	host, _ := os.Hostname()
	return parseTmux(string(out), host)
}

func parseTmux(out, host string) []TmuxSession {
	sessions := []TmuxSession{}
	for line := range strings.Lines(out) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(f) != 10 {
			continue
		}
		if n := len(sessions); n == 0 || sessions[n-1].Name != f[0] {
			created, _ := strconv.ParseInt(f[2], 10, 64)
			sessions = append(sessions, TmuxSession{ID: f[8], Name: f[0], Attached: f[1] != "0", Created: created})
		}
		title := f[5]
		if title == host { // the default when nobody set one
			title = ""
		}
		active, _ := strconv.ParseInt(f[7], 10, 64)
		pid, _ := strconv.Atoi(f[9])
		last := &sessions[len(sessions)-1]
		last.Panes = append(last.Panes, TmuxPane{PID: pid, Window: f[3], Command: f[4], Title: title, Path: f[6], Active: active})
	}
	return sessions
}
