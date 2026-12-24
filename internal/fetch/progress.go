package fetch

import (
	"cmp"
	"sync"
	"time"
)

// Progress is told a few times a second, from one goroutine.
type Progress struct {
	Pct           float64
	Bytes, Total  int64 // Total is 0 while nothing is known
	Guess         bool  // Total is one
	Rate          float64
	Left          time.Duration // -1 when it can't be said
	Piece, Pieces int           // how many are here. 0 of 0 for a plain file
	Trouble       error         // why nothing is asked for at the moment
	Wait          time.Duration // and for how much longer
}

const (
	tellEvery = 250 * time.Millisecond
	rateOver  = 20 // of those
)

// report tells how it goes until the returned function is called.
func (g *fetcher) report(tracks *[]*track) (stop func()) {
	if g.Tell == nil {
		return func() {}
	}
	type sample struct {
		at    time.Time
		bytes int64
	}
	past := []sample{{time.Now(), 0}}
	var last Progress
	var told time.Time
	tell := func(end bool) {
		now := time.Now()
		g.mu.Lock()
		p := g.count(*tracks)
		g.mu.Unlock()
		if why, wait := g.gate.closed(); why != nil && !end {
			if now.Sub(told) >= second {
				told = now
				p := last
				p.Trouble, p.Wait = why, wait
				g.Tell(p)
			}
			past = append(past[:0], sample{now, p.Bytes})
			return
		}
		if past = append(past, sample{now, p.Bytes}); len(past) > rateOver {
			past = past[1:]
		}
		if p.Pieces == 0 && p.Total == 0 || p.Bytes == last.Bytes && p.Piece == last.Piece {
			return
		}
		p.Pct, p.Left = max(p.Pct, last.Pct), -1
		if t := now.Sub(past[0].at).Seconds(); t > 0 && p.Bytes > past[0].bytes {
			p.Rate = float64(p.Bytes-past[0].bytes) / t
			if p.Total > 0 {
				p.Left = time.Duration(float64(max(p.Total-p.Bytes, 0)) / p.Rate * float64(time.Second))
			}
		}
		last = p
		g.Tell(p)
	}
	done, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		tick := time.NewTicker(tellEvery)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				tell(false)
			case <-done:
				tell(true)
				return
			}
		}
	}()
	return sync.OnceFunc(func() { close(done); <-ended })
}

// count adds up what is here. How much there will be is judged by the pieces that are.
func (g *fetcher) count(tracks []*track) (p Progress) {
	p.Bytes, p.Piece = g.bytes.Load(), int(g.pieces.Load())
	total := 0.0
	for _, t := range tracks {
		if t.plain {
			total += float64(t.size)
			continue
		}
		p.Guess = true
		p.Pieces += t.count
		t.mu.Lock()
		if t.shown > 0 {
			total += float64(t.got) / t.shown * cmp.Or(t.seconds, t.shown)
		}
		t.mu.Unlock()
	}
	if p.Total = int64(total); p.Total > 0 {
		p.Pct = min(float64(p.Bytes)/total*100, 100)
	}
	return p
}
