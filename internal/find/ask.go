package find

import (
	"math/bits"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// work is what one search needs. It is used again by the next one.
type work struct {
	finder
	words  folded
	plain  []string // the words of the query
	half   bool     // the last one may be half typed
	latin  bool
	all    []byte // the words without spaces
	short  bool   // little was typed, so that much is near to it by chance
	format int    // a kind of show that is asked for, if it isn't part of a name
	clean  bool

	number, numberAt int // a last word that is only a number
	toks             []qtok
	reads            []reading
	close            []close
	near             [][]close

	// For each word of the seg, what it can stand for: a place in cells, or 0.
	slot  []int32
	used  []uint32
	cells []cell
	// For each name, what its words have in common with the query.
	acc, cov []float32
	stamp    []uint8
	names    []uint32
	best     []rough
	docs     []docHit
	docAt    []int32
	joined   []joinHit
	joinAt   map[uint32]int32
	flat     []byte
	name     []byte
}

var pool = sync.Pool{New: func() any { return &work{joinAt: map[uint32]int32{}} }}

type qtok struct {
	word   string
	flat   []byte
	miss   float32 // what it costs when a name doesn't have it
	asking bool
}

// cell says that a word of the index can be word i of the query, or i and the next one together,
// or half of i.
type cell struct {
	next int32
	i    int8
	kind uint8
	used uint8
	cost float32
}

const (
	whole = iota
	joins // words i and i+1 of the query, written as one
	front // the front of word i, and the back is the next word of the name
	back
)

// reading is one way to take the query: "frieren 10" is a name, or season 10, or episode 10.
type reading struct {
	use          uint64 // the words that are part of the name
	season, part int
	final        bool
	ep           int
	from, to     int // years
	format       int
	cost         float32
	sure         bool // it says "season", it is no guess
}

const maxWords = 24

// What things cost, in the same coin as rarity: about how many times less likely, as a logarithm.
const (
	perSlip  = 3.0 // a mistake
	perKnown = 7.0 // between a show nobody knows and one that all do
	perMine  = .8  // decides between equals
)

// brief cuts a text that no one would search for.
func brief(text string) string {
	if len(text) <= 400 && len(text) > 6 {
		if at := strings.Index(strings.ToLower(text), "season"); at > 0 && at <= len(text) && text[at-1] != ' ' {
			w := text[strings.LastIndexByte(text[:at], ' ')+1 : at]
			if w = strings.ToLower(w); w == "final" || numOf(w).how != noNum && len(w) > 2 {
				text = text[:at] + " " + text[at:]
			}
		}
	}
	if len(text) <= 400 {
		return text
	}
	n := 400
	for n > 390 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n]
}

func (k *work) parse(text string) bool {
	f := &k.words
	f.mark = false
	f.fold(text)
	k.plain, k.toks, k.reads = k.plain[:0], k.toks[:0], k.reads[:0]
	if f.len() == 0 {
		return false
	}
	k.half = true
	if r, _ := utf8.DecodeLastRuneInString(text); r == ' ' || r == 0x3000 {
		k.half = false
	}
	k.latin = true
	for _, r := range text {
		if r >= 0x370 && unicode.IsLetter(r) {
			k.latin = false
		}
	}
	all := string(f.buf)
	n := min(f.len(), maxWords)
	for i := range n {
		w := all[f.from(i):f.ends[i]]
		if len(w) > long {
			w = w[:long]
		}
		k.plain = append(k.plain, w)
	}
	bare := 0 // words that are not just asking
	for _, w := range k.plain {
		if !asking[w] {
			bare++
		}
	}
	ask := asks(k.plain)
	k.all = k.all[:0]
	for i, w := range k.plain {
		t := qtok{word: w, flat: narrow(nil, []byte(w)), miss: 4.5}
		switch {
		case len(t.flat) < 3:
			t.miss = 2
		case len(t.flat) > 6:
			t.miss = 5.5
		}
		if little[w] {
			t.miss = .5
		} else if soft[w] {
			t.miss = 1
		}
		k.all = append(k.all, t.flat...)
		if (asking[w] || ask>>i&1 != 0) && bare > 0 {
			t.asking = true
			t.miss = .12
		}
		k.toks = append(k.toks, t)
	}
	typed := 0
	for _, t := range k.toks {
		if !t.asking {
			typed += len(t.flat)
		}
	}
	k.short = typed <= 5
	k.read()
	return true
}

// asks finds the words around a name that only ask for it: "where to watch", "anime like".
func asks(w []string) (m uint64) {
	for i, on := 0, false; i < len(w) && small(w[i]); i++ {
		if on = on || asking[w[i]] || seeks[w[i]]; on && (asking[w[i]] || seeks[w[i]] || links[w[i]]) {
			m = 1<<(i+1) - 1
		}
	}
	from := len(w)
	for i := len(w) - 1; i > 0 && small(w[i]); i-- {
		if asking[w[i]] || w[i] == "where" {
			from = i
		}
	}
	if m == 1<<len(w)-1 || from == 0 {
		return 0
	}
	return m | (1<<len(w)-1)&^(1<<from-1)
}

var (
	seeks = words("where find search similar recommend recommended recommendation recommendations")
	links = words("to with about called named like for me some show shows can")
)

func (k *work) read() {
	n := len(k.plain)
	all := uint64(1)<<n - 1
	k.reads = append(k.reads, reading{use: all})
	k.number, k.numberAt = 0, 0
	p := split(k.plain)
	base := reading{use: all &^ p.mask, season: p.season, part: p.part, ep: p.ep, final: p.final, sure: p.mask != 0}
	// A word for the format counts when a name has it, and is a wish when none does.
	free := func(i int) bool { return base.use>>i&1 != 0 }
	for i, w := range k.plain {
		if f := formatWords[w]; f > 1 && free(i) && base.use&^(1<<i) != 0 {
			base.format = f
			base.use &^= 1 << i
		} else if w == "final" && p.season == 0 && i > 0 && i == n-1 {
			base.final = true
			base.use &^= 1 << i
		}
	}
	k.format = base.format
	add := func(r reading) {
		if r.use != 0 && len(k.reads) < 8 {
			k.reads = append(k.reads, r)
		}
	}
	if p.mask != 0 || base.format > 0 || base.final {
		add(base)
	}
	last := n - 1
	for last > 0 && k.toks[last].asking {
		last--
	}
	for i, w := range k.plain {
		if v := numOf(w); v.how == digits && v.n >= 1950 && v.n < 2040 && free(i) {
			r := base
			r.from, r.to = v.n, v.n
			r.use &^= 1 << i
			r.cost = .4
			add(r)
		}
	}
	if last < 1 || !free(last) {
		return
	}
	v := numOf(k.plain[last])
	if v.how == noNum || v.how == nth || v.how == roman && (v.n == 1 || v.n == 5 || v.n == 10) || v.n < 1 || v.n > 1899 {
		return
	}
	k.number, k.numberAt = v.n, last
	r := base
	r.use &^= 1 << last
	if base.season == 0 && base.ep == 0 && v.n < 30 {
		s := r
		s.season, s.cost = v.n, .5
		add(s)
	}
	if base.ep == 0 && v.how == digits {
		e := r
		e.ep, e.cost = v.n, 1.3
		if base.season > 0 {
			e.cost = .2
		}
		add(e)
		if q := last - 1; q > 0 && free(q) && base.season == 0 {
			if u := numOf(k.plain[q]); u.how == digits && u.n > 0 && u.n < 30 {
				e.use &^= 1 << q
				e.season, e.cost = u.n, 1.4
				add(e)
			}
		}
	}
}

// flats gives the query without spaces, for the ways of reading that differ in it.
func (k *work) flats() (out [2]uint64, n int) {
	ask := uint64(0)
	for i, t := range k.toks {
		if t.asking {
			ask |= 1 << i
		}
	}
	add := func(m uint64) {
		if m&^ask != 0 {
			m &^= ask
		}
		if n < 2 && m != 0 && (n == 0 || out[0] != m) {
			out[n] = m
			n++
		}
	}
	if len(k.reads) > 1 && k.reads[1].sure {
		add(k.reads[1].use)
	} else {
		add(k.reads[0].use)
	}
	least := k.reads[0].use
	for _, r := range k.reads {
		if bits.OnesCount64(r.use) < bits.OnesCount64(least) {
			least = r.use
		}
	}
	add(least)
	return
}

func (k *work) join(m uint64) []byte {
	k.flat = k.flat[:0]
	for i, t := range k.toks {
		if m>>i&1 != 0 {
			k.flat = append(k.flat, t.flat...)
		}
	}
	return k.flat
}
