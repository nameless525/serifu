package server

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"serifu/internal/find"
	"serifu/internal/meta"
	"serifu/internal/model"
	"serifu/internal/text"
)

const (
	foundShows, foundKinds, foundPeople, foundEpisodes, foundLines = 12, 5, 5, 5, 6

	feedEvery = 300 * time.Millisecond

	good  = .6  // the score of something with one mistake in it
	exact = .95 // and of something with none
)

// How long an answer waits for AniList.
var findTimeout = 4 * time.Second

// ---- the index

// seeker is what search knows. It starts empty, so that opening Serifu takes no longer for it.
type seeker struct {
	once    sync.Once
	started atomic.Bool
	ready   chan struct{} // closed when idx can be asked
	idx     *find.Index
	full    bool        // the catalogue is in it
	lines   atomic.Bool // the subtitles have been read

	mu    sync.Mutex
	met   map[int]find.Doc // not in idx yet
	timer *time.Timer

	epMu  sync.Mutex
	eps   *find.Index   // titles of episodes. An ID is a place in epRef, from 1
	epRef []epRef       //
	epOf  map[int][]int // by show
}

type epRef struct {
	show    int
	n, name string
}

func (s *Server) startSearch() {
	s.seek.once.Do(func() { s.seek.started.Store(true); go s.loadSearch() })
}

// index waits for the index, which takes a moment the first time.
func (s *Server) index(ctx context.Context) (*find.Index, error) {
	s.startSearch()
	select {
	case <-s.seek.ready:
		return s.seek.idx, nil
	default:
	}
	select {
	case <-s.seek.ready:
		return s.seek.idx, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Server) loadSearch() {
	k := &s.seek
	var data []byte
	err := errors.New("there is none")
	if s.Titles != nil {
		data, err = s.Titles()
	}
	if err == nil {
		k.idx, err = find.Open(data)
	}
	if k.full = err == nil; !k.full {
		slog.Warn("search has no catalogue", "err", err)
		k.idx, _ = find.Open(nil)
	}
	var docs []find.Doc
	add := func(x model.Show) { docs = append(docs, k.doc(x)) }
	titles := s.Store.Titles()
	for _, t := range titles {
		add(t.Show)
	}
	sh, _, _ := s.Meta.PeekShelves()
	for _, x := range slices.Concat(sh.Season, sh.Trending, sh.Top, sh.Upcoming) {
		add(x)
	}
	week, _, _ := s.Meta.PeekWeek(monday(time.Now()))
	for _, a := range week {
		add(a.Show)
	}
	k.idx.Put(docs...)
	close(k.ready)

	docs = nil
	gone := s.Meta.EachCard(add)
	k.idx.Put(docs...)
	s.lost(gone)
	for _, t := range titles {
		if len(t.Eps) > 0 {
			s.meetEpisodes(t.Show.ID, s.Meta.ReadEpisodes(t.Show.ID))
		}
	}
	s.Subs.Load()
	k.lines.Store(true)
	// What search knows stays for good, and Go would let as much rubbish pile up beside it. Clearing up
	// sooner costs nothing that can be measured.
	debug.SetGCPercent(25)
	debug.FreeOSMemory() // reading all that took twice what is left of it
}

// doc is a show as the index wants it, with the kinds that the catalogue gave it.
func (k *seeker) doc(x model.Show, kinds ...string) find.Doc {
	d := find.Doc{ID: x.ID, Names: append([]string{x.Title.Main, x.Title.Romaji}, x.Names...), Format: x.Format, Year: x.Year, Season: x.Season,
		Eps: x.Episodes, Weight: find.Weight(x.Popularity), Kinds: kinds}
	if x.Title.Native != "" {
		d.Names = append(d.Names, x.Title.Native)
	}
	for _, g := range x.Genres {
		d.Kinds = append(d.Kinds, strings.ToLower(g))
	}
	if had, ok := k.idx.Doc(x.ID); ok {
		for _, g := range had.Kinds {
			if !contains(d.Kinds, g) {
				d.Kinds = append(d.Kinds, g)
			}
		}
		if x.Popularity == 0 {
			d.Weight = had.Weight
		}
		d.Format, d.Year, d.Season, d.Eps = cmp.Or(d.Format, had.Format), cmp.Or(d.Year, had.Year), cmp.Or(d.Season, had.Season), cmp.Or(d.Eps, had.Eps)
	}
	return d
}

func (s *Server) meet(shows []model.Show) {
	if s.seek.started.Load() { // otherwise loadSearch reads them
		s.feed(shows, nil)
	}
}

// meetStudios adds who made a show, which cards don't say.
func (s *Server) meetStudios(x model.Show, studios []string) {
	if !s.seek.started.Load() || len(studios) == 0 {
		return
	}
	kinds := make([]string, len(studios))
	for i, n := range studios {
		kinds[i] = "studio:" + strings.ToLower(n)
	}
	s.feed([]model.Show{x}, kinds)
}

// feed puts shows in the index, many at a time.
func (s *Server) feed(shows []model.Show, kinds []string) {
	k := &s.seek
	go func() {
		<-k.ready
		k.mu.Lock()
		defer k.mu.Unlock()
		if k.met == nil {
			k.met = map[int]find.Doc{}
		}
		for _, x := range shows {
			d := k.doc(x, kinds...)
			for _, g := range k.met[x.ID].Kinds {
				if !contains(d.Kinds, g) {
					d.Kinds = append(d.Kinds, g)
				}
			}
			k.met[x.ID] = d
		}
		if k.timer == nil {
			k.timer = time.AfterFunc(feedEvery, k.flush)
		}
	}()
}

func (k *seeker) flush() {
	k.mu.Lock()
	docs := make([]find.Doc, 0, len(k.met))
	for _, d := range k.met {
		docs = append(docs, d)
	}
	k.met, k.timer = nil, nil
	k.mu.Unlock()
	k.idx.Put(docs...)
}

// lost takes shows out that AniList doesn't have. What is in the library stays.
func (s *Server) lost(ids []int) {
	ids = slices.DeleteFunc(slices.Clone(ids), func(id int) bool { _, ok := s.Store.Title(id); return ok })
	if s.seek.started.Load() && len(ids) > 0 {
		<-s.seek.ready
		s.seek.idx.Drop(ids...)
	}
}

var plainEpRe = regexp.MustCompile(`(?i)^\W*(the )?(episode|ep|chapter|part|act|#)?\W*\d*\W*$`) // names nothing

func (s *Server) meetEpisodes(id int, eps []meta.EpInfo) {
	k := &s.seek
	if !k.started.Load() || len(eps) == 0 {
		return
	}
	k.epMu.Lock()
	defer k.epMu.Unlock()
	var refs []epRef
	for _, e := range eps {
		if name := strings.TrimSpace(e.Title); !plainEpRe.MatchString(name) {
			refs = append(refs, epRef{id, e.N, name})
		}
	}
	old := k.epOf[id]
	if slices.EqualFunc(old, refs, func(n int, r epRef) bool { return k.epRef[n-1] == r }) {
		return
	}
	if k.eps == nil {
		k.eps, _ = find.Open(nil)
		k.epOf = map[int][]int{}
	}
	k.eps.Drop(old...)
	k.epOf[id] = nil
	docs := make([]find.Doc, len(refs))
	for i, r := range refs {
		k.epRef = append(k.epRef, r)
		n := len(k.epRef)
		docs[i] = find.Doc{ID: n, Names: []string{r.name}}
		k.epOf[id] = append(k.epOf[id], n)
	}
	k.eps.Put(docs...)
}

// mine says how close a show is to the person.
func (s *Server) mine(id int) float32 {
	t, ok := s.Store.Title(id)
	if !ok {
		return 0
	}
	return map[string]float32{model.Watching: 1, model.Paused: .8, model.Planned: .8, model.Completed: .7, model.Dropped: .3}[t.Status]
}

// ---- cards

// shown is a show in an answer, from the nearest place that has it.
type shown struct {
	model.Show
	bare bool // only the catalogue knows it, so it has no picture
}

// look finds shows here. What it doesn't return, AniList doesn't have.
func (s *Server) look(idx *find.Index, ids []int) map[int]shown {
	out := make(map[int]shown, len(ids))
	var rest []int
	for _, id := range ids {
		if t, ok := s.Store.Title(id); ok && t.Show.Title.Main != "" {
			out[id] = shown{Show: t.Show}
		} else {
			rest = append(rest, id)
		}
	}
	known := s.Meta.PeekCards(rest)
	for id, x := range known.Shows {
		out[id] = shown{Show: x}
	}
	for _, id := range known.Lack {
		if d, ok := idx.Doc(id); ok && len(d.Names) > 0 {
			out[id] = shown{bareShow(d), true}
		}
	}
	return out
}

func bareShow(d find.Doc) model.Show {
	c := model.Card{ID: d.ID, Title: model.Title{Main: d.Names[0], Romaji: d.Names[0]}, Color: meta.Neutral, Format: d.Format, Year: d.Year, Season: d.Season, Episodes: d.Eps, Genres: []string{}}
	if len(d.Names) > 1 {
		c.Title.Romaji = d.Names[1]
	}
	han := ""
	for _, n := range d.Names {
		if strings.ContainsFunc(n, func(r rune) bool { return unicode.In(r, unicode.Hiragana, unicode.Katakana) }) {
			c.Title.Native = n
			break
		}
		if han == "" && strings.ContainsFunc(n, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			han = n
		}
	}
	c.Title.Native = cmp.Or(c.Title.Native, han)
	return model.Show{Card: c, Names: d.Names}
}

// nameOf is the title as the page shows it.
func (s *Server) nameOf(t model.Title) string {
	if s.Store.Settings().TitleLang == "romaji" && t.Romaji != "" {
		return t.Romaji
	}
	return cmp.Or(t.Main, t.Romaji, t.Native)
}

// ---- what words can mean

func newFound() *model.Found {
	return &model.Found{Order: []string{}, Shows: []model.FoundShow{}, Kinds: []model.FoundKind{}, People: []model.FoundPerson{}, Episodes: []model.FoundEpisode{}, Lines: []model.Quote{}}
}

func marks(m [][2]int) []model.Mark { return append([]model.Mark{}, m...) }

func (s *Server) getFind(w http.ResponseWriter, r *http.Request) error {
	q := strings.Join(strings.Fields(strings.ToValidUTF8(r.URL.Query().Get("q"), " ")), " ")
	if len(q) > 300 {
		return model.BadRequest("That search is too long.")
	}
	if q == "" { // somebody is about to type
		s.startSearch()
		return reply(w, newFound())
	}
	ctx, cancel := context.WithTimeout(r.Context(), findTimeout)
	defer cancel()
	idx, err := s.index(ctx)
	if err != nil {
		return err
	}
	return reply(w, s.meanings(ctx, idx, q, r.URL.Query().Get("more") == "1"))
}

func (s *Server) meanings(ctx context.Context, idx *find.Index, q string, more bool) *model.Found {
	out := newFound()
	letters := utf8.RuneCountInString(text.Norm(q))
	ranks := map[string]float32{}
	rank := func(group string, score float32) { ranks[group] = max(ranks[group], score) }

	if !strings.HasPrefix(q, `"`) { // a quote mark asks for lines and nothing else
		a := idx.Find(find.Ask{Text: q, Limit: foundShows, Mine: s.mine})
		all := a.Hits
		a.Hits = trim(a)
		if plain(a) {
			a.Hits = ofKind(idx, q, a, foundShows)
		}
		want := s.wanted(q, a)
		if more {
			s.Meta.Look(ctx, want)
		}
		out.More = !s.Meta.Unasked(want).None() // also after a look that failed, for the page to ask again
		fit := s.withAsked(q, a)
		s.putShows(idx, out, q, fit)
		best := find.Hit{}
		if len(out.Shows) > 0 {
			best = fit[0]
			rank("shows", best.Score)
		}
		for _, k := range a.Kinds {
			if len(out.Kinds) < foundKinds && k.Count > 0 && k.Score >= find.Fits {
				out.Kinds = append(out.Kinds, model.FoundKind{Label: k.Label, Query: kindQuery(k), Count: k.Count})
				rank("kinds", k.Score)
			}
		}
		for _, p := range s.people(q, best, sure(a)) {
			out.People = append(out.People, p.FoundPerson)
			switch {
			case best.Exact:
			case p.known && p.full:
				p.score = 1
			case !p.known && !strings.Contains(q, " "): // there is somebody called Demon, and Hero, and River
				p.score *= .85
			}
			rank("people", p.score)
		}
		if letters >= 4 {
			s.putEpisodes(idx, out, q, func(score float32) { rank("episodes", score-.05) })
		}
		s.putLines(out, q, letters, best, more, func(score float32) { rank("lines", score) })
		if len(out.Shows)+len(out.Kinds)+len(out.People)+len(out.Episodes)+len(out.Lines) == 0 && !out.More {
			s.putShows(idx, out, q, all[:min(len(all), 3)]) // better the closest there is than nothing
		}
	} else {
		s.putLines(out, q, letters, find.Hit{}, true, func(score float32) { rank("lines", score) })
	}

	for _, g := range []struct {
		name string
		n    int
	}{{"shows", len(out.Shows)}, {"kinds", len(out.Kinds)}, {"people", len(out.People)}, {"episodes", len(out.Episodes)}, {"lines", len(out.Lines)}} {
		if g.n > 0 {
			out.Order = append(out.Order, g.name)
		}
	}
	ranks["shows"] += .03 // they lead when in doubt
	slices.SortStableFunc(out.Order, func(a, b string) int { return cmp.Compare(ranks[b], ranks[a]) })
	return out
}

// sure says that a title was typed, and that the first hit is the one.
func sure(a find.Answer) bool {
	return len(a.Hits) > 0 && (a.Sure >= .9 || a.Hits[0].Exact && a.Sure >= .7)
}

// trim leaves out what hardly fits. The less it is clear what was meant, the fewer guesses there are.
func trim(a find.Answer) []find.Hit {
	if len(a.Hits) == 0 {
		return nil
	}
	best := a.Hits[0]
	n := len(a.Hits)
	switch {
	case sure(a) || best.Exact:
	case best.Score >= .9:
		n = min(n, 8)
	default:
		n = min(n, 5)
	}
	return slices.DeleteFunc(slices.Clone(a.Hits[:n]), func(h find.Hit) bool { return h.Score < max(find.Fits, best.Score*.6) })
}

// plain says that a kind of show was asked for: it was typed exactly, or fits better than any name.
func plain(a find.Answer) bool {
	return len(a.Kinds) > 0 && (a.Kinds[0].Score >= .99 || a.Kinds[0].Score >= .8 && (len(a.Hits) == 0 || a.Hits[0].Score < a.Kinds[0].Score))
}

func studio(k find.Kind) bool {
	return slices.ContainsFunc(k.Terms.Kinds, func(t string) bool { return strings.HasPrefix(t, "studio:") })
}

// ofKind are the best known shows of the kind that was asked for. Before them stand those with just that
// name, and well known ones whose name goes on from it: "dragon" may become Dragon Ball.
func ofKind(idx *find.Index, q string, a find.Answer, limit int) []find.Hit {
	k, typed := a.Kinds[0], text.Norm(q)
	hits := slices.DeleteFunc(slices.Clone(a.Hits), func(h find.Hit) bool {
		if h.Exact && h.Score >= k.Score-.02 {
			return false
		}
		d, _ := idx.Doc(h.ID)
		return studio(k) || d.Weight < .75 || !strings.HasPrefix(text.Norm(h.Name), typed)
	})
	hits = hits[:min(len(hits), 3)]
	for _, id := range idx.List(k.Terms) {
		if len(hits) >= limit {
			break
		}
		if !slices.ContainsFunc(hits[:min(len(hits), 3)], func(h find.Hit) bool { return h.ID == id }) {
			hits = append(hits, find.Hit{ID: id, Score: k.Score * .8}) // without a name: the words aren't in it
		}
	}
	return hits
}

// wanted is everything AniList could add to an answer, whether it was asked already or not.
func (s *Server) wanted(q string, a find.Answer) (w meta.Wanted) {
	for _, h := range a.Hits {
		if t, ok := s.Store.Title(h.ID); !ok || t.Show.Title.Main == "" {
			w.Cards = append(w.Cards, h.ID)
		}
	}
	if utf8.RuneCountInString(text.Norm(q)) < 2 || sure(a) {
		return w
	}
	if plain(a) {
		if studio(a.Kinds[0]) {
			w.Names = s.namesFor(q) // some studios are named after somebody
		}
		return w
	}
	if w.Names = s.namesFor(q); len(w.Names) > 0 || len(namesOf(q)) == 0 {
		w.Titles = s.titlesFor(q, a)
	}
	return w
}

// titlesOf are the ways to ask AniList for a title. It wants whole words, so while the last one is
// being typed the ones before it do better, and they stay the same.
func titlesOf(q string, a find.Answer) (out []string, last int) {
	i := strings.LastIndex(q, " ")
	last = utf8.RuneCountInString(q[i+1:])
	if i > 3 {
		out = append(out, q[:i])
	}
	for _, x := range append([]string{q}, a.Loose[:min(len(a.Loose), 1)]...) {
		if !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, x) }) {
			out = append(out, x)
		}
	}
	return out, last
}

// titlesFor is titlesOf, or nothing when that would hardly help.
func (s *Server) titlesFor(q string, a find.Answer) []string {
	titles, last := titlesOf(q, a)
	if _, asked := s.Meta.PeekTitles(titles[0]); asked && last < 4 && titles[0] != q {
		return nil
	}
	for _, h := range s.asked(q, titles, nil) {
		if h.Score >= .75 {
			return nil
		}
	}
	return titles
}

// asked is what AniList's search brought for these, without the shows in have, the best first.
func (s *Server) asked(q string, titles []string, have map[int]bool) []find.Hit {
	var ids []int
	for _, t := range titles {
		l, _ := s.Meta.PeekTitles(t)
		for _, id := range l {
			if !have[id] && !contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	var out []find.Hit
	for id, x := range s.Meta.PeekCards(ids).Shows {
		if score, name, m := find.Rate(q, x.AllNames()...); score >= find.Fits {
			out = append(out, find.Hit{ID: id, Name: name, Marks: m, Score: score, Exact: score >= exact})
		}
	}
	slices.SortFunc(out, func(a, b find.Hit) int { return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.ID, b.ID)) })
	return out
}

// withAsked puts what AniList's search found among the hits.
func (s *Server) withAsked(q string, a find.Answer) []find.Hit {
	hits := slices.Clone(a.Hits)
	have := map[int]bool{}
	for _, h := range hits {
		have[h.ID] = true
	}
	titles, _ := titlesOf(q, a)
	for _, h := range s.asked(q, titles, have) {
		if len(a.Hits) > 0 && h.Score < a.Hits[0].Score*.6 {
			break
		}
		at := slices.IndexFunc(hits, func(o find.Hit) bool { return o.Score < h.Score })
		if at < 0 {
			at = len(hits)
		}
		hits = slices.Insert(hits, at, h)
	}
	return hits
}

func hitIDs(hits []find.Hit) []int {
	out := make([]int, len(hits))
	for i, h := range hits {
		out[i] = h.ID
	}
	return out
}

func (s *Server) putShows(idx *find.Index, out *model.Found, q string, hits []find.Hit) {
	shows := s.look(idx, hitIDs(hits))
	for _, h := range hits {
		x, ok := shows[h.ID]
		if !ok {
			continue
		}
		f := model.FoundShow{Card: s.Store.Decorate(x.Card)}
		// The name that matched may differ from the one shown by a comma, or be in another language.
		name := s.nameOf(x.Title)
		if h.Name == "" {
			out.Shows = append(out.Shows, f)
			continue
		}
		if name == h.Name {
			f.Marks = h.Marks
		} else if own, _, m := find.Rate(q, name); own >= find.Fits {
			other, _, _ := find.Rate(q, h.Name)
			if own >= .7 || own >= other-.02 || strings.Contains(" "+text.Norm(name)+" ", " "+text.Norm(h.Name)+" ") {
				f.Marks = m
			}
		}
		if len(f.Marks) == 0 && name != h.Name && text.Norm(name) != text.Norm(h.Name) {
			f.Also = &model.FoundAlso{Name: h.Name, Marks: marks(h.Marks)}
		}
		if h.Ep != "" && s.hasEp(f.Card, x.bare, h.Ep) {
			f.Ep = h.Ep
		}
		out.Shows = append(out.Shows, f)
	}
}

func (s *Server) hasEp(c model.Card, bare bool, ep string) bool {
	if !model.ValidEp(ep) {
		return false
	}
	if h := s.Store.Has(c.ID); h != nil && (contains(h.Sub, ep) || contains(h.Dub, ep)) {
		return true
	}
	aired := c.Aired
	if bare || c.Status == "FINISHED" {
		aired = max(aired, c.Episodes)
	}
	n := model.EpNum(ep)
	return n >= 1 && n == math.Trunc(n) && n <= float64(aired)
}

// kindQuery is what goes after /browse?. A year or a season alone is a choice that page has anyway.
func kindQuery(k find.Kind) string {
	v, t := url.Values{}, k.Terms
	for _, x := range t.Kinds {
		v.Add("kind", x)
		if strings.HasPrefix(x, "studio:") { // with its capitals
			_, by, _ := strings.Cut(" "+strings.Replace(k.Label, "By ", "by ", 1), " by ")
			name, _, _ := strings.Cut(by, ", ")
			v.Set("name", cmp.Or(name, x[len("studio:"):]))
		}
	}
	set := func(key, val string) {
		if val != "" && val != "0" {
			v.Set(key, val)
		}
	}
	set("format", t.Format)
	set("season", t.Season)
	if t.YearFrom == t.YearTo {
		set("year", strconv.Itoa(t.YearFrom))
	} else {
		set("from", strconv.Itoa(t.YearFrom))
		set("to", strconv.Itoa(t.YearTo))
	}
	return v.Encode()
}

// ---- people

// noWords ask for somebody, or for what they made, and are in no name.
var noWords = map[string]bool{"by": true, "from": true, "the": true, "anime": true, "film": true, "films": true, "movie": true, "movies": true, "show": true,
	"shows": true, "series": true, "director": true, "directed": true, "writer": true, "written": true, "character": true, "voice": true, "actor": true, "actress": true, "seiyuu": true, "composer": true, "music": true}

// nameWords are the words of a query that can be of a name.
func nameWords(q string) []string {
	return slices.DeleteFunc(strings.Fields(text.Norm(q)), func(w string) bool { return noWords[w] })
}

// namesOf are the ways to ask AniList for a name. It wants whole words or their beginnings, and finds
// nothing for two at once. The first letters are the same for whoever goes on typing, and forgive
// what comes after them.
func namesOf(q string) []string {
	words := nameWords(q)
	if len(words) == 0 || len(words) > 3 || strings.ContainsFunc(q, unicode.IsDigit) {
		return nil
	}
	if strings.ContainsFunc(q, func(r rune) bool { return r >= 0x3000 }) {
		return []string{strings.Join(words, " ")}
	}
	words = slices.DeleteFunc(words, func(w string) bool { return utf8.RuneCountInString(w) < 3 })
	start := func(w string) string {
		if r := []rune(w); len(r) > 4 {
			return string(r[:4])
		}
		return w
	}
	var out []string
	add := func(l ...string) {
		for _, w := range l {
			if len(out) < 3 && !contains(out, w) {
				out = append(out, w)
			}
		}
	}
	switch len(words) {
	case 0:
	case 1:
		add(start(words[0]), words[0])
	default:
		first, last := words[0], words[len(words)-1]
		add(first, start(last), last, start(first))
	}
	return out
}

// namesFor is namesOf, or nothing when somebody who fits is here already.
func (s *Server) namesFor(q string) []string {
	names := namesOf(q)
	for _, p := range s.rated(q, names) {
		if p.full || p.score >= .75 {
			return nil
		}
	}
	return names
}

type ratedPerson struct {
	model.FoundPerson
	score, order float32
	full         bool // every word typed is one of the name
	known        bool // to many
}

// rated are the people AniList's search brought for these names, the best first.
func (s *Server) rated(q string, names []string) []ratedPerson {
	var all []meta.Person
	seen := map[int]bool{}
	for _, n := range names {
		people, _ := s.Meta.PeekPeople(n)
		for _, p := range people {
			key := p.ID
			if p.Character {
				key = -key
			}
			if !seen[key] {
				seen[key] = true
				all = append(all, p)
			}
		}
	}
	var out []ratedPerson
	words := nameWords(q)
	typed := strings.Join(words, " ")
	for _, p := range all {
		f := model.FoundPerson{ID: p.ID, Name: p.Name, Marks: []model.Mark{}, Role: "character", Show: p.Show}
		score, name, m := find.Rate(typed, p.Name, p.Native)
		if name == p.Name {
			f.Marks = marks(m)
		}
		if other, _, _ := find.Rate(typed, p.Names...); other >= exact && other*.9 > score {
			score, f.Marks = other*.9, []model.Mark{} // "Captain" is what somebody is called, and no name
		}
		own := append(strings.Fields(text.Norm(p.Name)), text.Norm(p.Native))
		full := !slices.ContainsFunc(words, func(w string) bool { return !contains(own, w) })
		if !full && family(p, words, all) {
			score, full = max(score, .9), true
			_, _, m = find.Rate(p.Name, p.Name)
			f.Marks = marks(m)
		}
		least := float32(good)
		if full {
			score = max(score, .75)
		} else if len(words) == 1 && !slices.ContainsFunc(own, func(w string) bool { return strings.HasPrefix(w, typed) }) {
			least = .7 // one word is easily like another
		}
		if score < least {
			continue
		}
		if !p.Character {
			f.Role, f.Does = "person", p.Does
			f.Query = url.Values{"person": {strconv.Itoa(p.ID)}, "name": {p.Name}}.Encode()
		}
		// A family name alone means the one everybody knows, not somebody in one episode who has no other.
		order := score
		if full {
			order = 1
		}
		out = append(out, ratedPerson{f, score, order + .08*float32(math.Log10(float64(max(p.Fans, 0))+1)), full, p.Fans >= 500})
	}
	if slices.ContainsFunc(out, func(p ratedPerson) bool { return p.full }) { // then the others only sound like it
		out = slices.DeleteFunc(out, func(p ratedPerson) bool { return !p.full })
	}
	slices.SortStableFunc(out, func(a, b ratedPerson) int { return cmp.Compare(b.order, a.order) })
	return out
}

// family knows somebody whom AniList lists without the family name that was typed as well, by somebody
// of that name in the same show.
func family(p meta.Person, typed []string, all []meta.Person) bool {
	own := strings.Fields(text.Norm(p.Name))
	if !p.Character || len(own) == 0 || slices.ContainsFunc(own, func(w string) bool { return !contains(typed, w) }) {
		return false
	}
	rest := slices.DeleteFunc(slices.Clone(typed), func(w string) bool { return contains(own, w) })
	return len(rest) == 1 && slices.ContainsFunc(all, func(o meta.Person) bool {
		return o.Character && o.ID != p.ID && o.Show.ID == p.Show.ID && contains(strings.Fields(text.Norm(o.Name)), rest[0])
	})
}

// people are those that fit well. best is the best show: whoever typed a title gets no list of
// characters with a similar name.
func (s *Server) people(q string, best find.Hit, sure bool) []ratedPerson {
	out := slices.DeleteFunc(s.rated(q, namesOf(q)), func(p ratedPerson) bool {
		return sure && p.score < exact || p.score < best.Score-.25
	})
	return out[:min(len(out), foundPeople)]
}

// ---- episodes and lines

func (s *Server) putEpisodes(idx *find.Index, out *model.Found, q string, rank func(float32)) {
	k := &s.seek
	k.epMu.Lock()
	eps, refs := k.eps, k.epRef // which only ever grows
	k.epMu.Unlock()
	if eps == nil {
		return
	}
	least := float32(.5)
	if !strings.Contains(q, " ") {
		least = exact // one word is in too many of them
	}
	hits := eps.Find(find.Ask{Text: q, Limit: 60}).Hits
	for i, h := range hits { // by how well they fit alone: no episode is better known than another
		hits[i].Score, _, hits[i].Marks = find.Rate(q, h.Name)
	}
	slices.SortStableFunc(hits, func(a, b find.Hit) int { return cmp.Compare(b.Score, a.Score) })
	all := !s.Store.Settings().HideSpoilers
	for _, h := range hits {
		if h.Score < least || h.ID > len(refs) || len(out.Episodes) == foundEpisodes {
			continue
		}
		r := refs[h.ID-1]
		t, ok := s.Store.Title(r.show)
		if !ok || !all && !s.finished(r.show, r.n) {
			continue
		}
		c := t.Show.Card
		out.Episodes = append(out.Episodes, model.FoundEpisode{ShowLink: model.ShowLink{ID: c.ID, Title: c.Title, Cover: c.CoverSmall, Color: c.Color}, Ep: r.n, Name: r.name, Marks: marks(h.Marks)})
		rank(h.Score)
	}
}

// putLines adds a few lines that were heard, each only once. A title shouldn't be drowned in lines that
// hold one of its words, so next to one they have to be plainly what was meant.
func (s *Server) putLines(out *model.Found, q string, letters int, best find.Hit, wait bool, rank func(float32)) {
	if letters < 3 && !strings.ContainsFunc(q, func(r rune) bool { return r >= 0x3000 }) {
		return
	}
	if !wait && !s.seek.lines.Load() {
		out.More = true
		return
	}
	least := float32(.5)
	switch { // a common word alone has .4, two of them .7, a short sentence .9
	case strings.HasPrefix(q, `"`):
		least = 0
	case best.Exact:
		least = .8
	}
	lines, scores := s.lines(q, 4*foundLines)
	seen := map[string]bool{}
	for i, x := range lines {
		if said := text.Norm(x.Line); scores[i] >= least && len(out.Lines) < foundLines && !seen[said] {
			seen[said] = true
			out.Lines = append(out.Lines, x)
			if scores[i] >= .8 {
				rank(scores[i] - .05)
			}
		}
	}
}
