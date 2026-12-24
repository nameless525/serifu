package find

import (
	"cmp"
	"math/bits"
	"slices"
)

// rough is a name that may be worth a closer look.
type rough struct {
	name uint32
	cost float32
}

// joinHit is a name that is near to the query when both are written without spaces.
type joinHit struct {
	name uint32
	cost float32 // of the mistakes
	left float32 // the share of the name that wasn't typed
	mask uint64  // the words of the query it stands for
	same bool    // letter for letter, and all of it
}

const maxReads = 8

// docHit is a show with the best it has for each way of reading the query.
type docHit struct {
	seg   int32
	doc   uint32
	cost  [maxReads]float32
	name  [maxReads]uint32
	exact [maxReads]uint8
	lack  [maxReads]uint8
}

// How exactly a name was typed.
const (
	notExact = iota
	joinedOther
	joinedMain
	exactOther
	exactMain
)

// fit is what a name and the query have in common.
type fit struct {
	mask  uint64 // the words of the query that it has
	cost  float32
	left  float32 // for what it has and the query doesn't
	exact bool
}

func grow[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	return s[:cap(s)]
}

func short(n int) float32 {
	switch {
	case n <= 3:
		return 2.4
	case n == 4:
		return 1.9
	case n == 5:
		return 1.4
	}
	return 1
}

// put notes that a word of the index can be word i.
func (k *work) put(word uint32, c cell) {
	if k.slot[word] == 0 {
		k.used = append(k.used, word)
	}
	c.next = k.slot[word]
	k.slot[word] = int32(len(k.cells))
	k.cells = append(k.cells, c)
}

// scan finds the names in a seg that may be meant, and adds their shows to k.docs.
func (k *work) scan(v *view, si int) {
	s := v.segs[si]
	n := len(s.of)
	k.slot = grow(k.slot, len(s.words.list))
	k.acc, k.cov, k.stamp = grow(k.acc, n), grow(k.cov, n), grow(k.stamp, n)
	k.docAt = grow(k.docAt, len(s.shows))
	k.cells, k.used, k.names = append(k.cells[:0], cell{}), k.used[:0], k.names[:0]
	k.joined = k.joined[:0]
	clear(k.joinAt)

	hit := func(name uint32, i int, gain, info float32) {
		switch k.stamp[name] {
		case uint8(i + 1):
			return
		case 0:
			k.names = append(k.names, name)
			k.acc[name], k.cov[name] = 0, 0
		}
		k.stamp[name] = uint8(i + 1)
		k.acc[name] += gain
		k.cov[name] += info
	}
	posts := func(w uint32) []uint32 { return s.in[s.at[w]:s.at[w+1]] }

	for i := range k.toks {
		t := &k.toks[i]
		half := k.half && i == len(k.toks)-1
		k.close = s.words.near(k.close[:0], &k.finder, bytesOf(t.word), half, k.latin)
		id, known := s.words.ids[t.word]
		if si == 0 && known && !t.asking {
			t.miss = s.info[id]
			if t.miss < 1.2 && !little[t.word] {
				t.miss = 1.2
			}
			if soft[t.word] {
				t.miss = min(t.miss, 1.5)
			}
		}
		slices.SortFunc(k.close, func(a, b close) int { return cmp.Compare(a.cost, b.cost) })
		wrong := 0
		for _, c := range k.close {
			cost := c.cost * perSlip * short(len(t.flat))
			if c.cost > .1 && len(t.flat) <= 5 && s.words.list[c.word][0] != t.word[0] && numOf(t.word).how == noNum {
				cost *= 1.5
			}
			if c.used > 0 {
				cost += .35 * (1 - float32(c.used)/float32(len(s.words.list[c.word])))
			}
			if c.cost > .3 {
				if wrong++; wrong > 80 {
					break
				}
			}
			if cost >= t.miss && !(cost <= .5) {
				continue
			}
			k.put(c.word, cell{i: int8(i), kind: whole, used: c.used, cost: cost})
			gain, info := t.miss-cost, s.info[c.word]
			for _, name := range posts(c.word) {
				hit(name, i, gain, info)
			}
		}
		if !known && len(t.flat) >= 4 && len(t.flat) <= 32 && len(t.flat) == len(t.word) {
			k.halves(s, i, posts, hit)
		}
		if i+1 < len(k.toks) && !t.asking && !k.toks[i+1].asking && len(t.flat)+len(k.toks[i+1].flat) >= 4 {
			u := &k.toks[i+1]
			w := append(append(k.name[:0], t.flat...), u.flat...)
			k.name = w
			if len(k.toks) < 7 {
				k.close = s.words.near(k.close[:0], &k.finder, w, false, k.latin)
			} else if k.close = k.close[:0]; true {
				if id, ok := s.words.ids[string(w)]; ok {
					k.close = append(k.close, close{word: id})
				}
			}
			for _, c := range k.close {
				if cost := c.cost*perSlip + .3; c.cost < 1.2 && cost < t.miss+u.miss {
					k.put(c.word, cell{i: int8(i), kind: joins, cost: cost})
					for _, name := range posts(c.word) {
						hit(name, i, t.miss+u.miss-cost, s.info[c.word])
					}
				}
			}
		}
	}

	var miss float32
	for _, t := range k.toks {
		miss += t.miss
	}
	h := v.hidden[si]
	known := func(name uint32) float32 {
		d := s.of[name]
		if h[d/64]>>(d%64)&1 != 0 {
			return -50
		}
		return perKnown * s.shows[d].weight
	}
	k.best = k.best[:0]
	for _, name := range k.names {
		c := miss - k.acc[name] + 1.6*(1-min(1, k.cov[name]/max(.1, s.total[name]))) - known(name)
		if k.cov[name] > s.total[name]-.01 {
			c -= 3 // all of the name is there
		}
		k.best = append(k.best, rough{name, c})
		k.stamp[name] = 0
	}
	if si == 0 {
		k.clean = false
		for _, b := range k.best {
			if k.acc[b.name] > miss-.36 && s.shows[s.of[b.name]].weight > .5 {
				k.clean = true
				break
			}
		}
	}
	k.best = lowest(k.best, 320)
	k.whole(s, known)
	k.initials(s, known)
	if k.few() || k.wishes() { // very many names have that, so these could be missing among the best
		for i := range s.shows {
			if w := &s.shows[i]; w.weight > .4 && k.starts(s, w) {
				k.best = append(k.best, rough{w.first, 0}, rough{w.first + min(1, w.names-1), 0})
			}
		}
	}

	for _, b := range k.best {
		if b.cost > 40 {
			continue
		}
		k.judge(v, si, b.name)
	}
	for _, d := range k.docs {
		if int(d.seg) == si {
			k.docAt[d.doc] = 0
		}
	}
	for _, w := range k.used {
		k.slot[w] = 0
	}
}

// halves finds the two words that were written as one.
func (k *work) halves(s *seg, i int, posts func(uint32) []uint32, hit func(uint32, int, float32, float32)) {
	t := &k.toks[i]
	for p := 1; p < len(t.word); p++ {
		a, ok := s.words.ids[t.word[:p]]
		if !ok {
			continue
		}
		b, ok := s.words.ids[t.word[p:]]
		if !ok || p == 1 && len(t.word) > 5 && !little[t.word[:p]] || s.info[a]+s.info[b] < 1.5 {
			continue
		}
		cost := float32(.4)
		k.put(a, cell{i: int8(i), kind: front, cost: cost})
		k.put(b, cell{i: int8(i), kind: back, cost: cost})
		from, other, step := posts(a), b, 1
		if len(posts(b)) < len(from) {
			from, other, step = posts(b), a, -1
		}
		for _, name := range from {
			toks := s.nameToks(name)
			for j, w := range toks {
				if o := j + step; w == other && o-2*step >= 0 && o-2*step < len(toks) {
					mate := toks[j-step]
					if step == 1 && mate == a || step == -1 && mate == b {
						hit(name, i, t.miss-cost, s.info[a]+s.info[b])
						break
					}
				}
			}
		}
	}
}

// lowest keeps the n best, in no order.
func lowest(r []rough, n int) []rough {
	if len(r) <= n {
		return r
	}
	const steps, low, per = 600, -12, 10
	var count [steps]int
	at := func(c float32) int { return min(steps-1, max(0, int((c-low)*per))) }
	for _, x := range r {
		count[at(x.cost)]++
	}
	cut, sum := 0, 0
	for cut < steps-1 && sum+count[cut] <= n {
		sum += count[cut]
		cut++
	}
	out := r[:0]
	rest := n - sum
	for _, x := range r {
		if b := at(x.cost); b < cut {
			out = append(out, x)
		} else if b == cut && rest > 0 {
			out = append(out, x)
			rest--
		}
	}
	return out
}

// whole compares the query with all names, both without spaces. So it doesn't matter where the
// words were cut, and a mistake in a short word weighs no more than in a long one.
func (k *work) whole(s *seg, known func(uint32) float32) {
	flats, ways := k.flats()
	for _, m := range flats[:ways] {
		flat := k.join(m)
		if len(flat) < 3 || len(flat) > long {
			continue
		}
		k.snd = sound(k.snd[:0], flat)
		l := len(k.snd)
		if l < 3 {
			continue
		}
		most, limit := slack(l)
		if l >= 13 {
			most, limit = 4, 3.3
		} else if l == 8 || l == 9 {
			most = 2
		}
		if k.clean { // every word is right and a well known show has them all
			most, limit = min(most, 1), min(limit, 1.2)
		}
		half := k.half && l > 3
		start := most
		if l < 7 {
			start = min(most, 1)
		}
		k.set(k.snd)
		q := mask(k.snd)
		// Letters say most of it before any distance is measured: those of the query have to be in the
		// name, and the first of the one among a few more of the first of the other.
		up := cuts - 1
		for up > 0 && cutAt[up-1] >= l+most {
			up--
		}
		has := s.masks[up]
		type look struct {
			masks []uint64
			q     uint64
			back  bool // the letters of the name have to be in the query
		}
		var looks [2 * cuts]look
		n := 0
		for c := cuts - 1; c >= 0; c-- {
			if at := cutAt[c]; at <= l-most {
				looks[n] = look{s.masks[c], mask(k.snd[:min(l, at+most)]), true}
				n++
				if at-most > 3 && c != up {
					looks[n] = look{s.masks[c], mask(k.snd[:at-most]), false}
					n++
				}
			}
		}
		skip, kind := uint64(0), s.masks[cuts-1]
		if k.latin {
			skip = other
		}
		from := len(k.joined)
	names:
		for i, m2 := range has {
			if bits.OnesCount64(q&^m2) > most || kind[i]&skip != 0 {
				continue
			}
			for _, o := range looks[:n] {
				d := o.q &^ o.masks[i]
				if o.back {
					d = o.masks[i] &^ o.q
				}
				if bits.OnesCount64(d) > most {
					continue names
				}
			}
			t := s.sound[s.sfrom[i]:s.sfrom[i+1]]
			size := len(t)
			if size < l-most || !half && size > l+most {
				continue
			}
			if size > l+most {
				t = t[:l+most]
			}
			a, p := k.count(t)
			all := a <= most && size <= l+most
			if !all && !(half && p <= start) {
				continue
			}
			k.joined = append(k.joined, joinHit{name: uint32(i), cost: float32(min(a, p)), mask: m})
		}
		// Of very many keep those with the fewest mistakes.
		found := k.joined[from:]
		if len(found) > 700 {
			var r []rough
			for i, j := range found {
				r = append(r, rough{uint32(i), j.cost*perSlip*.8 - known(j.name)})
			}
			r = lowest(r, 700)
			kept := make([]joinHit, len(r))
			for i, x := range r {
				kept[i] = found[x.name]
			}
			k.joined = append(k.joined[:from], kept...)
		}
		out := k.joined[:from]
		for _, j := range k.joined[from:] {
			snd := s.nameSound(j.name)
			k.name = k.name[:0]
			for _, t := range s.nameToks(j.name) {
				k.name = narrow(k.name, bytesOf(s.words.list[t]))
				if len(k.name) > long {
					break
				}
			}
			d, used := slip(flat, k.name, half, limit)
			if d > 0 {
				if e, u := slip(k.snd, snd, half, limit); e+ear(len(flat)) < d {
					d, used = e+ear(len(flat)), min(len(k.name), u+len(k.name)-len(snd))
				}
			}
			j.left = 1 - float32(used)/float32(max(1, len(k.name)))
			// The start of a long name is near to a few letters by chance.
			if d > limit || l <= 5 && d > 0 && j.left > 0 || l <= 3 && d > 0 && bits.OnesCount64(m) > 1 {
				continue
			}
			j.cost = d * perSlip * short(len(flat))
			if d > 0 && l <= 5 && k.name[0] != flat[0] {
				j.cost *= 1.5
			}
			j.same = d == 0 && j.left == 0
			out = append(out, j)
		}
		k.joined = out
	}
	for i, j := range k.joined {
		if o, ok := k.joinAt[j.name]; ok && k.joined[o].cost+k.joined[o].left+k.missing(k.joined[o].mask) <= j.cost+j.left+k.missing(j.mask) {
			continue
		}
		k.joinAt[j.name] = int32(i)
	}
	var r []rough
	for name, i := range k.joinAt {
		j := k.joined[i]
		r = append(r, rough{name, j.cost + 1.6*j.left + k.missing(j.mask) - known(name)})
	}
	k.best = append(k.best, lowest(r, 260)...)
}

// missing is what the words outside of m cost, if they were part of the name.
func (k *work) missing(m uint64) (c float32) {
	for i, t := range k.toks {
		if m>>i&1 == 0 {
			c += min(t.miss, 1)
		}
	}
	return
}

// initials finds names by their first letters.
func (k *work) initials(s *seg, known func(uint32) float32) {
	at := -1
	for i, t := range k.toks {
		if !t.asking && k.reads[len(k.reads)-1].use>>i&1 != 0 {
			if at >= 0 {
				return
			}
			at = i
		}
	}
	if at < 0 {
		return
	}
	w := k.toks[at].word
	if len(w) < 2 || len(w) > 10 {
		return
	}
	q := uint32(0)
	for _, c := range bytesOf(w) {
		if c < 'a' || c > 'z' {
			return
		}
		q |= 1 << (c - 'a')
	}
	// The start of a name that people know is likelier than letters nobody uses.
	behind := float32(0)
	for i := range s.shows {
		if d := &s.shows[i]; d.weight > .6 && k.starts(s, d) {
			behind = 3
			break
		}
	}
	var r []rough
	for i, f := range s.first {
		if f&^q != 0 || f == 0 {
			continue
		}
		n := int(s.from[i+1] - s.from[i])
		if n < 2 || n > min(len(w), 7) {
			continue
		}
		// Of a show hardly anybody knows, nobody writes it like that. By chance some name fits.
		if s.shows[s.of[i]].weight < .5 {
			continue
		}
		if c := k.spell(s, uint32(i), w) + behind; c < 5 {
			r = append(r, rough{uint32(i), c - known(uint32(i))})
			// It is kept as a name that is near without spaces, with what it costs.
			if o, ok := k.joinAt[uint32(i)]; !ok || k.joined[o].cost+1.6*k.joined[o].left > c {
				k.joinAt[uint32(i)] = int32(len(k.joined))
				k.joined = append(k.joined, joinHit{name: uint32(i), cost: c, mask: 1 << at})
			}
		}
	}
	k.best = append(k.best, lowest(r, 80)...)
}

func (k *work) spell(s *seg, name uint32, w string) float32 {
	toks := s.nameToks(name)
	var words [8]string
	for i, t := range toks {
		words[i] = s.words.list[t]
	}
	return spell(w, words[:len(toks)])
}

// spell is the cost of w as the first letters of words. A word may give more than one: jjk is
// Jujutsu Kaisen, fmab Fullmetal Alchemist: Brotherhood.
func spell(w string, words []string) float32 {
	if len(words) == 0 {
		if w == "" {
			return 1.4
		}
		return 99
	}
	if len(w) < len(words) || words[0] == "" || words[0][0] != w[0] {
		return 99
	}
	if len(w) > 4 && len(words) > 1 && starts(w, words) {
		return 1
	}
	if len(w) > 7 {
		return 99
	}
	best := spell(w[1:], words[1:])
	// One more letter from inside of this word, where a part of it may begin.
	if len(w) > len(words) {
		for i := 2; i < len(words[0]); i++ {
			if words[0][i] == w[1] && !isVowel(w[1]) {
				if c := spell(w[2:], words[1:]) + .5; c < best {
					best = c
				}
				break
			}
		}
	}
	if len(w) == 2 {
		best += .4
	}
	return best
}

// starts says whether w is made of the starts of all words, two letters or more of each: kyoani.
func starts(w string, words []string) bool {
	if len(words) == 0 {
		return w == ""
	}
	for l := min(len(w), len(words[0]), 5); l >= 2; l-- {
		if w[:l] == words[0][:l] && starts(w[l:], words[1:]) {
			return true
		}
	}
	return false
}

// align lays the words of the query on those of a name.
func (k *work) align(s *seg, name uint32) (f fit) {
	toks := s.nameToks(name)
	if len(toks) > 40 {
		toks = toks[:40]
	}
	var taken uint64
	prev, turns, right := -1, 0, true
	f.exact = true
	left := s.total[name]
	for i := range k.toks {
		if f.mask>>i&1 != 0 {
			continue
		}
		at, gain, back2, two := -1, float32(-99), false, false
		var c0 cell
		for j, w := range toks {
			if taken>>j&1 != 0 {
				continue
			}
			for o := k.slot[w]; o != 0; o = k.cells[o].next {
				c := k.cells[o]
				if int(c.i) != i {
					continue
				}
				g := k.toks[i].miss - c.cost
				pair, twice := false, false
				switch c.kind {
				case joins:
					if f.mask>>(i+1)&1 != 0 {
						continue
					}
					g += k.toks[i+1].miss
					pair = true
				case front:
					if j+1 >= len(toks) || taken>>(j+1)&1 != 0 || !k.can(toks[j+1], i) {
						continue
					}
					twice = true
				case back:
					continue
				}
				if j < prev {
					g -= .5
				} else if j == prev+1 {
					g += .01
				}
				if g > gain {
					at, gain, c0, two, back2 = j, g, c, pair, twice
				}
			}
		}
		if at < 0 || gain < -.6 {
			if !k.toks[i].asking {
				right = false
			}
			continue
		}
		f.mask |= 1 << i
		taken |= 1 << at
		info := s.info[toks[at]]
		if c0.used > 0 {
			info *= .3 + .7*float32(c0.used)/float32(len(s.words.list[toks[at]]))
			right = false
		}
		left -= info
		if two {
			f.mask |= 1 << (i + 1)
		}
		if back2 {
			taken |= 1 << (at + 1)
			left -= s.info[toks[at+1]]
			at++
		}
		if at < prev {
			turns++
		}
		prev = at
		f.cost += c0.cost
		if c0.cost > 0 {
			right = false
		}
	}
	f.cost += min(1, .5*float32(turns))
	left = max(0, left)
	f.left = 1.6*left/max(.1, s.total[name]) + min(1.2, .1*left)
	if taken&1 == 0 && s.info[toks[0]] > .35 {
		f.left += .3
	}
	f.exact = right && turns == 0 && taken == 1<<len(toks)-1 && f.cost == 0
	return
}

func (k *work) can(w uint32, i int) bool {
	for o := k.slot[w]; o != 0; o = k.cells[o].next {
		if c := k.cells[o]; int(c.i) == i && c.kind == back {
			return true
		}
	}
	return false
}

// judge rates a name for each way of reading, and keeps the best of each show.
func (k *work) judge(v *view, si int, name uint32) {
	s := v.segs[si]
	doc := s.of[name]
	if len(s.nameToks(name)) == 0 {
		return
	}
	f := k.align(s, name)
	at := k.docAt[doc]
	if at == 0 {
		d := docHit{seg: int32(si), doc: doc}
		for r := range d.cost {
			d.cost[r] = 99
		}
		k.docs = append(k.docs, d)
		at = int32(len(k.docs))
		k.docAt[doc] = at
	}
	d := &k.docs[at-1]
	w := &s.shows[doc]
	place := name - w.first
	aside := float32(0)
	main := place < 2 || place < 5 && scriptless(s.text[name])
	if !main {
		aside = .5
		if k.latin && foreign(s.text[name]) {
			aside = 1.2 // only its sound is like what was typed
			if k.short {
				aside = 3.5
			}
		}
	} else {
		aside = .02 * float32(place)
	}
	j, joined := k.joinAt[name]
	for r, read := range k.reads {
		miss, lack := k.lacks(read.use, f.mask)
		c, exact := f.cost+f.left+miss, uint8(notExact)
		if f.exact && k.only(read.use, f.mask) {
			exact = exactOther
		}
		if joined {
			h := &k.joined[j]
			e := h.cost + .05
			if h.left > 0 {
				e += 1.6*h.left + min(1.2, .1*h.left*s.total[name])
			}
			miss, share := k.lacks(read.use, h.mask)
			if e += miss; e < c {
				c, lack = e, share
				if h.same && exact == notExact && k.only(read.use, h.mask) {
					exact = joinedOther
				}
			}
		}
		if exact != notExact && main {
			exact++
		}
		if r == 0 && len(k.reads) > 1 && miss == 0 && f.cost < .8 && f.left < .8 && bits.OnesCount64(f.mask) > 3 {
			c -= 1.5 // the name says all of it, so there is nothing to work out about seasons
		}
		c += aside + read.cost
		if !main { // the more names there are, the more of them are a mistake away by chance
			if c += .3 * f.cost; k.short {
				c += .7 * f.cost
			}
		}
		if c-prize[exact] < d.cost[r]-prize[d.exact[r]] {
			d.cost[r], d.name[r], d.exact[r], d.lack[r] = c, name, exact, lack
		}
	}
}

// foreign says that a name is in letters that are neither Latin nor Japanese or Chinese.
func foreign(s string) bool {
	for _, r := range s {
		if r >= 0x370 && r < 0x1e00 || r >= 0xac00 && r < 0xd7a4 {
			return true
		}
	}
	return false
}

// lacks is what it costs that a name has only some of the words. When it is most of them, that is
// worse than their sum: the name was not meant then, however well known it is.
func (k *work) lacks(use, have uint64) (cost float32, share uint8) {
	var out, all float32
	for m := use; m != 0; m &= m - 1 {
		i := bits.TrailingZeros64(m)
		all += k.toks[i].miss
		if have>>i&1 == 0 {
			out += k.toks[i].miss
		}
	}
	if out == 0 {
		return 0, 0
	}
	return out + 4*(out/all)*(out/all), uint8(100 * out / all)
}

// only says whether what is missing of use are words that merely ask.
func (k *work) only(use, have uint64) bool {
	for m := use &^ have; m != 0; m &= m - 1 {
		if !k.toks[bits.TrailingZeros64(m)].asking {
			return false
		}
	}
	return have != 0
}

// What a name is ahead by when all of it was typed.
var prize = [...]float32{notExact: 0, joinedOther: 1.2, joinedMain: 2.5, exactOther: 3, exactMain: 4}
