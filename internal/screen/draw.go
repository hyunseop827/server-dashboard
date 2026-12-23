package screen

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"server-dashboard/internal/status"
)

// draw draws the whole screen: the state and the tabs on top, and the open tab below.
func draw(v view, s status.Status, now time.Time, width, height int, console bool) *canvas {
	c := newCanvas(width, height, console)
	line, rest := c.all().top(1)
	drawHeader(line, s, now)
	line, rest = rest.top(1)
	drawTabs(line, v)
	switch v.tab {
	case systemTab:
		drawSystem(rest, v, s, now)
	case sessionTab:
		left, right := rest.left(rest.width / 2)
		drawSSH(left, s.SSH, v.session)
		drawTmux(right, s.Tmux, v.session, now)
		list := sessions(s)
		if at := v.sessionAt(list); v.open && at >= 0 {
			drawInfo(rest, v, list[at].title, list[at].facts, "Kill it? Its processes end too.")
		}
	case processTab:
		drawProcesses(rest, v, s.Processes)
		if at := v.processAt(s.Processes); v.open && at >= 0 {
			p := s.Processes[at]
			drawInfo(rest, v, fmt.Sprintf("PROCESS %d", p.PID), aboutProcess(p, s), "")
		}
		if v.target != nil {
			drawMenu(rest, v)
		}
	case powerTab:
		drawPower(rest, v)
		if v.open {
			drawInfo(rest, v, strings.ToUpper(v.power), aboutPower(s), "Run sudo "+v.power+"? All of this ends.")
		}
	}
	return c
}

/* The first two rows */

func drawHeader(a area, s status.Status, now time.Time) {
	x := a.put(1, 0, white, s.Host.Name) + 2
	switch {
	case !connected(s.Network):
		x = a.put(x, 0, red+filled, " OFFLINE ")
	case len(s.Problems) > 0:
		x = a.put(x, 0, orange+filled, " ERROR ")
	default:
		x = a.put(x, 0, green+filled, " ONLINE ")
	}
	if s.Battery != nil {
		power := " (battery)"
		if s.Battery.PluggedIn {
			power = " (AC)"
		}
		x = a.put(x, 0, soft, power)
	}

	_, rest := a.left(x + 2)
	problems := strings.Join(s.Problems, ", ")
	up := time.Duration(s.Host.Uptime) * time.Second
	about := fmt.Sprintf("uptime: %s   %s ", duration(up), now.Format("2006-01-02 15:04:05"))
	if long := s.Host.OS + "   " + about; width(problems)+2+width(long) <= rest.width {
		about = long // the name of the system is the first thing to leave out when there is no room
	}
	rest.right(0, soft, about)
	rest, _ = rest.left(rest.width - width(about) - 2)
	rest.put(0, 0, orange, problems)
}

// connected tells if the server has an IP from the router. Without one the Mac cannot connect.
func connected(cards []status.Interface) bool {
	return slices.ContainsFunc(cards, func(card status.Interface) bool { return len(card.IPs) > 0 })
}

func drawTabs(a area, v view) {
	a, _ = a.left(a.width - 1)
	x := 1
	for i, name := range tabs {
		color := soft
		if i == v.tab {
			color = white + filled
		}
		text := fmt.Sprintf(" %d %s ", (i+1)%len(tabs), name)
		if i == powerTab { // on the right, away from the others
			a.right(0, color, text)
			a, _ = a.left(a.width - width(text) - 2)
		} else {
			x = a.put(x, 0, color, text) + 1
		}
	}
	_, rest := a.left(x)
	switch {
	case v.open || v.target != nil: // the window says what to press
	case v.tab == systemTab:
		rest.right(0, soft, "↑↓ logo")
	case v.tab != processTab && v.message != "":
		rest.right(0, white, v.message)
	case v.tab == sessionTab && v.session == "", v.tab == powerTab && v.power == "":
		rest.right(0, soft, "↓ choose")
	case v.tab == sessionTab:
		rest.right(0, soft, "←→↑↓ choose   Enter info   k kill")
	case v.tab == powerTab:
		rest.right(0, soft, "←→ choose   Enter press")
	case v.chosen == 0:
		rest.right(0, soft, "↓ choose   / filter   s sort")
	default:
		rest.right(0, soft, "↑↓ choose   Enter info   k kill   / filter   s sort")
	}
}

/* Tab 1: everything about the hardware, next to the logo */

func drawSystem(a area, v view, s status.Status, now time.Time) {
	in := a.box("SYSTEM", "")
	logo := logos[(ownLogo(s.Host.IDs)+v.logo)%len(logos)]
	if left, right := in.left(logoWidth + 8); right.width >= 45 {
		drawLogo(left, logo, logoHeight, now)
		in = right
	}
	rows := systemRows(s)
	if len(rows) > in.height { // too little room for empty rows
		rows = slices.DeleteFunc(rows, func(row func(area)) bool { return row == nil })
	}
	_, in = in.top((in.height - len(rows)) / 2)
	for _, row := range rows {
		var line area
		line, in = in.top(1)
		if row != nil {
			row(line)
		}
	}
}

// systemRows returns a function for each row, which draws it. An empty row is nil.
func systemRows(s status.Status) []func(area) {
	const nameWidth, textWidth = 9, 17
	var rows []func(area)
	add := func(row func(area)) { rows = append(rows, row) }
	title := func(text, note string) {
		if len(rows) > 0 {
			add(nil)
		}
		add(func(a area) {
			_, rest := a.left(a.put(0, 0, white, text) + 2)
			rest.right(0, soft, note)
		})
	}
	meter := func(name string, percent float64, text string, warn bool) {
		color := blue
		if warn {
			color = orange
		}
		add(func(a area) {
			a.put(0, 0, soft, cut(name, nameWidth-1))
			a.meter(nameWidth, 0, a.width-nameWidth-textWidth-1, color, percent)
			a.right(0, white, text)
		})
	}
	space := func(name string, used, total uint64) {
		percent := float64(used) / float64(max(1, total)) * 100
		meter(name, percent, bytes(used)+" / "+bytes(total), percent > 90)
	}

	about := []string{modelName(s.CPU.Model)}
	if s.CPU.GHz > 0 {
		about = append(about, fmt.Sprintf("%.1fGHz", s.CPU.GHz))
	}
	about = append(about, fmt.Sprintf("load %.2f %.2f %.2f", s.CPU.Load[0], s.CPU.Load[1], s.CPU.Load[2]))
	title(fmt.Sprintf("CPU usage  %.0f%%", s.CPU.Usage), strings.Join(about, "  "))
	half := (len(s.CPU.Threads) + 1) / 2 // like htop, fill the left column first
	for i := range half {
		add(func(a area) {
			left, right := a.left((a.width - 3) / 2)
			_, right = right.left(3)
			drawThread(left, s.CPU.Threads, i)
			drawThread(right, s.CPU.Threads, i+half)
		})
	}

	title("Memory", "")
	space("RAM", s.Memory.Used, s.Memory.Total)
	if s.Memory.SwapUsed > 0 {
		space("Swap", s.Memory.SwapUsed, s.Memory.SwapTotal)
	}

	title("Disk", "")
	for _, disk := range s.Disks {
		space(path.Base(disk.Path), disk.Used, disk.Used+disk.Free)
	}

	if b := s.Battery; b != nil {
		state := "unplugged"
		if b.PluggedIn {
			state = "plugged in"
		} else if b.Hours > 0 {
			state = duration(time.Duration(b.Hours*float64(time.Hour))) + " left"
		}
		title("Battery", "")
		meter("Charge", b.Percent, fmt.Sprintf("%.0f%%  %s", b.Percent, state), false)
	}

	if len(s.Sensors) > 0 {
		title("Temperature", "")
	}
	for _, sensor := range s.Sensors {
		meter(sensor.Name, sensor.Temp, fmt.Sprintf("%.0f°C", sensor.Temp), sensor.Hot())
	}

	title("Network", "")
	for _, card := range s.Network {
		address, note := "", "not connected"
		if len(card.IPs) > 0 {
			address, note = card.IPs[0]+"  ", ""
			if card.Gateway != "" {
				note = "router " + card.Gateway
			}
		} else if card.Kind == "lan" && !card.Up {
			note = "no cable"
		}
		add(func(a area) {
			a.put(0, 0, soft, cut(card.Name, nameWidth-1))
			a.put(a.put(nameWidth, 0, white, address), 0, soft, note)
		})
		if len(card.IPs) > 0 {
			speed := fmt.Sprintf("↓ %s/s  ↑ %s/s", bytes(uint64(card.Receive)), bytes(uint64(card.Send)))
			if card.Signal != 0 {
				speed += fmt.Sprintf("  %.0fdBm", card.Signal)
			}
			add(func(a area) { a.put(nameWidth, 0, soft, speed) })
		}
	}
	return rows
}

func drawThread(a area, threads []float64, i int) {
	if i < len(threads) { // the last row has only one with an odd number of threads
		a.put(0, 0, soft, fmt.Sprintf("%2d", i))
		a.meter(3, 0, a.width-8, blue, threads[i])
		a.right(0, white, fmt.Sprintf("%.0f%%", threads[i]))
	}
}

var modelNoise = regexp.MustCompile(`\((R|TM)\)|Intel|Core|CPU|@.*$`)

// modelName shortens "Intel(R) Core(TM) i5-10210U CPU @ 1.60GHz" to "i5-10210U".
func modelName(model string) string {
	return strings.Join(strings.Fields(modelNoise.ReplaceAllString(model, "")), " ")
}

/* Tab 2: SSH and tmux */

// row is one row of a list, with text on the left and on the right.
type row struct {
	color       color
	left, right string
	chosen      bool
}

func drawRows(a area, rows []row, empty string) {
	if len(rows) == 0 {
		a.put(0, 0, soft, empty)
	}
	// If there is no room for the chosen one, leave out what is at the top.
	at := slices.IndexFunc(rows, func(row row) bool { return row.chosen })
	rows = rows[max(0, min(at, at-a.height+4)):]
	for y, row := range rows {
		if y == a.height-1 && len(rows) > a.height {
			a.put(0, y, soft, "…")
			break
		}
		a.right(y, soft, row.right)
		left, _ := a.left(a.width - width(row.right) - 2)
		left.put(0, y, row.color, row.left)
		if row.chosen {
			a.mark(y, blue)
		}
	}
}

func drawSSH(a area, connections []status.SSH, chosen string) {
	var rows []row
	for i, c := range connections {
		if i > 0 {
			rows = append(rows, row{})
		}
		since := ""
		if c.Seconds > 0 {
			since = "for " + duration(time.Duration(c.Seconds)*time.Second)
		}
		rows = append(rows, row{white, c.From, since, sshID(c) == chosen}, row{soft, "  " + doing(c), "", false})
	}
	drawRows(a.box(fmt.Sprintf("SSH %d", len(connections)), ""), rows, "nobody is connected")
}

// doing tells what a connection is used for now.
func doing(c status.SSH) string {
	switch {
	case c.Waiting:
		return "waiting for a command"
	case c.Command == "":
		return "port forwarding"
	}
	return shortCommand(c.Command)
}

func drawTmux(a area, sessions []status.TmuxSession, chosen string, now time.Time) {
	var rows []row
	for i, session := range sessions {
		if i > 0 {
			rows = append(rows, row{})
		}
		state := "detached"
		if session.Attached {
			state = "attached"
		}
		rows = append(rows, row{white, session.Name, state, tmuxID(session) == chosen})
		for _, pane := range session.Panes {
			running := pane.Command
			// Leave out titles with letters that the console cannot show. They would only be a row of ?.
			if pane.Title != "" && !(a.console && strings.ContainsFunc(pane.Title, func(r rune) bool { return !drawable(r) })) {
				running += ": " + pane.Title
			}
			changed := max(0, now.Sub(time.Unix(pane.Active, 0)))
			rows = append(rows, row{soft, "  " + running, "changed " + duration(changed) + " ago", false})
		}
	}
	drawRows(a.box(fmt.Sprintf("TMUX %d", len(sessions)), ""), rows, "no sessions")
}

/* Tab 3: processes */

func drawProcesses(a area, v view, all []status.Process) {
	list := v.list(all)
	at := v.processAt(list)
	rows := max(0, a.height-4) // without the border, the filter and the titles
	first := max(0, min(at-rows/2, len(list)-rows))
	last := min(first+rows, len(list))

	note := ""
	if len(list) > rows {
		note = fmt.Sprintf("%d-%d of %d", first+1, last, len(list))
	}
	in := a.box(fmt.Sprintf("PROCESSES %d", len(all)), note)
	drawFilter(in, v, len(list))

	const format = "%7s  %-10s  %-8s  %6s  %7s  %7s  %s"
	pid, cpu, memory := "PID", "CPU%", "MEMORY"
	switch v.order {
	case byCPU:
		cpu += "↓"
	case byMemory:
		memory += "↓"
	case byPID:
		pid += "↑"
	}
	in.put(0, 1, soft, fmt.Sprintf(format, pid, "USER", "STATE", cpu, memory, "AGE", "COMMAND"))
	for i, p := range list[first:last] {
		in.put(0, 2+i, white, fmt.Sprintf(format, fmt.Sprint(p.PID), cut(p.User, 10), p.State, fmt.Sprintf("%.1f", p.CPU),
			bytes(p.Memory), duration(time.Duration(p.Seconds)*time.Second), shortCommand(p.Command)))
	}
	if at >= 0 {
		in.mark(2+at-first, blue)
	}
}

func drawFilter(a area, v view, found int) {
	x := 0
	if v.typing || v.filter != "" {
		x = a.put(0, 0, soft, "Filter: ")
		x = a.put(x, 0, white, v.filter)
		help := "Esc clear"
		if v.typing {
			a.put(x, 0, white+filled, " ") // the cursor
			help = "Enter done   " + help
		}
		x = a.put(x+3, 0, soft, fmt.Sprintf("%d found   %s", found, help)) + 3
	}
	_, rest := a.left(x)
	rest.right(0, white, v.message)
}

func drawMenu(a area, v view) {
	p, chosen := v.target, signals[v.signal]
	in := a.window(66, len(signals)+6).box("SEND A SIGNAL", "")
	in.put(0, 0, white, fmt.Sprintf("%d  %s  %s", p.PID, p.User, shortCommand(p.Command)))
	for i, s := range signals {
		in.put(0, 2+i, soft, fmt.Sprintf(" %-5s %s", s.name, s.meaning))
	}
	in.mark(2+v.signal, blue)
	if v.sure {
		drawButtons(in, v, orange, fmt.Sprintf("Send %s to %d?", chosen.name, p.PID), "no", "yes")
	} else {
		in.put(0, in.height-1, soft, "↑↓ choose   Enter send   Esc back")
	}
}

/* Windows */

const (
	infoName  = 11 // cells for the name of a fact
	infoWidth = 65 // cells for its value
)

// drawInfo draws a window that says more about something, with buttons. question is what it asks in the end.
func drawInfo(a area, v view, title string, facts []fact, question string) {
	in := a.window(infoName+infoWidth+4, max(14, len(facts)+4)).box(title, "")
	lines, _ := in.top(in.height - 2)
	for y, f := range facts {
		if y == lines.height-1 && len(facts) > lines.height {
			lines.put(0, y, soft, "…")
			break
		}
		lines.put(0, y, soft, cut(f.name, infoName-1))
		lines.put(infoName, y, white, f.value)
	}
	if v.sure {
		drawButtons(in, v, orange, question, "no", "yes")
	} else {
		drawButtons(in, v, soft, "←→ choose   Enter press   Esc back", "back", "kill")
	}
}

// drawButtons draws two buttons at the end of the last row, and text before them.
func drawButtons(a area, v view, color color, text, left, right string) {
	left, right = "  "+left+"  ", "  "+right+"  "
	_, line := a.top(a.height - 1)
	line, buttons := line.left(line.width - width(left) - width(right) - 2)
	line.put(0, 0, color, text)
	first, second := blue+filled, soft+filled
	if v.right {
		first, second = second, first
	}
	buttons.put(buttons.put(0, 0, first, left)+2, 0, second, right)
}

/* Shorter text */

var commandFolder = regexp.MustCompile(`^[^\s\[]*/(\S)`)

// shortCommand shortens "/usr/bin/vim notes.md" to "vim notes.md".
// Names of kernel workers ("[kworker/0:1]") stay as they are.
func shortCommand(command string) string {
	return commandFolder.ReplaceAllString(command, "$1")
}

func bytes(n uint64) string {
	v := float64(n)
	for _, unit := range []string{"B", "K", "M", "G"} {
		if v < 1000 {
			if unit == "B" || v >= 100 {
				return fmt.Sprintf("%.0f%s", v, unit)
			}
			return fmt.Sprintf("%.1f%s", v, unit)
		}
		v /= 1024
	}
	return fmt.Sprintf("%.1fT", v)
}

func duration(d time.Duration) string {
	days, hours, minutes := int(d.Hours())/24, int(d.Hours())%24, int(d.Minutes())%60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("%dm", minutes)
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}
