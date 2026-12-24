// Draws the pictures the packages need: the icon for Windows and Linux, and the installer's button.
// The shapes and numbers are those of app/icon/draw.swift, on the same grid of 1024.
//
//	go run ./packaging/draw <folder>
package main

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
)

type point struct{ x, y float64 }

// Scales are the screen scales of Windows that get a picture of their own, in percent.
var scales = []int{100, 125, 150, 175, 200, 250, 300}

// The installer's button, at 100 percent. installer.nsi has the same numbers.
const buttonW, buttonH, buttonR = 184, 46, 9

var (
	room   = rgb(0x0C1013)
	voice  = rgb(0xFFE14D)
	bright = rgb(0xFFEA85) // under the pointer
)

func rgb(hex uint32) color.NRGBA {
	return color.NRGBA{uint8(hex >> 16), uint8(hex >> 8), uint8(hex), 255}
}

// rounded is the system's rounded square, whose sides run into the corners without a break.
func rounded(x, y, w, h, r float64) []point {
	var out []point
	corner := func(at func(a, b float64) point) {
		bezier := func(p, a, b, q point) {
			for i := range 24 {
				t := float64(i) / 24
				u := 1 - t
				f := func(p, a, b, q float64) float64 { return u*u*u*p + 3*u*u*t*a + 3*u*t*t*b + t*t*t*q }
				out = append(out, point{f(p.x, a.x, b.x, q.x), f(p.y, a.y, b.y, q.y)})
			}
		}
		// How far along the first side and down the second, in radii.
		bezier(at(1.52866, 0), at(1.08849, 0), at(0.86841, 0), at(0.63149, 0.07491))
		bezier(at(0.63149, 0.07491), at(0.37282, 0.16906), at(0.16906, 0.37282), at(0.07491, 0.63149))
		bezier(at(0.07491, 0.63149), at(0, 0.86841), at(0, 1.08849), at(0, 1.52866))
	}
	corner(func(a, b float64) point { return point{x + w - a*r, y + b*r} })
	corner(func(a, b float64) point { return point{x + w - b*r, y + h - a*r} })
	corner(func(a, b float64) point { return point{x + a*r, y + h - b*r} })
	corner(func(a, b float64) point { return point{x + b*r, y + a*r} })
	return out
}

// bracket is 「 with its outer corner at x, y, and grown by g on all sides.
func bracket(x, y, wide, high, thick, g float64) []point {
	return []point{{x - g, y - g}, {x + wide + g, y - g}, {x + wide + g, y + thick + g}, {x + thick + g, y + thick + g},
		{x + thick + g, y + high + g}, {x - g, y + high + g}}
}

// turn gives the same shape on its head, which makes 」 of 「.
func turn(shape []point, size float64) []point {
	out := make([]point, len(shape))
	for i, p := range shape {
		out[i] = point{size - p.x, size - p.y}
	}
	return out
}

func shift(shape []point, dy float64) []point {
	out := slices.Clone(shape)
	for i := range out {
		out[i].y += dy
	}
	return out
}

// fill paints a shape, with soft edges: 16 lines for each pixel, and exact along the line.
func fill(m *image.NRGBA, shape []point, paint func(y int) color.NRGBA) {
	const lines = 16
	w, h := m.Rect.Dx(), m.Rect.Dy()
	cover := make([]float64, w)
	for y := range h {
		clear(cover)
		for l := range lines {
			at := float64(y) + (float64(l)+0.5)/lines
			var cuts []float64
			for i, p := range shape {
				q := shape[(i+1)%len(shape)]
				if (p.y <= at) != (q.y <= at) {
					cuts = append(cuts, p.x+(at-p.y)*(q.x-p.x)/(q.y-p.y))
				}
			}
			slices.Sort(cuts)
			for i := 0; i+1 < len(cuts); i += 2 {
				a, b := max(cuts[i], 0), min(cuts[i+1], float64(w))
				for x := int(a); x < w && float64(x) < b; x++ {
					cover[x] += max(0, min(b, float64(x+1))-max(a, float64(x))) / lines
				}
			}
		}
		c := paint(y)
		for x, v := range cover {
			if v > 0 {
				over(m, x, y, c, min(v, 1)*float64(c.A)/255)
			}
		}
	}
}

func over(m *image.NRGBA, x, y int, c color.NRGBA, a float64) {
	b := m.NRGBAAt(x, y)
	under := float64(b.A) / 255 * (1 - a)
	all := a + under
	mix := func(c, b uint8) uint8 { return uint8(math.Round((float64(c)*a + float64(b)*under) / all)) }
	m.SetNRGBA(x, y, color.NRGBA{mix(c.R, b.R), mix(c.G, b.G), mix(c.B, b.B), uint8(math.Round(all * 255))})
}

func plain(c color.NRGBA) func(int) color.NRGBA { return func(int) color.NRGBA { return c } }

// icon fills its square further than the one on the Mac does, as others on Windows and Linux do.
func icon(px int) image.Image {
	m := image.NewNRGBA(image.Rect(0, 0, px, px))
	size := float64(px)
	snap := func(v float64) float64 { return max(1, math.Round(v*size/1024)) }
	margin := 0.0
	if px >= 40 {
		margin = snap(28)
	}
	side := size - 2*margin
	top, bottom := rgb(0x25323B), rgb(0x11171B)
	fill(m, rounded(margin, margin, side, side, side*0.225), func(y int) color.NRGBA {
		t := max(0, min(1, (float64(y)+0.5-margin)/side))
		mix := func(a, b uint8) uint8 { return uint8(math.Round(float64(a)*(1-t) + float64(b)*t)) }
		return color.NRGBA{mix(top.R, bottom.R), mix(top.G, bottom.G), mix(top.B, bottom.B), 255}
	})
	// Small ones get a heavier mark. Every edge of the mark is on a whole pixel.
	thick, wide, high, spanX, spanY := 108.0, 278.0, 388.0, 560.0, 646.0
	if px < 40 {
		thick, wide, high, spanX, spanY = 124, 316, 440, 660, 730
	}
	from := func(span float64) float64 { return snap((1024 - span) / 2) }
	mark := bracket(from(spanX), from(spanY), snap(wide), snap(high), snap(thick), 0)
	if px >= 64 { // the black edge of a subtitle, thicker below than above
		edge := bracket(from(spanX), from(spanY), snap(wide), snap(high), snap(thick), snap(30))
		for _, s := range [][]point{edge, turn(edge, size)} {
			fill(m, s, plain(rgb(0)))
			fill(m, shift(s, snap(16)), plain(rgb(0)))
		}
	}
	fill(m, mark, plain(voice))
	fill(m, turn(mark, size), plain(voice))
	return m
}

func pngOf(m image.Image) []byte {
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, m); err != nil {
		log.Fatal(err)
	}
	return b.Bytes()
}

// dib is the picture the way icons held it before they could hold PNG. Old corners of Windows still
// want that for everything but the largest.
func dib(m image.Image) []byte {
	var b bytes.Buffer
	w, h := m.Bounds().Dx(), m.Bounds().Dy()
	binary.Write(&b, binary.LittleEndian, []uint32{40, uint32(w), uint32(2 * h), 1 | 32<<16, 0, uint32(4 * w * h), 0, 0, 0, 0})
	for y := h - 1; y >= 0; y-- {
		for x := range w {
			c := color.NRGBAModel.Convert(m.At(x, y)).(color.NRGBA)
			b.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	b.Write(make([]byte, (w+31)/32*4*h)) // the old mask: nothing is cut away
	return b.Bytes()
}

func ico(sizes ...int) []byte {
	var head, body bytes.Buffer
	binary.Write(&head, binary.LittleEndian, []uint16{0, 1, uint16(len(sizes))})
	for _, px := range sizes {
		data := dib(icon(px))
		if px == 256 {
			data = pngOf(icon(px))
		}
		head.Write([]byte{byte(px), byte(px), 0, 0, 1, 0, 32, 0})
		binary.Write(&head, binary.LittleEndian, []uint32{uint32(len(data)), uint32(6 + 16*len(sizes) + body.Len())})
		body.Write(data)
	}
	return append(head.Bytes(), body.Bytes()...)
}

// bmp has no transparency, so the picture stands on the colour of the window.
func bmp(m *image.NRGBA) []byte {
	var b bytes.Buffer
	w, h := m.Rect.Dx(), m.Rect.Dy()
	row := (3*w + 3) / 4 * 4
	b.WriteString("BM")
	binary.Write(&b, binary.LittleEndian, []uint32{uint32(54 + row*h), 0, 54, 40, uint32(w), uint32(h), 1 | 24<<16, 0, uint32(row * h), 0, 0, 0, 0})
	for y := h - 1; y >= 0; y-- {
		for x := range w {
			c := m.NRGBAAt(x, y)
			b.Write([]byte{c.B, c.G, c.R})
		}
		b.Write(make([]byte, row-3*w))
	}
	return b.Bytes()
}

func button(scale int, c color.NRGBA) []byte {
	px := func(v int) int { return v * scale / 100 }
	m := image.NewNRGBA(image.Rect(0, 0, px(buttonW), px(buttonH)))
	for i := range m.Rect.Dx() * m.Rect.Dy() {
		m.SetNRGBA(i%m.Rect.Dx(), i/m.Rect.Dx(), room)
	}
	fill(m, rounded(0, 0, float64(px(buttonW)), float64(px(buttonH)), buttonR*float64(scale)/100), plain(c))
	return bmp(m)
}

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: draw <folder>")
	}
	dir := os.Args[1]
	write := func(name string, data []byte) {
		path := filepath.Join(dir, name)
		if err := cmp.Or(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, data, 0o644)); err != nil {
			log.Fatal(err)
		}
	}
	write("Serifu.ico", ico(16, 20, 24, 32, 40, 48, 64, 96, 128, 256))
	for _, px := range []int{16, 24, 32, 48, 64, 128, 256, 512} {
		write(fmt.Sprintf("icon-%d.png", px), pngOf(icon(px)))
	}
	for _, s := range scales {
		write(fmt.Sprintf("button-%d.bmp", s), button(s, voice))
		write(fmt.Sprintf("button-%d-over.bmp", s), button(s, bright))
	}
}
