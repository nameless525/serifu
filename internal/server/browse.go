package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"serifu/internal/meta"
	"serifu/internal/model"
	"serifu/internal/store"
	"serifu/internal/subs"
	"serifu/internal/text"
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

// freshen asks for newer home data without waiting. Fresh data arrives as a `home` event.
func (s *Server) freshen() {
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

	m := model.Media{Card: s.Store.Decorate(d.Show.Card), Banner: d.Show.Banner, Synopsis: d.Synopsis, Studios: append([]string{}, d.Studios...),
		Source: d.Source, URL: d.URL, Trailer: d.Trailer, Progress: []model.Progress{}, Has: s.Store.Has(id), Similar: cards(s.Store, d.Similar)}
	m.Eps = s.episodes(d.Show, <-infos)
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

func (s *Server) getSearch(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	year, _ := strconv.Atoi(q.Get("year"))
	page, _ := strconv.Atoi(q.Get("page"))
	sq := meta.SearchQuery{Q: q.Get("q"), Genres: q["genre"], Year: year, Page: max(page, 1), Sort: q.Get("sort"),
		Season: strings.ToUpper(q.Get("season")), Format: strings.ToUpper(q.Get("format")), Status: strings.ToUpper(q.Get("status"))}
	for _, f := range []struct {
		v  string
		ok []string
	}{
		{sq.Season, []string{"WINTER", "SPRING", "SUMMER", "FALL"}},
		{sq.Format, []string{"TV", "TV_SHORT", "MOVIE", "SPECIAL", "OVA", "ONA", "MUSIC"}},
		{sq.Status, []string{"FINISHED", "RELEASING", "NOT_YET_RELEASED", "CANCELLED", "HIATUS"}},
		{sq.Sort, []string{"match", "trending", "popular", "score", "newest"}},
	} {
		if f.v != "" && !contains(f.ok, f.v) {
			return model.BadRequest("That filter isn't one Serifu knows.")
		}
	}
	if len(sq.Q) > 200 || len(sq.Genres) > 20 {
		return model.BadRequest("That search is too long.")
	}
	found, err := s.Meta.Search(r.Context(), sq)
	if sq.Page == 1 && sq.Q != "" && len(sq.Genres) == 0 && sq.Year == 0 && sq.Season+sq.Format+sq.Status == "" {
		// AniList only matches whole words, so half-typed ones are looked up among the shows
		// already here. This also covers for it when it is out of reach.
		near := s.searchHere(sq.Q)
		have := map[int]bool{}
		for _, x := range found.Items {
			have[x.ID] = true
		}
		near = slices.DeleteFunc(near, func(x model.Show) bool { return have[x.ID] })
		found.Items = append(slices.Clone(found.Items), near...)
		if len(found.Items) > 0 {
			err = nil
		}
	}
	if err != nil {
		return err
	}
	return reply(w, model.SearchResult{Items: cards(s.Store, found.Items), Page: sq.Page, More: found.More})
}

// searchHere matches the start of words in every title already on this computer.
func (s *Server) searchHere(q string) []model.Show {
	words := strings.Fields(text.Norm(q))
	if len(words) == 0 {
		return nil
	}
	var out []model.Show
	seen := map[int]bool{}
	try := func(x model.Show) {
		if seen[x.ID] {
			return
		}
		seen[x.ID] = true
		for _, name := range x.AllNames() {
			name = " " + text.Norm(name)
			if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, " "+w) }) {
				out = append(out, x)
				return
			}
		}
	}
	for _, t := range s.Store.Titles() {
		try(t.Show)
	}
	n := len(out) // the person's own shows come first, the rest by popularity
	sh, _, _ := s.Meta.PeekShelves()
	for _, l := range [][]model.Show{sh.Season, sh.Trending, sh.Top, sh.Upcoming} {
		for _, x := range l {
			try(x)
		}
	}
	week, _, _ := s.Meta.PeekWeek(monday(time.Now()))
	for _, a := range week {
		try(a.Show)
	}
	slices.SortStableFunc(out[n:], func(a, b model.Show) int { return b.Popularity - a.Popularity })
	return out[:min(len(out), 12)]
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
