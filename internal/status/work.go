package status

import (
	"cmp"
	"context"
	"maps"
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
	hertz     = 100 // 리눅스는 CPU 시간을 1/100초 단위로 센다
	topCount  = 15  // CPU를 많이 쓰는 순서와 메모리를 많이 쓰는 순서로 각각 몇 개를 보낼지
	maxLength = 300 // 명령이 아주 길면 자른다
)

// process는 /proc에서 읽은 프로세스 하나다.
type process struct {
	pid        int
	parent     int    // 나를 켠 프로세스
	group      int    // "cat 파일 | less"처럼 함께 켠 프로세스의 묶음
	foreground int    // 내 터미널의 맨 앞에서 돌고 있는 묶음. 터미널이 없으면 -1
	name       string // 프로그램 이름 (최대 15자)
	ticks      uint64 // 지금까지 쓴 CPU 시간
	started    uint64 // 컴퓨터가 켜지고 얼마 뒤에 시작했는지
	memory     uint64 // 바이트
}

func (p process) age(uptime float64) float64 {
	return max(0, uptime-float64(p.started)/hertz)
}

// 커널이 직접 돌리는 일꾼들이다. 2번 프로세스(kthreadd)가 모두 켠다.
func (p process) isKernel() bool { return p.pid == 2 || p.parent == 2 }

func readProcesses(proc string) map[int]process {
	list := make(map[int]process)
	entries, _ := os.ReadDir(proc)
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name()) // 이름이 숫자인 폴더가 프로세스다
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

// parseProcess는 /proc/PID/stat 한 줄을 읽는다. 값이 50개쯤 있고 순서는 man proc_pid_stat에 있다.
//
//	1234 (bash) S 1200 1234 1234 34816 1300 ...
func parseProcess(stat string) (process, bool) {
	// 이름에 공백이나 괄호가 들어갈 수 있어서, 마지막 괄호 뒤부터 나눈다.
	begin, end := strings.IndexByte(stat, '('), strings.LastIndexByte(stat, ')')
	if begin < 0 || end < begin {
		return process{}, false
	}
	f := strings.Fields(stat[end+1:]) // f[0]이 3번째 값이다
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
		ticks:      toUint(f[11]) + toUint(f[12]), // 프로그램이 쓴 시간 + 커널이 대신 쓴 시간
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

// commandLine은 "vim notes.md"처럼 처음에 친 명령을 준다.
func commandLine(proc string, p process) string {
	command := strings.ReplaceAll(readText(proc, strconv.Itoa(p.pid), "cmdline"), "\x00", " ")
	command = strings.TrimSpace(command)
	if command == "" { // 커널 일꾼은 명령이 없다
		return "[" + p.name + "]"
	}
	if len(command) > maxLength {
		command = strings.ToValidUTF8(command[:maxLength], "") + "…"
	}
	return command
}

// Processes는 실행 중인 프로세스다.
type Processes struct {
	Total int       `json:"total"` // 커널 일꾼을 뺀 개수
	List  []Process `json:"list"`
}

type Process struct {
	PID     int     `json:"pid"`
	User    string  `json:"user"`
	CPU     float64 `json:"cpu"` // 스레드 하나를 다 쓰면 100. 여러 개를 쓰면 100을 넘는다
	Memory  uint64  `json:"memory"`
	Seconds float64 `json:"seconds"` // 켜진 지 몇 초
	Command string  `json:"command"`
}

// topProcesses는 CPU를 많이 쓰는 것과 메모리를 많이 쓰는 것을 고른다.
func topProcesses(proc string, before, now counters, processes map[int]process, uptime float64) Processes {
	elapsed := now.time.Sub(before.time)
	usage := make(map[int]float64)
	result := Processes{List: []Process{}}
	for pid, p := range processes {
		// 지난번에 없던 프로세스는 그 뒤에 켜진 것이므로 0부터 계산하면 맞다.
		usage[pid] = rate(before.process[pid], p.ticks, elapsed) / hertz * 100
		if !p.isKernel() {
			result.Total++
		}
	}

	byCPU := slices.SortedFunc(maps.Keys(processes), func(a, b int) int {
		return cmp.Or(cmp.Compare(usage[b], usage[a]), cmp.Compare(processes[b].memory, processes[a].memory), a-b)
	})
	byMemory := slices.SortedFunc(maps.Keys(processes), func(a, b int) int {
		return cmp.Or(cmp.Compare(processes[b].memory, processes[a].memory), a-b)
	})
	picked := slices.Concat(byCPU[:min(topCount, len(byCPU))], byMemory[:min(topCount, len(byMemory))])
	slices.Sort(picked)
	for _, pid := range slices.Compact(picked) {
		p := processes[pid]
		result.List = append(result.List, Process{
			PID:     pid,
			User:    owner(proc, pid),
			CPU:     usage[pid],
			Memory:  p.memory,
			Seconds: p.age(uptime),
			Command: commandLine(proc, p),
		})
	}
	return result
}

// owner는 프로세스를 켠 계정의 이름을 준다.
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

// TmuxSession은 tmux 세션 하나다. SSH가 끊겨도 계속 돌아간다.
type TmuxSession struct {
	Name     string     `json:"name"`
	Attached bool       `json:"attached"` // 지금 누가 화면을 보고 있는지
	Created  int64      `json:"created"`  // 유닉스 시각 (초)
	Panes    []TmuxPane `json:"panes"`
}

// TmuxPane은 세션 안의 화면 한 칸이다.
type TmuxPane struct {
	Window  string `json:"window"`  // "0:bash"
	Command string `json:"command"` // 지금 돌고 있는 프로그램
	Title   string `json:"title"`   // 프로그램이 정한 제목. Claude Code는 하는 일을 여기에 적는다
	Path    string `json:"path"`
	Active  int64  `json:"active"` // 화면이 마지막으로 바뀐 시각 (유닉스, 초)
}

var tmuxFormat = strings.Join([]string{
	"#{session_name}", "#{session_attached}", "#{session_created}",
	"#{window_index}:#{window_name}", "#{pane_current_command}", "#{pane_title}",
	"#{pane_current_path}", "#{window_activity}",
}, "\t")

// readTmux는 tmux에게 켜져 있는 화면을 물어본다. tmux가 없거나 켜진 세션이 없으면 비어 있다.
func readTmux() []TmuxSession {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	// -u가 없으면 한글과 탭이 _로 바뀔 수 있다.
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
		if len(f) != 8 {
			continue
		}
		if n := len(sessions); n == 0 || sessions[n-1].Name != f[0] {
			created, _ := strconv.ParseInt(f[2], 10, 64)
			sessions = append(sessions, TmuxSession{Name: f[0], Attached: f[1] != "0", Created: created})
		}
		title := f[5]
		if title == host { // 아무도 정하지 않았을 때의 기본값
			title = ""
		}
		active, _ := strconv.ParseInt(f[7], 10, 64)
		last := &sessions[len(sessions)-1]
		last.Panes = append(last.Panes, TmuxPane{Window: f[3], Command: f[4], Title: title, Path: f[6], Active: active})
	}
	return sessions
}
