package screen

import (
	_ "embed"
	"math"
	"strings"
	"time"
)

// The Debian logo as fastfetch has it (MIT license). Another text in this file turns the same way.
//
//go:embed logo.txt
var logoText string

// These follow spin=yz, speed=1.2 and light=bottom-right in ~/.config/fetch/config.
const (
	turnSpeed = 1.44           // around the vertical axis, in radians per second. A full circle is 6.28
	rollSpeed = 1.2            // like a wheel
	shades    = ".,-~:;=!*#$@" // from dark to bright
)

var toLight = vector{0.41, 0.82, 0.41} // to the right, down, and out of the screen

type vector struct{ x, y, z float64 } // y goes down, z comes out of the screen

// surface is a small piece of the outside of the logo. A piece is bright when it faces the light.
type surface struct{ at, faces vector }

var logo = buildLogo(logoText)

// buildLogo makes a solid shape out of text. Big letters are thick and small ones like . are thin.
func buildLogo(text string) []surface {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	columns := 0
	for _, line := range lines {
		columns = max(columns, len(line))
	}
	thickness := func(column, row int) float64 {
		if row < 0 || row >= len(lines) || column < 0 || column >= len(lines[row]) || lines[row][column] == ' ' {
			return 0
		}
		if strings.ContainsRune(".,`'\"-_:;", rune(lines[row][column])) {
			return 0.45
		}
		return 1
	}

	// Cover each letter with 3x5 pieces, on the front, the back and the sides.
	// A letter is twice as high as it is wide, so a column counts as 0.5 and a row as 1.
	var pieces []surface
	for row := range lines {
		for column := range columns {
			z := thickness(column, row)
			if z == 0 {
				continue
			}
			slopeX := thickness(column-1, row) - thickness(column+1, row)
			slopeY := (thickness(column, row-1) - thickness(column, row+1)) / 2
			slope := math.Hypot(slopeX, slopeY)
			long := math.Hypot(slope, 1)
			for i := range 15 {
				x := (float64(column) + (float64(i%3)+0.5)/3 - float64(columns)/2) * 0.5
				y := float64(row) + (float64(i/3)+0.5)/5 - float64(len(lines))/2
				pieces = append(pieces,
					surface{vector{x, y, z}, vector{slopeX / long, slopeY / long, 1 / long}},
					surface{vector{x, y, -z}, vector{slopeX / long, slopeY / long, -1 / long}})
				for side := -0.8; side < 1 && slope > 0; side += 0.4 {
					pieces = append(pieces, surface{vector{x, y, z * side}, vector{slopeX / slope, slopeY / slope, 0}})
				}
			}
		}
	}
	return pieces
}

// drawLogo draws the logo as it is turned at this moment.
func drawLogo(a area, now time.Time) {
	seconds := float64(now.UnixMilli()) / 1000
	sinTurn, cosTurn := math.Sincos(seconds * turnSpeed)
	sinRoll, cosRoll := math.Sincos(seconds * rollSpeed)
	turn := func(v vector) vector {
		x, z := v.x*cosTurn+v.z*sinTurn, v.z*cosTurn-v.x*sinTurn
		return vector{x*cosRoll - v.y*sinRoll, x*sinRoll + v.y*cosRoll, z}
	}

	const distance = 26                                     // from the eye to the logo
	size := min(float64(a.height), float64(a.width)/2) / 21 // it has 17 rows, and needs more while it rolls
	nearest := make([]float64, a.width*a.height)            // what is in front hides what is behind it
	for _, piece := range logo {
		at, faces := turn(piece.at), turn(piece.faces)
		near := distance / (distance - at.z) // things that are nearer look bigger
		x := int(float64(a.width)/2 + at.x*near*size*2)
		y := int(float64(a.height)/2 + at.y*near*size)
		if x < 0 || x >= a.width || y < 0 || y >= a.height || near <= nearest[y*a.width+x] {
			continue
		}
		nearest[y*a.width+x] = near
		light := max(0, faces.x*toLight.x+faces.y*toLight.y+faces.z*toLight.z)
		a.put(x, y, red, string(shades[int((0.1+0.89*min(1, light))*float64(len(shades)))]))
	}
}
