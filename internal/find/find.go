// Package find searches shows by any of their names, with mistakes in them.
//
// A query is compared with every name in two ways: word by word, which finds words that were left
// out, added or put in another order, and as one string without spaces, which finds words that were
// joined or split. What had to be forgiven costs something, how well known a show is counts for it,
// and the costs are logarithms of how unlikely a thing is, so they can be added.
package find

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Doc is a show, as search sees it.
type Doc struct {
	ID     int
	Names  []string // the best first: English, romaji, then the others
	Format string   // as AniList has it: TV MOVIE OVA …, "" when unknown
	Year   int
	Season string // WINTER SPRING SUMMER FALL or ""
	Eps    int
	Weight float32  // 0 to 1: how well known
	Kinds  []string // "cooking", "romance", "studio:mappa"
}

// Ask is what somebody typed.
type Ask struct {
	Text  string
	Limit int
	Mine  func(id int) float32 // 0 to 1: how close to the person. nil is fine
}

// Answer is what that can mean.
type Answer struct {
	Hits  []Hit    // shows, the best first
	Kinds []Kind   // what else the words can mean, the best first
	Sure  float32  // 0 to 1: how likely the first hit is what was meant
	Loose []string // other ways to ask a search that needs whole, right words, the best first
}

type Hit struct {
	ID    int
	Name  string   // the name that matched
	Marks [][2]int // which parts of it, in UTF-16 units, as the page counts
	Ep    string   // "10", when an episode was asked for as well
	Score float32  // comparable within one answer, and with Rate
	Exact bool     // nothing had to be forgiven
}

// Fits is the lowest Score that is worth showing.
const Fits = .35

var debug func(string, ...any)

// ranked is a show on its way to being a hit.
type ranked struct {
	seg   *seg
	show  *show
	total float32
	known float32 // the weight that went into it
	read  int
	name  uint32
	own   bool // found by a name of its own, not as a part of its series
	exact uint8
	lack  uint8 // the share of the query it hasn't, in hundredths
}

func (x *Index) Find(a Ask) Answer {
	k := pool.Get().(*work)
	defer pool.Put(k)
	text := brief(a.Text)
	if !k.parse(text) {
		return Answer{}
	}
	v := x.view.Load()
	k.docs = k.docs[:0]
	for i := range v.segs {
		k.scan(v, i)
	}
	all := k.rank(v, a.Mine)
	titled, rival := k.titled(all)
	out := Answer{Kinds: v.kindsOf(k, titled, rival)}
	limit := a.Limit
	if limit <= 0 {
		limit = 50
	}
	if len(all) > 0 {
		out.Sure = sure(all)
		if len(out.Kinds) > 0 && all[0].exact < exactOther {
			out.Sure *= 1 - .6*out.Kinds[0].Score
		}
	}
	out.Loose = k.loose(text, all)
	low := float32(1)
	for _, r := range all[:min(limit, len(all))] {
		low = min(low, r.score())
		h := Hit{ID: int(r.show.id), Score: low, Exact: r.exact >= exactOther && r.own}
		if r.own {
			h.Name = r.seg.text[r.name]
		} else {
			h.Name = r.seg.text[r.show.first]
		}
		h.Marks = k.marks(h.Name)
		if ep := k.reads[r.read].ep; ep > 0 {
			h.Ep = strconv.Itoa(ep)
		}
		out.Hits = append(out.Hits, h)
	}
	return out
}

// wishes says that the query names nothing.
func (k *work) wishes() bool {
	return !slices.ContainsFunc(k.plain, func(w string) bool { return !vague[w] && !asking[w] })
}

// few says that hardly anything is there yet.
func (k *work) few() bool {
	n := len(k.plain) - 1
	return k.half && (len(k.all) <= 3 || len(k.plain[n]) <= 2 && n > 0 && !slices.ContainsFunc(k.plain[:n], func(w string) bool { return !vague[w] && !asking[w] }))
}

// opens gives the place of the main name of a show that starts with all that was typed, or -1, and
// whether a word of it ends there.
func (k *work) opens(s *seg, w *show) (place int, ends bool) {
	for n := w.first; n < w.first+min(w.names, 5); n++ {
		if n-w.first > 1 && !scriptless(s.text[n]) {
			continue
		}
		rest, ok := k.all, true
		for _, t := range s.nameToks(n) {
			word := s.words.list[t]
			if word[0] >= utf8.RuneSelf {
				k.name = narrow(k.name[:0], bytesOf(word))
				word = string(k.name)
			}
			l := min(len(word), len(rest))
			if ok = string(rest[:l]) == word[:l]; !ok || l == len(rest) {
				ends = l == len(word)
				rest = rest[l:]
				break
			}
			rest = rest[l:]
		}
		if ok && len(rest) == 0 {
			return int(n - w.first), ends
		}
	}
	return -1, false
}

func (k *work) starts(s *seg, w *show) bool {
	place, _ := k.opens(s, w)
	return place >= 0
}

// titled says whether the words are the name of a show with little doubt, and whether that show is
// so well known that they can't be taken for a kind.
func (k *work) titled(all []ranked) (titled, rival bool) {
	var real []string
	for _, w := range k.plain {
		if !small(w) {
			real = append(real, w)
		}
	}
	if len(all) > 0 {
		titled = all[0].score() > .8 && (all[0].exact != notExact || len(real) > 1 || all[0].score() > .85)
	}
	for _, r := range all[:min(len(all), 8)] {
		w := r.show
		if (r.exact == exactMain || r.exact == joinedMain) && w.weight > .65 || r.exact != notExact && r.lack == 0 && len(real) < len(k.plain) {
			rival = true
		}
		// "dragon" is also the start of Dragon Ball.
		if toks := r.seg.nameToks(w.first); w.weight > .7 && w.place != partOf && len(real) > 0 && len(toks) >= len(real) {
			rival = rival || !slices.ContainsFunc(toks[:len(real)], func(t uint32) bool { return !slices.Contains(real, r.seg.words.list[t]) })
		}
	}
	return
}

// score brings a cost to 0 to 1.
func score(total float32) float32 { return float32(1 / (1 + math.Exp(float64(total-2.2)/2.2))) }

// score is for people and for comparing with what isn't a show. There it matters more how well the
// words fit, and less how well known the show is.
func (r *ranked) score() float32 { return score(r.total + perKnown*.65*(r.known-usual)) }

// usual is how well known a thing is of which nothing is known.
const usual = .4

// sure compares the first hit with the rest, but for the other parts of its own series.
func sure(all []ranked) float32 {
	first := all[0]
	sum := 1.
	for _, r := range all[1:min(len(all), 30)] {
		if r.show.root != first.show.root {
			sum += math.Exp(float64(first.total-r.total) / 1.3)
		}
	}
	return first.score() / float32(sum)
}

// rank puts the shows in order. Within a series the parts follow the first, unless one was asked for.
func (k *work) rank(v *view, mine func(int) float32) []ranked {
	n := len(k.reads)
	at := make(map[int32]int, len(k.docs))
	for i, d := range k.docs {
		at[v.segs[d.seg].shows[d.doc].id] = i
	}
	// The other parts of the series whose first fits best come in, whatever they are called.
	type lead struct {
		id   int32
		cost float32
	}
	var leads []lead
	for _, d := range k.docs {
		w := &v.segs[d.seg].shows[d.doc]
		if w.place == alone && len(v.family[w.id]) > 0 {
			c := float32(99)
			for r := range n {
				c = min(c, d.cost[r]-prize[d.exact[r]])
			}
			leads = append(leads, lead{w.id, c - perKnown*w.weight})
		}
	}
	slices.SortFunc(leads, func(a, b lead) int { return cmp.Compare(a.cost, b.cost) })
	for _, l := range leads[:min(len(leads), 8)] {
		for _, m := range v.family[l.id] {
			w := &v.segs[m.seg].shows[m.doc]
			if _, ok := at[w.id]; !ok {
				d := docHit{seg: m.seg, doc: uint32(m.doc)}
				for r := range d.cost {
					d.cost[r] = 99
				}
				at[w.id] = len(k.docs)
				k.docs = append(k.docs, d)
			}
		}
	}
	wish, few := k.wishes(), k.few()
	out := make([]ranked, 0, len(k.docs))
	for i := range k.docs {
		d := &k.docs[i]
		s := v.segs[d.seg]
		w := &s.shows[d.doc]
		var first *docHit
		var root *show
		if w.place == partOf {
			if j, ok := at[w.root]; ok {
				first = &k.docs[j]
				root = &v.segs[first.seg].shows[first.doc]
			}
		}
		best := ranked{seg: s, show: w, total: 999}
		for r := range n {
			read := &k.reads[r]
			c, exact, own := d.cost[r], d.exact[r], true
			known := w.weight
			behind := first != nil && (first.cost[r] <= c+.3 || first.cost[r] <= c+1.3 && first.lack[r] <= d.lack[r])
			only := exact >= exactOther && first != nil && first.exact[r] == notExact && !(exact < exactMain && first.cost[r] < 1)
			if first != nil && first.cost[r]-prize[first.exact[r]]+.15 < c-prize[exact] {
				c, own = first.cost[r]+.15, false
				exact = first.exact[r]
				if read.season == 0 || read.season != int(w.season) {
					exact = notExact
				}
			}
			if c >= 90 {
				continue
			}
			if behind {
				known = min(known, root.weight)
				if f := first.exact[r]; f >= exactOther {
					exact = min(exact, f)
				}
			}
			if root != nil && (read.season > 0 && read.season == int(w.season) || read.part > 0 && read.part == int(w.part) || read.final) && isLong(w) {
				known = max(w.weight, root.weight) // the series is what they know
			}
			c += k.fits(v, read, w, root, behind && !(own && only), d.lack[r] > 0)
			// A name somebody may still be typing is more likely the start of one that people know.
			sum := prize[exact]
			if k.half && known < usual {
				sum *= .5
			}
			c -= sum + perKnown*known
			if c < best.total {
				if best.lack = d.lack[r]; !own {
					best.lack = first.lack[r]
				}
				best.total, best.known, best.read, best.own, best.exact, best.name = c, known, r, own, exact, d.name[r]
			}
		}
		if best.total > 900 {
			continue
		}
		if k.half && !few && !wish && best.exact == notExact {
			if place, _ := k.opens(s, w); place == 0 || place == 1 {
				best.total -= .7
			}
		}
		if few || wish {
			place, ends := k.opens(s, w)
			if wish && place < 0 && (best.exact == notExact || best.lack > 0) {
				continue // "best anime" is only a show if one is called that
			}
			// Two letters are the start of a name before they are anything else.
			abbr := best.exact != notExact && (ends || w.weight > .6 && len(k.all) == 3)
			if place < 0 && few && best.exact != exactMain && !abbr {
				best.total += 3.5
			} else if place >= 0 && best.exact != exactMain {
				c := 1 - perKnown*w.weight
				if place > 1 || scriptless(s.text[int(w.first)+place]) {
					c += 1.5
				}
				if !isLong(w) {
					c += .4
				}
				if root != nil && k.starts(v.segs[first.seg], root) {
					c += perKnown*max(0, w.weight-root.weight) + k.fits(v, &k.reads[0], w, root, true, false)
				}
				if !abbr || c < best.total {
					best.total, best.known, best.exact, best.lack = c, w.weight, notExact, 0
					best.name, best.own, best.read = w.first+uint32(place), true, 0
				}
			}
		}
		// Only a show that has all the words: "vinland saga 2" is not the first season, though they watch that.
		if mine != nil && best.lack == 0 {
			best.total -= perMine * min(1, max(0, mine(int(w.id))))
		}
		out = append(out, best)
	}
	if debug != nil {
		for i, r := range out {
			d := k.docs[i]
			debug("%s read %d %+v total %.2f cost %.2f exact %d own %v name %q", r.seg.text[r.show.first], r.read, k.reads[r.read], r.total, d.cost, r.exact, r.own, r.seg.text[r.name])
		}
	}
	slices.SortFunc(out, func(a, b ranked) int {
		return cmp.Or(cmp.Compare(a.total, b.total), cmp.Compare(b.show.weight, a.show.weight), cmp.Compare(a.show.id, b.show.id))
	})
	return cut(out)
}

// cut ends the list where it stops making sense: shows that have fewer of the words than the best
// ones, and those that fit much worse.
func cut(all []ranked) []ranked {
	if len(all) == 0 {
		return all
	}
	least := uint8(100)
	for _, r := range all[:min(3, len(all))] {
		least = min(least, r.lack)
	}
	high := all[0].score()
	out := all[:0]
	for i, r := range all {
		if s := r.score(); s < Fits || i > 0 && s < .6*high || high < .6 && len(out) == 8 {
			break
		}
		if r.lack <= least+25 {
			out = append(out, r)
		}
	}
	return out
}

func isLong(w *show) bool { return w.format <= 1 || w.format == 4 && w.eps != 1 || w.format == 7 }

// fits is what speaks against a show, apart from its name: the season, the year, the format. behind
// means that the first of the series fits the words as well, so that one goes first. short means that
// its names lack some of the words.
func (k *work) fits(v *view, r *reading, w, root *show, behind, short bool) (c float32) {
	season, part := int(w.season), int(w.part)
	if season == 0 && w.place != partOf {
		season = 1
	}
	off := float32(5)
	if !r.sure {
		off = 9
	}
	asked := false
	switch {
	case r.season > 0:
		asked = true
		switch {
		case season == r.season && !(r.season == 1 && w.place == partOf && !isLong(w)):
			if !isLong(w) {
				c += 2
			} else if w.format == 4 {
				c += .6
			}
			if r.part == 0 && part > 1 {
				c += .8 * float32(part-1)
			}
		case w.season == 0 && part == r.season && isLong(w):
			c += 1.2
			if v.goesTo(w.root, r.season) {
				c += 1.3
			}
		default:
			c += off
		}
		if r.part > 0 && season == r.season {
			switch {
			case part == r.part:
			case part == 0:
				c += 1
			default:
				c += 3
			}
		}
	case r.part > 0:
		asked = true
		switch {
		case part == r.part:
			c += .15 * float32(max(0, season-1))
		case part == 0 && int(w.season) == r.part:
			c += .5
		case r.part == 1 && w.place != partOf:
		default:
			c += 4
		}
	}
	if r.final {
		asked = true
		last := 0
		for _, m := range v.family[w.root] {
			if o := &v.segs[m.seg].shows[m.doc]; isLong(o) && o.format != 4 {
				last = max(last, int(o.season))
			}
		}
		if last > 1 && season == last && isLong(w) {
			c += .5 + .2*float32(max(0, part-1))
		} else {
			c += 4
		}
	}
	if n := k.number; n > 0 && r.use>>k.numberAt&1 != 0 && part == n && season != n && v.goesTo(w.root, n) {
		c += 2.5 // "name 2" is the second season before it is the second part of one
	}
	if k.format > 0 && r.format == 0 {
		if int(w.format) == k.format {
			asked = true
		} else if short {
			c += 2.5
		}
	}
	if r.ep > 0 {
		if w.format == 2 {
			c += 4
		} else if w.eps > 0 && r.ep > int(w.eps) {
			c += 3.5
		} else if w.eps == 0 && w.year == 0 {
			c += 2
		}
	}
	if r.ep > 0 && r.season == 0 && !r.sure {
		if v.goesTo(w.root, r.ep) {
			c += 3 // it is more likely that season than an episode
		}
	}
	if r.from > 0 {
		asked = true
		y := int(w.year)
		switch {
		case y >= r.from && y <= r.to:
		case y == r.from-1 || y == r.to+1:
			c += 1.5
		default:
			c += 5
		}
	}
	if r.format > 0 {
		if int(w.format) == r.format || r.format == 5 && w.format == 3 || r.format == 3 && w.format == 5 {
			asked = true
		} else {
			c += 5
		}
	}
	if behind && root != nil {
		after := float32(season)
		if w.season == 0 {
			after = float32(max(1, min(20, int(w.year)-int(root.year)))) * .6
			if w.year == 0 {
				after = 14
			}
		}
		b := float32(1)
		switch {
		case w.format == 4:
			b = 2.2
		case isLong(w):
		case w.format == 2:
			b = 1.9
		case w.format == 3:
			b = 2.3
		default:
			b = 2.7
		}
		b += .1 * min(after+.2*float32(part), 14)
		if asked {
			b *= .15
		}
		c += b
	}
	return
}

// goesTo says whether a series has such a season.
func (v *view) goesTo(root int32, season int) bool {
	return slices.ContainsFunc(v.family[root], func(m member) bool { return int(v.segs[m.seg].shows[m.doc].season) == season })
}

// Weight puts AniList's popularity on the scale of the catalogue: 2,000 is about .3, 20,000 .55,
// 200,000 .8 and 900,000 .96. Nothing is known of a show without any, so that is 0.
func Weight(popularity int) float32 {
	if popularity <= 0 {
		return 0
	}
	return float32(min(1, max(.05, .25*math.Log10(float64(popularity))-.53)))
}

// loose gives the words again, as a search wants them that forgives nothing: as they should have
// been written, then as they were, then the rarest alone.
func (k *work) loose(text string, all []ranked) []string {
	var out []string
	add := func(s string) {
		if s = strings.TrimSpace(s); len(s) > 1 && !slices.Contains(out, s) && len(out) < 4 {
			out = append(out, s)
		}
	}
	if len(all) > 0 && all[0].own && all[0].score() > .5 && !(k.latin && notLatin(all[0].seg.text[all[0].name])) {
		name := all[0].seg.text[all[0].name]
		var f folded
		f.mark = true
		f.fold(name)
		best, _ := k.try(&f, k.reads[0].use)
		add(pieces(name, &f, func(i int) bool {
			return slices.ContainsFunc(best.marks, func(m [2]int32) bool { return m[0] < f.ends[i] && m[1] > f.from(i) })
		}))
	}
	var f folded
	f.mark = true
	f.fold(text)
	rare, most := -1, float32(0)
	use := func(i int) bool {
		return i < len(k.toks) && !k.toks[i].asking && k.reads[len(k.reads)-1].use>>i&1 != 0
	}
	for i, t := range k.toks {
		if v := t.miss + .1*float32(len(t.flat)); use(i) && v > most && len(t.flat) > 2 && !little[t.word] && numOf(t.word).how == noNum {
			rare, most = i, v
		}
	}
	add(pieces(text, &f, use))
	if rare >= 0 {
		add(pieces(text, &f, func(i int) bool { return i == rare }))
	}
	return out
}

// pieces cuts the words that pass out of a text.
func pieces(text string, f *folded, pass func(int) bool) string {
	var b strings.Builder
	end := int32(-1)
	for i := range f.len() {
		if f.from(i) == f.ends[i] || !pass(i) {
			continue
		}
		from, to := f.at[f.from(i)], f.far[f.ends[i]-1]
		if end >= 0 && from != end {
			b.WriteByte(' ')
		}
		if from >= max(0, end) {
			b.WriteString(text[from:to])
		}
		end = to
	}
	return b.String()
}
