package screen

import (
	"embed"
	"math"
	"path"
	"slices"
	"strings"
	"time"
)

// The logos are from https://github.com/fastfetch-cli/fastfetch, which allows this as long as its
// LICENSE stays next to them. To add one, name the file after the ID in /etc/os-release. Use only
// ASCII letters, and a second color for a small part of the logo and of the name:
//
//	$1=red $2=white side=red     the color after $1, the color after $2, and that of the sides
//	        $2_,met$$$$$$gg.     the logo, where $$ is the letter $
//	                             an empty line
//	 __| |___| |__(_)__ _ _ _    the name
//
//go:embed logos/*.txt power/*.txt
var logoFiles embed.FS

const (
	thickness = 3.2 // of a logo, in letters
	turnTime  = 8   // seconds for a full turn
)

type logo struct {
	id         string
	body, name [][]cell
	side       cell
}

var logos = readLogos()

// Each logo gets as much room as the biggest one. So when another one is chosen, nothing else moves.
var logoWidth, logoHeight, nameHeight = biggest(logos)

func biggest(logos []logo) (width, height, nameHeight int) {
	for _, l := range logos {
		width = max(width, len(l.body[0]), len(l.name[0]))
		height = max(height, len(l.body))
		nameHeight = max(nameHeight, len(l.name))
	}
	return width, height, nameHeight
}

func readLogos() []logo {
	var logos []logo
	files, _ := logoFiles.ReadDir("logos")
	for _, file := range files {
		logos = append(logos, readLogo("logos/"+file.Name()))
	}
	return logos
}

func readLogo(file string) logo {
	data, _ := logoFiles.ReadFile(file)
	text := strings.NewReplacer("$$", "$", "$1", "\x01", "$2", "\x02", "$3", "\x03", "$4", "\x04", "$5", "\x05").Replace(string(data))
	head, text, _ := strings.Cut(text, "\n")
	body, name, _ := strings.Cut(text, "\n\n")

	colors := map[string]color{}
	for _, field := range strings.Fields(head) {
		key, name, _ := strings.Cut(field, "=")
		colors[key] = color(slices.Index(colorNames, name))
	}
	return logo{
		id:   strings.TrimSuffix(path.Base(file), ".txt"),
		body: readArt(body, colors["\x01"], colors),
		name: readArt(name, white, colors),
		side: cell{mostUsed(body), colors["side"]},
	}
}

// readArt returns the rows of letters with their colors, and makes them all equally long.
func readArt(text string, now color, colors map[string]color) [][]cell {
	var rows [][]cell
	width := 0
	for line := range strings.Lines(text) {
		var row []cell
		for _, letter := range strings.TrimSuffix(line, "\n") {
			if mark, ok := colors[string(letter)]; ok {
				now = mark
			} else {
				row = append(row, cell{letter, now})
			}
		}
		rows = append(rows, row)
		width = max(width, len(row))
	}
	for i, row := range rows {
		rows[i] = append(row, slices.Repeat([]cell{{' ', now}}, width-len(row))...)
	}
	return rows
}

// mostUsed returns the letter that a text has the most of.
func mostUsed(text string) rune {
	best, most := ' ', 0
	for _, letter := range text {
		if n := strings.Count(text, string(letter)); letter > ' ' && n > most {
			best, most = letter, n
		}
	}
	return best
}

// ownLogo returns the number of the logo of this system. Systems without one get the logo of Linux.
func ownLogo(ids []string) int {
	for _, id := range append(ids, "linux") {
		if i := slices.IndexFunc(logos, func(l logo) bool { return l.id == id }); i >= 0 {
			return i
		}
	}
	return 0
}

// drawLogo draws a logo as it is turned at this moment, and the name below it if there is room.
// height is the room for the logo without its name.
// It turns like a door, so a letter never leaves its row.
func drawLogo(a area, l logo, height int, now time.Time) {
	turn := 2 * math.Pi * float64(now.UnixMilli()%(turnTime*1000)) / (turnTime * 1000)
	turn -= 0.75 * math.Sin(turn) // slower while the front can be read
	all, name := height+1+nameHeight, l.name
	if a.height < all {
		all, name = height, nil
	}
	_, a = a.top((a.height - all) / 2)
	top, left := (height-len(l.body))/2, (a.width-len(l.body[0]))/2
	for y, row := range l.body {
		for x := range a.width {
			letter := l.see(row, float64(x-left), turn)
			a.put(x, top+y, letter.color, string(letter.char))
		}
	}
	for y, row := range name {
		for x, letter := range row {
			a.put((a.width-len(row))/2+x, height+1+y, letter.color, string(letter.char))
		}
	}
}

// Letters that look like each other in a mirror.
const mirror = "`',./\\()[]{}<>bdpqPY"

// see returns what the eye sees of a row at place x. This is a row from above:
//
//	   back
//	┌──┐ ┌─────┐
//	└──┘ └─────┘
//	   front
//
// It goes away from the eye in a straight line, until there is a letter.
func (l logo) see(row []cell, x, turn float64) cell {
	sin, cos := math.Sincos(turn)
	middle := float64(len(row)-1) / 2
	gap := false
	for away := -middle - thickness; away < middle+thickness; away += 0.25 {
		// Where this place is when the logo is not turned.
		column := int(math.Round(middle + (x-middle)*cos + away*sin))
		depth := away*cos - (x-middle)*sin
		if math.Abs(depth) > thickness/2 {
			continue // in front of the logo or behind it
		}
		if column < 0 || column >= len(row) || row[column].char == ' ' {
			gap = true // next to a letter or between two, so only a side can come now
			continue
		}
		if gap {
			return l.side
		}
		letter := row[column]
		if i := strings.IndexRune(mirror, letter.char); i >= 0 && cos < 0 {
			letter.char = rune(mirror[i^1]) // the other one of the two
		}
		return letter
	}
	return cell{' ', black}
}
