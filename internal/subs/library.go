package subs

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"serifu/internal/find"
	"serifu/internal/fsx"
	"serifu/internal/model"
)

type Key struct {
	ID int
	Ep string
}

// Library keeps every subtitle track that has been read, on disk, with a searchable copy of the
// text in memory.
type Library struct {
	dir string

	load    sync.Once
	mu      sync.RWMutex
	ribbons map[Key]*model.Ribbon
	blocks  map[Key]*block
	words   find.Words // every word that is said in them, by number
	names   []string   // by that number
	count   []uint32   // how often each is said
	spoken  int        // all of them together
}

// block is what is said in one episode, as numbers of words, so that a search compares numbers and
// decodes nothing.
type block struct {
	toks   []uint32
	starts []uint32 // where each line begins in toks
	secs   []float32
	mode   model.Mode // whose lines they are
}

// end is where a line ends in toks.
func (b *block) end(n int) int {
	if n+1 < len(b.starts) {
		return int(b.starts[n+1])
	}
	return len(b.toks)
}

// reached is how many lines have been heard. What comes after them is never looked at.
func (b *block) reached(h Heard) int {
	if h.All {
		return len(b.secs)
	}
	for n, s := range b.secs {
		if float64(s) > h.Pos {
			return n
		}
	}
	return len(b.secs)
}

type file struct {
	Track  model.CueTrack `json:"track"`
	Ribbon model.Ribbon   `json:"ribbon"`
}

func OpenLibrary(dir string) *Library {
	return &Library{dir: dir, ribbons: map[Key]*model.Ribbon{}, blocks: map[Key]*block{}}
}

func (l *Library) path(k Key, mode model.Mode) string {
	return filepath.Join(l.dir, strconv.Itoa(k.ID), k.Ep+"."+string(mode)+".json")
}

// Load reads the text of every stored track, the first time it is called. Only Find needs it.
func (l *Library) Load() {
	l.load.Do(func() {
		paths, _ := filepath.Glob(filepath.Join(l.dir, "*", "*.json"))
		next := make(chan string)
		var wg sync.WaitGroup
		for range min(runtime.GOMAXPROCS(0), 8) {
			wg.Go(func() {
				for p := range next {
					l.loadFile(p)
				}
			})
		}
		for _, p := range paths {
			next <- p
		}
		close(next)
		wg.Wait()
	})
}

func (l *Library) loadFile(path string) {
	id, err := strconv.Atoi(filepath.Base(filepath.Dir(path)))
	name := strings.TrimSuffix(filepath.Base(path), ".json")
	ep, dub := strings.CutSuffix(name, ".dub")
	mode := model.Dub
	if !dub {
		ep, mode = strings.TrimSuffix(name, ".sub"), model.Sub
	}
	var f struct {
		Track struct {
			Cues []model.Cue `json:"cues"`
		} `json:"track"`
	}
	if err != nil || !model.ValidEp(ep) || fsx.ReadJSON(path, &f) != nil {
		return
	}
	b, own := index(f.Track.Cues, mode)
	k := Key{id, ep}
	l.mu.Lock()
	defer l.mu.Unlock()
	if old := l.blocks[k]; old == nil || old.mode == model.Dub && mode == model.Sub {
		l.put(k, b, own)
	}
}

// Save stores a track and returns its ribbon.
func (l *Library) Save(k Key, mode model.Mode, t model.CueTrack, length float64) model.Ribbon {
	r := Ribbon(t.Cues, length)
	b, own := index(t.Cues, mode)
	l.mu.Lock()
	if old := l.ribbons[k]; old != nil {
		r.Op, r.Ed = old.Op, old.Ed
	}
	l.ribbons[k] = &r
	l.put(k, b, own)
	l.mu.Unlock()
	if data, err := json.Marshal(file{t, r}); err == nil {
		_ = fsx.WriteAtomic(l.path(k, mode), data, 0o600)
	}
	return r
}

func (l *Library) Track(k Key, mode model.Mode) (model.CueTrack, bool) {
	var f file
	err := fsx.ReadJSON(l.path(k, mode), &f)
	return f.Track, err == nil && f.Track.Cues != nil && f.Track.Signs != nil
}

func (l *Library) anyTrack(k Key) (model.CueTrack, bool) {
	if t, ok := l.Track(k, model.Sub); ok {
		return t, true
	}
	return l.Track(k, model.Dub)
}

func (l *Library) Ribbon(k Key) *model.Ribbon {
	l.mu.RLock()
	r, ok := l.ribbons[k]
	l.mu.RUnlock()
	if ok {
		return r
	}
	for _, m := range []model.Mode{model.Sub, model.Dub} {
		var f struct {
			Ribbon model.Ribbon `json:"ribbon"`
		}
		if fsx.ReadJSON(l.path(k, m), &f) == nil {
			r = &f.Ribbon
			break
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if now, ok := l.ribbons[k]; ok { // saved while this was looking
		return now
	}
	l.ribbons[k] = r // nil is remembered too
	return r
}

// Mark adds the opening and ending to a ribbon that is already known.
func (l *Library) Mark(k Key, skips []model.Skip) {
	r := l.Ribbon(k)
	if r == nil || len(skips) == 0 {
		return
	}
	n := *r
	for _, s := range skips {
		span := &[2]float64{s.S, s.E}
		switch s.Kind {
		case "op":
			n.Op = span
		case "ed":
			n.Ed = span
		}
	}
	l.mu.Lock()
	l.ribbons[k] = &n
	l.mu.Unlock()
	for _, m := range []model.Mode{model.Sub, model.Dub} {
		var f file
		if fsx.ReadJSON(l.path(k, m), &f) == nil {
			f.Ribbon = n
			if data, err := json.Marshal(f); err == nil {
				_ = fsx.WriteAtomic(l.path(k, m), data, 0o600)
			}
		}
	}
}

func (l *Library) LineAt(k Key, pos float64) string {
	if t, ok := l.anyTrack(k); ok {
		return LineAt(t.Cues, pos)
	}
	return ""
}

// index numbers the words of an episode. The numbers are its own, and put turns them into the library's:
// so many episodes can be read at once.
func index(cues []model.Cue, mode model.Mode) (*block, []string) {
	b := &block{starts: make([]uint32, 0, len(cues)), secs: make([]float32, 0, len(cues)), mode: mode}
	ids, own := map[string]uint32{}, []string{}
	var buf []byte
	var toks []tok
	all := make([]uint32, 0, len(cues)*8)
	for _, c := range cues {
		b.starts = append(b.starts, uint32(len(all)))
		b.secs = append(b.secs, float32(c.S))
		buf, toks = split(c.T, buf[:0], toks[:0])
		for _, t := range toks {
			id, ok := ids[string(buf[t.a:t.b])]
			if !ok {
				id = uint32(len(own))
				own = append(own, string(buf[t.a:t.b]))
				ids[own[id]] = id
			}
			all = append(all, id)
		}
	}
	b.toks = slices.Clip(slices.Clone(all))
	return b, own
}

// put keeps an episode's words in the place of what was there. l.mu is held.
func (l *Library) put(k Key, b *block, own []string) {
	if old := l.blocks[k]; old != nil {
		for _, id := range old.toks {
			l.count[id]--
		}
		l.spoken -= len(old.toks)
	}
	ids := make([]uint32, len(own))
	for i, w := range own {
		id, ok := l.words.ID(w)
		if !ok {
			id = l.words.Add([]byte(w))
			l.names, l.count = append(l.names, w), append(l.count, 0)
		}
		ids[i] = id
	}
	for i, id := range b.toks {
		b.toks[i] = ids[id]
		l.count[ids[id]]++
	}
	l.spoken += len(b.toks)
	l.blocks[k] = b
}

// fill adds what is said there and around it. heard is how many lines were: the next one is only told
// when it is among them.
func (h *Hit) fill(cues []model.Cue, heard int) bool {
	if h.Line >= len(cues) {
		return false
	}
	h.Cue = cues[h.Line]
	if h.Line > 0 {
		h.Before = cues[h.Line-1].T
	}
	if h.Line+1 < min(len(cues), heard) {
		h.After = cues[h.Line+1].T
	}
	return true
}

// QuoteAt finds the line that starts at s, for saving it.
func (l *Library) QuoteAt(k Key, s float64) (Hit, bool) {
	t, ok := l.anyTrack(k)
	if !ok || len(t.Cues) == 0 {
		return Hit{}, false
	}
	best := 0
	for i, c := range t.Cues {
		if abs(c.S-s) < abs(t.Cues[best].S-s) {
			best = i
		}
	}
	h := Hit{Key: k, Line: best}
	return h, h.fill(t.Cues, len(t.Cues)) && abs(h.Cue.S-s) <= 2
}

func abs(x float64) float64 { return max(x, -x) }
