package main

import "time"

// What stands in the middle of the window until the page is there: the brackets of app/icon/draw.swift,
// a while later with a line under them.
const (
	markAfter = 400 * time.Millisecond // most starts are over by then, or soon after
	lineAfter = 3 * time.Second
	markFade  = 240 * time.Millisecond
)

// The rooms before the page has said its own.
var night, day = room{"#111110", true}, room{"#f7f7f6", false}

// inks are the colours on a room, as in tokens.css: --now for the mark and --ink-3 for the line.
func (r room) inks() (mark, line room) {
	if r.Dark {
		return room{BG: "#ffe14d"}, room{BG: "#9c9b99"}
	}
	return room{BG: "#c66d00"}, room{BG: "#676664"}
}

// mix is the colour on the way from one to the other, as the system writes it. part goes from 0 to 1.
func mix(from, to room, part float64) uint32 {
	r, g, b, _ := from.rgb()
	R, G, B, _ := to.rgb()
	at := func(a, b uint8) uint32 {
		return uint32(float64(a) + (float64(b)-float64(a))*min(max(part, 0), 1) + 0.5)
	}
	return at(r, R) | at(g, G)<<8 | at(b, B)<<16
}

// markIn is the mark in the middle of an area: two bars for each bracket, every edge on a whole pixel.
func markIn(area rect, dpi int32) [4]rect {
	size := scale(52, dpi)
	of := func(n int32) int32 { return (2*n*size + 548) / (2 * 548) } // the numbers of the icon, which is 548 high
	thick, wide, high, w := of(92), of(236), of(330), of(476)
	l, t := area.Left+(area.w()-w)/2, area.Top+(area.h()-size)/2
	r, b := l+w, t+size
	return [4]rect{
		{l, t, l + wide, t + thick}, {l, t + thick, l + thick, t + high},
		{r - wide, b - thick, r, b}, {r - thick, b - high, r, b - thick},
	}
}
