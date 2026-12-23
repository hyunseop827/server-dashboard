package screen

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"server-dashboard/internal/status"
)

// fact is one line of the window about a session or a process. Without a name it belongs to the line above.
type fact struct{ name, value string }

func aboutSSH(c status.SSH, s status.Status) []fact {
	facts := []fact{
		{"User", c.User},
		{"Since", since(c.Seconds, s.Time)},
		{"TTY", c.TTY},
		{"Directory", c.Path},
	}
	return append(known(facts), together("Processes", tree(s.Processes, c.PID, ""))...)
}

func aboutTmux(t status.TmuxSession, s status.Status) []fact {
	state := "detached, it runs but nobody has it open"
	if t.Attached {
		state = "attached, someone has it open"
	}
	facts := []fact{{"State", state}, {"Since", since(s.Time.Sub(time.Unix(t.Created, 0)).Seconds(), s.Time)}}
	for _, pane := range t.Panes {
		lines := append([]string{pane.Path}, tree(s.Processes, pane.PID, "")...)
		facts = append(facts, together(pane.Window, lines)...)
	}
	return facts
}

// meaning explains the states of processes.
var meaning = map[string]string{
	"running":  "it uses the CPU, or waits for its turn",
	"sleeping": "it waits for something, such as a key or the network",
	"disk":     "it waits for the disk, and cannot be killed until that is done",
	"paused":   "it goes on after the signal CONT",
	"ended":    "only its PID is left, until its parent has read the result",
	"idle":     "a worker of the kernel that has nothing to do",
}

func aboutProcess(p status.Process, s status.Status) []fact {
	parent := fmt.Sprint(p.Parent)
	if at := slices.IndexFunc(s.Processes, func(other status.Process) bool { return other.PID == p.Parent }); at >= 0 {
		parent += " " + program(s.Processes[at])
	}
	state := p.State
	if why := meaning[state]; why != "" {
		state += ", " + why
	}
	facts := []fact{
		{"User", p.User},
		{"Parent", parent},
		{"State", state},
		{"Since", since(p.Seconds, s.Time)},
		{"Directory", p.Directory()},
		{"CPU", fmt.Sprintf("%.1f%% of one thread", p.CPU)},
		{"Memory", bytes(p.Memory)},
	}
	return append(together("Command", wrap(p.Command, infoWidth)), known(facts)...)
}

// known leaves out what is not known.
func known(facts []fact) []fact {
	return slices.DeleteFunc(facts, func(f fact) bool { return f.value == "" })
}

// together puts several values under one name.
func together(name string, values []string) []fact {
	var facts []fact
	for _, value := range values {
		facts = append(facts, fact{name, value})
		name = ""
	}
	return facts
}

func since(seconds float64, now time.Time) string {
	age := time.Duration(seconds * float64(time.Second))
	return now.Add(-age).Format("2006-01-02 15:04") + ", " + duration(age) + " ago"
}

// program is the command without the - that a login shell starts with, like "-bash".
func program(p status.Process) string {
	return strings.TrimPrefix(shortCommand(p.Command), "-")
}

// tree returns the command of a process, and below it those of the processes that it has started.
func tree(list []status.Process, pid int, indent string) []string {
	var own, started []string
	for _, p := range list {
		switch pid {
		case p.PID:
			own = []string{indent + program(p)}
		case p.Parent:
			started = append(started, tree(list, p.PID, indent+"  ")...)
		}
	}
	return append(own, started...)
}
