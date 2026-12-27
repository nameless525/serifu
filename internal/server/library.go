package server

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"serifu/internal/fsx"
	"serifu/internal/model"
	"serifu/internal/store"
	"serifu/internal/subs"
)

const maxStill = 800 << 10

func noContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// progress records a position and, when it finishes the episode, tells ani-cli's history.
func (s *Server) progress(show model.Show, r model.ProgressReport) {
	if s.Store.Report(show, r, s.skips(show, r.Ep)) {
		s.writeHistory(show, r.Ep)
	}
}

func (s *Server) postProgress(w http.ResponseWriter, r *http.Request) error {
	var p model.ProgressReport
	if err := read(r, 16<<10, &p); err != nil {
		return err
	}
	if err := s.checkEp(p.ID, p.Ep); err != nil {
		return err
	}
	if p.Pos < 0 || p.Dur < 0 || p.Pos > 1e6 || p.Dur > 1e6 || !p.Mode.Valid() || len(p.Line) > 2000 {
		return model.BadRequest("That isn't a position Serifu can keep.")
	}
	show, err := s.show(r.Context(), p.ID)
	if err != nil {
		return err
	}
	s.progress(show, p)
	return noContent(w)
}

func (s *Server) postMark(w http.ResponseWriter, r *http.Request) error {
	var q struct {
		ID   int    `json:"id"`
		Ep   string `json:"ep"`
		UpTo string `json:"upTo"`
		Done *bool  `json:"done"`
	}
	if err := read(r, 4096, &q); err != nil {
		return err
	}
	last := q.Ep + q.UpTo
	if q.Ep != "" && q.UpTo != "" {
		return model.BadRequest("Give either an episode or a last episode.")
	}
	if err := s.checkEp(q.ID, last); err != nil {
		return err
	}
	show, err := s.show(r.Context(), q.ID)
	if err != nil {
		return err
	}
	eps := []string{last}
	if q.UpTo != "" {
		eps = nil
		for _, e := range s.episodes(show, s.Meta.PeekEpisodes(q.ID)) {
			if model.EpNum(e.N) <= model.EpNum(last) {
				eps = append(eps, e.N)
			}
		}
		if len(eps) == 0 {
			eps = []string{last}
		}
	}
	done := q.Done == nil || *q.Done
	s.Store.Mark(show, eps, done, "")
	// Marking an early episode does not move the place, here or in ani-cli.
	if t, ok := s.Store.Title(q.ID); done && ok && t.Last == last {
		s.writeHistory(show, last)
	}
	return noContent(w)
}

func (s *Server) putStill(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ep := r.PathValue("ep")
	if err := s.checkEp(id, ep); err != nil {
		return err
	}
	if guest(r) != nil { // a phone can't fill the disk with pictures of nothing
		if t, ok := s.Store.Title(id); !ok || t.Eps[ep] == nil {
			return model.Err("not_found", "That episode isn't in the library.", "")
		}
	}
	data, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, maxStill))
	if err != nil {
		return model.BadRequest("That picture is too large.")
	}
	if !bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}) {
		return model.BadRequest("That isn't a JPEG.")
	}
	if err := fsx.WriteAtomic(s.stillPath(id, ep), data, 0o600); err != nil {
		return err
	}
	return noContent(w)
}

func (s *Server) getStill(w http.ResponseWriter, r *http.Request) error {
	name, ok := strings.CutSuffix(r.PathValue("name"), ".jpg")
	id, ep, ok2 := strings.Cut(name, "-")
	n, err := strconv.Atoi(id)
	if !ok || !ok2 || err != nil || !model.ValidEp(ep) {
		return model.Err("not_found", "No such picture.", "")
	}
	w.Header().Set("Content-Type", "image/jpeg")
	if r.URL.Query().Has("v") {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeFile(w, r, s.stillPath(n, ep))
	return nil
}

func (s *Server) getLibrary(w http.ResponseWriter, r *http.Request) error {
	out := struct {
		Items   []model.Card   `json:"items"`
		History []model.Resume `json:"history"`
	}{[]model.Card{}, []model.Resume{}}
	titles := s.Store.Titles()
	for _, t := range titles {
		out.Items = append(out.Items, s.Store.Decorate(t.Show.Card))
	}
	// Building a row looks at files, so only the rows that are shown are built.
	type row struct {
		title *store.Title
		ep    string
		at    int64
	}
	newest := func(a, b row) int { return cmp.Compare(b.at, a.at) }
	var rows []row
	for _, t := range titles {
		first := len(rows)
		for n, e := range t.Eps {
			if e.Dur != 0 { // otherwise it was marked as seen, not watched here
				rows = append(rows, row{t, n, e.At})
			}
		}
		slices.SortFunc(rows[first:], newest)
		rows = rows[:min(len(rows), first+50)]
	}
	slices.SortStableFunc(rows, newest)
	for _, r := range rows[:min(len(rows), 200)] {
		out.History = append(out.History, s.watched(r.title, r.ep))
	}
	return reply(w, out)
}

func (s *Server) finished(id int, ep string) bool {
	t, ok := s.Store.Title(id)
	return ok && t.Eps[ep] != nil && t.Eps[ep].Done
}

// watched describes an episode that was watched here.
func (s *Server) watched(t *store.Title, n string) model.Resume {
	e, c, infos := t.Eps[n], s.Store.Decorate(t.Show.Card), s.Meta.PeekEpisodes(t.Show.ID)
	r := model.Resume{Card: c, Kind: "paused", Ep: n, EpTitle: info(infos, n).Title, Pos: e.Pos, Dur: e.Dur, At: e.At, Mode: e.Mode, Line: e.Line,
		Still: t.Show.Banner, StillKind: "banner", NextEp: store.NextEp(c, s.listed(c.ID, e.Mode), n)}
	if r.Still == "" {
		r.Still, r.StillKind = c.Cover, "cover"
	}
	if x := info(infos, n).Still; x != "" && (e.Done || !s.Store.Settings().HideSpoilers) {
		r.Still, r.StillKind = x, "episode"
	}
	if f := s.frame(c.ID, n); f != "" {
		r.Still, r.StillKind = f, "frame"
	}
	return r
}

func (s *Server) putLibrary(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var q struct {
		Status *string `json:"status"`
		Score  *int    `json:"score"`
	}
	if err := read(r, 4096, &q); err != nil {
		return err
	}
	if q.Status != nil && !model.ValidStatus(*q.Status) {
		return model.BadRequest("That isn't a list.")
	}
	show, err := s.show(r.Context(), id)
	if err != nil {
		return err
	}
	return reply(w, s.Store.Set(show, q.Status, q.Score))
}

func (s *Server) deleteLibrary(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	s.Store.Remove(id)
	stills, _ := filepath.Glob(filepath.Join(s.Store.Dir(), "stills", strconv.Itoa(id)+"-*.jpg"))
	for _, p := range stills {
		removeFile(p)
	}
	return noContent(w)
}

func (s *Server) postImport(w http.ResponseWriter, r *http.Request) error {
	var q struct {
		User string `json:"user"`
	}
	if err := read(r, 4096, &q); err != nil {
		return err
	}
	if q.User = strings.TrimSpace(q.User); q.User == "" || len(q.User) > 60 {
		return model.BadRequest("Type an AniList user name.")
	}
	list, err := s.Meta.List(r.Context(), q.User)
	if err != nil {
		return err
	}
	var added, updated int
	for _, e := range list {
		a, u := s.Store.Import(e.Show, e.Status, e.Progress, e.Score, e.At)
		if a {
			added++
		}
		if u {
			updated++
		}
	}
	s.libraryChanged()
	return reply(w, map[string]int{"added": added, "updated": updated})
}

// ---- lines

// heard lists the episodes whose lines may be searched. Prefetched ones are left out, and an
// unfinished one only counts up to where it was paused.
func (s *Server) heard() []subs.Heard {
	var out []subs.Heard
	for _, t := range s.Store.Titles() {
		for n, e := range t.Eps {
			if e.Done || e.Pos > 0 {
				out = append(out, subs.Heard{Key: subs.Key{ID: t.Show.ID, Ep: n}, Pos: e.Pos, All: e.Done, At: e.At})
			}
		}
	}
	return out
}

// Quote describes a found line for the page.
func Quote(t *store.Title, h subs.Hit, savedAt int64) model.Quote {
	c := t.Show.Card
	return model.Quote{Key: quoteKey(h.ID, h.Ep, h.Cue.S), ID: h.ID, Title: c.Title, Cover: c.CoverSmall, Color: c.Color, Ep: h.Ep,
		S: h.Cue.S, Line: h.Cue.T, Before: h.Before, After: h.After, SavedAt: savedAt}
}

func quoteKey(id int, ep string, at float64) string {
	return fmt.Sprintf("%d/%s/%s", id, ep, strconv.FormatFloat(at, 'f', -1, 64))
}

func (s *Server) getQuotes(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 20
	}
	query := q.Get("q")
	if len(query) > 300 {
		return model.BadRequest("That line is too long to look for.")
	}
	out, _ := s.lines(query, min(limit, 100))
	return reply(w, out)
}

// lines looks for a line among all that was heard so far, and says for each how sure it is, from 0 to 1.
func (s *Server) lines(query string, limit int) ([]model.Quote, []float32) {
	saved := map[string]int64{}
	for _, x := range s.Store.Saved() {
		saved[x.Key] = x.SavedAt
	}
	s.Subs.Load()
	out, scores := []model.Quote{}, []float32{}
	for _, h := range s.Subs.Find(query, s.heard(), limit) {
		if t, ok := s.Store.Title(h.ID); ok {
			x := Quote(t, h, 0)
			x.SavedAt, x.Marks = saved[x.Key], h.Marks
			out, scores = append(out, x), append(scores, h.Score)
		}
	}
	return out, scores
}

func (s *Server) postSaved(w http.ResponseWriter, r *http.Request) error {
	var q struct {
		ID int     `json:"id"`
		Ep string  `json:"ep"`
		S  float64 `json:"s"`
	}
	if err := read(r, 4096, &q); err != nil {
		return err
	}
	if err := s.checkEp(q.ID, q.Ep); err != nil {
		return err
	}
	h, ok := s.Subs.QuoteAt(subs.Key{ID: q.ID, Ep: q.Ep}, q.S)
	if !ok {
		return model.Err("not_found", "There is no line there to save.", "")
	}
	show, err := s.show(r.Context(), q.ID)
	if err != nil {
		return err
	}
	x := Quote(&store.Title{Show: show}, h, time.Now().Unix())
	s.Store.Save(x)
	return reply(w, x)
}

func (s *Server) deleteSaved(w http.ResponseWriter, r *http.Request) error {
	s.Store.Unsave(r.URL.Query().Get("key"))
	return noContent(w)
}

// ---- settings and tools

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) error {
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 64<<10))
	if err != nil {
		return model.BadRequest("That request is too large.")
	}
	if g := guest(r); g != nil {
		if err := s.putGuestSettings(g, body); err != nil {
			return err
		}
		return reply(w, s.settings(r))
	}
	before := s.Store.Settings()
	after, err := s.Store.Patch(body)
	if err != nil {
		return err
	}
	if before.AniCliPath != after.AniCliPath {
		s.DoctorEvent(s.Doctor.Check(r.Context()))
	}
	return reply(w, after)
}

func (s *Server) postInstall(w http.ResponseWriter, r *http.Request) error {
	if err := s.Doctor.Install(r.Context()); err != nil {
		return err
	}
	d := s.Doctor.Check(r.Context())
	s.DoctorEvent(d)
	return reply(w, d)
}
