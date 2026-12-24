package subs

import (
	"bytes"
	"cmp"
	"encoding/json"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"serifu/internal/fsx"
	"serifu/internal/model"
	"serifu/internal/text"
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
}

// block is one episode's normalised lines, "\n" before and after each, so that a plain substring
// scan can find line starts without decoding anything.
type block struct {
	text   []byte
	starts []uint32 // offset of each line's first byte
	secs   []float32
	mode   model.Mode // whose lines they are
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
	b, k := index(f.Track.Cues, mode), Key{id, ep}
	l.mu.Lock()
	defer l.mu.Unlock()
	if old := l.blocks[k]; old == nil || old.mode == model.Dub && mode == model.Sub {
		l.blocks[k] = b
	}
}

// Save stores a track and returns its ribbon.
func (l *Library) Save(k Key, mode model.Mode, t model.CueTrack, length float64) model.Ribbon {
	r := Ribbon(t.Cues, length)
	b := index(t.Cues, mode)
	l.mu.Lock()
	if old := l.ribbons[k]; old != nil {
		r.Op, r.Ed = old.Op, old.Ed
	}
	l.ribbons[k], l.blocks[k] = &r, b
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

func index(cues []model.Cue, mode model.Mode) *block {
	n := 1
	for _, c := range cues {
		n += len(c.T) + 1
	}
	b := &block{text: make([]byte, 1, n), starts: make([]uint32, 0, len(cues)), secs: make([]float32, 0, len(cues)), mode: mode}
	b.text[0] = '\n'
	for _, c := range cues {
		b.starts = append(b.starts, uint32(len(b.text)))
		b.secs = append(b.secs, float32(c.S))
		b.text = append(text.AppendNorm(b.text, c.T), '\n')
	}
	return b
}

// Heard is an episode the person has watched: how far, and when.
type Heard struct {
	Key
	Pos float64
	All bool
	At  int64
}

// Hit is one found line. Line is its position in the track's cues.
type Hit struct {
	Key
	Line   int
	At     int64
	Cue    model.Cue
	Before string
	After  string
	mode   model.Mode
}

const (
	scoreWords  = 1 // every word is there
	scoreOrder  = 2 // in the order typed
	scorePhrase = 3 // next to each other
	scoreWhole  = 4 // the phrase is the whole line
)

// Find searches the lines heard so far, best match first and newest first among equals. It works
// through the kinds of match from best to worst and stops as soon as it has enough, so common
// words are as quick as rare ones.
func (l *Library) Find(query string, heard []Heard, limit int) []Hit {
	q := text.Norm(query)
	if q == "" || limit <= 0 {
		return nil
	}
	heard = slices.Clone(heard)
	slices.SortFunc(heard, func(a, b Heard) int {
		return cmp.Or(cmp.Compare(b.At, a.At), cmp.Compare(a.ID, b.ID), cmp.Compare(model.EpNum(a.Ep), model.EpNum(b.Ep)))
	})
	words := strings.Fields(q)
	phrase := []byte(q)

	type place struct {
		Key
		line int
	}
	taken := map[place]bool{}
	var hits []Hit
	l.mu.RLock()
	// scan visits lines holding pattern, newest episode first, until accept has had enough.
	scan := func(pattern []byte, accept func(h Hit, line []byte) (more bool)) {
		for _, h := range heard {
			b := l.blocks[h.Key]
			if b == nil {
				continue
			}
			for at := 0; at < len(b.text); {
				i := bytes.Index(b.text[at:], pattern)
				if i < 0 {
					break
				}
				i += at
				if pattern[0] == '\n' {
					i++
				}
				n, found := slices.BinarySearch(b.starts, uint32(i))
				if !found {
					n--
				}
				if !h.All && float64(b.secs[n]) > h.Pos {
					break
				}
				end := len(b.text)
				if n+1 < len(b.starts) {
					end = int(b.starts[n+1])
				}
				p := place{h.Key, n}
				if !taken[p] && !accept(Hit{Key: h.Key, Line: n, At: h.At, mode: b.mode}, b.text[b.starts[n]-1:end]) { // "\n" on both sides
					return
				}
				at = end - 1
			}
		}
	}
	add := func(h Hit) bool {
		taken[place{h.Key, h.Line}] = true
		hits = append(hits, h)
		return len(hits) < limit
	}
	// A line that is nothing but the phrase comes first. A rare phrase is found in full by the
	// first scan. A common one fills up early, and then whole lines are looked for by themselves.
	var whole, part []Hit
	common := false
	scan(phrase, func(h Hit, line []byte) bool {
		switch {
		case wordIndex(line, phrase, false) < 0:
		case len(line) == len(phrase)+2:
			whole = append(whole, h)
		default:
			part = append(part, h)
		}
		common = len(whole)+len(part) >= limit
		return !common
	})
	if common {
		whole = nil
		scan([]byte("\n"+q+"\n"), func(h Hit, _ []byte) bool {
			whole = append(whole, h)
			return len(whole) < limit
		})
	}
	for _, h := range append(whole, part...) {
		if len(hits) < limit {
			add(h)
		}
	}
	if len(hits) < limit && len(words) > 1 {
		var loose []Hit
		scan([]byte(slices.MaxFunc(words, func(a, b string) int { return cmp.Compare(len(a), len(b)) })), func(h Hit, line []byte) bool {
			all, ordered := match(line, words)
			if ordered {
				return add(h)
			}
			if all && len(loose) < limit {
				loose = append(loose, h)
			}
			return true
		})
		hits = append(hits, loose[:min(len(loose), limit-len(hits))]...)
	}
	l.mu.RUnlock()

	tracks := map[Key]model.CueTrack{}
	out := hits[:0]
	for _, h := range hits {
		t, ok := tracks[h.Key]
		if !ok {
			t, _ = l.Track(h.Key, h.mode)
			tracks[h.Key] = t
		}
		if h.fill(t.Cues) {
			out = append(out, h)
		}
	}
	return out
}

func (h *Hit) fill(cues []model.Cue) bool {
	if h.Line >= len(cues) {
		return false
	}
	h.Cue = cues[h.Line]
	if h.Line > 0 {
		h.Before = cues[h.Line-1].T
	}
	if h.Line+1 < len(cues) {
		h.After = cues[h.Line+1].T
	}
	return true
}

// match says whether every word is in the line, and whether they come in the order typed. The
// last word may be half typed.
func match(line []byte, words []string) (all, ordered bool) {
	at, ordered := 0, true
	for n, w := range words {
		whole := n < len(words)-1
		if ordered {
			if i := wordIndex(line[at:], []byte(w), whole); i >= 0 {
				at += i + len(w)
				continue
			}
			ordered = false
		}
		if wordIndex(line, []byte(w), whole) < 0 {
			return false, false
		}
	}
	return true, ordered
}

// wordIndex finds w where a word begins, and with whole set, where it also ends.
func wordIndex(line, w []byte, whole bool) int {
	for at := 0; ; {
		i := bytes.Index(line[at:], w)
		if i < 0 {
			return -1
		}
		i += at
		end := i + len(w)
		if i > 0 && line[i-1] <= ' ' && (!whole || end >= len(line) || line[end] <= ' ') {
			return i
		}
		at = i + 1
	}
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
	return h, h.fill(t.Cues) && abs(h.Cue.S-s) <= 2
}

func abs(x float64) float64 { return max(x, -x) }
