// Package screen draws the state of the home server on a terminal as text.
// The laptop has no windows or browser, so this is what its screen shows.
//
//	screen.go  prepares the terminal and draws again every second
//	draw.go    what to draw and where
//	canvas.go  the board that the letters are put on
package screen

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"homeserver/internal/status"
)

const (
	bigFont  = "Lat15-Terminus32x16" // one letter is 16x32 pixels, so it can be read from further away
	fontTime = 10 * time.Second      // after the size of the screen changes, set the font again for this long
)

// Run draws the screen again every second until ctx ends. The state comes from last.
//
// It draws everything every time, not only what changed. Messages from the kernel can get in the
// way and the colors can be reset during boot. Drawing again repairs that within a second.
func Run(ctx context.Context, last func() status.Status) error {
	if width, _ := terminalSize(); width == 0 {
		return errors.New("this can only draw on a terminal")
	}
	console := os.Getenv("TERM") == "linux" // the screen of the laptop. Over SSH the terminal has another name

	// Do not print the keys that are pressed, do not let Ctrl+S stop the screen, and ignore all keys.
	settings := run("stty", "-g") // the settings now
	run("stty", "-echo", "-icanon", "-ixon")
	go io.Copy(io.Discard, os.Stdin)
	fmt.Print("\x1b[?1049h") // put the current screen aside
	defer func() {
		if console {
			fmt.Print("\x1b]R") // original colors
		}
		fmt.Print("\x1b[0m\x1b[H\x1b[2J\x1b[?1049l\x1b[?25h") // clear, then bring back the old screen and the cursor
		run("stty", settings)
	}()

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var width, height int
	var changed time.Time
	for {
		if w, h := terminalSize(); w != width || h != height { // the size can change at any time
			width, height, changed = w, h, time.Now()
		}
		// Use a bigger font on the console. If the graphics driver starts late during boot, another
		// program resets the font. That also changes the size of the screen, so then set it again.
		if console && time.Since(changed) < fontTime {
			run("setfont", bigFont)
			width, height = terminalSize()
		}
		if _, err := os.Stdout.WriteString(draw(last(), time.Now(), width, height, console).encode()); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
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
