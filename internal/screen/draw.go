package screen

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"homeserver/internal/status"
)

// draw는 화면 전체를 그린다. 위에서부터 줄을 떼어 가며 하나씩 채운다.
func draw(s status.Status, now time.Time, width, height int, console bool) *canvas {
	c := newCanvas(width, height, console)
	part, rest := c.all().top(1)
	drawHeader(part, s, now)

	part, rest = rest.top(threadRows(len(s.CPU.Threads)) + 2)
	drawCPU(part, s)

	part, rest = rest.top(min(2+max(len(meters(s))+1, networkRows(s.Network)), rest.height/2))
	left, right := part.left(part.width / 2)
	drawSystem(left, s)
	drawNetwork(right, s.Network)

	// 접속과 tmux는 필요한 만큼, 많아도 남은 줄의 절반까지만 쓴다.
	panes := 0
	for _, session := range s.Tmux {
		panes += len(session.Panes)
	}
	part, rest = rest.top(min(3+max(1, len(s.SSH), panes), rest.height/2))
	left, right = part.left(part.width / 2)
	drawSSH(left, s.SSH)
	drawTmux(right, s.Tmux, now)

	drawProcesses(rest, s.Processes)
	return c
}

/* 맨 윗줄 */

func drawHeader(a area, s status.Status, now time.Time) {
	up := time.Duration(s.Host.Uptime) * time.Second
	about := fmt.Sprintf("up %s   %s ", duration(up), now.Format("2006-01-02 15:04:05"))
	if a.width > 110 {
		about = s.Host.OS + "   " + about
	}
	a.right(0, soft, about)
	a, _ = a.left(a.width - width(about) - 2)

	x := a.put(1, 0, white, s.Host.Name) + 2
	switch {
	case !connected(s.Network):
		a.put(x, 0, red+filled, " OFFLINE ")
	case len(s.Problems) > 0:
		var reasons []string
		for _, p := range s.Problems {
			reasons = append(reasons, p.English)
		}
		x = a.put(x, 0, orange+filled, " ERROR ") + 1
		a.put(x, 0, orange, strings.Join(reasons, ", "))
	default:
		a.put(x, 0, green+filled, " ONLINE ")
	}
}

// connected는 공유기에서 받은 IP가 있는지 알려 준다. 없으면 맥북에서 접속할 수 없다.
func connected(cards []status.Interface) bool {
	return slices.ContainsFunc(cards, func(card status.Interface) bool { return len(card.IPs) > 0 })
}

/* CPU: 스레드마다 막대 하나 */

const threadColumns = 2

func threadRows(threads int) int { return (threads + threadColumns - 1) / threadColumns }

func drawCPU(a area, s status.Status) {
	note := []string{modelName(s.CPU.Model)}
	if s.CPU.GHz > 0 {
		note = append(note, fmt.Sprintf("%.1fGHz", s.CPU.GHz))
	}
	note = append(note, fmt.Sprintf("load %.2f %.2f %.2f", s.CPU.Load[0], s.CPU.Load[1], s.CPU.Load[2]))
	in := a.box(fmt.Sprintf("CPU %.0f%%", s.CPU.Usage), strings.Join(note, "  "))

	// htop처럼 왼쪽 열을 다 채운 다음 오른쪽 열로 간다.
	const gap = 3
	rows, width := threadRows(len(s.CPU.Threads)), (in.width-gap)/threadColumns
	for i, usage := range s.CPU.Threads {
		x, y := i/rows*(width+gap), i%rows
		in.put(x, y, soft, fmt.Sprintf("%2d", i))
		in.meter(x+3, y, width-3-5, blue, usage)
		in.put(x+width-4, y, white, fmt.Sprintf("%3.0f%%", usage))
	}
}

var modelNoise = regexp.MustCompile(`\((R|TM)\)|Intel|Core|CPU|@.*$`)

// modelName은 "Intel(R) Core(TM) i5-10210U CPU @ 1.60GHz"를 "i5-10210U"로 줄인다.
func modelName(model string) string {
	return strings.Join(strings.Fields(modelNoise.ReplaceAllString(model, "")), " ")
}

/* 메모리, 디스크, 배터리, 온도 */

type meter struct {
	name    string
	percent float64
	text    string
	color   color
}

func meters(s status.Status) []meter {
	full := func(percent float64) color {
		if percent > 90 {
			return orange
		}
		return blue
	}
	var list []meter
	add := func(name string, used, total uint64) {
		if total > 0 {
			percent := float64(used) / float64(total) * 100
			list = append(list, meter{name, percent, bytes(used) + " / " + bytes(total), full(percent)})
		}
	}
	add("Memory", s.Memory.Used, s.Memory.Total)
	if s.Memory.SwapUsed > 0 {
		add("Swap", s.Memory.SwapUsed, s.Memory.SwapTotal)
	}
	for _, disk := range s.Disks {
		name := "Disk"
		if disk.Path != "/" {
			name = path.Base(disk.Path)
		}
		add(name, disk.Used, disk.Used+disk.Free)
	}
	if b := s.Battery; b != nil {
		m := meter{"Battery", b.Percent, fmt.Sprintf("%.0f%%  plugged in", b.Percent), blue}
		if !b.PluggedIn {
			m.color, m.text = orange, fmt.Sprintf("%.0f%%  unplugged", b.Percent)
			if b.Hours > 0 {
				m.text = fmt.Sprintf("%.0f%%  %s left", b.Percent, duration(time.Duration(b.Hours*float64(time.Hour))))
			}
		}
		list = append(list, m)
	}
	return list
}

func drawSystem(a area, s status.Status) {
	const nameWidth, textWidth = 9, 17
	in := a.box("SYSTEM", "")
	y := 0
	for _, m := range meters(s) {
		in.put(0, y, soft, cut(m.name, nameWidth-1))
		in.meter(nameWidth, y, in.width-nameWidth-textWidth-1, m.color, m.percent)
		in.right(y, white, m.text)
		y++
	}

	names := map[string]string{"와이파이": "Wi-Fi", "메인보드": "Board", "칩셋": "Chipset"}
	in.put(0, y, soft, "Temp")
	if len(s.Sensors) == 0 {
		in.put(nameWidth, y, soft, "no sensors")
	}
	x := nameWidth
	for _, sensor := range s.Sensors {
		x = in.put(x, y, soft, cmp.Or(names[sensor.Name], sensor.Name)+" ")
		x = in.put(x, y, white, fmt.Sprintf("%.0f°C", sensor.Temp)) + 2
	}
}

/* 네트워크 */

// networkRows는 필요한 줄 수다. 연결된 카드는 둘째 줄에 속도를 쓴다.
func networkRows(cards []status.Interface) int {
	rows := len(cards)
	for _, card := range cards {
		if len(card.IPs) > 0 {
			rows++
		}
	}
	return rows
}

func drawNetwork(a area, cards []status.Interface) {
	in := a.box("NETWORK", "")
	const nameWidth = 9
	y := 0
	for _, card := range cards {
		in.put(0, y, soft, cut(card.Name, nameWidth-1))
		if len(card.IPs) == 0 {
			text := "not connected"
			if card.Kind == "lan" && !card.Up {
				text = "no cable"
			}
			in.put(nameWidth, y, soft, text)
			y++
			continue
		}
		x := in.put(nameWidth, y, white, card.IPs[0]) + 2
		if card.Gateway != "" {
			in.put(x, y, soft, "router "+card.Gateway)
		}
		text := fmt.Sprintf("↓ %s/s  ↑ %s/s", bytes(uint64(card.Receive)), bytes(uint64(card.Send)))
		if card.Signal != 0 {
			text += fmt.Sprintf("  %.0fdBm", card.Signal)
		}
		in.put(nameWidth, y+1, soft, text)
		y += 2
	}
}

/* 표 */

type column struct {
	title string
	width int  // 0이면 남는 자리를 모두 쓴다
	right bool // 숫자는 오른쪽에 맞춘다
}

// table은 표를 그린다. 자리가 모자라면 마지막 줄에 몇 개가 더 있는지 쓴다.
func (a area) table(columns []column, rows [][]string, empty string) {
	const gap = 2
	free := a.width - gap*(len(columns)-1)
	for _, c := range columns {
		free -= c.width
	}
	line := func(y int, color color, texts []string) {
		x := 0
		for i, c := range columns {
			w := c.width
			if w == 0 {
				w = max(0, free)
			}
			cell := area{a.canvas, a.x + x, a.y + y, max(0, min(w, a.width-x)), min(1, a.height-y)}
			if c.right {
				cell.right(0, color, texts[i])
			} else {
				cell.put(0, 0, color, texts[i])
			}
			x += w + gap
		}
	}

	var titles []string
	for _, c := range columns {
		titles = append(titles, c.title)
	}
	line(0, soft, titles)
	if len(rows) == 0 {
		a.put(0, 1, soft, empty)
	}
	for i, row := range rows {
		if i == a.height-2 && len(rows) > a.height-1 {
			a.put(0, i+1, soft, fmt.Sprintf("+%d more", len(rows)-i))
			break
		}
		line(i+1, white, row)
	}
}

func drawSSH(a area, list []status.SSH) {
	in := a.box(fmt.Sprintf("SSH %d", len(list)), "")
	var rows [][]string
	for _, c := range list {
		doing := "port forwarding"
		if c.Waiting {
			doing = "idle"
		} else if c.Command != "" {
			doing = shortCommand(c.Command)
		}
		since := ""
		if c.Seconds > 0 {
			since = duration(time.Duration(c.Seconds) * time.Second)
		}
		rows = append(rows, []string{c.From, doing, since})
	}
	in.table([]column{{"FROM", 15, false}, {"DOING", 0, false}, {"SINCE", 7, true}}, rows, "nobody is connected")
}

func drawTmux(a area, sessions []status.TmuxSession, now time.Time) {
	in := a.box(fmt.Sprintf("TMUX %d", len(sessions)), "")
	var rows [][]string
	for _, session := range sessions {
		for i, pane := range session.Panes {
			name := session.Name
			if i > 0 {
				name = ""
			}
			running := pane.Command
			// 제목에 콘솔이 보여 줄 수 없는 글자가 있으면 ?만 늘어서므로 뺀다.
			if pane.Title != "" && !(a.console && strings.ContainsFunc(pane.Title, func(r rune) bool { return !drawable(r) })) {
				running += ": " + pane.Title
			}
			quiet := max(0, now.Sub(time.Unix(pane.Active, 0)))
			rows = append(rows, []string{name, running, duration(quiet)})
		}
	}
	in.table([]column{{"SESSION", 14, false}, {"RUNNING", 0, false}, {"QUIET", 7, true}}, rows, "no sessions")
}

func drawProcesses(a area, processes status.Processes) {
	in := a.box(fmt.Sprintf("PROCESSES %d", processes.Total), "100% = one thread")
	list := slices.SortedFunc(slices.Values(processes.List), func(a, b status.Process) int {
		return cmp.Or(cmp.Compare(b.CPU, a.CPU), cmp.Compare(b.Memory, a.Memory))
	})
	var rows [][]string
	for _, p := range list[:min(len(list), max(0, in.height-1))] {
		rows = append(rows, []string{
			fmt.Sprint(p.PID), p.User, fmt.Sprintf("%.1f", p.CPU), bytes(p.Memory),
			duration(time.Duration(p.Seconds) * time.Second), shortCommand(p.Command),
		})
	}
	in.table([]column{{"PID", 7, true}, {"USER", 10, false}, {"CPU%", 6, true}, {"MEMORY", 7, true},
		{"TIME", 7, true}, {"COMMAND", 0, false}}, rows, "")
}

/* 글자를 짧게 줄이기 */

var commandFolder = regexp.MustCompile(`^[^\s\[]*/(\S)`)

// shortCommand는 "/usr/bin/vim notes.md"를 "vim notes.md"로 줄인다.
// 커널 일꾼의 이름("[kworker/0:1]")은 그대로 둔다.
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
