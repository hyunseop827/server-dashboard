package screen

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"server-dashboard/internal/status"
)

type signal struct {
	name    string
	meaning string
	number  syscall.Signal
}

// signals are the lines of the signal menu. kill -l shows all signals that Linux has.
var signals = []signal{
	{"TERM", "ask it to end", syscall.SIGTERM},
	{"KILL", "end it at once, it cannot save anything", syscall.SIGKILL},
	{"INT", "the same as Ctrl+C", syscall.SIGINT},
	{"HUP", "the terminal was closed, or read the settings again", syscall.SIGHUP},
	{"STOP", "pause", syscall.SIGSTOP},
	{"CONT", "go on after a pause", syscall.SIGCONT},
}

// sendSignal sends a signal and returns what became of it.
// An account can only reach its own processes, and that is also true for the dashboard.
func sendSignal(p status.Process, s signal) string {
	what := fmt.Sprintf("%s to %d %s", s.name, p.PID, shortCommand(p.Command))

	// Linux gives the number of an ended process to a new one. So first hold on to the process that
	// has the number now, and then check that it is still the one that was on the screen.
	target, err := os.FindProcess(p.PID)
	if err != nil {
		return err.Error()
	}
	defer target.Release()
	if !p.Running() {
		return "It has already ended: " + what
	}
	err = target.Signal(s.number)
	if errors.Is(err, os.ErrPermission) {
		return fmt.Sprintf("Not allowed, it belongs to %s: %s", p.User, what)
	} else if err != nil {
		return fmt.Sprintf("%v: %s", err, what)
	}
	return "Sent " + what
}
