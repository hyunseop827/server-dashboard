package screen

import (
	"cmp"
	"os"
	"os/exec"
	"strings"
	"time"

	"server-dashboard/internal/status"
)

// powers are the two sides of tab 0. The files of the signs are like those of the logos.
var powers = []struct {
	name    string // also the command
	meaning string
	sign    logo
}{
	{"poweroff", "Off until you press its power button", readLogo("power/poweroff.txt")},
	{"reboot", "Off and on again by itself", readLogo("power/reboot.txt")},
}

// asRoot runs a command as root and returns what it says. sudo does this without a password only for
// poweroff and reboot, and only after the step in README.md. The tests replace this function, so
// that they never turn a computer off.
var asRoot = func(command string) (string, error) {
	cmd := exec.Command("sudo", "-n", command) // -n: do not ask for a password
	cmd.Env = append(os.Environ(), "LC_ALL=C") // in English, the console has no Korean letters
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func runPower(name string) string {
	if out, err := asRoot("/usr/sbin/" + name); err != nil {
		return cmp.Or(out, err.Error()) + ". See README.md"
	}
	return "The server is shutting down"
}

// aboutPower lists what ends together with the server.
func aboutPower(s status.Status) []fact {
	var connections, sessions []string
	for _, c := range s.SSH {
		connections = append(connections, c.From+"  "+doing(c))
	}
	for _, t := range s.Tmux {
		var running []string
		for _, pane := range t.Panes {
			running = append(running, pane.Command)
		}
		sessions = append(sessions, t.Name+"  "+strings.Join(running, ", "))
	}
	if connections == nil {
		connections = []string{"nobody is connected"}
	}
	if sessions == nil {
		sessions = []string{"no sessions"}
	}
	facts := []fact{{"Since", since(s.Host.Uptime, s.Time)}}
	return append(append(facts, together("SSH", connections)...), together("tmux", sessions)...)
}

/* Keys */

// pressInPower is for tab 0 and its window. poweroff is on the left and reboot on the right.
func (v *view) pressInPower(key string) {
	switch {
	case v.open && (key == "esc" || key == "enter" && !v.right):
		v.open = false
	case v.open && key == "enter":
		v.open = false
		v.message = runPower(v.power)
	case v.open:
		v.pressInButtons(key)
	case key == "up" || key == "esc":
		v.power = ""
	case key == "down" && v.power == "" || key == "left" && v.power != "":
		v.power = "poweroff"
	case key == "right" && v.power != "":
		v.power = "reboot"
	case key == "enter" && v.power != "":
		v.open, v.sure, v.right = true, true, false
	}
}

/* Drawing */

func drawPower(a area, v view) {
	left, right := a.left(a.width / 2)
	for i, side := range []area{left, right} {
		p := powers[i]
		in := side.box(strings.ToUpper(p.name), "")
		picture, text := in.top(in.height - 3)
		drawLogo(picture, p.sign, len(p.sign.body), time.UnixMilli(0)) // from the front, it does not turn
		text.put(max(0, (text.width-width(p.meaning))/2), 0, soft, p.meaning)
		if p.name == v.power {
			text.mark(0, blue)
		}
	}
}
