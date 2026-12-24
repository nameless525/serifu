package find

import (
	"bytes"
	"cmp"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
)

// Index is safe for many readers and one writer, and a Find never waits for a Put.
type Index struct {
	mu   sync.Mutex
	view atomic.Pointer[view]
	gone map[int32]bool // dropped for good
}

// view is what a Find sees. It never changes; a Put makes another one.
type view struct {
	segs   []*seg             // the catalogue, then what was met since. The later one wins
	hidden [][]uint64         // for each seg, the shows a later one has, or that were dropped
	family map[int32][]member // the other parts of a series, by the id of its first
	kinds  *kindBook
}

type member struct{ seg, doc int32 }

const (
	alone = iota // a show of its own, or the first of a series
	partOf
	twin // of the same name, made again
)

type show struct {
	id           int32
	root         int32 // the first of its series
	weight       float32
	first, names uint32 // its names
	eps          int32
	year         int16
	season, part uint8 // of its series, 0 when unknown
	place        uint8
	format       uint8
	quarter      uint8 // 1 to 4
	kinds        []uint16
}

var (
	formats  = []string{"", "TV", "MOVIE", "OVA", "ONA", "SPECIAL", "MUSIC", "TV_SHORT"}
	quarters = []string{"", "WINTER", "SPRING", "SUMMER", "FALL"}
)

// seg is a part of the index that is built once.
type seg struct {
	words vocab
	info  []float32 // for each word, how much it tells: rare ones more
	at    []uint32  // for each word, where its names start in in
	in    []uint32
	shows []show
	byID  map[int32]uint32

	text  []string // for each name
	of    []uint32 // its show
	from  []uint32 // its first word in toks
	toks  []uint32
	total []float32 // what its words tell together
	first []uint32  // the first letters of its words
	sfrom []uint32
	sound []byte         // all of it without spaces, by sound
	masks [cuts][]uint64 // of the first 4, 8, 16, 32 letters, and of all
}

const cuts = 5

var cutAt = [cuts]int{4, 8, 16, 32, long}

// Little words say nothing about which show is meant.
var little = words("no the of wa to ga ni wo de o e a an and x in on la le les el los las der die das und et y no na mo ka is i my du des da do em")

// Open reads the catalogue. Without one the index is empty and works. It keeps data, which must
// not change afterwards.
func Open(data []byte) (*Index, error) {
	x := &Index{gone: map[int32]bool{}}
	book := newKindBook()
	var rows []row
	codes := map[string]uint16{}
	text := unsafe.String(unsafe.SliceData(data), len(data))
	if n := bytes.Count(data, []byte{'\n'}); n > 0 {
		rows = make([]row, 0, n)
	}
	last, root := 0, int32(0)
	bad := 0
	for len(text) > 0 {
		var l string
		l, text, _ = strings.Cut(text, "\n")
		if l == "" || l[0] == '#' {
			continue
		}
		if l[0] == '=' {
			if len(l) > 4 {
				codes[l[1:3]] = book.id(l[4:])
			}
			continue
		}
		f := strings.Split(l, "\t")
		if len(f) < 8 || f[0] == "" {
			bad++
			continue
		}
		id, err := strconv.Atoi(f[0])
		if f[0][0] == '+' {
			id += last
			last = id
		}
		if err != nil || id <= 0 || id > math.MaxInt32 {
			bad++
			continue
		}
		r := row{show: show{id: int32(id)}, names: f[6:]}
		if w := f[1]; w != "" {
			r.format = uint8(1 + strings.IndexByte("TMONS", w[0]))
			if len(w) >= 5 {
				y, _ := strconv.Atoi(w[1:5])
				r.year = int16(y)
			}
			if len(w) == 6 {
				r.quarter = uint8(1 + strings.IndexByte("WPSF", w[5]))
			}
		}
		n, _ := strconv.Atoi(f[2])
		r.eps = int32(n)
		n, _ = strconv.Atoi(f[3])
		r.weight = min(1, max(0, float32(n)/99))
		if f[4] == "" || root == 0 {
			root = r.id
		} else {
			r.place = partOf
			if f[4][0] == '~' {
				r.place = twin
			}
			s, p, _ := strings.Cut(f[4][1:], ".")
			a, _ := strconv.Atoi(s)
			b, _ := strconv.Atoi(p)
			r.season, r.part = uint8(a), uint8(b)
		}
		r.root = root
		if r.names[1] == "" {
			r.names[1] = r.names[0]
		}
		r.kinds = make([]uint16, 0, len(f[5])/2)
		for i := 0; i+2 <= len(f[5]); i += 2 {
			if k, ok := codes[f[5][i:i+2]]; ok {
				r.kinds = append(r.kinds, k)
			}
		}
		rows = append(rows, r)
	}
	if bad > len(rows) {
		return nil, errors.New("the catalogue can't be read")
	}
	v := &view{kinds: book}
	if len(rows) > 0 {
		v.segs = []*seg{build(rows, nil)}
	}
	v.settle(x.gone)
	x.view.Store(v)
	return x, nil
}

type row struct {
	show
	names []string
}

// build makes a seg. base lends it the sense of which words are rare.
func build(rows []row, base *seg) *seg {
	n := 0
	for _, r := range rows {
		n += len(r.names)
	}
	s := &seg{shows: make([]show, len(rows)), byID: make(map[int32]uint32, len(rows)),
		text: make([]string, 0, n), of: make([]uint32, 0, n), from: make([]uint32, 0, n+1), sfrom: make([]uint32, 0, n+1),
		first: make([]uint32, 0, n), toks: make([]uint32, 0, n*4), sound: make([]byte, 0, n*20)}
	for i := range s.masks {
		s.masks[i] = make([]uint64, 0, n)
	}
	s.words.ids = make(map[string]uint32, n)
	s.words.nums = map[int][]uint32{}
	// Folding is most of the work, and can be shared out.
	const each = 1024
	parts := make([]folds, (len(rows)+each-1)/each)
	var wg sync.WaitGroup
	for i := range parts {
		wg.Add(1)
		work := func() {
			defer wg.Done()
			parts[i].do(rows[i*each : min(len(rows), (i+1)*each)])
		}
		if len(parts) == 1 {
			work()
		} else {
			go work()
		}
	}
	wg.Wait()
	name := 0
	for i := range rows {
		r := &rows[i]
		p := &parts[i/each]
		if i%each == 0 {
			name = 0
		}
		w := r.show
		w.first = uint32(len(s.text))
		for j, t := range r.names {
			at := name
			name++
			if j == 1 && t == r.names[0] {
				continue
			}
			s.text = append(s.text, t)
			s.of = append(s.of, uint32(i))
			s.from = append(s.from, uint32(len(s.toks)))
			s.sfrom = append(s.sfrom, uint32(len(s.sound)))
			first := uint32(0)
			for k := p.names[at]; k < p.names[at+1]; k++ {
				word := p.buf[p.words[k]:p.words[k+1]]
				if word[0] >= 'a' && word[0] <= 'z' {
					first |= 1 << (word[0] - 'a')
				}
				s.toks = append(s.toks, s.words.add(word))
			}
			s.first = append(s.first, first)
			snd := p.snd[p.snds[at]:p.snds[at+1]]
			s.sound = append(s.sound, snd...)
			for c := range s.masks {
				s.masks[c] = append(s.masks[c], p.masks[at][c])
			}
		}
		w.names = uint32(len(s.text)) - w.first
		s.shows[i] = w
		s.byID[w.id] = uint32(i)
	}
	s.from, s.sfrom = append(s.from, uint32(len(s.toks))), append(s.sfrom, uint32(len(s.sound)))
	s.post(base)
	return s
}

// folds is the folded form of many names.
type folds struct {
	buf   []byte
	words []uint32 // where each word starts in buf, and the end
	names []uint32 // where each name starts in words
	snd   []byte
	snds  []uint32
	masks [][cuts]uint64
}

func (p *folds) do(rows []row) {
	var f folded
	var flat []byte
	for i := range rows {
		for _, t := range rows[i].names {
			p.names = append(p.names, uint32(len(p.words)))
			f.fold(t)
			for k := range min(f.len(), 40) {
				p.words = append(p.words, uint32(len(p.buf))+uint32(f.from(k)))
			}
			p.buf = append(p.buf, f.buf[:f.from(min(f.len(), 40))]...)
			from := len(p.snd)
			p.snds = append(p.snds, uint32(from))
			flat = narrow(flat[:0], f.buf)
			p.snd = sound(p.snd, flat)
			if len(p.snd) > from+long {
				p.snd = p.snd[:from+long]
			}
			var m [cuts]uint64
			for c, n := range cutAt {
				m[c] = mask(p.snd[from:min(len(p.snd), from+n)])
			}
			if notLatin(t) {
				m[cuts-1] |= other
			}
			p.masks = append(p.masks, m)
		}
	}
	p.names, p.words = append(p.names, uint32(len(p.words))), append(p.words, uint32(len(p.buf)))
	p.snds = append(p.snds, uint32(len(p.snd)))
}

func (s *seg) post(base *seg) {
	n := len(s.words.list)
	s.at = make([]uint32, n+1)
	for i := range s.of {
		for k, t := range s.nameToks(uint32(i)) {
			if !slices.Contains(s.nameToks(uint32(i))[:k], t) {
				s.at[t+1]++
			}
		}
	}
	latin := make([]bool, n)
	for i := range s.of {
		if s.masks[cuts-1][i]&other == 0 {
			for _, t := range s.nameToks(uint32(i)) {
				latin[t] = true
			}
		}
	}
	for l := range s.words.by {
		b := &s.words.by[l]
		for i, id := range b.ids {
			if !latin[id] {
				b.masks[i] |= other
			}
		}
	}
	s.info = make([]float32, n)
	all := math.Log(float64(max(len(s.of), 1000)))
	for w, t := range s.words.list {
		if base != nil {
			if id, ok := base.words.ids[t]; ok {
				s.info[w] = base.info[id]
				continue
			}
			s.info[w] = 5
			continue
		}
		s.info[w] = float32(min(6, max(.6, (all-math.Log(float64(s.at[w+1])+1)-1.5)*.62)))
	}
	for w, t := range s.words.list {
		if little[t] {
			s.info[w] = .35
		} else if marker(t) {
			s.info[w] = min(s.info[w], .7)
		}
	}
	for i := range n {
		s.at[i+1] += s.at[i]
	}
	s.in = make([]uint32, s.at[n])
	next := slices.Clone(s.at[:n])
	s.total = make([]float32, len(s.of))
	for i := range s.of {
		toks := s.nameToks(uint32(i))
		for k, t := range toks {
			s.total[i] += s.info[t]
			if !slices.Contains(toks[:k], t) {
				s.in[next[t]] = uint32(i)
				next[t]++
			}
		}
	}
}

// marker words number the parts of a series, or say what kind of thing something is.
func marker(w string) bool {
	return len(w) > 1 && (seasonWords[w] || partWords[w]) || formatWords[w] != 0 || w == "final" || numOf(w).how == nth || numOf(w).how == roman
}

func (s *seg) nameToks(n uint32) []uint32 { return s.toks[s.from[n]:s.from[n+1]] }

func (s *seg) nameSound(n uint32) []byte { return s.sound[s.sfrom[n]:s.sfrom[n+1]] }

// settle works out what depends on all segs together.
func (v *view) settle(gone map[int32]bool) {
	v.hidden = make([][]uint64, len(v.segs))
	v.family = map[int32][]member{}
	for i, s := range v.segs {
		h := make([]uint64, (len(s.shows)+63)/64)
		for _, later := range v.segs[i+1:] {
			for id := range later.byID {
				if d, ok := s.byID[id]; ok {
					h[d/64] |= 1 << (d % 64)
				}
			}
		}
		for id := range gone {
			if d, ok := s.byID[id]; ok {
				h[d/64] |= 1 << (d % 64)
			}
		}
		v.hidden[i] = h
		for d := range s.shows {
			if w := &s.shows[d]; w.place != alone && !v.hides(i, uint32(d)) {
				v.family[w.root] = append(v.family[w.root], member{int32(i), int32(d)})
			}
		}
	}
}

func (v *view) hides(seg int, d uint32) bool { return v.hidden[seg][d/64]>>(d%64)&1 != 0 }

func (v *view) find(id int32) (*seg, *show) {
	for i := len(v.segs) - 1; i >= 0; i-- {
		if d, ok := v.segs[i].byID[id]; ok {
			return v.segs[i], &v.segs[i].shows[d]
		}
	}
	return nil, nil
}

func (s *seg) namesOf(w *show) []string { return s.text[w.first : w.first+w.names] }

// Doc gives a show back as it was put in.
func (x *Index) Doc(id int) (Doc, bool) {
	v := x.view.Load()
	s, w := v.find(int32(id))
	if w == nil || v.hides(slices.Index(v.segs, s), s.byID[w.id]) {
		return Doc{}, false
	}
	return v.doc(s, w), true
}

func (v *view) doc(s *seg, w *show) Doc {
	d := Doc{ID: int(w.id), Format: formats[w.format], Year: int(w.year), Season: quarters[w.quarter], Eps: int(w.eps), Weight: w.weight}
	d.Names = slices.Clone(s.namesOf(w))
	if len(d.Names) == 1 || scriptless(d.Names[1]) {
		d.Names = slices.Insert(d.Names, 1, d.Names[0])
	}
	for _, k := range w.kinds {
		d.Kinds = append(d.Kinds, v.kinds.keys[k])
	}
	return d
}

// scriptless: a second name in kana or characters is not the romaji one, so that was the first.
func scriptless(s string) bool {
	for _, r := range s {
		if isHan(r) || r >= 0x3040 && r <= 0x30ff {
			return true
		}
	}
	return false
}

// Drop forgets shows for good.
func (x *Index) Drop(ids ...int) {
	x.mu.Lock()
	defer x.mu.Unlock()
	was := len(x.gone)
	for _, id := range ids {
		x.gone[int32(id)] = true
	}
	if len(x.gone) == was {
		return
	}
	old := x.view.Load()
	v := &view{segs: old.segs, kinds: old.kinds}
	v.settle(x.gone)
	x.view.Store(v)
}

// Put adds shows met since. It replaces by ID and keeps names and kinds it had.
func (x *Index) Put(docs ...Doc) {
	x.mu.Lock()
	defer x.mu.Unlock()
	old := x.view.Load()
	book := old.kinds
	own := false
	last := map[int32]int{}
	for i, d := range docs {
		last[int32(d.ID)] = i
	}
	var rows []row
	for i, d := range docs {
		id := int32(d.ID)
		names := slices.DeleteFunc(slices.Clone(d.Names), func(s string) bool { return strings.TrimSpace(s) == "" })
		if d.ID <= 0 || d.ID > math.MaxInt32 || len(names) == 0 || last[id] != i || x.gone[id] {
			continue
		}
		if len(names) == 1 {
			names = append(names, names[0])
		}
		r := row{show: show{id: id, root: id, weight: min(1, max(0, d.Weight)), eps: int32(d.Eps), year: int16(d.Year),
			format: uint8(max(0, slices.Index(formats, d.Format))), quarter: uint8(max(0, slices.Index(quarters, d.Season)))}, names: names}
		s, w := old.find(id)
		for _, k := range d.Kinds {
			n, ok := book.has(k)
			if !ok {
				if !own { // readers have the old one
					book, own = book.clone(), true
				}
				n = book.id(k)
			}
			if !slices.Contains(r.kinds, n) {
				r.kinds = append(r.kinds, n)
			}
		}
		if w != nil {
			if r.weight == 0 {
				r.weight = w.weight
			}
			for _, n := range w.kinds {
				if !slices.Contains(r.kinds, n) {
					r.kinds = append(r.kinds, n)
				}
			}
			had := old.doc(s, w).Names
			for _, n := range had {
				if !slices.Contains(r.names, n) {
					r.names = append(r.names, n)
				}
			}
			if len(r.names) == len(had) && slices.Equal(r.names[:2], had[:2]) && r.year == w.year && r.eps == w.eps && r.format == w.format &&
				r.quarter == w.quarter && math.Abs(float64(r.weight-w.weight)) < .02 && len(r.kinds) == len(w.kinds) {
				continue
			}
			r.root, r.season, r.part, r.place = w.root, w.season, w.part, w.place
		} else {
			old.join(&r, nil)
		}
		r.names = shared(r.names)
		rows = append(rows, r)
	}
	// The first of a series may have come along with the others.
	came := map[string]*show{}
	for i := range rows {
		if r := &rows[i]; r.place == alone {
			for j, n := range r.names[:min(len(r.names), 6)] {
				if s := Sound(Cut(n)); s != "" && (j != 1 || n != r.names[0]) && (came[s] == nil || came[s].weight < r.weight) {
					came[s] = &r.show
				}
			}
		}
	}
	for i := range rows {
		if r := &rows[i]; r.place == alone && len(rows) > 1 {
			if _, w := old.find(r.id); w == nil {
				old.join(r, came)
			}
		}
	}
	if len(rows) == 0 {
		return
	}
	// What was met before is kept in few segs: a new one swallows those that aren't bigger than it.
	v := &view{segs: slices.Clone(old.segs), kinds: book}
	low := 0
	if len(v.segs) > 0 && len(v.segs[0].shows) > 5000 {
		low = 1
	}
	var base *seg
	if low == 1 {
		base = v.segs[0]
	}
	for len(v.segs) > low && len(v.segs[len(v.segs)-1].shows) < 2*len(rows)+256 {
		s := v.segs[len(v.segs)-1]
		v.segs = v.segs[:len(v.segs)-1]
		have := map[int32]bool{}
		for _, r := range rows {
			have[r.id] = true
		}
		for i := range s.shows {
			if w := s.shows[i]; !have[w.id] {
				names := slices.Clone(s.namesOf(&w))
				if len(names) == 1 || scriptless(names[1]) {
					names = slices.Insert(names, 1, names[0])
				}
				rows = append(rows, row{w, names})
			}
		}
	}
	slices.SortFunc(rows, func(a, b row) int { return cmp.Compare(a.id, b.id) })
	v.segs = append(v.segs, build(rows, base))
	v.settle(x.gone)
	x.view.Store(v)
}

// shared drops names that are there twice, but for the first two.
func shared(names []string) []string {
	out := names[:0:0]
	for i, n := range names {
		if i < 2 || !slices.Contains(names[:i], n) {
			out = append(out, n)
		}
	}
	return out
}

// join finds the series a new show belongs to, by its name: "Frieren Season 4" goes on from Frieren.
// With came it looks only among those that came along with it.
func (v *view) join(r *row, came map[string]*show) {
	var best *show
	var place Place
	for i, n := range r.names[:min(len(r.names), 6)] {
		if i == 1 && n == r.names[0] {
			continue
		}
		w := Cut(n)
		p := PlaceOf(w)
		if p.Season < 2 && p.Part < 2 && !p.Final && p.Bare < 2 || p.Base == 0 {
			continue
		}
		want := []byte(Sound(w[:p.Base]))
		if len(want) < 3 {
			continue
		}
		if came != nil {
			if w := came[string(want)]; w != nil && w.id != r.id && w.place == alone {
				best, place = w, p
			}
			continue
		}
		m := mask(want)
		for si, s := range v.segs {
			for k, o := range s.masks[cuts-1] {
				if o&^other == m && bytes.Equal(s.nameSound(uint32(k)), want) {
					w := &s.shows[s.of[k]]
					if w.place != partOf && !v.hides(si, s.of[k]) && (best == nil || w.weight > best.weight) {
						best, place = w, p
					}
				}
			}
		}
	}
	if best == nil || best.id == r.id {
		return
	}
	r.root, r.place, r.part = best.root, partOf, uint8(place.Part)
	r.season = uint8(cmp.Or(place.Season, place.Bare))
}
