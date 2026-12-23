// Package screen shows the state of the home server on a terminal as text and reads its keyboard.
// The laptop has no windows or browser, so this is what its screen shows.
//
//	screen.go  prepares the terminal and draws again when time passes or a key is pressed
//	keys.go    what each key does
//	session.go ends SSH connections and tmux sessions
//	signal.go  sends signals to processes
//	power.go   turns the server off or restarts it
//	draw.go    what to draw and where
//	info.go    what the window about a session or a process says
//	logo.go    the logo that turns
//	canvas.go  the board that the letters are put on
package screen

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"server-dashboard/internal/status"
)

const (
	bigFont  = "Lat15-Terminus32x16" // one letter is 16x32 pixels, so it can be read from further away
	fontTime = 10 * time.Second      // after the size of the screen changes, set the font again for this long
	frames   = 15                    // how often the logo is drawn in a second
)

// Run draws the state from the monitor and does what the keyboard says until ctx ends.
//
// Once a second it sends the whole screen. Messages from the kernel can get in the way and the
// colors can be reset during boot, and this repairs it. In between it only sends what has changed.
func Run(ctx context.Context, monitor *status.Monitor) error {
	if width, _ := terminalSize(); width == 0 {
		return errors.New("this can only draw on a terminal")
	}
	console := os.Getenv("TERM") == "linux" // the screen of the laptop. Over SSH the terminal has another name

	// Get each key at once instead of a line after Enter, do not print it, and do not let Ctrl+S stop the screen.
	settings := run("stty", "-g") // the settings now
	run("stty", "-icanon", "-echo", "-ixon")
	keys := make(chan string)
	go readKeys(os.Stdin, keys)
	fmt.Print("\x1b[?1049h") // put the current screen aside
	defer func() {
		if console {
			fmt.Print("\x1b]R") // original colors
		}
		fmt.Print("\x1b[0m\x1b[H\x1b[2J\x1b[?1049l\x1b[?25h") // clear, then bring back the old screen and the cursor
		run("stty", settings)
	}()

	var v view
	var shown *canvas // what is on the screen, nil to send everything
	var second int64
	var width, height int
	var changed time.Time
	for {
		now := time.Now()
		if now.Unix() != second {
			second, shown = now.Unix(), nil
		}
		if w, h := terminalSize(); w != width || h != height { // the size can change at any time
			width, height, changed, shown = w, h, now, nil
		}
		// Use a bigger font on the console. If the graphics driver starts late during boot, another
		// program resets the font. That also changes the size of the screen, so then set it again.
		if console && shown == nil && now.Sub(changed) < fontTime {
			run("setfont", bigFont)
			width, height = terminalSize()
		}
		state := monitor.Last()
		v.update(state)
		board := draw(v, state, now, width, height, console)
		if _, err := os.Stdout.WriteString(board.encode(shown)); err != nil {
			return err
		}
		shown = board

		every := time.Second
		if v.tab == systemTab {
			every /= frames
		}
		select {
		case <-ctx.Done():
			return nil
		case key := <-keys:
			v.press(key, state)
			if v.message != "" { // something may have ended
				monitor.Refresh()
			}
		case <-time.After(every - now.Sub(now.Truncate(every))):
		}
	}
}

// terminalSize asks the kernel how many columns and rows the terminal has. 0 without a terminal.
func terminalSize() (width, height int) {
	var size struct{ rows, columns, x, y uint16 }
	syscall.Syscall(syscall.SYS_IOCTL, os.Stdout.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&size)))
	return int(size.columns), int(size.rows)
}

// run runs a command that changes the terminal. Drawing works without it, so errors are ignored.
func run(name string, args ...string) string {
	cmd := exec.Command(name, args...)
	cmd.Stdin = os.Stdin // stty and setfont change the terminal that is connected to their input
	out, _ := cmd.Output()
	return strings.TrimSpace(string(out))
}
