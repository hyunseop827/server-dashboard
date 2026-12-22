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
	id   string
	name string
	end  func() string // ends it and returns what became of it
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
			end := func() string { return sendSignal(s.Processes[at], signals[0]) }
			list = append(list, session{sshID(c), "SSH from " + c.From + ", " + doing(c), end})
		}
	}
	for _, t := range s.Tmux {
		list = append(list, session{tmuxID(t), "tmux session " + t.Name, func() string { return endTmux(t) }})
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

func (v *view) pressInSessions(key string, list []session) {
	if len(list) == 0 {
		return
	}
	at := v.currentSession(list)
	if key == "k" {
		v.ending = &list[at]
	}
	v.session = list[max(0, min(at+steps[key], len(list)-1))].id
}

// currentSession tells where the chosen one is in the list. If it is gone, the one at the top is chosen.
func (v *view) currentSession(list []session) int {
	return max(0, slices.IndexFunc(list, func(s session) bool { return s.id == v.session }))
}

// pressInQuestion is for the question if it may really end.
func (v *view) pressInQuestion(key string, list []session) {
	switch strings.ToLower(key) {
	case "y":
		v.message = "It has already ended: " + v.ending.name
		if slices.ContainsFunc(list, func(s session) bool { return s.id == v.ending.id }) {
			v.message = v.ending.end()
		}
		v.ending = nil
	case "n", "esc":
		v.ending = nil
	}
}
