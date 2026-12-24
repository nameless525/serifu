package fetch

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
)

// kind is what the first bytes of a piece say it is. The server's label is often wrong on purpose.
type kind int

const (
	unknown kind = iota
	stream       // an MPEG transport stream
	boxes        // mp4, whole or in pieces
	sound        // AAC, MP3 or AC-3 without anything around it
)

const (
	packet  = 188
	headLen = 128 << 10 // enough to know a piece by, and for the first times in it
)

// kindOf also says how many bytes to leave out: some servers hide a transport stream behind the start
// of a picture.
func kindOf(b []byte) (k kind, pad int) {
	if len(b) >= 8 {
		switch string(b[4:8]) {
		case "ftyp", "styp", "moof", "sidx", "moov", "emsg", "prft", "mdat", "free", "skip", "wide", "uuid", "pdin":
			return boxes, 0
		}
	}
	for i := range min(len(b), 64<<10) {
		if b[i] == 0x47 && at(b, i+packet) && at(b, i+2*packet) && at(b, i+3*packet) && (i == 0 || i+packet < len(b)) {
			return stream, i
		}
	}
	if bytes.HasPrefix(b, []byte("ID3")) || len(b) > 2 && (b[0] == 0xff && b[1]&0xe0 == 0xe0 || b[0] == 0x0b && b[1] == 0x77) {
		return sound, 0
	}
	return unknown, 0
}

func at(b []byte, i int) bool { return i >= len(b) || b[i] == 0x47 }

// box calls f for each box in b, until it returns false.
func box(b []byte, f func(name string, body []byte) bool) {
	for len(b) >= 8 {
		size, head := uint64(binary.BigEndian.Uint32(b)), 8
		if size == 1 && len(b) >= 16 {
			size, head = binary.BigEndian.Uint64(b[8:]), 16
		}
		if size == 0 || size > uint64(len(b)) {
			size = uint64(len(b))
		}
		if size < uint64(head) || !f(string(b[4:8]), b[head:size]) {
			return
		}
		b = b[size:]
	}
}

// in finds the first box at a path.
func in(b []byte, path ...string) []byte {
	for _, name := range path {
		var found []byte
		box(b, func(n string, body []byte) bool {
			if n == name {
				found = body
			}
			return found == nil
		})
		if found == nil {
			return nil
		}
		b = found
	}
	return b
}

// number reads a value at off in a version 0 box, or its longer form at long in a version 1 box.
func number(b []byte, off, long int) (uint64, bool) {
	switch {
	case len(b) > 0 && b[0] == 0 && len(b) >= off+4:
		return uint64(binary.BigEndian.Uint32(b[off:])), true
	case len(b) > 0 && b[0] == 1 && len(b) >= long+8:
		return binary.BigEndian.Uint64(b[long:]), true
	}
	return 0, false
}

// clock is what a track in a moov counts its time by.
type clock struct {
	id, scale uint32
	video     bool
	seconds   float64
}

func clocks(moov []byte) (out []clock) {
	box(moov, func(name string, trak []byte) bool {
		if name != "trak" {
			return true
		}
		tkhd, mdhd, hdlr := in(trak, "tkhd"), in(trak, "mdia", "mdhd"), in(trak, "mdia", "hdlr")
		var c clock
		if long := len(tkhd) > 0 && tkhd[0] == 1; long && len(tkhd) >= 24 {
			c.id = binary.BigEndian.Uint32(tkhd[20:])
		} else if !long && len(tkhd) >= 16 {
			c.id = binary.BigEndian.Uint32(tkhd[12:])
		}
		if long := len(mdhd) > 0 && mdhd[0] == 1; long && len(mdhd) >= 32 {
			c.scale = binary.BigEndian.Uint32(mdhd[20:])
		} else if !long && len(mdhd) >= 20 {
			c.scale = binary.BigEndian.Uint32(mdhd[12:])
		}
		if n, ok := number(mdhd, 16, 24); ok && c.scale > 0 {
			c.seconds = float64(n) / float64(c.scale)
		}
		if len(hdlr) >= 12 {
			c.video = string(hdlr[8:12]) == "vide"
			if !c.video && string(hdlr[8:12]) != "soun" {
				return true
			}
		}
		if c.scale > 0 {
			out = append(out, c)
		}
		return true
	})
	return out
}

// starts says at which second the first picture in a piece is, or the first sound when there is no
// picture. head is the EXT-X-MAP that goes with it.
func starts(k kind, b, head []byte) (float64, bool) {
	switch k {
	case stream:
		return streamStarts(b)
	case boxes:
		return boxStarts(b, clocks(in(head, "moov")))
	}
	return 0, false
}

func boxStarts(b []byte, cs []clock) (at float64, ok bool) {
	video := false
	box(in(b, "moof"), func(name string, traf []byte) bool {
		tfhd, tfdt := in(traf, "tfhd"), in(traf, "tfdt")
		if name != "traf" || len(tfhd) < 8 {
			return true
		}
		for _, c := range cs {
			if n, is := number(tfdt, 4, 4); is && c.id == binary.BigEndian.Uint32(tfhd[4:]) && (!ok || c.video && !video) {
				at, ok, video = float64(n)/float64(c.scale), true, c.video
			}
		}
		return true
	})
	return at, ok
}

func streamStarts(b []byte) (at float64, ok bool) {
	for ; len(b) >= packet && b[0] == 0x47; b = b[packet:] {
		p := b[:packet]
		if p[1]&0x40 == 0 || p[3]&0x10 == 0 { // nothing starts here
			continue
		}
		body := p[4:]
		if p[3]&0x20 != 0 {
			if int(body[0])+1 >= len(body) {
				continue
			}
			body = body[body[0]+1:]
		}
		if len(body) < 14 || body[0] != 0 || body[1] != 0 || body[2] != 1 || body[7]&0x80 == 0 {
			continue
		}
		pts := uint64(body[9]&0x0e)<<29 | uint64(body[10])<<22 | uint64(body[11]&0xfe)<<14 | uint64(body[12])<<7 | uint64(body[13])>>1
		t := float64(pts) / 90000
		switch id := body[3]; {
		case id&0xf0 == 0xe0:
			return t, true
		case id&0xe0 == 0xc0 && !ok:
			at, ok = t, true
		}
	}
	return at, ok
}

// apart is how far two moments are from each other. A transport stream's clock starts again after a day.
func apart(k kind, a, b float64) float64 {
	d := math.Abs(a - b)
	if day := float64(1<<33) / 90000; k == stream {
		d = math.Mod(d, day)
		d = min(d, day-d)
	}
	return d
}

// mp4 is what the index of a finished film says.
type mp4 struct {
	seconds float64 // of the picture, or of the sound without one
	sound   float64
	early   bool // the index is at the front, so that playing starts at once
	pieces  bool // it is in fragments, and its index says nothing of its length
}

var errNotMP4 = errors.New("not an mp4")

func lookMP4(file string) (m mp4, err error) {
	f, err := os.Open(file)
	if err != nil {
		return m, err
	}
	defer f.Close()
	var head [16]byte
	data := false
	for off := int64(0); ; {
		if n, err := f.ReadAt(head[:], off); n < 8 {
			if errors.Is(err, io.EOF) {
				err = errNotMP4
			}
			return m, err
		}
		size := int64(binary.BigEndian.Uint32(head[:]))
		if size == 1 {
			size = int64(binary.BigEndian.Uint64(head[8:]))
		}
		switch name := string(head[4:8]); {
		case off == 0 && name != "ftyp":
			return m, errNotMP4
		case name == "mdat":
			data = true
		case name == "moov":
			if size < 8 || size > 64<<20 {
				return m, errNotMP4
			}
			b := make([]byte, size)
			if _, err := f.ReadAt(b, off); err != nil {
				return m, errNotMP4
			}
			moov := in(b, "moov")
			m.early, m.pieces = !data, in(moov, "mvex") != nil
			video := false
			for _, c := range clocks(moov) {
				if c.video {
					m.seconds, video = max(c.seconds, m.seconds), true
				} else {
					m.sound = max(c.seconds, m.sound)
				}
			}
			if !video {
				m.seconds = m.sound
			}
			return m, nil
		}
		if size < 8 || off > math.MaxInt64-size {
			return m, errNotMP4
		}
		off += size
	}
}
