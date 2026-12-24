package meta

import (
	"math"
	"strconv"
	"strings"

	"serifu/internal/model"
)

// Neutral is the colour of a cover nobody has seen yet.
var Neutral = model.Color{Hue: 75, Tint: 0.15}

// colorOf turns a cover's hex colour into an OKLCH hue and how colourful it is.
func colorOf(hex string) model.Color {
	hex = strings.TrimPrefix(hex, "#")
	n, err := strconv.ParseUint(hex, 16, 32)
	if err != nil || len(hex) != 6 {
		return Neutral
	}
	lin := func(v uint64) float64 {
		c := float64(v&255) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	r, g, b := lin(n>>16), lin(n>>8), lin(n)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	A := 1.9779984951*l - 2.4285922050*m + 0.4505937099*s
	B := 0.0259040371*l + 0.7827717662*m - 0.8086757660*s
	h := math.Atan2(B, A) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	tint := min(max(math.Hypot(A, B)/0.12, 0), 1)
	if tint < 0.01 {
		h = 75 // grey has no hue of its own
	}
	return model.Color{Hue: math.Round(h*10) / 10, Tint: math.Round(tint*100) / 100}
}
