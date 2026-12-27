package qr

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// From the standard itself (annex I, "01234567" as 1-M) and from the much copied example "HELLO WORLD".
func TestCorrection(t *testing.T) {
	for _, c := range []struct{ data, fix []byte }{
		{[]byte{0x10, 0x20, 0x0c, 0x56, 0x61, 0x80, 0xec, 0x11, 0xec, 0x11, 0xec, 0x11, 0xec, 0x11, 0xec, 0x11},
			[]byte{0xa5, 0x24, 0xd4, 0xc1, 0xed, 0x36, 0xc7, 0x87, 0x2c, 0x55}},
		{[]byte{32, 91, 11, 120, 209, 114, 220, 77, 67, 64, 236, 17, 236, 17, 236, 17},
			[]byte{196, 35, 39, 119, 235, 215, 231, 226, 93, 23}},
	} {
		if got := correction(c.data, 10); !bytes.Equal(got, c.fix) {
			t.Errorf("%x, not %x", got, c.fix)
		}
	}
}

// The tables that the standard prints for level M, and for versions 7 to 10.
func TestWhatTheCodeSaysAboutItself(t *testing.T) {
	for mask, want := range []string{"101010000010010", "101000100100101", "101111001111100", "101101101001011",
		"100010111111001", "100000011001110", "100111110010111", "100101010100000"} {
		if got := fmt.Sprintf("%015b", formatBits(mask)); got != want {
			t.Errorf("mask %d: %s, not %s", mask, got, want)
		}
	}
	for n, want := range map[int]string{7: "000111110010010100", 8: "001000010110111100", 9: "001001101010011001", 10: "001010010011010011"} {
		if got := fmt.Sprintf("%018b", n<<12|remainder(n, 12, 0x1f25)); got != want {
			t.Errorf("version %d: %s, not %s", n, got, want)
		}
	}
}

func TestEncode(t *testing.T) {
	const letters = "http://192.168.1.5:4650/pair#ABCDEFGHIJKLMNOPQRSTUVWXYZ234567 é \x00\xff"
	long := strings.Repeat(letters, 5)
	sizes := map[int]bool{}
	for n := range 214 {
		rows, err := Encode(long[:n])
		if err != nil {
			t.Fatal(n, err)
		}
		got, err := decode(rows)
		if err != nil || got != long[:n] {
			t.Fatalf("%d bytes: %q %v", n, got, err)
		}
		sizes[len(rows)] = true
	}
	if len(sizes) != 10 {
		t.Errorf("%d sizes", len(sizes))
	}
	if _, err := Encode(long[:214]); err == nil {
		t.Error("214 bytes fit")
	}
}

// Whichever mask wins, all eight have to be right.
func TestMasks(t *testing.T) {
	const text = "http://name.local:4650/pair#x"
	for n := 3; n < len(versions); n++ {
		for m := range masks {
			p := draw(n, interleave(versions[n], pack(n, text)), m)
			rows := make([]string, p.size)
			for y := range rows {
				for x := range p.size {
					rows[y] += map[bool]string{true: "1", false: "0"}[p.dark[y][x]]
				}
			}
			if got, err := decode(rows); err != nil || got != text {
				t.Errorf("version %d, mask %d: %q %v", n, m, got, err)
			}
		}
	}
}

func TestPenalty(t *testing.T) {
	p := &picture{size: 21}
	for range 21 {
		p.dark = append(p.dark, make([]bool, 21))
	}
	// All light: 42 lines of 3+16, 400 blocks, and as far from one half as can be.
	if got := p.penalty(); got != 42*19+400*3+100 {
		t.Error(got)
	}
}

// decode reads a code the way a phone would, by the rules and not by what is above: only the picture goes in.
func decode(rows []string) (string, error) {
	size := len(rows)
	n := (size - 17) / 4
	if size != 17+4*n || n < 1 || n > 10 {
		return "", fmt.Errorf("%d rows", size)
	}
	dark := func(x, y int) int { return int(rows[y][x] - '0') }
	for y, r := range rows {
		if len(r) != size || strings.Trim(r, "01") != "" {
			return "", fmt.Errorf("row %d is %q", y, r)
		}
	}
	finder := []string{"1111111", "1000001", "1011101", "1011101", "1011101", "1000001", "1111111"}
	for y, want := range finder {
		if rows[y][:8] != want+"0" || rows[y][size-8:] != "0"+want || rows[size-7+y][:8] != want+"0" {
			return "", fmt.Errorf("the squares are wrong in row %d", y)
		}
	}
	if s := strings.Repeat("0", 8); rows[7][:8] != s || rows[7][size-8:] != s || rows[size-8][:8] != s {
		return "", fmt.Errorf("the squares have no edge")
	}
	for i := 8; i < size-8; i++ {
		if dark(i, 6) != 1-i%2 || dark(6, i) != 1-i%2 {
			return "", fmt.Errorf("the lines between the squares are wrong at %d", i)
		}
	}
	if dark(8, size-8) != 1 {
		return "", fmt.Errorf("the dark one is missing")
	}

	// Which mask: read at both places, the first bit first.
	var one, two int
	for _, at := range [][2]int{{0, 8}, {1, 8}, {2, 8}, {3, 8}, {4, 8}, {5, 8}, {7, 8}, {8, 8}, {8, 7}, {8, 5}, {8, 4}, {8, 3}, {8, 2}, {8, 1}, {8, 0}} {
		one = one<<1 | dark(at[0], at[1])
	}
	for i := range 15 {
		if i < 7 {
			two = two<<1 | dark(8, size-1-i)
		} else {
			two = two<<1 | dark(size-15+i, 8)
		}
	}
	if one != two {
		return "", fmt.Errorf("the format is %015b here and %015b there", one, two)
	}
	one ^= 0b101010000010010
	if one>>13 != 0 {
		return "", fmt.Errorf("not level M: %015b", one)
	}
	mask := one >> 10 & 7

	taken := make([][]bool, size)
	for y := range taken {
		taken[y] = make([]bool, size)
		for x := range size {
			taken[y][x] = x == 6 || y == 6 || x < 9 && y < 9 || x > size-9 && y < 9 || x < 9 && y > size-9 ||
				n > 6 && (x < 6 && y > size-12 || y < 6 && x > size-12)
		}
	}
	centres := map[int][]int{2: {18}, 3: {22}, 4: {26}, 5: {30}, 6: {34}, 7: {6, 22, 38}, 8: {6, 24, 42}, 9: {6, 26, 46}, 10: {6, 28, 50}}[n]
	for _, cy := range centres {
		for _, cx := range centres {
			if len(centres) > 1 && (cx == 6 && cy == 6 || cx == 6 && cy == size-7 || cy == 6 && cx == size-7) {
				continue
			}
			for y := cy - 2; y <= cy+2; y++ {
				for x := cx - 2; x <= cx+2; x++ {
					edge := x == cx-2 || x == cx+2 || y == cy-2 || y == cy+2 || x == cx && y == cy
					if dark(x, y) == 1 != edge {
						return "", fmt.Errorf("the small square at %d, %d is wrong", cx, cy)
					}
					taken[y][x] = true
				}
			}
		}
	}

	flip := func(i, j int) bool { // i is the row, as in the standard
		switch mask {
		case 0:
			return (i+j)%2 == 0
		case 1:
			return i%2 == 0
		case 2:
			return j%3 == 0
		case 3:
			return (i+j)%3 == 0
		case 4:
			return (i/2+j/3)%2 == 0
		case 5:
			return (i*j)%2+(i*j)%3 == 0
		case 6:
			return ((i*j)%2+(i*j)%3)%2 == 0
		}
		return ((i+j)%2+(i*j)%3)%2 == 0
	}
	var stream []int
	up := true
	for right := size - 1; right > 0; right -= 2 {
		if right == 6 {
			right = 5
		}
		for k := range size {
			y := k
			if up {
				y = size - 1 - k
			}
			for _, x := range []int{right, right - 1} {
				if !taken[y][x] {
					b := dark(x, y)
					if flip(y, x) {
						b = 1 - b
					}
					stream = append(stream, b)
				}
			}
		}
		up = !up
	}
	words := make([]byte, len(stream)/8)
	for i := range 8 * len(words) {
		words[i/8] = words[i/8]<<1 | byte(stream[i])
	}
	total := []int{0, 26, 44, 70, 100, 134, 172, 196, 242, 292, 346}[n]
	if len(words) != total {
		return "", fmt.Errorf("%d codewords instead of %d", len(words), total)
	}

	// The blocks: how many, how many words each has for correction, and how much data the first has.
	table := [][3]int{{}, {1, 10, 16}, {1, 16, 28}, {1, 26, 44}, {2, 18, 32}, {2, 24, 43}, {4, 16, 27}, {4, 18, 31}, {4, 22, 38}, {5, 22, 36}, {5, 26, 43}}[n]
	count, fix, short := table[0], table[1], table[2]
	longer := total - count*(fix+short) // so many, at the end, have one more
	blocks := make([][]byte, count)
	for i := 0; i < short+1; i++ {
		for b := range blocks {
			if i < short || b >= count-longer {
				blocks[b], words = append(blocks[b], words[0]), words[1:]
			}
		}
	}
	var data []byte
	for _, b := range blocks {
		data = append(data, b...)
	}
	for i := range words {
		blocks[i%count] = append(blocks[i%count], words[i])
	}
	// Every block, as a polynomial, is nothing at 1, 2, 4, 8 and so on.
	mul := func(a, b int) (p int) {
		for ; b > 0; b >>= 1 {
			if b&1 == 1 {
				p ^= a
			}
			if a <<= 1; a > 255 {
				a ^= 0x11d
			}
		}
		return
	}
	for i, b := range blocks {
		root := 1
		for range fix {
			s := 0
			for _, w := range b {
				s = mul(s, root) ^ int(w)
			}
			if s != 0 {
				return "", fmt.Errorf("block %d is damaged", i)
			}
			root = mul(root, 2)
		}
	}

	at := 0
	take := func(width int) (v int) {
		for range width {
			v = v<<1 | int(data[at/8]>>(7-at%8)&1)
			at++
		}
		return
	}
	if m := take(4); m != 4 {
		return "", fmt.Errorf("mode %d", m)
	}
	width := 8
	if n > 9 {
		width = 16
	}
	text := make([]byte, take(width))
	for i := range text {
		text[i] = byte(take(8))
	}
	if left := 8*len(data) - at; left >= 4 && take(4) != 0 {
		return "", fmt.Errorf("no end")
	}
	rest := data[min((at+7)/8, len(data)):]
	if want := bytes.Repeat([]byte{0xec, 0x11}, len(rest)); !slices.Equal(rest, want[:len(rest)]) {
		return "", fmt.Errorf("filled up with %x", rest)
	}
	return string(text), nil
}
