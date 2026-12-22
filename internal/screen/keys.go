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

	"homeserver/internal/status"
)

var tabs = []string{"System", "Sessions", "Processes"}

const (
	systemTab = iota
	sessionTab
	processTab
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

	session string   // ID of the chosen SSH connection or tmux session
	ending  *session // asks if this one may end, nil while there is no question

	order  int    // of the processes
	filter string // only show processes with these words
	typing bool   // letters go into the filter
	chosen int    // PID of the chosen process, 0 for whatever is at the top

	target *status.Process // the process that gets the signal, nil while the signal menu is closed
	signal int             // the chosen line of the menu
	sure   bool            // asking one more time

	message string // what became of the last signal or session
}

// press does what a key stands for.
func (v *view) press(key string, s status.Status) {
	v.message = ""
	switch {
	case v.ending != nil:
		v.pressInQuestion(key, sessions(s))
		return
	case v.target != nil:
		v.pressInMenu(key)
		return
	case v.typing && steps[key] == 0:
		v.pressInFilter(key)
		return
	}

	key = strings.ToLower(key)
	switch key {
	case "1", "2", "3":
		v.tab = int(key[0] - '1')
	case "right", "tab":
		v.tab = (v.tab + 1) % len(tabs)
	case "left":
		v.tab = (v.tab + len(tabs) - 1) % len(tabs)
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
	}
}

func (v *view) pressInProcesses(key string, list []status.Process) {
	at := v.position(list)
	if step := steps[key]; step != 0 {
		v.chosen = 0
		if at = min(at+step, len(list)-1); at > 0 {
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
	case "k":
		if len(list) > 0 {
			v.target, v.signal, v.sure = &list[at], 0, false
		}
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
	key = strings.ToLower(key)
	switch {
	case key == "esc" || v.sure && key == "n":
		v.target = nil
	case v.sure && key == "y":
		v.message = sendSignal(*v.target, signals[v.signal])
		v.target = nil
	case v.sure: // nothing else counts as an answer
	case key == "up":
		v.signal = max(0, v.signal-1)
	case key == "down":
		v.signal = min(v.signal+1, len(signals)-1)
	case key == "enter":
		v.sure = true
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

// position tells where the chosen process is in the list. If it is gone, the one at the top is chosen.
func (v *view) position(list []status.Process) int {
	return max(0, slices.IndexFunc(list, func(p status.Process) bool { return p.PID == v.chosen }))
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
