package screen

import (
	"fmt"
	"strings"
	"unicode"
)

// color is the color of a letter. These are the color numbers of the Linux console, which has 16.
// palette says what each one looks like.
type color uint8

const (
	black  color = iota // background
	red                 // offline
	green               // online
	orange              // error
	blue                // bars
	gray                // borders and the empty part of bars
	soft                // less important text
	white               // normal text
	yellow              // this one and the next ones are only for logos
	cyan
	purple
	dim

	filled color = 16 // add this to color the background instead of the letter. Only for the first 8
)

// colorNames is how the files of the logos call them.
var colorNames = []string{"black", "red", "green", "orange", "blue", "gray", "soft", "white", "yellow", "cyan", "purple", "dim"}

var palette = []uint32{0x000000, 0xff5c5c, 0x2fcf57, 0xff9a1f, 0x4aa3ff, 0x4a4a4a, 0xa8a8a8, 0xf0f0f0, 0xffcf33, 0x3cc8dc, 0xa895f5, 0x787878}

type cell struct {
	char  rune // 0 if the letter on the left takes up two cells
	color color
}

// canvas is a board to put letters on. It goes to the terminal in one piece, so nothing flickers.
type canvas struct {
	width, height int
	cells         []cell // row by row, from the top left
	console       bool   // on the Linux console, which has only 16 colors and no Korean letters
}

func newCanvas(width, height int, console bool) *canvas {
	c := &canvas{width: width, height: height, cells: make([]cell, width*height), console: console}
	for i := range c.cells {
		c.cells[i].char = ' '
	}
	return c
}

func (c *canvas) all() area { return area{c, 0, 0, c.width, c.height} }

// encode turns the board into the text that is sent to the terminal. If the last board is given,
// only the letters that have changed are sent.
// What starts with ESC (\x1b) is not shown. It tells the terminal to move the cursor or change color.
func (c *canvas) encode(last *canvas) string {
	var b strings.Builder
	if last == nil {
		b.WriteString("\x1b[?25l") // hide the cursor
		if c.console {
			for i, rgb := range palette {
				fmt.Fprintf(&b, "\x1b]P%x%06x", i, rgb) // the real color of each color number
			}
		}
	}
	next, now := -1, color(255) // where the cursor is and the color it writes in
	for i, cell := range c.cells {
		if cell.char == 0 || last != nil && cell == last.cells[i] {
			continue
		}
		if i != next || i%c.width == 0 {
			fmt.Fprintf(&b, "\x1b[%d;%dH", i/c.width+1, i%c.width+1)
		}
		if cell.color != now {
			now = cell.color
			b.WriteString(c.colorCode(now))
		}
		b.WriteRune(cell.char)
		next = i + runeWidth(cell.char)
	}
	return b.String()
}

func (c *canvas) colorCode(n color) string {
	fill := ""
	if n >= filled {
		fill = ";7" // swap the colors of the letter and the background
	}
	n %= filled
	if c.console && n > white {
		return fmt.Sprintf("\x1b[0;9%dm", n-8)
	} else if c.console {
		return fmt.Sprintf("\x1b[0;3%d%sm", n, fill)
	}
	rgb := palette[n]
	return fmt.Sprintf("\x1b[0;48;2;0;0;0;38;2;%d;%d;%d%sm", rgb>>16, rgb>>8&0xff, rgb&0xff, fill)
}

// area is a rectangle on the board. Letters that would go outside are cut off.
type area struct {
	*canvas
	x, y, width, height int
}

// top takes n rows off the top.
func (a area) top(n int) (top, rest area) {
	n = max(0, min(n, a.height))
	top, rest = a, a
	top.height = n
	rest.y += n
	rest.height -= n
	return top, rest
}

// left takes n columns off the left.
func (a area) left(n int) (left, rest area) {
	n = max(0, min(n, a.width))
	left, rest = a, a
	left.width = n
	rest.x += n
	rest.width -= n
	return left, rest
}

// put writes text at (x, y) and returns the x for the next text. It ends with … if there is no room.
func (a area) put(x, y int, color color, text string) int {
	if y < 0 || y >= a.height {
		return x
	}
	text = a.clean(text)
	if x+width(text) > a.width {
		text = cut(text, a.width-x)
	}
	for _, r := range text {
		if at := (a.y+y)*a.canvas.width + a.x + x; x >= 0 {
			a.cells[at] = cell{r, color}
			if runeWidth(r) == 2 {
				a.cells[at+1] = cell{0, color}
			}
		}
		x += runeWidth(r)
	}
	return x
}

// right writes text at the right edge.
func (a area) right(y int, color color, text string) {
	a.put(max(0, a.width-width(a.clean(text))), y, color, text)
}

// mark colors the background of a row.
func (a area) mark(y int, color color) {
	if y < 0 || y >= a.height {
		return
	}
	start := (a.y+y)*a.canvas.width + a.x
	for i := range a.width {
		a.cells[start+i].color = color + filled
	}
}

// window clears a place in the middle, to draw something on top of the rest.
func (a area) window(width, height int) area {
	width, height = min(width, a.width), min(height, a.height)
	w := area{a.canvas, a.x + (a.width-width)/2, a.y + (a.height-height)/2, width, height}
	for y := range height {
		w.put(0, y, white, strings.Repeat(" ", width))
	}
	return w
}

// box draws a border with a title and returns the inside. note is written on the right of the border.
func (a area) box(title, note string) area {
	if a.width < 4 || a.height < 2 {
		return area{canvas: a.canvas}
	}
	line := strings.Repeat("─", a.width-2)
	a.put(0, 0, gray, "┌"+line+"┐")
	for y := 1; y < a.height-1; y++ {
		a.put(0, y, gray, "│")
		a.put(a.width-1, y, gray, "│")
	}
	a.put(0, a.height-1, gray, "└"+line+"┘")

	edge := area{a.canvas, a.x + 2, a.y, a.width - 4, 1}
	if note != "" {
		edge.right(0, soft, " "+note+" ")
	}
	edge.put(0, 0, white, " "+title+" ")
	return area{a.canvas, a.x + 2, a.y + 1, a.width - 4, a.height - 2}
}

// meter draws a bar like the ones in btop: ■■■■■■■■
func (a area) meter(x, y, length int, color color, percent float64) {
	length = max(0, min(length, a.width-x))
	full := int(percent/100*float64(length) + 0.5)
	if percent >= 1 {
		full = max(1, full) // fill at least one if it does anything at all
	}
	full = max(0, min(full, length))
	a.put(x, y, color, strings.Repeat("■", full))
	a.put(x+full, y, gray, strings.Repeat("■", length-full))
}

// clean replaces letters that must not be sent to the terminal as they are.
// If a command or tmux title contains ESC, the terminal would take it as an order.
func (c *canvas) clean(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case !unicode.IsPrint(r):
			return ' '
		case c.console && !drawable(r):
			return '?'
		}
		return r
	}, text)
}

// drawable tells if the font of the Linux console has the letter. It has little more than Latin letters.
func drawable(r rune) bool {
	return r < 0x100 || strings.ContainsRune("─│┌┐└┘■█…←→↑↓", r)
}

// runeWidth is the number of cells that a letter takes. Korean, Chinese and emoji take two.
func runeWidth(r rune) int {
	switch {
	case r >= 0x1100 && r <= 0x115f, r >= 0x2e80 && r <= 0xa4cf, r >= 0xac00 && r <= 0xd7a3,
		r >= 0xf900 && r <= 0xfaff, r >= 0xfe30 && r <= 0xfe6f, r >= 0xff00 && r <= 0xff60,
		r >= 0x1f300 && r <= 0x1faff, r >= 0x20000 && r <= 0x3fffd:
		return 2
	}
	return 1
}

func width(text string) int {
	n := 0
	for _, r := range text {
		n += runeWidth(r)
	}
	return n
}

// cut shortens text so that it fits in n cells.
func cut(text string, n int) string {
	if n <= 0 {
		return ""
	}
	if width(text) <= n {
		return text
	}
	used := 0
	for i, r := range text {
		if used+runeWidth(r) > n-1 { // the last cell is for the …
			return text[:i] + "…"
		}
		used += runeWidth(r)
	}
	return text
}

// wrap splits text into lines of at most n cells.
func wrap(text string, n int) []string {
	var lines []string
	start, used := 0, 0
	for i, r := range text {
		if used+runeWidth(r) > n {
			lines = append(lines, text[start:i])
			start, used = i, 0
		}
		used += runeWidth(r)
	}
	return append(lines, text[start:])
}
