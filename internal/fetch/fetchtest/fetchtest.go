// Package fetchtest makes up films for tests: a grey square, ten times a second, that carries its number
// in its own colours, and silence. So a test can tell which pictures a finished film has, in which order,
// and no video has to lie around.
package fetchtest

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"testing"
)

const (
	PerSecond = 10
	Early     = 1.4 // where a stream's clock usually starts
	packet    = 188
)

type bits struct {
	b []byte
	n int
}

func (w *bits) put(v uint, n int) {
	for i := n - 1; i >= 0; i-- {
		if w.n%8 == 0 {
			w.b = append(w.b, 0)
		}
		w.b[w.n/8] |= byte(v>>i&1) << (7 - w.n%8)
		w.n++
	}
}

func (w *bits) ue(v uint) {
	n := 0
	for x := v + 1; x > 1; x >>= 1 {
		n++
	}
	w.put(0, n)
	w.put(v+1, n+1)
}

func (w *bits) end() []byte {
	for w.put(1, 1); w.n%8 != 0; {
		w.put(0, 1)
	}
	return w.b
}

// Mark is what picture n is filled with.
func Mark(n int) []byte { return []byte{0xf1, byte(1 + n/200), byte(1 + n%200), 0xf2} }

// picture is H.264 with a single block, sent as it is.
func picture(n int) []byte {
	sps := bits{}
	sps.put(66, 8)
	sps.put(0xc0, 8)
	sps.put(10, 8)
	for _, v := range []uint{0, 0, 2, 1} {
		sps.ue(v)
	}
	sps.put(0, 1)
	sps.ue(0)
	sps.ue(0)
	sps.put(0b1100, 4)
	pps := bits{}
	pps.ue(0)
	pps.ue(0)
	pps.put(0, 2)
	for range 3 {
		pps.ue(0)
	}
	pps.put(0, 3)
	for range 3 {
		pps.ue(0)
	}
	pps.put(0, 3)
	idr := bits{}
	idr.ue(0)
	idr.ue(7)
	idr.ue(0)
	idr.put(0, 4)
	idr.ue(uint(n % 2))
	idr.put(0, 2)
	idr.ue(0)
	idr.ue(25)
	for idr.n%8 != 0 {
		idr.put(0, 1)
	}
	idr.b = append(idr.b, bytes.Repeat(Mark(n), 96)...)
	idr.n = len(idr.b) * 8
	var out []byte
	for _, x := range [][]byte{{9, 0x10}, append([]byte{0x67}, sps.end()...), append([]byte{0x68}, pps.end()...), append([]byte{0x65}, idr.end()...)} {
		out = append(append(out, 0, 0, 0, 1), x...)
	}
	return out
}

func crc(b []byte) (c uint32) {
	c = 0xffffffff
	for _, x := range b {
		c ^= uint32(x) << 24
		for range 8 {
			if c&0x80000000 != 0 {
				c = c<<1 ^ 0x04c11db7
			} else {
				c <<= 1
			}
		}
	}
	return c
}

type muxer struct {
	out bytes.Buffer
	cc  map[int]byte
}

func (m *muxer) send(pid int, start bool, clock int64, b []byte) {
	for first := true; len(b) > 0; first = false {
		p := []byte{0x47, byte(pid >> 8), byte(pid), 0x10 | m.cc[pid]&15}
		m.cc[pid]++
		if first && start {
			p[1] |= 0x40
		}
		var field []byte
		if first && clock >= 0 {
			field = []byte{0x10, byte(clock >> 25), byte(clock >> 17), byte(clock >> 9), byte(clock >> 1), byte(clock<<7) | 0x7e, 0}
		}
		room := packet - 4
		if field != nil {
			room -= len(field) + 1
		}
		if n := room - len(b); n > 0 || field != nil {
			if field == nil {
				if n--; n > 0 {
					field = append(field, 0)
					n--
				}
			}
			field = append(field, bytes.Repeat([]byte{0xff}, max(n, 0))...)
			p[3] |= 0x20
			p = append(append(p, byte(len(field))), field...)
		}
		n := min(packet-len(p), len(b))
		p = append(p, b[:n]...)
		b = b[n:]
		m.out.Write(p)
	}
}

func (m *muxer) table(pid int, b []byte) {
	b = binary.BigEndian.AppendUint32(b, crc(b))
	m.send(pid, true, -1, append(append([]byte{0}, b...), bytes.Repeat([]byte{0xff}, packet-5-len(b))...))
}

func (m *muxer) pes(pid int, id byte, at float64, clocked bool, b []byte) {
	t := int64(at * 90000)
	h := []byte{0, 0, 1, id, 0, 0, 0x80, 0x80, 5, 0x21 | byte(t>>29&0x0e), byte(t >> 22), byte(t>>14) | 1, byte(t >> 7), byte(t<<1) | 1}
	if id != 0xe0 {
		binary.BigEndian.PutUint16(h[4:], uint16(len(b)+8))
	}
	clock := int64(-1)
	if clocked {
		clock = max(t-9000, 0)
	}
	m.send(pid, true, clock, append(h, b...))
}

const soundEvery = 1024 / 44100.0

// Silence is one ADTS frame of it.
func Silence() []byte {
	f := []byte{0x21, 0x10, 0x04, 0x60, 0x8c, 0x1c}
	n := len(f) + 7
	return append([]byte{0xff, 0xf1, 0x50, 0x80 | byte(n>>11), byte(n >> 3), byte(n<<5) | 0x1f, 0xfc}, f...)
}

// TS is a transport stream with the pictures from..to, whose first one is at start.
func TS(from, to int, start float64, seen, sound bool) []byte {
	m := &muxer{cc: map[int]byte{}}
	m.table(0, []byte{0, 0xb0, 13, 0, 1, 0xc1, 0, 0, 0, 1, 0xf0, 0})
	pmt := []byte{2, 0xb0, 0, 0, 1, 0xc1, 0, 0, 0xe1, 0, 0xf0, 0}
	if seen {
		pmt = append(pmt, 0x1b, 0xe1, 0, 0xf0, 0)
	}
	if sound {
		pmt = append(pmt, 0x0f, 0xe1, 1, 0xf0, 0)
	}
	pmt[2] = byte(len(pmt) + 4 - 3)
	m.table(0x1000, pmt)
	heard := float64(from) / PerSecond
	heard = float64(int(heard/soundEvery+0.999)) * soundEvery
	for n := from; n < to; n++ {
		if seen {
			m.pes(0x100, 0xe0, start+float64(n-from)/PerSecond, true, picture(n))
		}
		for ; sound && heard < float64(n+1)/PerSecond; heard += soundEvery {
			m.pes(0x101, 0xc0, start+heard-float64(from)/PerSecond, !seen, Silence())
		}
	}
	return m.out.Bytes()
}

// Pieces cuts a film of so many seconds into pieces of two.
func Pieces(seconds int) (out [][]byte) {
	for s := 0; s < seconds; s += 2 {
		out = append(out, TS(s*PerSecond, min(s+2, seconds)*PerSecond, Early+float64(s), true, true))
	}
	return out
}

// FFmpeg finds one, or skips the test.
func FFmpeg(t *testing.T) string {
	t.Helper()
	path := os.Getenv("SERIFU_FFMPEG")
	if path == "" {
		path, _ = exec.LookPath("ffmpeg")
	}
	if path == "" {
		t.Skip("no ffmpeg here. SERIFU_FFMPEG can say where one is")
	}
	return path
}
