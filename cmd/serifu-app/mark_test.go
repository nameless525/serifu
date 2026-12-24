package main

import "testing"

func TestMarkIn(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192, 288} {
		area := rect{0, 0, scale(1001, dpi), scale(700, dpi)}
		m := markIn(area, dpi)
		// Turned around the middle, one bracket is the other.
		cx, cy := m[0].Left+m[2].Right, m[0].Top+m[2].Bottom
		for i := range 2 {
			if a, b := m[i], m[i+2]; b != (rect{cx - a.Right, cy - a.Bottom, cx - a.Left, cy - a.Top}) {
				t.Errorf("%d dpi: %v and %v", dpi, a, b)
			}
		}
		if h := m[2].Bottom - m[0].Top; h != scale(52, dpi) {
			t.Errorf("%d dpi: %d high", dpi, h)
		}
		if thick := m[0].h(); m[1].w() != thick || m[0].Left != m[1].Left || m[0].Bottom != m[1].Top {
			t.Errorf("%d dpi: the bars don't meet: %v", dpi, m)
		}
		if dx, dy := cx-area.Right, cy-area.Bottom; dx < -1 || dx > 1 || dy < -1 || dy > 1 {
			t.Errorf("%d dpi: %d, %d away from the middle", dpi, dx, dy)
		}
	}
}

func TestMix(t *testing.T) {
	yellow, _ := night.inks()
	for part, want := range map[float64]uint32{-1: 0x101111, 0: 0x101111, 1: 0x4de1ff, 7: 0x4de1ff} {
		if got := mix(night, yellow, part); got != want {
			t.Errorf("%v: %06x, want %06x", part, got, want)
		}
	}
}
