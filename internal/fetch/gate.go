package fetch

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// second is what waits are counted in. Tests have shorter ones.
var second = time.Second

const (
	maxWait  = 30  // seconds between two tries
	maxAsked = 300 // a server that asks for a longer wait than this is not waited for
	triesAll = 12
	triesFew = 4 // for what asking again is unlikely to change
)

// Unfit is why something can't be fetched however often it is asked for, in words for people.
type Unfit string

func (u Unfit) Error() string { return string(u) }

const (
	errPlaylist  = Unfit("The server's playlist makes no sense.")
	errAddress   = Unfit("The server's playlist leads nowhere.")
	errProtected = Unfit("This video is copy protected, so it can't be downloaded.")
	errKey       = Unfit("The server's key doesn't open its video.")
	errRanges    = Unfit("The server can't send a part of a file.")
)

// GaveUp is the end of many tries.
type GaveUp struct {
	Err   error
	Tries int
}

func (g *GaveUp) Error() string {
	return fmt.Sprintf("Got error: %v. Giving up after %d retries", g.Err, g.Tries)
}
func (g *GaveUp) Unwrap() error { return g.Err }

// status is an answer without what was asked for.
type status struct {
	code  int
	after time.Duration // how long the server says to wait
}

func (s *status) Error() string {
	return strings.TrimSpace(fmt.Sprintf("HTTP Error %d: %s", s.code, http.StatusText(s.code)))
}

// tries is how often to ask for what failed with err.
func tries(err error) int {
	var s *status
	if errors.As(err, &s) {
		switch {
		case s.after > maxAsked*second:
			return 1
		case s.code == 403, s.code == 408, s.code == 425, s.code == 429, s.code >= 500:
			return triesAll
		}
		return triesFew
	}
	if errors.Is(err, errEmpty) || errors.Is(err, errPage) {
		return triesFew
	}
	return triesAll
}

func retryAfter(h http.Header, now time.Time) time.Duration {
	v := h.Get("Retry-After")
	if n, err := strconv.ParseUint(v, 10, 31); err == nil {
		return time.Duration(n) * second
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

// gate is what every request goes through. When the server refuses one, nobody asks for anything for a
// while, then one tries alone, and only when that works do the others follow, a few at a time. So a
// server that wants quiet gets it from the whole download and not just from one piece of it.
type gate struct {
	most int

	mu      sync.Mutex
	change  chan struct{} // closed at every change
	limit   int
	busy    int
	level   int       // the next wait is 1, 2, 4 ... seconds
	row     int       // refusals since something last worked
	good    int       // what worked since the last refusal
	until   time.Time // when it opens again
	refused time.Time // when it closed
	why     error
}

func newGate(most int) *gate { return &gate{most: most, limit: most, change: make(chan struct{})} }

func (g *gate) changed() {
	close(g.change)
	g.change = make(chan struct{})
}

func (g *gate) enter(ctx context.Context) (began time.Time, err error) {
	for {
		if ctx.Err() != nil {
			return began, ctx.Err()
		}
		g.mu.Lock()
		limit, wait := g.limit, time.Until(g.until)
		if g.row > 0 {
			limit = 1
		}
		if wait <= 0 && g.busy < limit {
			g.busy++
			g.mu.Unlock()
			return time.Now(), nil
		}
		change := g.change
		g.mu.Unlock()
		if wait <= 0 {
			wait = time.Hour
		}
		t := time.NewTimer(wait)
		select {
		case <-change:
		case <-t.C:
		case <-ctx.Done():
		}
		t.Stop()
	}
}

func (g *gate) leave() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.busy--
	g.changed()
}

// well is told of what worked. When it began before the last refusal it says nothing of what is now.
func (g *gate) well(began time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if began.Before(g.refused) {
		return
	}
	if g.good++; g.good%10 == 0 {
		g.level = max(g.level-1, 0)
	}
	if g.row > 0 || g.good%5 == 0 {
		g.limit = min(g.limit+1, g.most)
	}
	g.row = 0
	g.changed()
}

// refuse closes the gate. Requests that were already under way when it last closed count as the same
// refusal. It returns how many there were in a row.
func (g *gate) refuse(began time.Time, err error) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	now, wait := time.Now(), time.Duration(0)
	if !began.Before(g.refused) {
		wait = min(second<<g.level, maxWait*second)
		g.level = min(g.level+1, 5)
		g.row, g.good, g.refused, g.why = g.row+1, 0, now, err
		g.limit = max(g.limit/2, 1)
	}
	var s *status
	if errors.As(err, &s) {
		wait = max(wait, s.after)
	}
	if t := now.Add(wait); t.After(g.until) {
		g.until = t
	}
	g.changed()
	return g.row
}

// closed says what the gate is closed for, and for how much longer.
func (g *gate) closed() (why error, left time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if left = time.Until(g.until); left <= 0 {
		return nil, 0
	}
	return g.why, left
}
