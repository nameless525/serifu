package meta

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"serifu/internal/fsx"
	"serifu/internal/model"
)

const (
	CardsFile = "cards.txt" // in the folder meta of the library
	cardsHead = "serifu cards 1\n"
	maxCards  = 6000
	maxAsked  = 2000
	perLook   = 50 // cards in one request, as many as AniList gives

	goneFor  = 30 * 24 * time.Hour // until a show AniList didn't have is asked for again
	askedFor = 36 * time.Hour      // how long the answer to a search is good
)

// How long after a change the file is written. All of it can be fetched again.
var cardsLater = 45 * time.Second

// cards keeps every show that was ever met, and what AniList's searches brought. Shows stay encoded: a
// page wants thirty of thousands.
type cards struct {
	path string
	load sync.Once

	writing sync.Mutex // held while the file is written, and taken before mu

	mu    sync.Mutex
	shows map[int]*card
	asked map[string]*asked
	timer *time.Timer
}

type card struct {
	raw      []byte // a model.Show, nil when AniList doesn't have it
	at, used int64
}

type asked struct {
	IDs    []int    `json:"ids,omitempty"`
	People []Person `json:"people,omitempty"`
	at     int64
}

// open reads the file, the first time, and takes the lock.
func (k *cards) open() {
	k.load.Do(func() {
		k.mu.Lock()
		defer k.mu.Unlock()
		k.shows, k.asked = map[int]*card{}, map[string]*asked{}
		data, _ := os.ReadFile(k.path)
		rest, ok := bytes.CutPrefix(data, []byte(cardsHead))
		if !ok {
			return
		}
		tab, end := []byte("\t"), []byte("\n")
		for line := range bytes.Lines(rest) {
			line, whole := bytes.CutSuffix(line, end)
			kind, line, _ := bytes.Cut(line, tab)
			key, line, _ := bytes.Cut(line, tab)
			when, line, ok := bytes.Cut(line, tab)
			at, err := strconv.ParseInt(string(when), 10, 64)
			if !whole || !ok || err != nil {
				continue
			}
			switch string(kind) {
			case "c": // id, at, used, show
				used, raw, _ := bytes.Cut(line, tab)
				c := &card{at: at}
				c.used, _ = strconv.ParseInt(string(used), 10, 64)
				if len(raw) > 0 {
					c.raw = raw
				}
				if id, _ := strconv.Atoi(string(key)); id > 0 {
					k.shows[id] = c
				}
			case "q": // search, at, answer
				a := &asked{at: at}
				if json.Unmarshal(line, a) == nil {
					a.People = slices.DeleteFunc(a.People, func(p Person) bool { return p.Show == nil })
					k.asked[string(key)] = a
				}
			}
		}
	})
	k.mu.Lock()
}

// touch has the file written some time later. The caller holds the lock.
func (k *cards) touch() {
	if k.timer == nil {
		k.timer = time.AfterFunc(cardsLater, k.flush)
	}
}

func (k *cards) flush() {
	k.writing.Lock()
	defer k.writing.Unlock()
	k.mu.Lock()
	if k.timer == nil {
		k.mu.Unlock()
		return
	}
	k.timer.Stop()
	k.timer = nil
	if n := len(k.shows) - maxCards; n > 0 {
		ids := slices.SortedFunc(maps.Keys(k.shows), func(a, b int) int { return cmp.Compare(k.shows[a].used, k.shows[b].used) })
		for _, id := range ids[:n] {
			delete(k.shows, id)
		}
	}
	maps.DeleteFunc(k.asked, func(_ string, a *asked) bool { return a.old() })
	if n := len(k.asked) - maxAsked; n > 0 {
		keys := slices.SortedFunc(maps.Keys(k.asked), func(a, b string) int { return cmp.Compare(k.asked[a].at, k.asked[b].at) })
		for _, key := range keys[:n] {
			delete(k.asked, key)
		}
	}
	var b bytes.Buffer
	b.WriteString(cardsHead)
	for id, c := range k.shows {
		fmt.Fprintf(&b, "c\t%d\t%d\t%d\t%s\n", id, c.at, c.used, c.raw)
	}
	for key, a := range k.asked {
		if data, err := json.Marshal(a); err == nil {
			fmt.Fprintf(&b, "q\t%s\t%d\t%s\n", key, a.at, data)
		}
	}
	k.mu.Unlock()
	if err := fsx.WriteAtomic(k.path, b.Bytes(), 0o600); err != nil {
		slog.Warn("could not save the cards", "err", err)
	}
}

// Flush writes what is only in memory yet.
func (c *Client) Flush() { c.cards.flush() }

func (a *asked) old() bool { return old(time.Unix(a.at, 0), askedFor) }

// gone says that AniList didn't have this one lately.
func (c card) gone() bool { return c.raw == nil && !old(time.Unix(c.at, 0), goneFor) }

// meet remembers shows and passes them on.
func (c *Client) meet(shows []model.Show) {
	if len(shows) == 0 {
		return
	}
	k, now := &c.cards, time.Now().Unix()
	raws := make([][]byte, len(shows))
	for i, x := range shows {
		x.Entry = nil
		raws[i], _ = json.Marshal(x)
	}
	k.open()
	for i, x := range shows {
		if raws[i] != nil {
			k.shows[x.ID] = &card{raws[i], now, now}
		}
	}
	k.touch()
	k.mu.Unlock()
	if c.Met != nil {
		c.Met(shows)
	}
}

// tired says that a card should be asked for again. What airs changes every week, the rest hardly ever.
func tired(x *model.Show, at int64) bool {
	ttl := 21 * 24 * time.Hour
	if x.Status != "FINISHED" && x.Status != "CANCELLED" {
		ttl = 6 * time.Hour
	}
	return old(time.Unix(at, 0), ttl)
}

// Known is what is here about some shows.
type Known struct {
	Shows map[int]model.Show
	Lack  []int // never seen
	Tired []int // here, but old
	Gone  []int // AniList doesn't have them, or only for adults
}

// PeekCards tells what is known of shows, without asking anybody.
func (c *Client) PeekCards(ids []int) Known {
	out := Known{Shows: make(map[int]model.Show, len(ids))}
	k, now := &c.cards, time.Now().Unix()
	raws := make([]card, len(ids))
	k.open()
	for i, id := range ids {
		if x := k.shows[id]; x != nil {
			x.used = now
			raws[i] = *x
		}
	}
	k.mu.Unlock()
	for i, id := range ids {
		var x model.Show
		switch r := raws[i]; {
		case r.at > 0 && r.gone():
			out.Gone = append(out.Gone, id)
		case r.raw == nil || json.Unmarshal(r.raw, &x) != nil || x.ID != id:
			out.Lack = append(out.Lack, id)
		default:
			out.Shows[id] = x
			if tired(&x, r.at) {
				out.Tired = append(out.Tired, id)
			}
		}
	}
	return out
}

// Cards returns what is known of shows, and asks AniList once for the rest, 50 at most.
func (c *Client) Cards(ctx context.Context, ids []int) map[int]model.Show {
	c.Look(ctx, Wanted{Cards: ids})
	return c.PeekCards(ids).Shows
}

// EachCard hands over every show ever met, and returns the numbers of those that are gone.
func (c *Client) EachCard(f func(model.Show)) (gone []int) {
	k := &c.cards
	k.open()
	all := make(map[int][]byte, len(k.shows))
	for id, x := range k.shows {
		if x.raw != nil {
			all[id] = x.raw
		} else if x.gone() {
			gone = append(gone, id)
		}
	}
	k.mu.Unlock()
	for id, raw := range all {
		var x model.Show
		if json.Unmarshal(raw, &x) == nil && x.ID == id {
			f(x)
		}
	}
	return gone
}
