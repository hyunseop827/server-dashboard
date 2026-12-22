package screen

import (
	"fmt"
	"strings"
	"unicode"
)

// color는 글자 색이다. 0부터 7은 리눅스 콘솔의 색 번호이고, 실제 색은 palette가 정한다.
type color uint8

const (
	black  color = iota // 배경
	red                 // 오프라인
	green               // 온라인
	orange              // 오류
	blue                // 막대
	gray                // 테두리와 막대의 빈 부분
	soft                // 덜 중요한 글자
	white               // 보통 글자

	filled color = 8 // 더하면 글자가 아니라 배경을 그 색으로 칠한다
)

var palette = [8]uint32{0x000000, 0xff5c5c, 0x2fcf57, 0xff9a1f, 0x4aa3ff, 0x4a4a4a, 0xa8a8a8, 0xf0f0f0}

type cell struct {
	char  rune // 0이면 왼쪽 글자가 두 칸을 차지해서 비워 둔 칸이다
	color color
}

// canvas는 글자를 놓는 판이다. 다 놓은 뒤 한꺼번에 터미널로 보내서 깜빡이지 않는다.
type canvas struct {
	width, height int
	cells         []cell // 맨 윗줄 왼쪽부터 차례로
	console       bool   // 리눅스 콘솔인지. 한글을 보여 줄 수 없고 색도 8개뿐이다
}

func newCanvas(width, height int, console bool) *canvas {
	c := &canvas{width: width, height: height, cells: make([]cell, width*height), console: console}
	for i := range c.cells {
		c.cells[i].char = ' '
	}
	return c
}

func (c *canvas) all() area { return area{c, 0, 0, c.width, c.height} }

// encode는 판을 터미널에 보낼 글자로 바꾼다.
// ESC(\x1b)로 시작하는 것은 보이는 글자가 아니라 커서를 옮기거나 색을 바꾸라는 명령이다.
func (c *canvas) encode() string {
	var b strings.Builder
	b.WriteString("\x1b[?25l") // 커서를 숨긴다
	if c.console {
		for i, rgb := range palette {
			fmt.Fprintf(&b, "\x1b]P%x%06x", i, rgb) // 색 번호마다 실제 색을 정한다
		}
	}
	for y := range c.height {
		fmt.Fprintf(&b, "\x1b[%d;1H", y+1) // 다음 줄의 맨 앞으로 간다
		now := color(255)
		for _, cell := range c.cells[y*c.width : (y+1)*c.width] {
			if cell.char == 0 {
				continue
			}
			if cell.color != now {
				now = cell.color
				b.WriteString(c.colorCode(now))
			}
			b.WriteRune(cell.char)
		}
	}
	return b.String()
}

func (c *canvas) colorCode(n color) string {
	fill := ""
	if n >= filled {
		fill = ";7" // 글자 색과 배경 색을 바꾼다
	}
	n %= filled
	if c.console {
		return fmt.Sprintf("\x1b[0;3%d%sm", n, fill)
	}
	rgb := palette[n]
	return fmt.Sprintf("\x1b[0;48;2;0;0;0;38;2;%d;%d;%d%sm", rgb>>16, rgb>>8&0xff, rgb&0xff, fill)
}

// area는 판에서 네모난 한 부분이다. 밖으로 나가는 글자는 잘린다.
type area struct {
	*canvas
	x, y, width, height int
}

// top은 위에서 n줄을 떼어 낸다.
func (a area) top(n int) (top, rest area) {
	n = max(0, min(n, a.height))
	top, rest = a, a
	top.height = n
	rest.y += n
	rest.height -= n
	return top, rest
}

// left는 왼쪽에서 n칸을 떼어 낸다.
func (a area) left(n int) (left, rest area) {
	n = max(0, min(n, a.width))
	left, rest = a, a
	left.width = n
	rest.x += n
	rest.width -= n
	return left, rest
}

// put은 (x, y)에 글자를 쓰고, 다음 글자를 쓸 x를 준다. 자리가 모자라면 …로 끝낸다.
func (a area) put(x, y int, color color, text string) int {
	if y < 0 || y >= a.height {
		return x
	}
	text = a.clean(text)
	if x+width(text) > a.width {
		text = cut(text, a.width-x)
	}
	for _, r := range text {
		at := (a.y+y)*a.canvas.width + a.x + x
		a.cells[at] = cell{r, color}
		if runeWidth(r) == 2 {
			a.cells[at+1] = cell{0, color}
		}
		x += runeWidth(r)
	}
	return x
}

// right는 오른쪽 끝에 맞춰 글자를 쓴다.
func (a area) right(y int, color color, text string) {
	a.put(max(0, a.width-width(a.clean(text))), y, color, text)
}

// box는 테두리와 제목을 그리고 안쪽을 준다. note는 테두리 오른쪽에 쓴다.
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

// meter는 btop처럼 ■■■■■■■■ 모양의 막대를 그린다.
func (a area) meter(x, y, length int, color color, percent float64) {
	length = max(0, min(length, a.width-x))
	full := int(percent/100*float64(length) + 0.5)
	if percent >= 1 {
		full = max(1, full) // 조금이라도 일하면 한 칸은 채운다
	}
	full = max(0, min(full, length))
	a.put(x, y, color, strings.Repeat("■", full))
	a.put(x+full, y, gray, strings.Repeat("■", length-full))
}

// clean은 터미널에 그대로 보내면 안 되는 글자를 바꾼다.
// 명령이나 tmux 제목에 ESC가 섞여 있으면 터미널이 그것을 명령으로 알아듣기 때문이다.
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

// drawable은 리눅스 콘솔의 글꼴에 있는 글자인지 알려 준다. 알파벳과 유럽 글자, 선 정도만 있다.
func drawable(r rune) bool {
	return r < 0x100 || strings.ContainsRune("─│┌┐└┘■…↑↓", r)
}

// runeWidth는 글자가 차지하는 칸이다. 한글, 한자, 그림 문자는 두 칸이다.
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

// cut은 글자를 n칸 안에 들어가게 자른다.
func cut(text string, n int) string {
	if n <= 0 {
		return ""
	}
	used := 0
	for i, r := range text {
		if used+runeWidth(r) > n-1 { // 마지막 한 칸은 …의 자리다
			return text[:i] + "…"
		}
		used += runeWidth(r)
	}
	return text
}
