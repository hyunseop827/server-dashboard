package screen

import (
	"cmp"
	"context"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"homeserver/internal/status"
)

// session is what can be chosen on tab 2: an SSH connection or a tmux session.
type session struct {
	id    string
	tmux  bool // it is on the right side of the screen
	title string
	facts []fact
	end   func() string // ends it and returns what became of it
}

// fact is one line of the window about a session. Without a name it belongs to the line above.
type fact struct{ name, value string }

func sshID(c status.SSH) string { return strconv.Itoa(c.PID) }

// When tmux starts again it counts from $0 again, and then the time is different.
func tmuxID(t status.TmuxSession) string { return t.ID + " " + strconv.FormatInt(t.Created, 10) }

// sessions returns them in the order of the screen: SSH from top to bottom, then tmux.
func sessions(s status.Status) []session {
	var list []session
	for i, c := range s.SSH {
		// Several programs can use one connection. They end together, so choose them together.
		again := slices.ContainsFunc(s.SSH[:i], func(other status.SSH) bool { return other.PID == c.PID })
		at := slices.IndexFunc(s.Processes, func(p status.Process) bool { return p.PID == c.PID })
		if at >= 0 && !again {
			end := func() string { return sendSignal(s.Processes[at], signals[0]) }
			list = append(list, session{sshID(c), false, "SSH FROM " + c.From, aboutSSH(c, s), end})
		}
	}
	for _, t := range s.Tmux {
		end := func() string { return endTmux(t) }
		list = append(list, session{tmuxID(t), true, "TMUX SESSION " + t.Name, aboutTmux(t, s), end})
	}
	return list
}

func endTmux(t status.TmuxSession) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "tmux", "kill-session", "-t", t.ID).CombinedOutput(); err != nil {
		return cmp.Or(strings.TrimSpace(string(out)), err.Error())
	}
	return "Ended tmux session " + t.Name
}

func aboutSSH(c status.SSH, s status.Status) []fact {
	facts := []fact{
		{"Account", c.User},
		{"Since", since(s.Time.Add(-time.Duration(c.Seconds)*time.Second), s.Time)},
		{"Terminal", c.TTY},
		{"Folder", c.Path},
	}
	facts = slices.DeleteFunc(facts, func(f fact) bool { return f.value == "" })
	return append(facts, together("Programs", programs(s.Processes, c.PID, ""))...)
}

func aboutTmux(t status.TmuxSession, s status.Status) []fact {
	state := "detached, it runs but nobody has it open"
	if t.Attached {
		state = "attached, someone has it open"
	}
	facts := []fact{{"State", state}, {"Since", since(time.Unix(t.Created, 0), s.Time)}}
	for _, pane := range t.Panes {
		lines := append([]string{pane.Path}, programs(s.Processes, pane.PID, "")...)
		facts = append(facts, together(pane.Window, lines)...)
	}
	return facts
}

func since(start, now time.Time) string {
	return start.Format("2006-01-02 15:04") + ", " + duration(now.Sub(start)) + " ago"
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

// programs returns the command of a process, and below it those of the processes that it has started.
func programs(list []status.Process, pid int, indent string) []string {
	var own, started []string
	for _, p := range list {
		switch pid {
		case p.PID:
			own = []string{indent + strings.TrimPrefix(shortCommand(p.Command), "-")} // a login shell starts with -
		case p.Parent:
			started = append(started, programs(list, p.PID, indent+"  ")...)
		}
	}
	return append(own, started...)
}

/* Keys */

// sessionAt tells where the chosen one is in the list, -1 for none.
func (v *view) sessionAt(list []session) int {
	return slices.IndexFunc(list, func(s session) bool { return s.id == v.session })
}

func (v *view) pressInSessions(key string, list []session) {
	at := v.sessionAt(list)
	if step := steps[key]; step != 0 {
		v.session = ""
		if at = move(at, step, len(list)); at >= 0 {
			v.session = list[at].id
		}
	}
	if at < 0 {
		return
	}
	switch key {
	case "left", "right":
		// Go to the same place on the other side, if there is something.
		other := (key == "right") != list[at].tmux
		if first := slices.IndexFunc(list, func(s session) bool { return s.tmux }); other && first > 0 {
			if key == "right" {
				at = min(first+at, len(list)-1)
			} else {
				at = min(at-first, first-1)
			}
			v.session = list[at].id
		}
	case "enter":
		v.open, v.sure, v.right = true, false, false
	case "k":
		v.open, v.sure, v.right = true, true, false
	case "esc":
		v.session = ""
	}
}

// pressInSession is for the window about one session. First its buttons are Close and End, and then No and Yes.
func (v *view) pressInSession(key string, list []session) {
	switch {
	case key == "esc" || key == "enter" && !v.right:
		v.open = false
	case key == "enter" && v.sure:
		v.open = false
		if at := v.sessionAt(list); at >= 0 {
			v.message = list[at].end()
		}
	case key == "enter" || key == "k":
		v.sure, v.right = true, false
	default:
		v.pressInButtons(key)
	}
}
