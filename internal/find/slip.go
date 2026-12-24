package find

import "unicode"

// How far what was typed is from what was meant.

// slot is the row of keys and the place in it, for "next to it on the keyboard".
var keyAt = func() (at [256][2]float32) {
	for i := range at {
		at[i] = [2]float32{-9, -9}
	}
	for y, row := range []string{"qwertyuiop", "asdfghjkl", "zxcvbnm"} {
		for x := range row {
			at[row[x]] = [2]float32{float32(y), float32(x) + []float32{0, .25, .75}[y]}
		}
	}
	return
}()

// swapCost is what it costs to take one letter for another.
var swapCost = func() (t [256][256]float32) {
	for a := range 256 {
		for b := range 256 {
			c := float32(1)
			dy, dx := keyAt[a][0]-keyAt[b][0], keyAt[a][1]-keyAt[b][1]
			switch {
			case a == b:
				c = 0
			case a >= '0' && a <= '9' || b >= '0' && b <= '9':
				c = 2.2
			case keyAt[a][0] < 0 || keyAt[b][0] < 0:
			case dy*dy+dx*dx < 1.7:
				c = .75
			case isVowel(byte(a)) && isVowel(byte(b)):
				c = .8
			}
			t[a][b] = c
		}
	}
	for _, p := range []string{"gj", "gz", "sz", "td", "mn", "ck", "kg", "bp", "iy", "lr", "bv", "sc", "fh", "uw", "xs"} {
		t[p[0]][p[1]], t[p[1]][p[0]] = .7, .7
	}
	return
}()

const long = 64 // no word or name is compared beyond this many letters

// slip is the cost of turning what was typed into what was meant: about 1 for each mistake, less
// for the ones that happen easily. With part, only the start of meant has to be there, and used is
// how much of it was. Above limit it gives up.
func slip(typed, meant []byte, part bool, limit float32) (cost float32, used int) {
	n, m := len(typed), min(len(meant), long)
	if part {
		m = min(m, n+4)
	}
	if n > long || n == 0 {
		return 99, 0
	}
	var rows [3][long + 1]float32
	was, row, next := &rows[0], &rows[1], &rows[2]
	for j := 1; j <= m; j++ {
		row[j] = row[j-1] + lost(meant, j-1)
	}
	for i := 1; i <= n; i++ {
		a := typed[i-1]
		extra := float32(1)
		if i > 1 && typed[i-2] == a {
			extra = .5
		} else if i > 1 && swapCost[a][typed[i-2]] == .75 || i < n && swapCost[a][typed[i]] == .75 {
			extra = .85
		}
		if a <= '9' && a >= '0' {
			extra = 1.8
		}
		if i == 1 {
			extra += .15
		}
		next[0] = row[0] + extra
		low := next[0]
		cost := &swapCost[a]
		for j := 1; j <= m; j++ {
			b := meant[j-1]
			c := row[j-1] + cost[b]
			if i == 1 && j == 1 && a != b {
				c += .2
			}
			if d := row[j] + extra; d < c {
				c = d
			}
			if a != b {
				if d := next[j-1] + lost(meant, j-1); d < c {
					c = d
				}
				if i > 1 && j > 1 && a == meant[j-2] && typed[i-2] == b {
					if d := was[j-2] + .65; d < c {
						c = d
					}
				}
			}
			next[j] = c
			low = min(low, c)
		}
		if low > limit {
			return 99, 0
		}
		was, row, next = row, next, was
	}
	if !part {
		return row[m], m
	}
	cost, used = row[m], m
	for j := m - 1; j > 0; j-- {
		if row[j] <= cost {
			cost, used = row[j], j
		}
	}
	return
}

// lost is the cost of leaving out letter j.
func lost(w []byte, j int) float32 {
	switch c := w[j]; {
	case j > 0 && w[j-1] == c:
		return .5
	case c >= '0' && c <= '9':
		return 1.8
	case j == 0:
		return 1.15
	case c == 'h' || c == 'u':
		return .85
	}
	return .95
}

// quick counts mistakes in whole numbers, a swap of two neighbours as one, 64 letters at a time
// (Myers and Hyyrö). It sorts out what isn't worth slip.
type quick struct {
	has [256]uint64
	w   []byte
}

func (q *quick) set(w []byte) {
	for _, c := range q.w {
		q.has[c] = 0
	}
	if len(w) > long {
		w = w[:long]
	}
	q.w = append(q.w[:0], w...)
	for i, c := range q.w {
		q.has[c] |= 1 << i
	}
}

// count gives the mistakes against all of t, and against the best start of it.
func (q *quick) count(t []byte) (all, start int) {
	n := len(q.w)
	vp, vn, d0, before := ^uint64(0), uint64(0), uint64(0), uint64(0)
	last := uint64(1) << (n - 1)
	all, start = n, n
	for _, c := range t {
		pm := q.has[c]
		d0 = (^d0&pm)<<1&before | ((pm & vp) + vp ^ vp) | pm | vn
		hp := vn | ^(d0 | vp)
		hn := d0 & vp
		if hp&last != 0 {
			all++
		} else if hn&last != 0 {
			all--
		}
		start = min(start, all)
		hp = hp<<1 | 1
		vp = hn<<1 | ^(d0 | hp)
		vn = hp & d0
		before = pm
	}
	return
}

// other marks what is not in Latin letters, in a mask. Whoever types Latin letters doesn't mean it:
// each show has a name in those.
const other = uint64(1) << 63

// notLatin says that a name has letters of another script.
func notLatin(s string) bool {
	for _, r := range s {
		if r >= 0x370 && (r < 0x1e00 || r >= 0x3040) && unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// mask says which letters are in a word, and which are there twice.
func mask(w []byte) (m uint64) {
	for _, c := range w {
		switch {
		case c >= 'a':
			b := uint64(1) << (c & 31)
			if c > 'z' {
				b = 1 << (53 + c%10)
			} else if m&b != 0 {
				b <<= 26
			}
			m |= b
		default:
			m |= 1 << (53 + c%10)
		}
	}
	return
}
