package main

import (
	"os"
	"testing"
)

func TestMemory(t *testing.T) {
	dir := t.TempDir()
	m := recall(dir, night)
	if m.Room != (room{"#111110", true}) || m.Place != (place{}) {
		t.Fatalf("a new one is %+v", m)
	}
	m.Room, m.Place = room{"#f4efe6", false}, place{X: -1900, Y: 40, W: 1000, H: 700, DPI: 120, Max: true}
	if err := m.save(); err != nil {
		t.Fatal(err)
	}
	if got := recall(dir, night); got != m {
		t.Errorf("got %+v, want %+v", got, m)
	}
	if err := os.WriteFile(m.file, []byte(`{"room":{"bg":"red"},"pl`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := recall(dir, night); got.Room.BG != "#111110" {
		t.Errorf("a broken file gives %+v", got)
	}
}

func TestRGB(t *testing.T) {
	if r, g, b, ok := (room{BG: "#0f1a12"}).rgb(); !ok || r != 0x0f || g != 0x1a || b != 0x12 {
		t.Error(r, g, b, ok)
	}
	for _, bad := range []string{"", "#fff", "0f1a12#", "#0f1a1g", "#-f1a12"} {
		if _, _, _, ok := (room{BG: bad}).rgb(); ok {
			t.Errorf("%q is no colour", bad)
		}
	}
}

func TestPlaceOn(t *testing.T) {
	area := rect{0, 0, 1920, 1040}
	left := rect{-2560, 0, 0, 1400}
	for name, c := range map[string]struct {
		p    place
		area rect
		dpi  int32
		seen bool
		want place
	}{
		"the first time":              {place{}, area, 96, true, place{X: 320, Y: 110, W: 1280, H: 820, DPI: 96}},
		"the first time, sharp":       {place{}, rect{0, 0, 3840, 2080}, 192, true, place{X: 640, Y: 220, W: 2560, H: 1640, DPI: 192}},
		"a small screen":              {place{}, rect{0, 0, 1280, 720}, 96, true, place{X: 0, Y: 0, W: 1280, H: 720, DPI: 96}},
		"as it was":                   {place{X: 100, Y: 50, W: 900, H: 700, DPI: 96, Max: true}, area, 96, true, place{X: 100, Y: 50, W: 900, H: 700, DPI: 96, Max: true}},
		"on the screen to the left":   {place{X: -2000, Y: 50, W: 900, H: 700, DPI: 96}, left, 96, true, place{X: -2000, Y: 50, W: 900, H: 700, DPI: 96}},
		"its screen is gone":          {place{X: -2000, Y: 50, W: 900, H: 700, DPI: 96}, area, 96, false, place{X: 510, Y: 170, W: 900, H: 700, DPI: 96}},
		"the screen is sharper now":   {place{X: 100, Y: 50, W: 800, H: 600, DPI: 96}, area, 144, true, place{X: 100, Y: 50, W: 1200, H: 900, DPI: 144}},
		"its bar is below the screen": {place{X: 100, Y: 1030, W: 900, H: 700, DPI: 96}, area, 96, true, place{X: 510, Y: 170, W: 900, H: 700, DPI: 96}},
		"nearly out at the right":     {place{X: 1880, Y: 100, W: 900, H: 700, DPI: 96}, area, 96, true, place{X: 510, Y: 170, W: 900, H: 700, DPI: 96}},
		"hidden edges are no reason":  {place{X: -8, Y: -8, W: 900, H: 700, DPI: 96}, area, 96, true, place{X: -8, Y: -8, W: 900, H: 700, DPI: 96}},
	} {
		if got := c.p.on(c.area, c.dpi, c.seen); got != c.want {
			t.Errorf("%s: got %+v, want %+v", name, got, c.want)
		}
	}
}
