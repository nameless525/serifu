package find

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Kind is something else than a title that the words can mean.
type Kind struct {
	Label string // "Romance, 2016", "By MAPPA"
	Terms Terms  // for List
	Count int
	Score float32
}

type Terms struct {
	Kinds            []string
	Format           string
	YearFrom, YearTo int
	Season           string
}

// kindBook knows the kinds by number, and by what people call them.
type kindBook struct {
	keys    []string
	ids     map[string]uint16
	phrases vocab // what people type, without spaces
	mean    [][]uint16
}

func newKindBook() *kindBook {
	b := &kindBook{ids: map[string]uint16{}}
	for _, s := range Sorts {
		b.id(s.Key)
	}
	return b
}

func (b *kindBook) clone() *kindBook {
	c := &kindBook{keys: slices.Clone(b.keys), ids: maps.Clone(b.ids), mean: slices.Clone(b.mean)}
	for _, p := range b.phrases.list {
		c.phrases.add([]byte(p))
	}
	return c
}

func (b *kindBook) has(k string) (uint16, bool) { n, ok := b.ids[kindKey(k)]; return n, ok }

// kindKey brings a studio's name down to one spelling.
func kindKey(k string) string {
	k = strings.ToLower(strings.TrimSpace(k))
	if s, ok := strings.CutPrefix(k, "studio:"); ok {
		s = strings.Join(Cut(s), " ")
		for {
			cut := s
			for _, tail := range []string{" inc", " co", " ltd", " llc", " k k", " corp"} {
				cut = strings.TrimSuffix(cut, tail)
			}
			if cut == s {
				break
			}
			s = cut
		}
		if t, ok := sameStudio[s]; ok {
			s = t
		}
		return "studio:" + s
	}
	return k
}

func (b *kindBook) id(k string) uint16 {
	k = kindKey(k)
	if n, ok := b.ids[k]; ok || len(b.keys) >= 65535 {
		return n
	}
	n := uint16(len(b.keys))
	b.keys = append(b.keys, k)
	b.ids[k] = n
	call := func(s string) {
		p := strings.Join(Cut(s), "")
		if p == "" {
			return
		}
		at := int(b.phrases.add([]byte(p)))
		for len(b.mean) <= at {
			b.mean = append(b.mean, nil)
		}
		if !slices.Contains(b.mean[at], n) {
			b.mean[at] = append(slices.Clone(b.mean[at]), n)
		}
	}
	if s, ok := strings.CutPrefix(k, "studio:"); ok {
		call(s)
		if t, ok := strings.CutPrefix(s, "studio "); ok && len(t) > 3 {
			call(t)
		}
		for _, tail := range []string{" animation", " entertainment", " pictures", " works", " films", " production"} {
			if t, ok := strings.CutSuffix(s, tail); ok && len(t) > 3 {
				call(t)
			}
		}
		return n
	}
	for _, s := range Sorts {
		if s.Key == k {
			call(s.Label)
			call(s.Key)
			for _, w := range s.Words {
				call(w)
			}
		}
	}
	return n
}

func (b *kindBook) label(n uint16) string {
	k := b.keys[n]
	if s, ok := strings.CutPrefix(k, "studio:"); ok {
		return "By " + StudioLabel(s)
	}
	for _, s := range Sorts {
		if s.Key == k {
			return s.Label
		}
	}
	return k
}

// The spellings of studios that aren't just their words with capitals.
var studioLabels = func() map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(`MAPPA|WIT Studio|ufotable|CloverWorks|TRIGGER|MADHOUSE|SHAFT|GAINAX|GONZO|feel.|WHITE FOX|P.A. Works|A-1 Pictures|J.C. Staff|Production I.G|TMS Entertainment|TNK|LIDENFILMS|8bit|Brain's Base|SILVER LINK.|GoHands|OLM|Ajia-do|AIC|AIC A.S.T.A.|AIC Build|Studio 4°C|DLE|TROYCA|SANZIGEN|Project No.9|EMT Squared|C2C|C-Station|OZ|NAZ|NUT|TYO Animations|Tezuka Productions|Xebec|ZEXCS|Zero-G|A.C.G.T.|Hal Film Maker|Shin-Ei Animation|Tatsunoko Production|CoMix Wave Films|asread.|Seven Arcs|SynergySP|BN Pictures|Kyoto Animation|Studio Ghibli|Toei Animation|Doga Kobo|David Production|Science SARU|Orange|Studio Bind|Kinema Citrus|Lerche|Satelight|Studio Deen|Sunrise|Bones|Pierrot|Passione|Polygon Pictures|Khara|CygamesPictures|LandQ Studios|Studio Kai|Studio Gokumi|Bandai Namco Pictures|Yumeta Company|BeSTACK|DR Movie|MSC|NHK|CG Year|ENGI|SILVER|Tear Studio|Geno Studio|Drive|Okuruto Noboru|Bibury Animation Studios|Nippon Animation|Imagin|Artland|Actas|Mushi Production|Eiken|Group TAC|Bee Train|Manglobe|Telecom Animation Film|Studio Comet|Hoods Entertainment|Studio Hibari|St. Signpost|B.CMAY Pictures|bilibili|WAO World|XFLAG|iDRAGONS Creative Studio|GEMBA|SOLA Digital Arts|LAN Studio|HMCH|UTA|KJJ Animation|CLAP|SHAFT`, "|") {
		m[kindKey("studio:"+l)] = l
	}
	return m
}()

// sameStudio is for names of one house, by their folded words.
var sameStudio = map[string]string{
	"8 bit": "8bit", "eightbit": "8bit", "eight bit": "8bit", "liden films": "lidenfilms", "ajiado": "ajia do", "j c staff": "jc staff", "studio pierrot": "pierrot", "studio bones": "bones", "bones film": "bones",
	"dogakobo": "doga kobo", "studio trigger": "trigger", "studio shaft": "shaft", "studio madhouse": "madhouse", "studio mappa": "mappa", "maho film": "maho film", "saru": "science saru",
	"tokyo movie shinsha": "tms entertainment", "tokyo movie": "tms entertainment", "anime international company": "aic", "anime international": "aic", "ghibli": "studio ghibli", "studio wit": "wit studio",
	"p a works": "pa works", "a 1 pictures": "a1 pictures", "production i g": "production ig", "studio orange": "orange", "studio lerche": "lerche",
}

// StudioLabel writes a studio's name as the studio does.
func StudioLabel(s string) string {
	if l, ok := studioLabels["studio:"+s]; ok {
		return l
	}
	w := strings.Fields(s)
	for i := range w {
		r := []rune(w[i])
		r[0] = unicode.ToUpper(r[0])
		w[i] = string(r)
	}
	return strings.Join(w, " ")
}

var formatWords = map[string]int{"movie": 2, "movies": 2, "film": 2, "films": 2, "ova": 3, "ovas": 3, "oav": 3, "ona": 4, "special": 5, "specials": 5, "tv": 1, "series": 1}

var formatLabels = []string{"", "Series", "Films", "OVAs", "ONAs", "Specials"}

var quarterWords = map[string]int{"winter": 1, "spring": 2, "summer": 3, "fall": 4, "autumn": 4}

// asking words are how people ask, not what for. They count when a title has them.
var asking = words("watch watching stream streaming online free anime animes full hd english eng sub subs subbed dub dubbed dubs subtitle subtitles episodes ep episode download legendado vostfr uncensored cartoon")

// soft words often only ask as well, but titles are full of them: a kind may have them beside it.
var soft = words("japanese jp version show shows called named where can that the one with about find search please me for want all new best top good like some by from studio studios set year years tv list cast name titled which has have need raw popular recommended recommend recommendation recommendations similar great latest upcoming trending famous underrated")

// vague words wish for something, and no title can be told from them.
var vague = words("best top good great new popular recommended recommend recommendation recommendations similar about with latest upcoming trending famous underrated sad old classic show shows list some to like the for me a")

var articles = words("a an the my")

// asked are the words somebody types after a kind.
var asked = []string{"anime", "shows", "series", "movies", "episodes", "online"}

// small words are never a kind on their own.
func small(w string) bool { return asking[w] || soft[w] || little[w] || vague[w] }

type term struct {
	kind     []uint16
	format   int
	from, to int
	quarter  int
	cost     float32
	years    bool
	guess    bool // it was not typed exactly
}

// kindsOf reads the words as kinds. It gives nothing back unless they all are, or only ask. titled
// means that a show fits the words well, and then they must be right as they are. The score is 1 for
// what was typed exactly, unless a show is as likely (rival).
func (v *view) kindsOf(k *work, titled, rival bool) []Kind {
	w := k.plain
	if len(w) == 0 || len(w) > 10 {
		return nil
	}
	var terms []term
	b := v.kinds
	hard, over := false, false // over: something is left that is no kind
	for i := 0; i < len(w); {
		last := i == len(w)-1
		n := numOf(w[i])
		if n.how == digits {
			switch {
			case i+1 < len(w) && w[i+1] == "s" && n.n%10 == 0 && (n.n < 100 || n.n >= 1910 && n.n < 2040):
				y := n.n
				if y < 30 {
					y += 2000
				} else if y < 100 {
					y += 1900
				}
				terms = append(terms, term{from: y, to: y + 9, years: true})
				i += 2
				hard = true
				continue
			case n.n >= 1917 && n.n < 2040:
				t := term{from: n.n, to: n.n, years: true}
				i++
				if i < len(w) {
					if m := numOf(w[i]); m.how == digits && m.n > n.n && m.n < 2040 {
						t.to = m.n
						i++
					}
				}
				terms = append(terms, t)
				hard = true
				continue
			}
		}
		if q := quarterWords[w[i]]; q > 0 && len(w) > 1 {
			terms = append(terms, term{quarter: q})
			i++
			continue
		}
		var best term
		bestN := 0
		for l := min(5, len(w)-i); l > 0 && bestN == 0; l-- {
			if !slices.ContainsFunc(w[i:i+l], func(s string) bool { return !small(s) }) {
				continue
			}
			p := strings.Join(w[i:i+l], "")
			if len(p) < 3 && !v.shortKind(w, i, l) {
				continue
			}
			end := i+l == len(w) && k.half
			k.close = b.phrases.near(k.close[:0], &k.finder, []byte(p), end, false)
			for _, c := range k.close {
				cost := c.cost
				word := b.phrases.list[c.word]
				if c.cost > 0 || c.used > 0 {
					// A guess has to be one word, and the only guess.
					if titled || l > 1 || len(p) < 4 || slices.ContainsFunc(terms, func(t term) bool { return t.guess }) {
						continue
					}
				}
				if c.used > 0 {
					if len(p) < 4 {
						continue
					}
					cost += .5 + .5*float32(len(word)-int(c.used))/float32(len(word))
				}
				if c.cost > 1.1 || len(p) < 6 && c.cost > 1 || len(p) < 5 && c.cost > .66 {
					continue
				}
				if bestN == 0 || cost < best.cost {
					best, bestN = term{kind: b.mean[c.word], cost: cost, guess: cost > 0}, l
				} else if cost == best.cost {
					best.kind = append(slices.Clone(best.kind), b.mean[c.word]...)
				}
			}
		}
		if bestN > 0 {
			terms = append(terms, best)
			i += bestN
			hard = true
			continue
		}
		if f := formatWords[w[i]]; f > 0 && !(f == 1 && w[i] == "tv" && len(w) == 1) {
			terms = append(terms, term{format: f})
			i++
			continue
		}
		if last && !titled && len(terms) == 0 && len(w[i]) > 4 {
			if t, ok := v.studioFrom(w[i]); ok {
				terms, hard = append(terms, t), true
				i++
				continue
			}
		}
		if !small(w[i]) {
			ask := len(w[i]) > 2 && slices.ContainsFunc(asked, func(a string) bool { return strings.HasPrefix(a, w[i]) })
			if !last || !k.half || len(w[i]) > 2 && !ask || len(terms) == 0 {
				return nil
			}
			over = true
		} else if !asking[w[i]] && !soft[w[i]] {
			// "princess mo" and "a silent" are on their way to a title.
			over = over || last && k.half && len(w[i]) < 3 || i == 0 && !last && articles[w[i]] && !small(w[1])
		}
		i++
	}
	if len(terms) == 0 || !hard && len(terms) < 2 {
		return nil
	}
	kinds := 0
	for _, t := range terms {
		if t.kind != nil {
			kinds++
		}
	}
	if titled && kinds > 1 { // Spy x Family is not about both
		return nil
	}
	// The first meaning of each word together, then the others one at a time.
	var out []Kind
	add := func(pick int) {
		var t Terms
		var labels []string
		var cost float32
		n, guess := 0, false
		tail, year := "", ""
		for _, m := range terms {
			cost += m.cost
			guess = guess || m.guess
			switch {
			case m.years:
				t.YearFrom, t.YearTo = m.from, m.to
				if year = strconv.Itoa(m.from); m.from != m.to {
					year += " to " + strconv.Itoa(m.to)
				}
			case m.quarter > 0:
				t.Season = quarters[m.quarter]
			case m.format > 0:
				t.Format = formats[m.format]
				tail = formatLabels[m.format]
			default:
				if pick > 0 && len(m.kind) <= pick {
					cost += .2
				}
				id := m.kind[min(pick, len(m.kind)-1)]
				if key := b.keys[id]; !slices.Contains(t.Kinds, key) {
					t.Kinds = append(t.Kinds, key)
					l := b.label(id)
					if len(labels) > 0 && strings.HasPrefix(l, "By ") {
						l = "by" + l[2:]
						labels[len(labels)-1] += " " + l
					} else {
						labels = append(labels, l)
					}
				}
			}
			n++
		}
		if t.Season != "" {
			s := t.Season[:1] + strings.ToLower(t.Season[1:])
			year = strings.TrimSpace(s + " " + year)
		}
		if tail != "" {
			if len(labels) > 0 && strings.HasPrefix(labels[0], "By ") {
				labels[0] = tail + " by" + labels[0][2:]
			} else {
				labels = append(labels, tail)
			}
		}
		if year != "" {
			labels = append(labels, year)
		}
		c := len(v.having(t))
		if c == 0 {
			return
		}
		score := .9 + .02*float32(min(n, 3)-1) - .3*cost - .04*float32(pick)
		if !guess && !rival {
			score = 1 - .04*float32(pick)
		}
		if over {
			score = min(score, .6) - .04*float32(pick)
		}
		out = append(out, Kind{Label: strings.Join(labels, ", "), Terms: t, Count: c, Score: max(.05, score)})
	}
	most := 1
	for _, t := range terms {
		most = max(most, len(t.kind))
	}
	for p := range min(most, 4) {
		add(p)
	}
	slices.SortStableFunc(out, func(a, b Kind) int { return cmp.Compare(b.Score, a.Score) })
	return out
}

// studioFrom finds a studio by the starts of its words: kyoani.
func (v *view) studioFrom(w string) (t term, ok bool) {
	for id, k := range v.kinds.keys {
		if s, ok := strings.CutPrefix(k, "studio:"); ok {
			if words := strings.Fields(s); len(words) > 1 && starts(w, words) {
				return term{kind: []uint16{uint16(id)}, cost: .15, guess: true}, true
			}
		}
	}
	return
}

// shortKind says whether one or two letters can be a kind: a studio only when nothing else was typed.
func (v *view) shortKind(w []string, at, l int) bool {
	id, ok := v.kinds.phrases.ids[strings.Join(w[at:at+l], "")]
	if !ok {
		return false
	}
	for _, n := range v.kinds.mean[id] {
		s, studio := strings.CutPrefix(v.kinds.keys[n], "studio:")
		if !studio || s == strings.Join(w[at:at+l], " ") && !slices.ContainsFunc(slices.Concat(w[:at], w[at+l:]), func(s string) bool { return !small(s) }) {
			return true
		}
	}
	return false
}

// List gives all of a kind. First come well known shows that are about it more than about other
// things, and of a series one part before the rest.
func (x *Index) List(t Terms) []int { return x.view.Load().list(t) }

// having finds the shows of a kind.
func (v *view) having(t Terms) (out []member) {
	var ks []uint16
	for _, k := range t.Kinds {
		n, ok := v.kinds.has(k)
		if !ok {
			return nil
		}
		ks = append(ks, n)
	}
	for i, s := range v.segs {
	next:
		for d := range s.shows {
			w := &s.shows[d]
			if t.Format != "" && formats[w.format] != t.Format && !(t.Format == "TV" && w.format == 7) || t.Season != "" && quarters[w.quarter] != t.Season ||
				t.YearFrom > 0 && int(w.year) < t.YearFrom || t.YearTo > 0 && (int(w.year) > t.YearTo || w.year == 0) {
				continue
			}
			for _, k := range ks {
				if !slices.Contains(w.kinds, k) {
					continue next
				}
			}
			if !v.hides(i, uint32(d)) {
				out = append(out, member{int32(i), int32(d)})
			}
		}
	}
	return
}

func (v *view) list(t Terms) []int {
	all := v.having(t)
	// The words that call the kinds, by which a name shows that it is about one.
	var call []map[string]bool
	for _, k := range t.Kinds {
		if strings.HasPrefix(kindKey(k), "studio:") {
			continue
		}
		m := map[string]bool{}
		for _, s := range Sorts {
			if s.Key == kindKey(k) {
				for _, w := range append([]string{s.Key, s.Label}, s.Words...) {
					if c := Cut(w); len(c) == 1 && len(c[0]) > 2 {
						m[c[0]] = true
					}
				}
			}
		}
		call = append(call, m)
	}
	type hit struct {
		w  *show
		at float32
	}
	near := v.company(t)
	// Of a wide kind people want what is well known, of a narrow one what is about it.
	fame := 1.15 + .25*min(1, float32(len(all))/3000)
	hits := make([]hit, len(all))
	first := map[int32]int{} // of each series
	for i, m := range all {
		s := v.segs[m.seg]
		w := &s.shows[m.doc]
		h := hit{w: w, at: fame * w.weight}
		if len(call) > 0 {
			n, sum, most := 0, float32(0), float32(0)
			for _, k := range w.kinds {
				if !strings.HasPrefix(v.kinds.keys[k], "studio:") {
					n++
					sum += near[k]
					most = max(most, near[k])
				}
			}
			h.at += .3*sum/float32(n+2) + .13*most - .2*float32(math.Log(float64(max(n, 5))/5))
			for _, c := range call {
				if s.calls(w, c) {
					h.at += .2 / float32(len(call))
				}
			}
		}
		if w.place == partOf {
			h.at -= .1
		}
		if !isLong(w) && w.format != 2 {
			h.at -= .1
		}
		hits[i] = h
		if j, ok := first[w.root]; !ok || before(w, hits[j].w) {
			first[w.root] = i
		}
	}
	for i := range hits {
		if first[hits[i].w.root] != i && hits[i].w.place != twin {
			hits[i].at -= .5
		}
	}
	slices.SortFunc(hits, func(a, b hit) int { return cmp.Or(cmp.Compare(b.at, a.at), cmp.Compare(a.w.id, b.w.id)) })
	out := make([]int, len(hits))
	for i, h := range hits {
		out[i] = int(h.w.id)
	}
	return out
}

// company says for each kind how much oftener than usual it comes along with those asked for, as a
// logarithm. A show that is about basketball is also about sports and clubs. One in which somebody
// plays it once is about romance.
func (v *view) company(t Terms) []float32 {
	out := make([]float32, len(v.kinds.keys))
	for _, key := range t.Kinds {
		id, ok := v.kinds.has(key)
		if !ok || strings.HasPrefix(v.kinds.keys[id], "studio:") {
			continue
		}
		with, all := make([]float32, len(out)), make([]float32, len(out))
		n, total := float32(0), float32(0)
		for i, s := range v.segs {
			for d := range s.shows {
				w := &s.shows[d]
				if len(w.kinds) < 3 || v.hides(i, uint32(d)) {
					continue
				}
				total++
				in := slices.Contains(w.kinds, id)
				if in {
					n++
				}
				for _, k := range w.kinds {
					all[k]++
					if in {
						with[k]++
					}
				}
			}
		}
		for k := range out {
			if k == int(id) || all[k] == 0 {
				continue
			}
			usual := all[k] / total
			lift := math.Log(float64((with[k] + 20*usual) / (n + 20) / usual))
			out[k] += float32(max(-1.5, min(2.5, lift)))
		}
	}
	return out
}

// before says which of two parts of a series stands for it.
func before(a, b *show) bool {
	if (a.place != partOf) != (b.place != partOf) {
		return a.place != partOf
	}
	if isLong(a) != isLong(b) {
		return isLong(a)
	}
	return a.year < b.year || a.year == b.year && a.quarter < b.quarter
}

// calls says whether one of the first names has one of the words.
func (s *seg) calls(w *show, words map[string]bool) bool {
	for n := w.first; n < w.first+min(w.names, 8); n++ {
		for _, t := range s.nameToks(n) {
			if words[s.words.list[t]] {
				return true
			}
		}
	}
	return false
}
