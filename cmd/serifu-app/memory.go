package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
)

// memory is what the window knows from the last time, so that it opens as it was closed.
type memory struct {
	Room  room  `json:"room"`
	Place place `json:"place"`
	file  string
}

// room is the colour of the page's background.
type room struct {
	BG   string `json:"bg"`
	Dark bool   `json:"dark"`
}

// place is the window's frame in pixels, on a screen with this many dots per inch.
type place struct {
	X   int32 `json:"x"`
	Y   int32 `json:"y"`
	W   int32 `json:"w"`
	H   int32 `json:"h"`
	DPI int32 `json:"dpi"`
	Max bool  `json:"max"`
}

type rect struct{ Left, Top, Right, Bottom int32 }

func (r rect) w() int32 { return r.Right - r.Left }
func (r rect) h() int32 { return r.Bottom - r.Top }

const (
	usualW, usualH = 1280, 820
	leastW, leastH = 480, 400
)

// recall reads what is known. The room is the usual one until the page has said its own.
func recall(dir string, usual room) memory {
	m := memory{file: filepath.Join(dir, "window.json")}
	if data, err := os.ReadFile(m.file); err == nil {
		_ = json.Unmarshal(data, &m)
	}
	if _, _, _, ok := m.Room.rgb(); !ok {
		m.Room = usual
	}
	return m
}

func (m *memory) save() error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err = os.WriteFile(m.file+".new", data, 0o600); err != nil {
		return err
	}
	return os.Rename(m.file+".new", m.file)
}

func (r room) rgb() (red, green, blue uint8, ok bool) {
	if len(r.BG) != 7 || r.BG[0] != '#' {
		return
	}
	n, err := strconv.ParseUint(r.BG[1:], 16, 32)
	return uint8(n >> 16), uint8(n >> 8), uint8(n), err == nil
}

// scale turns a length on an ordinary screen into one on this screen.
func scale(n, dpi int32) int32 { return int32(int64(n) * int64(dpi) / 96) }

// on is the place on a screen with this free area. A place that was never set, or whose screen
// is gone (seen is false), goes to the middle.
func (p place) on(area rect, dpi int32, seen bool) place {
	if p.W <= 0 || p.H <= 0 || p.DPI <= 0 {
		p, seen = place{W: scale(usualW, dpi), H: scale(usualH, dpi), Max: p.Max}, false
	} else if p.DPI != dpi {
		p.W, p.H = int32(int64(p.W)*int64(dpi)/int64(p.DPI)), int32(int64(p.H)*int64(dpi)/int64(p.DPI))
	}
	p.DPI = dpi
	p.W = min(max(p.W, scale(leastW, dpi)), area.w())
	p.H = min(max(p.H, scale(leastH, dpi)), area.h())
	bar := scale(40, dpi) // what is needed to take hold of it
	if !seen || p.Y < area.Top-bar/4 || p.Y > area.Bottom-bar || p.X+p.W < area.Left+3*bar || p.X > area.Right-3*bar {
		p.X, p.Y = area.Left+(area.w()-p.W)/2, area.Top+(area.h()-p.H)/2
	}
	return p
}
