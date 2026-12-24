package server

import (
	"cmp"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"serifu/internal/find"
	"serifu/internal/meta"
	"serifu/internal/model"
	"serifu/internal/store"
	"serifu/internal/subs"
)

const maxResumes = 20

func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func monday(t time.Time) int64 {
	return midnight(t).AddDate(0, 0, -(int(t.Weekday())+6)%7).Unix()
}

// ---- home

// cachedHome builds the home page from what is already here. It returns nil when there is nothing
// worth showing yet.
func (s *Server) cachedHome() *model.Home {
	h := &model.Home{Resume: s.resumes(maxResumes), Today: []model.Airing{}, Shelves: []model.Shelf{}, At: time.Now().Unix()}
	now := time.Now()
	if week, _, ok := s.Meta.PeekWeek(monday(now)); ok {
		from := midnight(now)
		until := from.AddDate(0, 0, 1).Unix()
		for _, a := range week {
			if a.At < from.Unix() || a.At >= until {
				continue
			}
			c := s.Store.Decorate(a.Show.Card)
			if a.Show.Popularity >= 500 || c.Entry != nil {
				h.Today = append(h.Today, model.Airing{Card: c, Ep: a.Ep, At: a.At})
			}
		}
	}
	if sh, at, ok := s.Meta.PeekShelves(); ok {
		h.At = at.Unix()
		season, year := meta.SeasonOf(now)
		next, nextYear := meta.SeasonOf(now.AddDate(0, 3, 1-now.Day()))
		inSeason := func(n string, y int) string { return "sort=popular&season=" + n + "&year=" + strconv.Itoa(y) }
		h.Shelves = []model.Shelf{
			{ID: "season", Title: "Popular this season", Items: cards(s.Store, sh.Season), Query: inSeason(season, year)},
			{ID: "trending", Title: "Trending", Items: cards(s.Store, sh.Trending), Query: "sort=trending"},
			{ID: "top", Title: "Best rated", Items: cards(s.Store, sh.Top), Query: "sort=score"},
			{ID: "upcoming", Title: "Coming next season", Items: cards(s.Store, sh.Upcoming), Query: inSeason(next, nextYear)},
		}
		h.Shelves = slices.DeleteFunc(h.Shelves, func(x model.Shelf) bool { return len(x.Items) == 0 })
	}
	if len(h.Resume)+len(h.Shelves)+len(h.Today) == 0 {
		return nil
	}
	return h
}

// loadHome asks for newer home data without waiting. Fresh data arrives as a `home` event.
func (s *Server) loadHome() {
	if !s.loading.TryLock() {
		return
	}
	go func() {
		defer s.loading.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, _, had := s.Meta.PeekShelves()
		_, err := s.Meta.Shelves(ctx)
		_, _, hadWeek := s.Meta.PeekWeek(monday(time.Now()))
		_, werr := s.Meta.Week(ctx, monday(time.Now()))
		if err == nil && !had || werr == nil && !hadWeek {
			s.homeChanged()
		}
	}()
}

func (s *Server) getHome(w http.ResponseWriter, r *http.Request) error {
	week := make(chan struct{})
	go func() { s.Meta.Week(r.Context(), monday(time.Now())); close(week) }()
	_, err := s.Meta.Shelves(r.Context())
	<-week
	if h := s.cachedHome(); h != nil {
		return reply(w, h)
	}
	if err != nil {
		return err
	}
	return reply(w, model.Home{Resume: []model.Resume{}, Today: []model.Airing{}, Shelves: []model.Shelf{}, At: time.Now().Unix()})
}

// ---- resume

func (s *Server) resumes(limit int) []model.Resume {
	out := []model.Resume{}
	for _, t := range s.Store.Titles() {
		if t.Status != model.Watching {
			continue
		}
		if r := s.resume(t); r != nil {
			out = append(out, *r)
		}
	}
	slices.SortStableFunc(out, func(a, b model.Resume) int { return int(b.At - a.At) })
	return out[:min(len(out), limit)]
}

// resume works out where a title would pick up, or nil when there is nothing to pick up.
func (s *Server) resume(t *store.Title) *model.Resume {
	id := t.Show.ID
	c := s.Store.Decorate(t.Show.Card)
	var last string
	for n, e := range t.Eps {
		if last == "" || e.At > t.Eps[last].At || e.At == t.Eps[last].At && model.EpNum(n) > model.EpNum(last) {
			last = n
		}
	}
	mode := s.Store.Settings().Mode
	r := &model.Resume{Card: c, Mode: mode, At: t.UpdatedAt}
	if e := t.Eps[last]; e != nil {
		r.At = e.At
		if e.Mode.Valid() {
			r.Mode = e.Mode
		}
		if e.Pos > 10 && !store.Finished(e.Pos, e.Dur, s.skips(t.Show, last)) {
			k := subs.Key{ID: id, Ep: last}
			r.Kind, r.Ep, r.Pos, r.Dur, r.Line = "paused", last, e.Pos, e.Dur, e.Line
			if r.Line == "" {
				r.Line = s.Subs.LineAt(k, e.Pos)
			}
			r.NextEp = store.NextEp(c, s.listed(id, r.Mode), last)
		}
	}
	if r.Kind == "" {
		next := c.Entry.NextEp
		if t.Last == "" {
			next = store.NextEp(c, s.listed(id, r.Mode), "0")
		}
		if next == "" || t.Last == "" && len(t.Eps) == 0 {
			return nil
		}
		r.Kind, r.Ep = "next", next
		r.NextEp = store.NextEp(c, s.listed(id, r.Mode), next)
	}
	r.Ribbon = s.Subs.Ribbon(subs.Key{ID: id, Ep: r.Ep})
	r.Still, r.StillKind = c.Cover, "cover"
	if t.Show.Banner != "" {
		r.Still, r.StillKind = t.Show.Banner, "banner"
	}
	ep := info(s.Meta.PeekEpisodes(id), r.Ep)
	r.EpTitle = ep.Title
	if ep.Still != "" && !s.Store.Settings().HideSpoilers { // not finished, and it can show any moment of it
		r.Still, r.StillKind = ep.Still, "episode"
	}
	if f := s.frame(id, r.Ep); f != "" {
		r.Still, r.StillKind = f, "frame"
	}
	return r
}

func (s *Server) listed(id int, mode model.Mode) []string {
	h := s.Store.Has(id)
	switch {
	case h == nil:
		return nil
	case mode == model.Dub && len(h.Dub) > 0:
		return h.Dub
	}
	return h.Sub
}

// skips returns openings and endings already known, without asking anyone.
func (s *Server) skips(show model.Show, ep string) []model.Skip {
	if s.Skips != nil {
		if k, ok := s.Skips(show.ID, ep); ok {
			return k
		}
	}
	return s.Meta.PeekSkips(show.MalID, ep)
}

func (s *Server) stillPath(id int, ep string) string {
	return filepath.Join(s.Store.Dir(), "stills", strconv.Itoa(id)+"-"+ep+".jpg")
}

// frame is the address of a captured frame. The time in it changes with the picture.
func (s *Server) frame(id int, ep string) string {
	i, err := os.Stat(s.stillPath(id, ep))
	if err != nil {
		return ""
	}
	return "/stills/" + strconv.Itoa(id) + "-" + ep + ".jpg?v=" + strconv.FormatInt(i.ModTime().UnixMilli(), 36)
}

// ---- titles

func (s *Server) getMedia(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	infos := make(chan []meta.EpInfo, 1)
	go func() {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		e, _ := s.Meta.Episodes(ctx, id, s.infoAge(id))
		infos <- e
	}()
	d, err := s.Meta.Detail(r.Context(), id)
	if err != nil {
		var show model.Show
		if t, ok := s.Store.Title(id); ok {
			show = t.Show
		} else if show, _, ok = s.Downloads.Show(id); !ok {
			return err
		}
		d = meta.Detail{Show: show, URL: "https://anilist.co/anime/" + strconv.Itoa(id)} // offline, but in the library or downloaded
	}
	s.Meta.FetchFlags(d.Show.MalID, s.libraryChanged)
	s.Store.SetShow(d.Show)
	eps := <-infos
	s.meetEpisodes(id, eps)
	s.meetStudios(d.Show, d.Studios)

	m := model.Media{Card: s.Store.Decorate(d.Show.Card), Banner: d.Show.Banner, Synopsis: d.Synopsis, Studios: append([]string{}, d.Studios...),
		Source: d.Source, URL: d.URL, Trailer: d.Trailer, Progress: []model.Progress{}, Has: s.Store.Has(id), Similar: cards(s.Store, d.Similar)}
	m.Eps = s.episodes(d.Show, eps)
	if n := len(m.Eps); m.Aired == 0 && n > 0 {
		for _, e := range m.Eps {
			if e.Aired {
				m.Aired = max(m.Aired, int(model.EpNum(e.N)))
			}
		}
	}
	if t, ok := s.Store.Title(id); ok {
		for n, e := range t.Eps {
			m.Progress = append(m.Progress, model.Progress{Ep: n, Pos: e.Pos, Dur: e.Dur, Done: e.Done, At: e.At, Mode: e.Mode})
		}
		slices.SortFunc(m.Progress, func(a, b model.Progress) int { return cmpEp(a.Ep, b.Ep) })
		m.Resume = s.resume(t)
	}
	return reply(w, m)
}

func cmpEp(a, b string) int {
	switch x, y := model.EpNum(a), model.EpNum(b); {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return strings.Compare(a, b)
}

func (s *Server) infoAge(id int) time.Duration {
	if d, ok := s.Meta.PeekDetail(id); ok && d.Show.Status == "RELEASING" {
		return time.Hour
	}
	return 6 * time.Hour
}

// episodes joins the three things that know about episodes: AniList's counts, ani.zip's titles and
// stills, and what ani-cli has listed.
func (s *Server) episodes(show model.Show, infos []meta.EpInfo) []model.Episode {
	now := time.Now()
	c := show.Card.Now(now)
	byN := map[string]meta.EpInfo{}
	for _, i := range infos {
		byN[i.N] = i
	}
	flags, _ := s.Meta.PeekFlags(show.MalID)
	total := max(c.Episodes, c.Aired)
	if c.Next != nil {
		total = max(total, c.Next.Ep)
	}
	if total == 0 { // AniList does not know, so ani.zip's aired episodes will do
		for _, i := range infos {
			if i.AiredAt > 0 && i.AiredAt <= now.Unix() {
				total = max(total, int(model.EpNum(i.N)))
			}
		}
	}
	names := make([]string, 0, total)
	for n := 1; n <= min(total, 5000); n++ {
		names = append(names, strconv.Itoa(n))
	}
	listed := map[string]bool{}
	if h := s.Store.Has(show.ID); h != nil {
		for _, n := range append(append([]string{}, h.Sub...), h.Dub...) {
			if !listed[n] && model.ValidEp(n) {
				listed[n] = true
				if f := model.EpNum(n); f != float64(int(f)) || f < 1 || f > float64(total) {
					names = append(names, n)
				}
			}
		}
	}
	slices.SortFunc(names, cmpEp)
	out := make([]model.Episode, 0, len(names))
	for _, n := range names {
		i := byN[n]
		num := model.EpNum(n)
		e := model.Episode{N: n, Title: i.Title, Synopsis: i.Synopsis, Still: i.Still, AiredAt: i.AiredAt, Minutes: i.Minutes}
		switch {
		case listed[n] || c.Aired > 0 && num <= float64(c.Aired) || c.Status == "FINISHED":
			e.Aired = true
		case c.Next == nil && c.Status == "RELEASING":
			e.Aired = i.AiredAt > 0 && i.AiredAt <= now.Unix()
		}
		if c.Next != nil && num == float64(c.Next.Ep) {
			e.AiredAt = c.Next.At
		}
		if num == float64(int(num)) {
			e.Filler, e.Recap = contains(flags.Filler, int(num)), contains(flags.Recap, int(num))
		}
		e.Ribbon = s.Subs.Ribbon(subs.Key{ID: show.ID, Ep: n})
		out = append(out, e)
	}
	return out
}

func (s *Server) getChain(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	links, err := s.Meta.Chain(r.Context(), id)
	if err != nil {
		return err
	}
	out := make([]model.ChainItem, len(links))
	for i, l := range links {
		out[i] = model.ChainItem{Card: s.Store.Decorate(l.Show.Card), Kind: l.Kind, Current: l.Show.ID == id}
	}
	return reply(w, out)
}

func (s *Server) getWeek(w http.ResponseWriter, r *http.Request) error {
	from := monday(time.Now())
	if v := r.URL.Query().Get("from"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < time.Now().Unix()-400*86400 || n > time.Now().Unix()+400*86400 {
			return model.BadRequest("That isn't a week Serifu can show.")
		}
		from = n - n%900 // every time zone starts its day on a quarter hour
	}
	week, err := s.Meta.Week(r.Context(), from)
	if err != nil {
		return err
	}
	out := make([]model.Airing, 0, len(week))
	for _, a := range week {
		c := s.Store.Decorate(a.Show.Card)
		if a.Show.Popularity >= 200 || c.Entry != nil {
			out = append(out, model.Airing{Card: c, Ep: a.Ep, At: a.At})
		}
	}
	return reply(w, out)
}

func (s *Server) getSkips(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	id, err := parseID(q.Get("id"))
	if err != nil {
		return err
	}
	ep := q.Get("ep")
	if err := s.checkEp(id, ep); err != nil {
		return err
	}
	if s.Skips != nil {
		if k, ok := s.Skips(id, ep); ok {
			return reply(w, k)
		}
	}
	length, _ := strconv.ParseFloat(q.Get("len"), 64)
	show, err := s.show(r.Context(), id)
	if err != nil {
		return reply(w, []model.Skip{})
	}
	skips, err := s.Meta.Skips(r.Context(), show.MalID, ep, min(max(length, 0), 1e5))
	if err != nil {
		return reply(w, []model.Skip{}) // nice to have, never worth an error
	}
	s.Subs.Mark(subs.Key{ID: id, Ep: ep}, skips)
	return reply(w, skips)
}

// show finds a title's metadata in the nearest place that has it.
func (s *Server) show(ctx context.Context, id int) (model.Show, error) {
	if d, ok := s.Meta.PeekDetail(id); ok {
		return d.Show, nil
	}
	if t, ok := s.Store.Title(id); ok && t.Show.Title.Main != "" {
		return t.Show, nil
	}
	show, full, ok := s.Downloads.Show(id)
	if full {
		return show, nil
	}
	d, err := s.Meta.Detail(ctx, id)
	if err != nil && ok {
		return show, nil
	}
	return d.Show, err
}

// refreshLibrary brings the stored cards of current shows up to date, in as few requests as possible.
func (s *Server) refreshLibrary(ctx context.Context) {
	var ids []int
	now := time.Now()
	for _, t := range s.Store.Titles() {
		age := now.Sub(time.Unix(t.ShowAt, 0))
		moving := t.Show.Status != "FINISHED" && t.Show.Status != "CANCELLED"
		if moving && age > time.Hour || age > 14*24*time.Hour || age < 0 { // or the clock was wrong
			ids = append(ids, t.Show.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	shows, _ := s.Meta.ByID(ctx, ids)
	for _, x := range shows {
		s.Store.SetShow(x)
	}
	if len(shows) > 0 {
		s.homeChanged()
	}
}

// warm fetches episode titles and stills for what the home page shows, so they are cached by the
// time they are wanted.
func (s *Server) warm(ctx context.Context) {
	found := false
	for _, r := range s.resumes(8) {
		if s.Meta.PeekEpisodes(r.Card.ID) == nil {
			if e, err := s.Meta.Episodes(ctx, r.Card.ID, 6*time.Hour); err == nil && len(e) > 0 {
				found = true
			}
		}
	}
	if found {
		s.homeChanged()
	}
}

// ---- Browse

const (
	searchPage  = 30
	maxLooks    = 3 // requests for one page, when a filter needs cards that aren't here
	searchLimit = 400
)

var seasons = []string{"WINTER", "SPRING", "SUMMER", "FALL"}

// wide is a search that the index answers, because AniList can't: by words with mistakes in them, by
// kind, by person, or over several years.
type wide struct {
	meta.SearchQuery
	Kinds    []string
	From, To int
	Person   int
}

func (s *Server) getSearch(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	year, _ := strconv.Atoi(q.Get("year"))
	page, _ := strconv.Atoi(q.Get("page"))
	sq := wide{SearchQuery: meta.SearchQuery{Q: strings.Join(strings.Fields(strings.ToValidUTF8(q.Get("q"), " ")), " "), Genres: q["genre"], Year: year, Page: min(max(page, 1), 100), Sort: q.Get("sort"),
		Season: strings.ToUpper(q.Get("season")), Format: strings.ToUpper(q.Get("format")), Status: strings.ToUpper(q.Get("status"))}}
	for _, f := range []struct {
		v  string
		ok []string
	}{
		{sq.Season, seasons},
		{sq.Format, []string{"TV", "TV_SHORT", "MOVIE", "SPECIAL", "OVA", "ONA", "MUSIC"}},
		{sq.Status, []string{"FINISHED", "RELEASING", "NOT_YET_RELEASED", "CANCELLED", "HIATUS"}},
		{sq.Sort, []string{"match", "trending", "popular", "score", "newest"}},
	} {
		if f.v != "" && !contains(f.ok, f.v) {
			return model.BadRequest("That filter isn't one Serifu knows.")
		}
	}
	if len(sq.Q) > 200 || len(sq.Genres) > 20 || len(q["kind"]) > 8 {
		return model.BadRequest("That search is too long.")
	}
	for name, to := range map[string]*int{"from": &sq.From, "to": &sq.To} {
		if v := q.Get(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1900 || n > 2200 {
				return model.BadRequest("That isn't a year Serifu can look for.")
			}
			*to = n
		}
	}
	if sq.From > 0 && sq.To > 0 && sq.From > sq.To {
		sq.From, sq.To = sq.To, sq.From
	}
	if v := q.Get("person"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 || n > 1<<31-1 { // what fits into GraphQL's Int
			return model.BadRequest("That isn't a person's number.")
		}
		sq.Person = n
	}
	for _, k := range q["kind"] {
		if k = strings.ToLower(strings.TrimSpace(k)); k != "" && !contains(sq.Kinds, k) {
			sq.Kinds = append(sq.Kinds, k)
		}
	}
	if sq.Q == "" && len(sq.Kinds) == 0 && sq.Person+sq.From+sq.To == 0 {
		found, err := s.Meta.Search(r.Context(), sq.SearchQuery)
		if err != nil {
			return err
		}
		return reply(w, model.SearchResult{Items: cards(s.Store, found.Items), Page: sq.Page, More: found.More})
	}
	out, err := s.searchWide(r.Context(), sq)
	if err != nil {
		return err
	}
	return reply(w, out)
}

func (s *Server) searchWide(ctx context.Context, q wide) (out model.SearchResult, err error) {
	out = model.SearchResult{Items: []model.Card{}, Page: q.Page}
	ctx, cancel := context.WithTimeout(ctx, 2*findTimeout)
	defer cancel()
	idx, err := s.index(ctx)
	if err != nil {
		return out, err
	}
	for _, k := range q.Kinds {
		if s.seek.full && len(idx.List(find.Terms{Kinds: []string{k}})) == 0 {
			return out, model.BadRequest("That kind isn't one Serifu knows.")
		}
	}

	// all gives the shows that fit the words, the person and the kinds, in the order of the first of these.
	var all func() []int
	var only []map[int]bool
	add := func(l func() []int) {
		if all == nil {
			all = l
			return
		}
		in := map[int]bool{}
		for _, id := range l() {
			in[id] = true
		}
		only = append(only, in)
	}
	var want meta.Wanted
	if q.Q != "" {
		a := idx.Find(find.Ask{Text: q.Q, Limit: searchLimit, Mine: s.mine})
		if plain(a) {
			a.Hits = ofKind(idx, q.Q, a, searchLimit)
		} else {
			want.Titles, _ = titlesOf(q.Q, a)
		}
		add(func() []int { // again after each request, since that may have brought more
			hits := s.withAsked(q.Q, a)
			least := float32(find.Fits)
			if len(hits) > 0 && q.Sort != "" && q.Sort != "match" { // another order would bring up what hardly fits
				least = max(least, hits[0].Score*.6)
			}
			return hitIDs(slices.DeleteFunc(hits, func(h find.Hit) bool { return h.Score < least }))
		})
	}
	if q.Person > 0 {
		works, err := s.Meta.Works(ctx, q.Person)
		if err != nil {
			return out, err
		}
		l := make([]int, len(works))
		for i, x := range works {
			l[i] = x.ID
		}
		add(func() []int { return l })
	}
	if len(q.Kinds) > 0 || q.From+q.To > 0 {
		t := find.Terms{Kinds: q.Kinds, Format: q.Format, Season: q.Season, YearFrom: q.From, YearTo: q.To}
		if q.Year > 0 {
			t.YearFrom, t.YearTo = q.Year, q.Year
		}
		l := idx.List(t)
		add(func() []int { return l })
	}

	from := (q.Page - 1) * searchPage
	var shows map[int]shown
	for looks := 0; ; looks++ {
		l := slices.DeleteFunc(slices.Clone(all()), func(id int) bool {
			return slices.ContainsFunc(only, func(in map[int]bool) bool { return !in[id] })
		})
		l = s.sorted(idx, l, q)
		shows = s.look(idx, l)
		var pass, lack []int
		for _, id := range l {
			x, ok := shows[id]
			if !ok || !fits(x, q) {
				continue
			}
			unsure := x.bare && (len(q.Genres) > 0 || q.Status != "")
			if x.bare && (unsure || len(pass) >= from) && len(lack) < 50 {
				lack = append(lack, id)
			}
			if !unsure || looks == maxLooks || ctx.Err() != nil {
				if unsure && !likely(idx, id, q) {
					continue
				}
				pass = append(pass, id)
			}
			if len(pass) > from+searchPage {
				break
			}
		}
		want.Cards = lack
		if q.Sort == "score" && looks < 2 { // the order needs to know them
			for _, id := range l[:min(len(l), 100)] {
				if shows[id].bare && len(want.Cards) < 50 && !contains(want.Cards, id) {
					want.Cards = append(want.Cards, id)
				}
			}
		}
		before := s.Meta.Unasked(want)
		if looks < maxLooks && !before.None() && ctx.Err() == nil {
			s.Meta.Look(ctx, want)
			if after := s.Meta.Unasked(before); len(after.Cards) == len(before.Cards) && len(after.Titles) == len(before.Titles) {
				looks = maxLooks - 1 // nobody answers, so this has to do
			}
			continue
		}
		if len(pass) == 0 && q.Q != "" && len(before.Titles) > 0 && !s.seek.full {
			return out, meta.ErrOffline
		}
		for _, id := range pass[min(from, len(pass)):min(from+searchPage, len(pass))] {
			out.Items = append(out.Items, s.Store.Decorate(shows[id].Card))
		}
		out.More = len(pass) > from+searchPage
		return out, nil
	}
}

// fits says whether a show passes the filters, as far as is known.
func fits(x shown, q wide) bool {
	c := x.Card
	if q.Year > 0 && c.Year != q.Year || q.From > 0 && c.Year < q.From || q.To > 0 && (c.Year > q.To || c.Year == 0) ||
		q.Season != "" && c.Season != q.Season || q.Format != "" && c.Format != q.Format {
		return false
	}
	if x.bare {
		return true
	}
	if q.Status != "" && c.Status != q.Status || q.Status == "" && q.Sort == "newest" && c.Status == "NOT_YET_RELEASED" {
		return false
	}
	return !slices.ContainsFunc(q.Genres, func(g string) bool { return !contains(c.Genres, g) })
}

// likely decides the same for a show whose card can't be had.
func likely(idx *find.Index, id int, q wide) bool {
	d, _ := idx.Doc(id)
	return q.Status == "" && !slices.ContainsFunc(q.Genres, func(g string) bool { return !contains(d.Kinds, strings.ToLower(g)) })
}

// sorted puts shows in the order asked for. They come with the best match, or the best known, first.
func (s *Server) sorted(idx *find.Index, ids []int, q wide) []int {
	var by func(id int) float32
	switch q.Sort {
	case "newest":
		by = func(id int) float32 {
			d, _ := idx.Doc(id)
			return float32(d.Year*4 + slices.Index(seasons, d.Season))
		}
	case "score":
		known := s.look(idx, ids[:min(len(ids), 100)])
		by = func(id int) float32 { return float32(known[id].Score) }
	case "popular", "trending":
		if q.Q == "" { // they are
			return ids
		}
		by = func(id int) float32 { d, _ := idx.Doc(id); return d.Weight }
	default:
		return ids
	}
	keys := make(map[int]float32, len(ids))
	for _, id := range ids {
		keys[id] = by(id)
	}
	slices.SortStableFunc(ids, func(a, b int) int { return cmp.Compare(keys[b], keys[a]) })
	return ids
}
