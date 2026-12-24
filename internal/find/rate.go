package find

import (
	"cmp"
	"slices"
	"unicode/utf16"
)

// laid is a query laid on one name, without an index.
type laid struct {
	fit
	marks [][2]int32 // in the folded name
	whole bool       // it was compared without spaces
	same  bool
}

// lay does what align does for one name whose words are in f. It looks at every pair of words.
func (k *work) lay(f *folded) laid {
	n, m := len(k.toks), min(f.len(), 40)
	var l laid
	var taken uint64
	info := make([]float32, m)
	total := float32(0)
	for j := range m {
		info[j] = tells(string(f.word(j)))
		total += info[j]
	}
	left := total
	prev, turns, right := -1, 0, true
	for i := range k.toks {
		t := &k.toks[i]
		half := k.half && i == n-1
		at, gain, used := -1, float32(-.6), 0
		for j := range m {
			if taken>>j&1 != 0 {
				continue
			}
			w := f.word(j)
			c, u := k.pair(t, w, half)
			g := t.miss - c
			if j < prev {
				g -= .5
			} else if j == prev+1 {
				g += .01
			}
			if g > gain {
				at, gain, used = j, g, u
			}
		}
		if at < 0 {
			if !t.asking {
				right = false
			}
			continue
		}
		w := f.word(at)
		c, _ := k.pair(t, w, half)
		l.mask |= 1 << i
		taken |= 1 << at
		l.cost += c
		if c > 0 {
			right = false
		}
		share := float32(used) / float32(len(w))
		left -= info[at] * share
		if at < prev {
			turns++
		}
		prev = at
		from := f.from(at)
		l.marks = append(l.marks, [2]int32{from, from + int32(used)})
	}
	left = max(0, left)
	l.cost += min(1, .5*float32(turns))
	l.left = 1.6*left/max(.1, total) + min(1.2, .1*left)
	if m > 0 && taken&1 == 0 && info[0] > .35 {
		l.left += .3
	}
	l.exact = right && turns == 0 && l.cost == 0 && left < .01 && m > 0
	return l
}

// tells guesses how rare a word is by its length.
func tells(w string) float32 {
	switch {
	case little[w]:
		return .35
	case marker(w):
		return .7
	}
	return min(4.5, 1.5+.4*float32(len(w)))
}

// pair is the cost of taking w for a word of the query, and how much of w was typed.
func (k *work) pair(t *qtok, w []byte, half bool) (cost float32, used int) {
	if string(w) == t.word {
		return 0, len(w)
	}
	a, b := numOf(t.word), numOf(string(w))
	if a.how != noNum && b.how != noNum && a.n == b.n {
		return .1, len(w)
	}
	if a.how == digits || b.how == digits || isHanWord(t.word) && len(t.word) == 3 || len(w) == 3 && isHanWord(string(w)) {
		return 99, 0
	}
	one := narrow(k.one[:0], w)
	k.one = one
	n := len(t.flat)
	if n < 3 && !half {
		return 99, 0
	}
	most, limit := slack(n)
	half2 := half && n < len(one)
	if !half2 && (n-len(one) > most || len(one)-n > most) {
		return 99, 0
	}
	if n < 3 {
		if half2 && string(one[:n]) == string(t.flat) {
			return .35 * (1 - float32(n)/float32(len(one))), min(n, len(w))
		}
		return 99, 0
	}
	c, u := slip(t.flat, one, half2, limit)
	if c > .25 {
		x := sound(nil, t.flat)
		y := sound(nil, one)
		if d, v := slip(x, y, half2, limit); d+ear(n) < c {
			c, u = d+ear(n), min(len(one), v+len(one)-len(y))
			if half2 {
				u = min(len(one), v)
			}
		}
	}
	if c > limit {
		return 99, 0
	}
	if len(one) != len(w) {
		u = len(w)
	}
	c *= perSlip * short(n)
	if u < len(w) {
		c += .35 * (1 - float32(u)/float32(len(w)))
	}
	return c, u
}

// try lays the query on a name in all ways and returns the cheapest, with what is missing of use.
func (k *work) try(f *folded, use uint64) (laid, float32) {
	best := k.lay(f)
	lacks, _ := k.lacks(use, best.mask)
	cost := best.cost + best.left + lacks
	flats, n := k.flats()
	k.name = narrow(k.name[:0], f.buf)
	if len(k.name) > long {
		k.name = k.name[:long]
	}
	for _, m := range flats[:n] {
		flat := k.join(m)
		if len(flat) < 3 || len(flat) > long || len(k.name) == 0 {
			continue
		}
		_, limit := slack(len(flat))
		if len(flat) > 13 {
			limit = 3.3
		}
		half := k.half && len(flat) < len(k.name)
		d, used := slip(flat, k.name, half, limit)
		if d > .25 {
			x, y := sound(nil, flat), sound(nil, k.name)
			if e, u := slip(x, y, half, limit); e+ear(len(flat)) < d {
				if d > limit {
					used = min(len(k.name), max(u, len(flat)))
				}
				d = e + ear(len(flat))
			}
		}
		if d > limit {
			continue
		}
		share := 1 - float32(used)/float32(len(k.name))
		c := d*perSlip + .05
		if share > 0 {
			c += 1.6*share + .4*share
		}
		lacks, _ := k.lacks(use, m)
		if c += lacks; c < cost {
			cost = c
			best = laid{fit: fit{mask: m, cost: d * perSlip}, whole: true, same: d == 0 && share == 0}
			if len(k.name) == len(f.buf) {
				best.marks = [][2]int32{{0, int32(used)}}
			} else {
				best.marks = [][2]int32{{0, int32(len(f.buf))}}
			}
		}
	}
	// The first letters of the words.
	at := -1
	for i, t := range k.toks {
		if !t.asking && use>>i&1 != 0 {
			if at >= 0 {
				return best, cost
			}
			at = i
		}
	}
	if at >= 0 && f.len() > 1 && f.len() <= 7 && len(k.toks[at].word) <= 7 && len(k.toks[at].word) >= f.len() {
		words := make([]string, f.len())
		for i := range words {
			words[i] = string(f.word(i))
		}
		if c := spell(k.toks[at].word, words); c < cost {
			cost = c
			best = laid{fit: fit{mask: 1 << at, cost: c}}
			for i := range words {
				best.marks = append(best.marks, [2]int32{f.from(i), f.from(i) + 1})
			}
		}
	}
	return best, cost
}

// marks says which letters of a name were typed.
func (k *work) marks(name string) [][2]int {
	var f folded
	f.mark = true
	f.fold(name)
	if f.len() == 0 {
		return nil
	}
	var best laid
	low := float32(1e9)
	for _, r := range k.reads {
		if l, c := k.try(&f, r.use); c+r.cost < low {
			best, low = l, c+r.cost
		}
	}
	return spots(name, &f, best.marks)
}

// spots turns places in the folded name into places in the name, counted like the page does.
func spots(name string, f *folded, marks [][2]int32) [][2]int {
	type span struct{ from, to int32 }
	var spans []span
	for _, m := range marks {
		if m[0] >= m[1] || int(m[1]) > len(f.at) {
			continue
		}
		from, to := f.at[m[0]], f.far[m[1]-1]
		for i := m[0]; i < m[1]; i++ {
			from, to = min(from, f.at[i]), max(to, f.far[i])
		}
		spans = append(spans, span{from, to})
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.from, b.from) })
	var out [][2]int
	end := int32(0)
	unit := func(at int32) int {
		n := 0
		for _, r := range name[:at] {
			n += max(1, utf16.RuneLen(r))
		}
		return n
	}
	for i, s := range spans {
		from, to := unit(s.from), unit(s.to)
		if i > 0 && s.from <= end {
			if to > out[len(out)-1][1] {
				out[len(out)-1][1] = to
			}
		} else {
			out = append(out, [2]int{from, to})
		}
		end = max(end, s.to)
	}
	return out
}

// Rate is the measure of Find for something that isn't in the index.
func Rate(query string, names ...string) (high float32, name string, marks [][2]int) {
	k := pool.Get().(*work)
	defer pool.Put(k)
	if !k.parse(brief(query)) {
		return 0, "", nil
	}
	var f folded
	f.mark = true
	low := float32(1e9)
	var spot []([2]int32)
	for i, n := range names {
		f.fold(n)
		if f.len() == 0 {
			continue
		}
		for _, r := range k.reads {
			l, c := k.try(&f, r.use)
			c += r.cost + .02*float32(min(i, 10))
			if r.season > 0 || r.part > 0 || r.from > 0 || r.format > 0 || r.final {
				c += 2 // nothing is known about that here
			}
			if l.exact && k.only(r.use, l.mask) {
				c -= prize[exactMain]
			} else if l.same {
				c -= prize[joinedMain]
			}
			if c < low {
				low, name, spot = c, n, l.marks
			}
		}
	}
	if low > 1e8 {
		return 0, "", nil
	}
	f.fold(name)
	return score(low - usual*perKnown), name, spots(name, &f, spot)
}
