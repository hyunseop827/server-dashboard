package screen

import (
	"cmp"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"server-dashboard/internal/status"
)

// Their keys are 1, 2, 3 and 0.
var tabs = []string{"System", "Sessions", "Processes", "Power"}

const (
	systemTab = iota
	sessionTab
	processTab
	powerTab
)

const (
	byCPU = iota
	byMemory
	byPID
	orders // how many there are
)

// steps is how far these keys go in a list.
var steps = map[string]int{"up": -1, "down": 1, "pageup": -10, "pagedown": 10}

// view is what the person chose with the keyboard.
type view struct {
	tab  int
	logo int // how many logos after that of this system

	session string // ID of the chosen SSH connection or tmux session, "" for none

	order  int    // of the processes
	filter string // only show processes with these words
	typing bool   // letters go into the filter
	chosen int    // PID of the chosen process, 0 for none

	power string // "poweroff" or "reboot" is chosen, "" for none

	target *status.Process // the process that gets the signal, nil while the signal menu is closed
	signal int             // the chosen line of the menu

	open  bool // the window about what is chosen is open, with the buttons back and kill
	sure  bool // the window or the menu asks one more time, with the buttons no and yes
	right bool // the button on the right is chosen

	message string // what became of the last thing that was done
}

// press does what a key stands for.
func (v *view) press(key string, s status.Status) {
	v.message = ""
	if v.typing && steps[key] == 0 {
		v.pressInFilter(key)
		return
	}
	key = strings.ToLower(key)
	switch {
	case v.target != nil:
		v.pressInMenu(key)
		return
	case v.open && v.tab == sessionTab:
		v.pressInSession(key, sessions(s))
		return
	case v.open && v.tab == powerTab:
		v.pressInPower(key)
		return
	case v.open:
		v.pressInProcess(key, v.list(s.Processes))
		return
	}

	switch key {
	case "0", "1", "2", "3":
		v.openTab(int(key[0]) - '1')
	case "tab":
		v.openTab(v.tab + 1)
	case "left", "right":
		if v.session != "" || v.power != "" {
			break // they go between the two sides of the tab
		} else if key == "left" {
			v.openTab(v.tab - 1)
		} else {
			v.openTab(v.tab + 1)
		}
	}
	switch v.tab {
	case systemTab:
		if step := steps[key]; step != 0 {
			v.logo += len(logos) + step
		}
	case sessionTab:
		v.pressInSessions(key, sessions(s))
	case processTab:
		v.pressInProcesses(key, v.list(s.Processes))
	case powerTab:
		v.pressInPower(key)
	}
}

// openTab opens a tab. Nothing is chosen there until an arrow goes down into the list.
func (v *view) openTab(n int) {
	v.tab = (n + len(tabs)) % len(tabs)
	v.session, v.chosen, v.power = "", 0, ""
}

// update lets go of the session or the process that was chosen when it is gone.
func (v *view) update(s status.Status) {
	switch {
	case v.tab == powerTab,
		v.tab == sessionTab && v.sessionAt(sessions(s)) >= 0,
		v.tab == processTab && v.processAt(v.list(s.Processes)) >= 0:
		return
	}
	if v.open {
		v.message = "It has ended"
	}
	v.session, v.chosen, v.open = "", 0, false
}

// move returns the place in a list of n after a step. Above the first one is -1, where nothing is chosen.
func move(at, step, n int) int {
	if at > 0 {
		at = max(0, at+step) // stop at the first one before leaving the list
	} else {
		at += step
	}
	return max(-1, min(at, n-1))
}

// pressInButtons is for the two buttons of a window.
func (v *view) pressInButtons(key string) {
	switch key {
	case "left":
		v.right = false
	case "right":
		v.right = true
	case "tab":
		v.right = !v.right
	}
}

func (v *view) pressInProcesses(key string, list []status.Process) {
	at := v.processAt(list)
	if step := steps[key]; step != 0 {
		v.chosen = 0
		if at = move(at, step, len(list)); at >= 0 {
			v.chosen = list[at].PID // follow this process when the order changes
		}
	}
	switch key {
	case "/":
		v.typing = true
	case "esc":
		v.filter, v.chosen = "", 0
	case "s":
		v.order = (v.order + 1) % orders
	case "enter":
		v.open, v.sure, v.right = at >= 0, false, false
	case "k":
		if at >= 0 {
			v.target, v.signal, v.sure = &list[at], 0, false
		}
	}
}

// pressInProcess is for the window about one process.
func (v *view) pressInProcess(key string, list []status.Process) {
	switch {
	case key == "esc" || key == "enter" && !v.right:
		v.open = false
	case key == "enter" || key == "k":
		v.open = false
		v.pressInProcesses("k", list) // opens the signal menu
	default:
		v.pressInButtons(key)
	}
}

func (v *view) pressInFilter(key string) {
	switch key {
	case "enter":
		v.typing = false
		return
	case "esc":
		v.typing, v.filter = false, ""
	case "backspace":
		_, size := utf8.DecodeLastRuneInString(v.filter)
		v.filter = v.filter[:len(v.filter)-size]
	default:
		if utf8.RuneCountInString(key) == 1 { // a letter, not the name of a key
			v.filter += key
		}
	}
	v.chosen = 0
}

func (v *view) pressInMenu(key string) {
	switch {
	case key == "esc" || key == "enter" && v.sure && !v.right:
		v.target = nil
	case key == "enter" && v.sure:
		v.message = sendSignal(*v.target, signals[v.signal])
		v.target = nil
	case key == "enter":
		v.sure, v.right = true, false
	case v.sure:
		v.pressInButtons(key)
	default:
		v.signal = max(0, min(v.signal+steps[key], len(signals)-1))
	}
}

// list returns the processes to show, in the chosen order. Each word of the filter must be in the
// PID, the account or the command.
func (v *view) list(all []status.Process) []status.Process {
	words := strings.Fields(strings.ToLower(v.filter))
	var list []status.Process
	for _, p := range all {
		text := strings.ToLower(fmt.Sprint(p.PID, " ", p.User, " ", shortCommand(p.Command)))
		if !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) }) {
			list = append(list, p)
		}
	}
	slices.SortFunc(list, func(a, b status.Process) int {
		cpu, memory, pid := cmp.Compare(b.CPU, a.CPU), cmp.Compare(b.Memory, a.Memory), a.PID-b.PID
		switch v.order {
		case byMemory:
			return cmp.Or(memory, cpu, pid)
		case byPID:
			return pid
		}
		return cmp.Or(cpu, memory, pid)
	})
	return list
}

// processAt tells where the chosen process is in the list, -1 for none.
func (v *view) processAt(list []status.Process) int {
	return slices.IndexFunc(list, func(p status.Process) bool { return p.PID == v.chosen })
}

/* From the terminal */

// readKeys sends the name of each key that is pressed. The name of a letter is the letter.
func readKeys(in io.Reader, keys chan<- string) {
	buffer := make([]byte, 256)
	for {
		n, err := in.Read(buffer)
		if err != nil {
			return
		}
		for _, key := range parseKeys(string(buffer[:n])) {
			keys <- key
		}
	}
}

var keyNames = map[string]string{
	"\x1b[A": "up", "\x1b[B": "down", "\x1b[C": "right", "\x1b[D": "left",
	"\x1b[5~": "pageup", "\x1b[6~": "pagedown",
	"\x1b": "esc", "\t": "tab", "\n": "enter", "\r": "enter", "\x7f": "backspace", "\b": "backspace",
}

// A key without a letter, such as an arrow, arrives as several letters that start with ESC.
var longKey = regexp.MustCompile(`^\x1b(\[\[.|[\[O][0-9;]*.)?`)

func parseKeys(text string) []string {
	var keys []string
	for text = strings.ToValidUTF8(text, ""); text != ""; {
		key := longKey.FindString(text)
		if key == "" {
			_, size := utf8.DecodeRuneInString(text)
			key = text[:size]
		}
		text = text[len(key):]
		if name := keyNames[key]; name != "" {
			keys = append(keys, name)
		} else if r, _ := utf8.DecodeRuneInString(key); unicode.IsPrint(r) {
			keys = append(keys, key)
		}
	}
	return keys
}
