package screen

import (
	"cmp"
	"context"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"server-dashboard/internal/status"
)

// session is what can be chosen on tab 2: an SSH connection or a tmux session.
type session struct {
	id    string
	tmux  bool // it is on the right side of the screen
	title string
	facts []fact
	kill  func() string // ends it and returns what became of it
}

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
			kill := func() string { return sendSignal(s.Processes[at], signals[0]) }
			list = append(list, session{sshID(c), false, "SSH FROM " + c.From, aboutSSH(c, s), kill})
		}
	}
	for _, t := range s.Tmux {
		kill := func() string { return killTmux(t) }
		list = append(list, session{tmuxID(t), true, "TMUX SESSION " + t.Name, aboutTmux(t, s), kill})
	}
	return list
}

func killTmux(t status.TmuxSession) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "tmux", "kill-session", "-t", t.ID).CombinedOutput(); err != nil {
		return cmp.Or(strings.TrimSpace(string(out)), err.Error())
	}
	return "Killed tmux session " + t.Name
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

// pressInSession is for the window about one session. First its buttons are back and kill, and then no and yes.
func (v *view) pressInSession(key string, list []session) {
	switch {
	case key == "esc" || key == "enter" && !v.right:
		v.open = false
	case key == "enter" && v.sure:
		v.open = false
		if at := v.sessionAt(list); at >= 0 {
			v.message = list[at].kill()
		}
	case key == "enter" || key == "k":
		v.sure, v.right = true, false
	default:
		v.pressInButtons(key)
	}
}
