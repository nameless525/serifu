// Package store keeps what the person has: library, progress, settings and saved lines.
package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"serifu/internal/fsx"
	"serifu/internal/host"
	"serifu/internal/model"
)

// Ep is what is remembered about one episode.
type Ep struct {
	Pos  float64    `json:"pos"`
	Dur  float64    `json:"dur"`
	Done bool       `json:"done,omitempty"`
	At   int64      `json:"at"`
	Mode model.Mode `json:"mode"`
	Line string     `json:"line,omitempty"`
}

// Title is one library entry. Show is a copy, so the library can be drawn without the network.
// A Title that is in the library is never changed, only replaced, so it can be handed out as it is.
type Title struct {
	Show      model.Show     `json:"show"`
	ShowAt    int64          `json:"showAt"` // when Show was fetched
	Status    string         `json:"status"`
	Score     int            `json:"score,omitempty"`
	Last      string         `json:"last,omitempty"` // last finished episode
	UpdatedAt int64          `json:"updatedAt"`
	Eps       map[string]*Ep `json:"eps,omitempty"`
}

// Pick is what ani-cli taught us about a title, so later runs get it right the first time.
type Pick struct {
	Query string              `json:"query,omitempty"`
	Title string              `json:"title,omitempty"`
	Nth   int                 `json:"nth,omitempty"` // which one, when several share the title
	Eps   map[string][]string `json:"eps,omitempty"` // mode → episodes listed
}

type library struct {
	Titles   map[int]*Title    `json:"titles"`
	HistSeen map[string]string `json:"histSeen,omitempty"` // ani-cli history as last read
}

type Store struct {
	dir string

	writing sync.Mutex // held while files are written, and taken before mu
	history sync.Mutex // held while ani-cli's history is read, changed and written back

	mu       sync.RWMutex
	lib      library
	settings model.Settings
	saved    []model.Quote
	picks    map[int]*Pick
	dirty    map[string]bool
	timer    *time.Timer
	due      time.Time // when timer fires
}

// How long a change may wait to be written. While something plays the position changes every ten
// seconds, and each write is the whole library. Only when that is large is it worth waiting, since
// what waits is lost in a crash.
const (
	writeSoon  = 400 * time.Millisecond
	writeLater = 25 * time.Second
	large      = 1000 // shows, some 1.5 MB
)

// Open loads the state in dir. A file that cannot be read is set aside, never fatal.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, settings: Defaults(), picks: map[int]*Pick{}, dirty: map[string]bool{}}
	load(dir, "library.json", &s.lib)
	load(dir, "settings.json", &s.settings)
	load(dir, "saved.json", &s.saved)
	load(dir, "picks.json", &s.picks)
	if s.lib.Titles == nil {
		s.lib.Titles = map[int]*Title{}
	}
	if s.lib.HistSeen == nil {
		s.lib.HistSeen = map[string]string{}
	}
	if s.picks == nil {
		s.picks = map[int]*Pick{}
	}
	for id, p := range s.picks {
		if p == nil {
			delete(s.picks, id)
			continue
		}
		for m, l := range p.Eps {
			p.Eps[m] = slices.DeleteFunc(l, func(ep string) bool { return !model.ValidEp(ep) })
		}
	}
	for id, t := range s.lib.Titles {
		if t == nil || t.Show.ID != id {
			delete(s.lib.Titles, id)
			continue
		}
		if t.Eps == nil {
			t.Eps = map[string]*Ep{}
		}
		for n, e := range t.Eps {
			if e == nil || !model.ValidEp(n) {
				delete(t.Eps, n)
			}
		}
	}
	s.settings = Clean(s.settings)
	return s, nil
}

// ReadSettings reads the settings in dir and changes nothing there.
func ReadSettings(dir string) model.Settings {
	s := Defaults()
	if fsx.ReadJSON(filepath.Join(dir, "settings.json"), &s) != nil {
		s = Defaults()
	}
	return Clean(s)
}

func load[T any](dir, name string, v *T) {
	path := filepath.Join(dir, name)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	fresh := *v
	if err == nil {
		err = json.Unmarshal(data, v)
	}
	if err != nil {
		*v = fresh
		slog.Warn("set aside an unreadable file", "file", path, "err", err)
		_ = os.Rename(path, path+".bad")
	}
}

func (s *Store) Dir() string { return s.dir }

// touch schedules a write. The caller holds the lock.
func (s *Store) touch(name string) { s.touchWithin(name, writeSoon) }

func (s *Store) patience() time.Duration {
	if len(s.lib.Titles) > large && !host.OnPhone() { // where an app can be ended at any moment
		return writeLater
	}
	return writeSoon
}

func (s *Store) touchWithin(name string, d time.Duration) {
	s.dirty[name] = true
	if at := time.Now().Add(d); s.timer == nil {
		s.timer, s.due = time.AfterFunc(d, func() { _ = s.Flush() }), at
	} else if at.Before(s.due) && s.timer.Reset(d) {
		s.due = at
	}
}

// Flush writes everything that changed. When it returns, so has any flush before it, and what could
// not be written is tried again with the next change.
func (s *Store) Flush() error {
	s.writing.Lock()
	defer s.writing.Unlock()
	files := map[string]any{}
	s.mu.Lock()
	for name := range s.dirty { // what is inside these never changes, so copies of the outside will do
		switch name {
		case "library.json":
			files[name] = library{maps.Clone(s.lib.Titles), maps.Clone(s.lib.HistSeen)}
		case "settings.json":
			files[name] = s.settings
		case "saved.json":
			files[name] = slices.Clone(s.saved)
		case "picks.json":
			files[name] = maps.Clone(s.picks)
		}
	}
	clear(s.dirty)
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.mu.Unlock()
	var first error
	for name, v := range files {
		data, err := json.Marshal(v)
		if err == nil {
			err = fsx.WriteDurable(filepath.Join(s.dir, name), data, 0o600)
		}
		if err != nil {
			first = cmp.Or(first, err)
			slog.Error("could not save", "file", name, "err", err)
			s.mu.Lock()
			s.dirty[name] = true
			s.mu.Unlock()
		}
	}
	return first
}

// ---- library

func (t *Title) clone() *Title {
	c := *t
	c.Eps = make(map[string]*Ep, len(t.Eps))
	for k, e := range t.Eps {
		x := *e
		c.Eps[k] = &x
	}
	return &c
}

// Title returns an entry, which must not be changed.
func (s *Store) Title(id int) (*Title, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.lib.Titles[id]
	return t, ok
}

// Titles returns everything, most recently touched first. The entries must not be changed.
func (s *Store) Titles() []*Title {
	s.mu.RLock()
	out := make([]*Title, 0, len(s.lib.Titles))
	for _, t := range s.lib.Titles {
		out = append(out, t)
	}
	s.mu.RUnlock()
	slices.SortFunc(out, func(a, b *Title) int {
		return cmp.Or(cmp.Compare(b.UpdatedAt, a.UpdatedAt), cmp.Compare(a.Show.ID, b.Show.ID))
	})
	return out
}

// eps lists what ani-cli offers for a title, sub first. The caller holds the lock.
func (s *Store) eps(id int) []string {
	if p := s.picks[id]; p != nil {
		if l := p.Eps[string(model.Sub)]; len(l) > 0 {
			return l
		}
		return p.Eps[string(model.Dub)]
	}
	return nil
}

// NextEp is the first aired episode after ep, or "".
func NextEp(c model.Card, listed []string, ep string) string {
	c = c.Now(time.Now())
	if i := slices.Index(listed, ep); i >= 0 && i+1 < len(listed) {
		return listed[i+1]
	}
	n := int(math.Floor(model.EpNum(ep))) + 1
	aired := c.Aired
	if len(listed) > 0 && aired == 0 {
		return ""
	}
	if n <= aired {
		return strconv.Itoa(n)
	}
	return ""
}

func (s *Store) entry(t *Title) *model.Entry {
	return &model.Entry{Status: t.Status, Ep: t.Last, NextEp: NextEp(t.Show.Card, s.eps(t.Show.ID), t.Last), Score: t.Score, UpdatedAt: t.UpdatedAt}
}

// Decorate adds the person's entry to a card.
func (s *Store) Decorate(c model.Card) model.Card {
	c = c.Now(time.Now())
	if c.Genres == nil {
		c.Genres = []string{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	c.Entry = nil
	if t, ok := s.lib.Titles[c.ID]; ok {
		c.Entry = s.entry(t)
	}
	return c
}

// edit returns a title to make changes to: a new one, or a copy in place of the one that was there.
// The caller holds the lock until it is done.
func (s *Store) edit(show model.Show) *Title {
	t := &Title{Show: show, ShowAt: time.Now().Unix(), Status: model.Planned, Eps: map[string]*Ep{}}
	if old, ok := s.lib.Titles[show.ID]; ok {
		t = old.clone()
	}
	s.lib.Titles[show.ID] = t
	if t.Show.Title.Main == "" {
		t.Show = show
	}
	return t
}

// SetShow refreshes the stored metadata of a title already in the library.
func (s *Store) SetShow(show model.Show) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.lib.Titles[show.ID]; ok {
		show.Entry = nil
		t := s.edit(show)
		t.Show, t.ShowAt = show, time.Now().Unix()
		s.touch("library.json")
	}
}

// maxEps is more episodes than any show has. It stops what isn't one from growing the library for ever.
const maxEps = 5000

// Report records a position. It returns true when this report finished the episode.
func (s *Store) Report(show model.Show, r model.ProgressReport, skips []model.Skip) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().Unix()
	if old := s.lib.Titles[show.ID]; old != nil && old.Eps[r.Ep] == nil && len(old.Eps) >= maxEps {
		return false
	}
	t := s.edit(show)
	e := t.Eps[r.Ep]
	if e == nil {
		e = &Ep{}
		t.Eps[r.Ep] = e
	}
	was := e.Done
	if r.Dur > 0 {
		e.Dur = r.Dur
	}
	if e.Dur > 0 {
		r.Pos = min(r.Pos, e.Dur)
	}
	e.Pos, e.At, e.Mode, e.Line = r.Pos, now, r.Mode, r.Line
	t.UpdatedAt, t.Status = now, model.Watching
	if !Finished(e.Pos, e.Dur, skips) {
		s.touchWithin("library.json", s.patience())
		return false
	}
	s.touch("library.json")
	e.Done = true
	fresh := !was || t.Last != r.Ep
	t.Last = r.Ep
	if t.allDone() {
		t.Status = model.Completed
	}
	return fresh
}

func (t *Title) allDone() bool {
	return t.Show.Episodes > 0 && t.Last != "" && model.EpNum(t.Last) >= float64(t.Show.Episodes)
}

// Finished says whether a position counts as having seen the episode: 90% in, or into an ending
// with less than three minutes after it.
func Finished(pos, dur float64, skips []model.Skip) bool {
	if dur <= 0 {
		return false
	}
	if pos >= dur*0.9 {
		return true
	}
	for _, k := range skips {
		if k.Kind == "ed" && pos >= k.S && k.S > dur/2 && dur-k.E < 180 {
			return true
		}
	}
	return false
}

// Mark sets one episode, or every episode up to one, as seen or not.
func (s *Store) Mark(show model.Show, eps []string, done bool, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().Unix()
	t := s.edit(show)
	for _, n := range eps {
		e := t.Eps[n]
		if e == nil {
			if !done || len(t.Eps) >= maxEps {
				continue
			}
			e = &Ep{Mode: s.settings.Mode}
			t.Eps[n] = e
		}
		if e.Done != done {
			e.At = now
		}
		e.Done, e.Pos, e.Line = done, 0, ""
	}
	if done && len(eps) > 0 {
		if last := eps[len(eps)-1]; model.EpNum(last) > model.EpNum(t.Last) {
			t.Last = last
		}
		if t.Status == model.Planned {
			t.Status = model.Watching
		}
	} else if e := t.Eps[t.Last]; e == nil || !e.Done {
		t.Last = ""
		for n, e := range t.Eps {
			if e.Done && model.EpNum(n) > model.EpNum(t.Last) {
				t.Last = n
			}
		}
	}
	if t.allDone() && done {
		t.Status = model.Completed
	} else if t.Status == model.Completed && !t.allDone() {
		t.Status = model.Watching
	}
	if status != "" {
		t.Status = status
	}
	t.UpdatedAt = now
	s.touch("library.json")
}

// Set changes list status and score. Nil leaves a field alone.
func (s *Store) Set(show model.Show, status *string, score *int) *model.Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.edit(show)
	if status != nil {
		t.Status = *status
	}
	if score != nil {
		t.Score = min(max(*score, 0), 100)
	}
	t.UpdatedAt = time.Now().Unix()
	s.touch("library.json")
	return s.entry(t)
}

func (s *Store) Remove(id int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.lib.Titles, id)
	s.touch("library.json")
}

// Import merges a list from elsewhere. An entry only moves forward.
func (s *Store) Import(show model.Show, status string, progress, score int, at int64) (added, updated bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.lib.Titles[show.ID]
	if ok && float64(progress) <= model.EpNum(t.Last) && (t.Score > 0 || score == 0) {
		return false, false
	}
	t = s.edit(show)
	if !ok {
		t.Status, t.UpdatedAt = status, at
	}
	if t.Score == 0 {
		t.Score = min(max(score, 0), 100)
	}
	if float64(progress) > model.EpNum(t.Last) {
		t.Last = strconv.Itoa(progress)
		for n := 1; n <= progress && n <= 5000; n++ {
			if k := strconv.Itoa(n); t.Eps[k] == nil {
				t.Eps[k] = &Ep{Done: true, At: at, Mode: s.settings.Mode}
			} else {
				t.Eps[k].Done = true
			}
		}
		t.Status, t.UpdatedAt = status, max(t.UpdatedAt, at)
	}
	s.touch("library.json")
	return !ok, ok
}

// Seed puts a title in place exactly as given. Only the demo uses it.
func (s *Store) Seed(t *Title) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lib.Titles[t.Show.ID] = t
	s.touch("library.json")
}

// ---- picks

func (s *Store) Pick(id int) (Pick, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.picks[id]
	if !ok {
		return Pick{}, false
	}
	return *p, true
}

// Picks are replaced, never changed in place, because Pick hands out the same maps.
func (s *Store) learn(id int, change func(p *Pick)) {
	p := &Pick{Eps: map[string][]string{}}
	if old := s.picks[id]; old != nil {
		p.Query, p.Title, p.Nth = old.Query, old.Title, old.Nth
		maps.Copy(p.Eps, old.Eps)
	}
	change(p)
	s.picks[id] = p
	s.touch("picks.json")
}

// LearnPick remembers the search and menu entry that led to the right show.
func (s *Store) LearnPick(id int, n Pick) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.learn(id, func(p *Pick) { p.Query, p.Title, p.Nth = n.Query, n.Title, n.Nth })
}

// LearnEps remembers which episodes ani-cli listed. It returns true when that is news.
func (s *Store) LearnEps(id int, mode model.Mode, eps []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.picks[id]; old != nil && slices.Equal(old.Eps[string(mode)], eps) {
		return false
	}
	s.learn(id, func(p *Pick) { p.Eps[string(mode)] = eps })
	return true
}

func (s *Store) Has(id int) *model.Has {
	p, ok := s.Pick(id)
	if !ok || len(p.Eps) == 0 {
		return nil
	}
	return &model.Has{Sub: p.Eps["sub"], Dub: p.Eps["dub"]}
}

// ---- saved lines

func (s *Store) Saved() []model.Quote {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.Quote{}, s.saved...)
}

func (s *Store) Save(q model.Quote) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = slices.DeleteFunc(s.saved, func(o model.Quote) bool { return o.Key == q.Key })
	s.saved = append([]model.Quote{q}, s.saved...)
	s.touch("saved.json")
}

func (s *Store) Unsave(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = slices.DeleteFunc(s.saved, func(o model.Quote) bool { return o.Key == key })
	s.touch("saved.json")
}
