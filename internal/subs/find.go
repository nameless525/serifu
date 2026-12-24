package subs

import (
	"cmp"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"serifu/internal/model"
)

// Heard is an episode the person has watched: how far, and when.
type Heard struct {
	Key
	Pos float64
	All bool
	At  int64
}

// Hit is one found line. Line is its position in the track's cues. When what was looked for goes on in
// the next subtitles, it is the first of them.
type Hit struct {
	Key
	Line   int
	At     int64
	Cue    model.Cue
	Before string
	After  string       // "" when it hasn't been heard yet
	Marks  []model.Mark // which parts of Cue.T fit
	// Score is 0 to 1: how sure it is that this line was meant. It has two parts: how well the line fits
	// (1 when it has the words as typed, in a row), and how much was typed. One common word is about 0.3
	// at best, one rare word or two common ones 0.7, a short sentence more than 0.9.
	Score float32
	mode  model.Mode
}

// How well a line fits, for the kinds that need nothing forgiven. Everything else stays below.
const (
	fitWhole  = 1.0  // the words are the whole line
	fitPhrase = .97  // they are next to each other
	fitOrder  = .93  // they are all there, in the order typed. Up to .96 when they are close together
	fitSpread = .92  // next to each other, but over two or three subtitles
	fitOther  = .90  // the most that a line can get when something was forgiven
	halfTyped = .004 // what it costs when the last word goes on after what was typed
)

// ---- what is looked for

// form is a word that stands for some of the words asked for: those from lo up to hi.
type form struct {
	lo, hi uint8
	how    uint8
	q      float32 // how well, 1 for the word itself
}

const (
	other = iota // something has to be forgiven
	typed        // the word as it was typed
	half         // the last word, half typed
)

// plan is a query, ready to be held against lines. A word that is short for two asks for both.
type plan struct {
	ask    []string  // the words asked for
	weight []float32 // how much each of them counts
	total  float32
	info   float64  // how much all of it tells, in nats
	cjk    uint64   // which of them are single characters
	joined uint64   // which of those have another one right after them
	seq    []uint32 // the words as typed, when somebody has said all of them. The last may be half typed
	count  int      // how many words were typed
	need   float32  // how well a line has to fit
	needs  int      // and with how many words
	letter int      // how long the last one is, when it may be half typed
	class  []uint16 // by word: where its forms are
	forms  [][]form
	halves uint16 // the class of a word that the last one may become, and nothing else
}

const mostWords = 60 // that fit into a mask

func (p *plan) add(id uint32, f form) {
	c := p.class[id]
	if c == 0 || c == p.halves {
		var had []form
		if c != 0 {
			had = slices.Clone(p.forms[c])
		}
		p.forms = append(p.forms, had)
		c = uint16(len(p.forms) - 1)
		p.class[id] = c
	}
	for i := range p.forms[c] {
		if o := &p.forms[c][i]; o.lo == f.lo && o.hi == f.hi {
			if f.q > o.q {
				*o = f
			}
			return
		}
	}
	p.forms[c] = append(p.forms[c], f)
}

// plan reads a query. It is nil when there is nothing in it to look for. l.mu is held.
func (l *Library) plan(query string) *plan {
	buf, toks := split(query, nil, nil)
	if len(toks) == 0 {
		return nil
	}
	end, _ := utf8.DecodeLastRuneInString(query)
	open := unicode.IsLetter(end) || unicode.IsNumber(end)
	p := &plan{class: make([]uint16, len(l.names)), forms: make([][]form, 1, 64), count: len(toks)}
	known := true
	for i, t := range toks {
		word, last := string(buf[t.a:t.b]), open && i == len(toks)-1 && !t.cjk
		id, ok := l.words.ID(word)
		if known = known && (ok || last); known {
			p.seq = append(p.seq, id)
			if !ok {
				p.seq[i] = math.MaxUint32
			}
		}
		if last {
			p.letter = utf8.RuneCountInString(word)
		}
		parts := spoken(word)
		if parts == nil {
			parts = short[word]
		}
		if parts == nil && t.apos {
			parts = shortWithMark[word]
		}
		var near []uint32
		var cost []float32
		if !t.cjk && parts == nil {
			for _, n := range l.words.Near(word, last) {
				near, cost = append(near, n.Word), append(cost, n.Cost)
			}
			if !ok && (len(cost) == 0 || cost[0] > .3) {
				parts = l.apart(word)
			}
		}
		if parts == nil {
			parts = []string{word}
		}
		if len(p.ask)+len(parts) > mostWords {
			p.count, known = 0, false
			break
		}
		lo, hi := uint8(len(p.ask)), uint8(len(p.ask)+len(parts))
		if last {
			p.forms = append(p.forms, []form{{lo, hi, half, .93}})
			p.halves = uint16(len(p.forms) - 1)
			if parts[0] != word || len(parts) > 1 {
				for _, n := range l.words.Near(word, true) {
					near, cost = append(near, n.Word), append(cost, n.Cost)
				}
			}
			for _, n := range near {
				if strings.HasPrefix(l.names[n], word) && p.class[n] == 0 {
					p.class[n] = p.halves
				}
			}
		}
		if ok {
			p.add(id, form{lo, hi, typed, 1})
		}
		for k, n := range near {
			if strings.HasPrefix(l.names[n], word) && last || n == id && ok || len(parts) > 1 && cost[k] > .3 {
				continue
			}
			q := 1 - cost[k]
			if ok { // it is a word, so it is likely that this one was meant
				q *= .85
			}
			p.add(n, form{lo, hi, other, q})
		}
		for k, part := range parts {
			alt := strings.Split(part, "|")
			at := form{lo + uint8(k), lo + uint8(k) + 1, other, .97}
			for _, w := range alt {
				l.offer(p, w, at)
				at.q = .9
			}
			if !t.cjk {
				l.relatives(p, alt[0], at)
			}
			p.ask = append(p.ask, alt[0])
			w, tells := l.weigh(p, int(lo)+k, alt[0], len(parts) > 1)
			p.weight = append(p.weight, w)
			p.total += w
			p.info += tells
			if t.cjk {
				p.cjk |= 1 << (lo + uint8(k))
				if i+1 < len(toks) && toks[i+1].cjk && toks[i+1].from == t.to {
					p.joined |= 1 << lo
				}
			}
		}
	}
	if !known {
		p.seq = nil
	}
	l.together(p)
	p.need, p.needs = p.enough()
	return p
}

// offer adds a word if somebody has said it.
func (l *Library) offer(p *plan, w string, f form) {
	if id, ok := l.words.ID(w); ok {
		p.add(id, f)
	}
}

// relatives adds the words that differ only in form.
func (l *Library) relatives(p *plan, w string, at form) {
	for _, x := range endings(w) {
		at.q = .93
		l.offer(p, x, at)
	}
	for _, x := range kin[w] {
		at.q = .88
		l.offer(p, x, at)
	}
	for _, x := range alike[w] {
		at.q = .82
		l.offer(p, x, at)
	}
	if n, ok := written([]string{w}); ok {
		at.q = .97
		l.offer(p, n, at)
	}
}

// together adds words that stand for several of those asked for: don't, 25, everyday.
func (l *Library) together(p *plan) {
	for lo := range p.ask {
		for hi := lo + 2; hi <= min(lo+5, len(p.ask)); hi++ {
			if p.cjk>>lo&(1<<(hi-lo)-1) != 0 {
				break
			}
			ws := p.ask[lo:hi]
			f := form{uint8(lo), uint8(hi), other, .96}
			if n, ok := written(ws); ok {
				l.offer(p, n, f)
			}
			for _, s := range long[strings.Join(ws, " ")] {
				if f.q = .96; shortWithMark[s] != nil {
					f.q = .8
				}
				l.offer(p, s, f)
			}
			if one := strings.Join(ws, ""); hi-lo < 4 && len(one) > 4 {
				f.q = .94
				l.offer(p, one, f)
			}
		}
	}
}

// apart finds the two words that were typed as one.
func (l *Library) apart(w string) []string {
	if len(w) < 5 || !isLatin(w) {
		return nil
	}
	common := func(s string) float64 {
		id, ok := l.words.ID(s)
		if !ok || len(s) < 3 && (often[s] == 0 || len(w) < 7) {
			return 0
		}
		return float64(l.count[id]) + often[s]*1e5
	}
	var best float64
	var out []string
	for i := 1; i < len(w); i++ {
		if n := min(common(w[:i]), common(w[i:])); n > best {
			best, out = n, []string{w[:i], w[i:]}
		}
	}
	return out
}

// weigh says how much a word asked for counts, between 0.3 and 1, and how much it tells in nats. Rare
// words count more.
func (l *Library) weigh(p *plan, at int, word string, part bool) (weight float32, tells float64) {
	var said float64 // by the closest word there is, or by all that a half typed one can become
	var best float32
	if id, ok := l.words.ID(word); ok {
		said, best = float64(l.count[id]), 2
	}
	for id, c := range p.class {
		if c == 0 {
			continue
		}
		if c == p.halves {
			if int(p.forms[c][0].lo) == at {
				said, best = said+float64(l.count[id]), 2
			}
			continue
		}
		for _, f := range p.forms[c] {
			if int(f.lo) == at && int(f.hi) == at+1 && f.q >= best {
				if f.q > best {
					said = 0
				}
				said, best = said+float64(l.count[id]), f.q
			}
		}
	}
	if best == 0 { // nobody has ever said this, so no line can have it
		return .7, 0
	}
	const usual = 1e5 // how many words `often` speaks for
	tells = -math.Log((said + often[word]*usual + .5) / (float64(l.spoken) + usual))
	weight = float32(.3 + .7*min(max((tells-3)/6, 0), 1))
	if part {
		weight *= .7
	}
	return weight, tells
}

// ---- how a line fits

// event is a word of a line that stands for something asked for.
type event struct {
	at     int // in block.toks
	lo, hi uint8
	how    uint8
	gain   float32
}

func (e *event) mask() uint64 { return (1<<e.hi - 1) &^ (1<<e.lo - 1) }

// use is a word of the line that fits. letters is how many of its letters, 0 for all.
type use struct{ at, letters int }

type scratch struct {
	events [96]event
	sum    [96]float32
	prev   [96]int
	used   [96]bool
}

// events lists what fits between two places of an episode.
func (p *plan) events(s *scratch, toks []uint32, from, to int) []event {
	ev := s.events[:0]
	for at := from; at < to; at++ {
		c := p.class[toks[at]]
		if c == 0 {
			continue
		}
		for _, f := range p.forms[c] {
			if len(ev) == cap(ev) {
				return ev
			}
			var gain float32
			for i := f.lo; i < f.hi; i++ {
				gain += p.weight[i] * f.q
			}
			ev = append(ev, event{at, f.lo, f.hi, f.how, gain})
		}
	}
	if p.joined == 0 {
		return ev
	}
	// A single character says nothing. It counts when a neighbour from the query is its neighbour here too.
	next := func(a, b *event) bool { return a.at+1 == b.at && a.lo+1 == b.lo && p.joined>>a.lo&1 != 0 }
	keep := s.events[:0]
	for i := range ev {
		e := ev[i]
		ok := p.cjk>>e.lo&1 == 0 || p.joined>>e.lo&1 == 0 && (e.lo == 0 || p.joined>>(e.lo-1)&1 == 0)
		for j := i + 1; !ok && j < len(ev) && ev[j].at <= e.at+1; j++ {
			ok = next(&e, &ev[j])
		}
		for j := len(keep) - 1; !ok && j >= 0 && keep[j].at >= e.at-1; j-- {
			ok = next(&keep[j], &e)
		}
		if ok {
			keep = append(keep, e)
		}
	}
	return keep
}

// fit measures how well the words between two places are what was asked for, from 0 to 1: how much of it
// is there, in which order, and how close together. breaks are where the next subtitles begin.
func (p *plan) fit(s *scratch, toks []uint32, from, to int, breaks []int, uses *[]use) (fit float32, tells int, first, last int, ends [2]float32) {
	ev := p.events(s, toks, from, to)
	if len(ev) == 0 {
		return
	}
	mean := p.total / float32(len(p.weight))
	top := 0
	for i := range ev {
		e := &ev[i]
		s.sum[i], s.prev[i] = e.gain, -1
		for j := i - 1; j >= 0; j-- {
			d := &ev[j]
			if d.at >= e.at || d.hi > e.lo {
				continue
			}
			more := float32((e.at - d.at - 1) - int(e.lo-d.hi)) // words in between that nobody asked for
			lost := mean * min(.5, .07*max(more, 0))
			for _, b := range breaks {
				if d.at < b && b <= e.at {
					lost += .1 * mean
				}
			}
			if x := s.sum[j] + e.gain - lost; x > s.sum[i] {
				s.sum[i], s.prev[i] = x, j
			}
		}
		if s.sum[i] > s.sum[top] {
			top = i
		}
	}
	got, sum := uint64(0), s.sum[top]
	first, last = ev[top].at, ev[top].at
	used := s.used[:len(ev)]
	clear(used)
	take := func(i int) {
		e := &ev[i]
		for j := range ev { // a word said once stands for a word asked for once
			used[j] = used[j] || ev[j].at == e.at
		}
		got |= e.mask()
		tells++
		if breaks != nil {
			if e.at < breaks[0] {
				ends[0] += e.gain / p.total
			} else if e.at >= breaks[len(breaks)-1] {
				ends[1] += e.gain / p.total
			}
		}
		if uses != nil {
			u := use{at: e.at}
			if e.how == half {
				u.letters = p.letter
			}
			*uses = append(*uses, u)
		}
	}
	for i := top; i >= 0; i = s.prev[i] {
		take(i)
		first = ev[i].at
	}
	// What is there, but somewhere else.
	for all := uint64(1)<<len(p.weight) - 1; got != all; {
		best := -1
		for i := range ev {
			if !used[i] && ev[i].mask()&got == 0 && (best < 0 || ev[i].gain > ev[best].gain) {
				best = i
			}
		}
		if best < 0 {
			break
		}
		sum += ev[best].gain * .8
		take(best)
	}
	return min(sum/p.total, 1), tells, first, last, ends
}

// exact finds the words as they were typed, in a row.
func (p *plan) exact(toks []uint32, from, to int) (at int, whole, ok bool) {
	n := len(p.seq)
	for at = from; n > 0 && at+n <= to; at++ {
		i := 0
		for i < n && (toks[at+i] == p.seq[i] || i == n-1 && p.isHalf(toks[at+i])) {
			i++
		}
		if i == n {
			return at, toks[at+n-1] == p.seq[n-1], true
		}
	}
	return 0, false, false
}

func (p *plan) isHalf(id uint32) bool {
	c := p.class[id]
	if p.halves == 0 || c == 0 {
		return false
	}
	return c == p.halves || slices.ContainsFunc(p.forms[c], func(f form) bool { return f.how == half })
}

// enough is how well a line has to fit to be worth showing, and with how many words. The more words of a
// long query are there, the more of the others may be wrong.
func (p *plan) enough() (fit float32, words int) {
	switch n := len(p.weight); {
	case n == 1:
		return .78, 1
	case p.cjk != 0 && n < 4 || n < 3:
		return .66, 1
	case n == 3:
		return .7, 2
	case n < 6:
		return .6, 2
	default:
		return .5, 4
	}
}

// ---- looking

// found is a hit before its text is read. ep is its place among the episodes, newest first.
type found struct {
	fit      float32
	ep, line int
	lines    int // how many subtitles it goes over
}

func better(a, b found) int {
	return cmp.Or(cmp.Compare(b.fit, a.fit), cmp.Compare(a.ep, b.ep), cmp.Compare(a.line, b.line))
}

// best keeps the best few, in order.
type best struct {
	list []found
	most int
	all  *atomic.Uint32 // the highest worst of all processors, as bits. Nothing below it can be among the best
}

// worst is what a hit has to beat. Of two that fit equally well the newer one counts, and that is the one
// that came first.
func (b *best) worst() float32 {
	if len(b.list) < b.most {
		return 0
	}
	return b.list[len(b.list)-1].fit
}

func (b *best) add(f found) {
	i, _ := slices.BinarySearchFunc(b.list, f, better)
	if i == b.most {
		return
	}
	if len(b.list) == b.most {
		b.list = b.list[:b.most-1]
	}
	b.list = slices.Insert(b.list, i, f)
	for w := b.worst(); w > 0; {
		old := b.all.Load()
		if math.Float32frombits(old) >= w || b.all.CompareAndSwap(old, math.Float32bits(w)) {
			break
		}
	}
}

// beats says whether something that fits so well can be among the best.
func (b *best) beats(fit float32) bool {
	return fit > b.worst() && fit >= math.Float32frombits(b.all.Load())
}

// Find searches the lines heard so far, the best first and the newest first among equals. Lines that hold
// the words as typed come before all others.
func (l *Library) Find(query string, heard []Heard, limit int) []Hit {
	if limit <= 0 || strings.TrimSpace(query) == "" {
		return nil
	}
	heard = slices.Clone(heard)
	slices.SortFunc(heard, func(a, b Heard) int {
		return cmp.Or(cmp.Compare(b.At, a.At), cmp.Compare(a.ID, b.ID), cmp.Compare(model.EpNum(a.Ep), model.EpNum(b.Ep)))
	})
	l.mu.RLock()
	p := l.plan(query)
	if p == nil {
		l.mu.RUnlock()
		return nil
	}
	all := l.search(p, heard, limit*2+8)
	blocks := make([]*block, len(all))
	for i, f := range all {
		blocks[i] = l.blocks[heard[f.ep].Key]
	}
	l.mu.RUnlock()
	strength := float32(1 - math.Exp(-p.info/9))
	var out []Hit
	tracks := map[Key]model.CueTrack{}
	for i, f := range all {
		if len(out) == limit || f.fit < all[0].fit*.75 {
			break
		}
		h, b := heard[f.ep], blocks[i]
		// A sentence over two subtitles is found once, not again for each half.
		if slices.ContainsFunc(all[:i], func(o found) bool {
			return o.ep == f.ep && o.lines+f.lines > 2 && o.line < f.line+f.lines && f.line < o.line+o.lines
		}) {
			continue
		}
		t, ok := tracks[h.Key]
		if !ok {
			t, _ = l.Track(h.Key, b.mode)
			tracks[h.Key] = t
		}
		x := Hit{Key: h.Key, Line: f.line, At: h.At, Score: f.fit * strength, mode: b.mode}
		if x.fill(t.Cues, b.reached(h)) {
			x.Marks = p.marks(b, f, x.Cue.T)
			out = append(out, x)
		}
	}
	return out
}

// search goes through all episodes, on several processors when there are many.
func (l *Library) search(p *plan, heard []Heard, most int) []found {
	const chunk = 8
	var next atomic.Int64
	var worst atomic.Uint32
	workers := min(runtime.GOMAXPROCS(0), 8, len(heard)/64+1)
	lists := make([]best, workers)
	work := func(b *best) {
		b.most, b.all = most, &worst
		s := new(scratch)
		for {
			from := int(next.Add(chunk)) - chunk
			if from >= len(heard) {
				return
			}
			for ep := from; ep < min(from+chunk, len(heard)); ep++ {
				if x := l.blocks[heard[ep].Key]; x != nil {
					p.scan(s, x, x.reached(heard[ep]), ep, b)
				}
			}
		}
	}
	var wg sync.WaitGroup
	for i := 1; i < workers; i++ {
		wg.Go(func() { work(&lists[i]) })
	}
	work(&lists[0])
	wg.Wait()
	var all []found
	for _, b := range lists {
		all = append(all, b.list...)
	}
	slices.SortFunc(all, better)
	return all[:min(len(all), most)]
}

// side is what one subtitle has of the words asked for.
type side struct {
	sum float32
	got uint64
	fit float32 // on its own
}

// scan looks at the first `lines` subtitles of an episode and at nothing after them.
func (p *plan) scan(s *scratch, b *block, lines, ep int, out *best) {
	every := uint64(1)<<len(p.weight) - 1
	var had [mostWords]float32
	var one, two side // the subtitles before this one
	for n := range lines {
		from, to := int(b.starts[n]), b.end(n)
		var now side
		plain := uint64(0)
		for _, id := range b.toks[from:to] {
			c := p.class[id]
			if c == 0 {
				continue
			}
			for _, f := range p.forms[c] {
				for i := f.lo; i < f.hi; i++ {
					g, bit := p.weight[i]*f.q, uint64(1)<<i
					if now.got&bit == 0 {
						now.got |= bit
						had[i] = 0
					}
					if g > had[i] {
						now.sum += g - had[i]
						had[i] = g
					}
					if f.how != other {
						plain |= bit
					}
				}
			}
		}
		fit := float32(0)
		if now.got != 0 {
			if most := p.most(now, plain, every, to-from); most >= p.need*fitOther && out.beats(most) {
				if fit = p.line(s, b, from, to, plain == every); fit > 0 {
					out.add(found{fit, ep, n, 1})
				}
			}
			// The words may go on from the subtitles before. Both have to add something.
			if len(p.weight) >= 4 {
				for k, before := range [2]side{one, {sum: one.sum + two.sum, got: one.got | two.got}} {
					if n <= k || k == 1 && two.got == 0 || before.got&^now.got == 0 || now.got&^before.got == 0 || b.secs[n]-b.secs[n-k-1] > 20 {
						continue
					}
					if most := min((before.sum+now.sum)/p.total, 1); most < p.need+.1 || most*fitSpread <= fit || !out.beats(most*fitSpread) {
						continue
					}
					// Most likely a little word that happens to be there too, when that is all it adds.
					if x, less := p.spread(s, b, n-k-1, n); x > max(fit, one.fit, two.fit)+.04+max(.2-less, 0) {
						out.add(found{x, ep, n - k - 1, k + 2})
					}
				}
			}
		}
		now.fit = fit
		one, two = now, one
	}
}

// most is what a line can get at best, by what it has.
func (p *plan) most(has side, plain, every uint64, words int) float32 {
	switch {
	case plain != every || p.seq == nil:
		return min(has.sum/p.total, 1) * fitOther
	case words == p.count:
		return fitWhole
	}
	return fitPhrase
}

// round makes steps, so that among lines which fit about equally well the newest is first.
func round(x float32) float32 { return float32(math.Round(float64(x)*50)) / 50 }

func (p *plan) line(s *scratch, b *block, from, to int, plain bool) float32 {
	if plain && p.seq != nil {
		if _, full, ok := p.exact(b.toks, from, to); ok {
			fit := float32(fitPhrase)
			if to-from == p.count {
				fit = fitWhole
			}
			if !full {
				fit -= halfTyped
			}
			return fit
		}
	}
	fit, words, first, last, _ := p.fit(s, b.toks, from, to, nil, nil)
	if fit < p.need || words < p.needs {
		return 0
	}
	if plain && p.inOrder(s, b.toks, from, to) {
		return fitOrder + .03*round(float32(p.count)/float32(max(last-first+1, p.count)))
	}
	// Among equals, the line with less besides.
	return round(fit*(.95+.05*float32(words)/float32(to-from))) * fitOther
}

// inOrder says whether every word is there as it was typed, one after the other.
func (p *plan) inOrder(s *scratch, toks []uint32, from, to int) bool {
	next := uint8(0)
	for at := from; at < to && int(next) < len(p.weight); at++ {
		for _, f := range p.forms[p.class[toks[at]]] {
			if f.lo == next && f.how != other {
				next = f.hi
				break
			}
		}
	}
	return int(next) == len(p.weight)
}

// spread measures a sentence that goes over the subtitles from one to another.
// less is what the subtitle has that adds the least.
func (p *plan) spread(s *scratch, b *block, one, other int) (fit, less float32) {
	from, to := int(b.starts[one]), b.end(other)
	var breaks []int
	for n := one + 1; n <= other; n++ {
		breaks = append(breaks, int(b.starts[n]))
	}
	begins, ends := breaks[0], breaks[len(breaks)-1]
	if at, _, ok := p.exact(b.toks, from, to); ok && at < begins && at+p.count > ends {
		return fitSpread, 1
	}
	fit, words, _, _, parts := p.fit(s, b.toks, from, to, breaks, nil)
	less = min(parts[0], parts[1])
	if less < .07 || fit < p.need+.1 || words < p.needs {
		return 0, less
	}
	return round(fit*.95) * fitOther, less
}

// marks finds the parts of the shown line that fit.
func (p *plan) marks(b *block, f found, line string) []model.Mark {
	from, to := int(b.starts[f.line]), b.end(f.line+f.lines-1)
	var uses []use
	if at, _, ok := p.exact(b.toks, from, to); ok {
		for i := range p.count {
			u := use{at: at + i}
			if i == p.count-1 && b.toks[u.at] != p.seq[i] {
				u.letters = p.letter
			}
			uses = append(uses, u)
		}
	} else {
		var breaks []int
		for n := f.line + 1; n < f.line+f.lines; n++ {
			breaks = append(breaks, int(b.starts[n]))
		}
		p.fit(new(scratch), b.toks, from, to, breaks, &uses)
		slices.SortFunc(uses, func(a, b use) int { return cmp.Compare(a.at, b.at) })
	}
	_, toks := split(line, nil, nil)
	out := []model.Mark{}
	before := -2
	for _, u := range uses {
		i := u.at - from
		if i >= len(toks) || i == before {
			continue
		}
		m := model.Mark{toks[i].from, toks[i].to}
		if u.letters > 0 {
			m[1] = beginning(line, toks[i], u.letters)
		}
		if i == before+1 { // words next to each other are one mark
			out[len(out)-1][1] = m[1]
		} else {
			out = append(out, m)
		}
		before = i
	}
	return out
}

// beginning finds where in the shown line the first letters of a word end.
func beginning(line string, t tok, letters int) int {
	at := 0
	for i, r := range line {
		wide := 1
		if r > 0xffff {
			wide = 2
		}
		if at >= t.from {
			_, part := split(line[:i+utf8.RuneLen(r)], nil, nil)
			if x := part[len(part)-1]; x.from == t.from && x.to >= t.from {
				buf, _ := split(line[:i+utf8.RuneLen(r)], nil, nil)
				if utf8.RuneCount(buf[x.a:x.b]) >= letters {
					return x.to
				}
			}
		}
		at += wide
	}
	return t.to
}
