// Package qr draws QR codes: bytes, error level M, versions 1 to 10, which is up to 213 of them.
package qr

import (
	"errors"
	"math/bits"
)

// version is how level M fills a code of one size: the codewords for correction in each block, and the
// blocks of data, where the second kind is one longer than the first.
type version struct {
	fix, first, second, data int
	align                    []int // the centres of the small squares, in both directions
}

var versions = [...]version{
	1:  {10, 1, 0, 16, nil},
	2:  {16, 1, 0, 28, []int{6, 18}},
	3:  {26, 1, 0, 44, []int{6, 22}},
	4:  {18, 2, 0, 32, []int{6, 26}},
	5:  {24, 2, 0, 43, []int{6, 30}},
	6:  {16, 4, 0, 27, []int{6, 34}},
	7:  {18, 4, 0, 31, []int{6, 22, 38}},
	8:  {22, 2, 2, 38, []int{6, 24, 42}},
	9:  {22, 3, 2, 36, []int{6, 26, 46}},
	10: {26, 4, 1, 43, []int{6, 28, 50}},
}

func (v version) capacity() int { return v.first*v.data + v.second*(v.data+1) }

var errLong = errors.New("too long for a QR code")

// Encode draws text, a row per string, where "1" is dark. The quiet zone around it is not in there.
func Encode(text string) ([]string, error) {
	for n := 1; n < len(versions); n++ {
		if head := headBits(n); head+8*len(text) <= 8*versions[n].capacity() {
			return best(n, interleave(versions[n], pack(n, text))), nil
		}
	}
	return nil, errLong
}

// headBits is what stands before the text: the mode, and how long it is.
func headBits(n int) int {
	if n < 10 {
		return 4 + 8
	}
	return 4 + 16
}

// pack makes the data codewords.
func pack(n int, text string) []byte {
	var out []byte
	free := 0
	put := func(v, width int) {
		for i := width - 1; i >= 0; i-- {
			if free == 0 {
				out, free = append(out, 0), 8
			}
			free--
			out[len(out)-1] |= byte(v>>i&1) << free
		}
	}
	most := versions[n].capacity()
	put(0b0100, 4)
	put(len(text), headBits(n)-4)
	for i := range len(text) {
		put(int(text[i]), 8)
	}
	put(0, min(4, 8*(most-len(out))+free))
	for pad := byte(0xec); len(out) < most; pad ^= 0xec ^ 0x11 {
		out = append(out, pad)
	}
	return out
}

// interleave cuts the data into blocks, adds the correction to each, and deals them all out in turn.
func interleave(v version, data []byte) []byte {
	var blocks, fixes [][]byte
	for i := range v.first + v.second {
		size := v.data
		if i >= v.first {
			size++
		}
		blocks, fixes = append(blocks, data[:size]), append(fixes, correction(data[:size], v.fix))
		data = data[size:]
	}
	var out []byte
	deal := func(from [][]byte, longest int) {
		for i := range longest {
			for _, b := range from {
				if i < len(b) {
					out = append(out, b[i])
				}
			}
		}
	}
	deal(blocks, v.data+1)
	deal(fixes, v.fix)
	return out
}

// ---- Reed and Solomon's arithmetic, in the field of 256 with x^8+x^4+x^3+x^2+1

var exp, log = func() (exp [510]byte, log [256]int) {
	x := 1
	for i := range 255 {
		exp[i], exp[i+255], log[x] = byte(x), byte(x), i
		if x <<= 1; x > 255 {
			x ^= 0x11d
		}
	}
	return
}()

func times(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return exp[log[a]+log[b]]
}

// correction is what is left of data after dividing by (x-1)(x-2)(x-4)…, n of them.
func correction(data []byte, n int) []byte {
	by := make([]byte, n) // without the first 1
	by[n-1] = 1
	for i := range n {
		for j := range n {
			by[j] = times(by[j], exp[i])
			if j+1 < n {
				by[j] ^= by[j+1]
			}
		}
	}
	left := make([]byte, n)
	for _, d := range data {
		f := d ^ left[0]
		copy(left, left[1:])
		left[n-1] = 0
		for j := range left {
			left[j] ^= times(by[j], f)
		}
	}
	return left
}

// ---- the picture

type picture struct {
	size  int
	dark  [][]bool
	fixed [][]bool // belongs to the pattern, so there is no data in it and no mask on it
}

func newPicture(n int) *picture {
	p := &picture{size: 17 + 4*n}
	for range p.size {
		p.dark, p.fixed = append(p.dark, make([]bool, p.size)), append(p.fixed, make([]bool, p.size))
	}
	for i := range p.size {
		p.set(i, 6, i%2 == 0)
		p.set(6, i, i%2 == 0)
	}
	for _, c := range [][2]int{{3, 3}, {p.size - 4, 3}, {3, p.size - 4}} {
		p.square(c[0], c[1], 4, func(ring int) bool { return ring != 2 && ring != 4 })
	}
	align := versions[n].align
	for i, x := range align {
		for j, y := range align {
			last := len(align) - 1
			if i == 0 && j == 0 || i == 0 && j == last || i == last && j == 0 {
				continue // the large ones are there
			}
			p.square(x, y, 2, func(ring int) bool { return ring != 1 })
		}
	}
	p.format(0) // keeps its place
	if n >= 7 {
		v := n<<12 | remainder(n, 12, 0x1f25)
		for i := range 18 {
			a, b := p.size-11+i%3, i/3
			p.set(a, b, v>>i&1 == 1)
			p.set(b, a, v>>i&1 == 1)
		}
	}
	return p
}

func (p *picture) set(x, y int, dark bool) { p.dark[y][x], p.fixed[y][x] = dark, true }

// square draws rings around a point, as far as they are in the picture.
func (p *picture) square(x, y, rings int, dark func(ring int) bool) {
	for dy := -rings; dy <= rings; dy++ {
		for dx := -rings; dx <= rings; dx++ {
			if x+dx >= 0 && x+dx < p.size && y+dy >= 0 && y+dy < p.size {
				p.set(x+dx, y+dy, dark(max(dx, -dx, dy, -dy)))
			}
		}
	}
}

// remainder is the correction of the few bits about the code itself.
func remainder(v, width, by int) int {
	v <<= width
	for bits.Len(uint(v)) > width {
		v ^= by << (bits.Len(uint(v)) - width - 1)
	}
	return v
}

// formatBits say which level this is, M being 0, and which mask.
func formatBits(mask int) int { return (mask<<10 | remainder(mask, 10, 0x537)) ^ 0x5412 }

func (p *picture) format(mask int) {
	v := formatBits(mask)
	for i := range 15 {
		on := v>>i&1 == 1
		switch { // around the square at the top left
		case i < 6:
			p.set(8, i, on)
		case i < 8:
			p.set(8, i+1, on)
		case i == 8:
			p.set(7, 8, on)
		default:
			p.set(14-i, 8, on)
		}
		if i < 8 { // and again beside the two others
			p.set(p.size-1-i, 8, on)
		} else {
			p.set(8, p.size-15+i, on)
		}
	}
	p.set(8, p.size-8, true)
}

// each goes over the places for data, two columns at a time, up and down in turn.
func (p *picture) each(f func(x, y int)) {
	for n, right := 0, p.size-1; right > 0; n, right = n+1, right-2 {
		if right == 6 {
			right--
		}
		for i := range p.size {
			y := i
			if n%2 == 0 {
				y = p.size - 1 - i
			}
			for x := right; x > right-2; x-- {
				if !p.fixed[y][x] {
					f(x, y)
				}
			}
		}
	}
}

var masks = [8]func(x, y int) bool{
	func(x, y int) bool { return (x+y)%2 == 0 },
	func(x, y int) bool { return y%2 == 0 },
	func(x, y int) bool { return x%3 == 0 },
	func(x, y int) bool { return (x+y)%3 == 0 },
	func(x, y int) bool { return (y/2+x/3)%2 == 0 },
	func(x, y int) bool { return x*y%2+x*y%3 == 0 },
	func(x, y int) bool { return (x*y%2+x*y%3)%2 == 0 },
	func(x, y int) bool { return ((x+y)%2+x*y%3)%2 == 0 },
}

func draw(n int, words []byte, mask int) *picture {
	p := newPicture(n)
	i := 0
	p.each(func(x, y int) {
		// What is left over after the last word stays light, before the mask.
		p.dark[y][x] = i < 8*len(words) && words[i/8]>>(7-i%8)&1 == 1 != masks[mask](x, y) || i >= 8*len(words) && masks[mask](x, y)
		i++
	})
	p.format(mask)
	return p
}

// best tries all masks and takes the one that is easiest to read.
func best(n int, words []byte) []string {
	var p *picture
	for m := range masks {
		if q := draw(n, words, m); p == nil || q.penalty() < p.penalty() {
			p = q
		}
	}
	out := make([]string, p.size)
	for y, row := range p.dark {
		line := make([]byte, p.size)
		for x, dark := range row {
			line[x] = '0'
			if dark {
				line[x] = '1'
			}
		}
		out[y] = string(line)
	}
	return out
}

// penalty is the standard's measure of what confuses a reader: long runs, blocks, whatever looks like
// one of the three squares, and too much of one colour.
func (p *picture) penalty() (sum int) {
	total := 0
	for turn := range 2 {
		at := func(line, i int) bool {
			if turn == 1 {
				return p.dark[i][line]
			}
			return p.dark[line][i]
		}
		for line := range p.size {
			run, last := 0, 0 // the last eleven, as bits
			for i := range p.size {
				if i > 0 && at(line, i) == at(line, i-1) {
					run++
				} else {
					run = 1
				}
				if run == 5 {
					sum += 3
				} else if run > 5 {
					sum++
				}
				last = last << 1 & 0x7ff
				if at(line, i) {
					last |= 1
				}
				if i >= 10 && (last == 0b10111010000 || last == 0b00001011101) {
					sum += 40
				}
			}
		}
	}
	for y := range p.size {
		for x := range p.size {
			d := p.dark[y][x]
			if d {
				total++
			}
			if x > 0 && y > 0 && d == p.dark[y][x-1] && d == p.dark[y-1][x] && d == p.dark[y-1][x-1] {
				sum += 3
			}
		}
	}
	all := p.size * p.size
	off := 20*total - 10*all // twentieths away from one half
	return sum + max(off, -off)/all*10
}
