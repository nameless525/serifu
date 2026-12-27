package anicli

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"serifu/internal/model"
	"serifu/internal/store"
)

const (
	maxRuns  = 2
	maxTries = 3
	runLimit = 45 * time.Second
)

// Driver finds episodes with ani-cli, at most two at a time. A person always goes ahead of a
// prefetch, and stops one if there is no room.
type Driver struct {
	Path  func() string // where ani-cli is, "" when it is missing
	Store *store.Store

	mu      sync.Mutex
	running map[*ticket]bool
	freed   chan struct{} // closed and replaced whenever a place opens
	waiting int           // people waiting for a place
}

type ticket struct {
	urgent *atomic.Bool
	cancel context.CancelFunc
}

// enter waits for a place. The returned function gives it back.
func (d *Driver) enter(ctx context.Context, urgent *atomic.Bool, cancel context.CancelFunc) (func(), error) {
	t := &ticket{urgent, cancel}
	queued := false
	d.mu.Lock()
	defer func() {
		if queued {
			d.waiting--
		}
		d.mu.Unlock()
	}()
	for {
		if d.running == nil {
			d.running, d.freed = map[*ticket]bool{}, make(chan struct{})
		}
		mine := urgent.Load()
		if mine && !queued {
			queued = true
			d.waiting++
		}
		room := len(d.running) < maxRuns
		if !mine { // one guess at a time, and never in front of a person
			room = room && d.waiting == 0
			for o := range d.running {
				room = room && o.urgent.Load()
			}
		}
		if room {
			d.running[t] = true
			return func() {
				d.mu.Lock()
				delete(d.running, t)
				close(d.freed)
				d.freed = make(chan struct{})
				d.mu.Unlock()
			}, nil
		}
		if mine {
			for o := range d.running {
				if !o.urgent.Load() {
					o.cancel()
					break
				}
			}
		}
		freed := d.freed
		d.mu.Unlock()
		select {
		case <-freed:
		case <-time.After(100 * time.Millisecond): // a waiting prefetch may have become urgent
		case <-ctx.Done():
			d.mu.Lock()
			return nil, ctx.Err()
		}
		d.mu.Lock()
	}
}

// Find runs ani-cli until it has the right show, which nearly always takes one run. A quick run
// that comes to nothing is repeated plainly, so being quick can cost time but never an episode.
func (d *Driver) Find(ctx context.Context, q Query) (*Result, error) {
	script := d.Path()
	if script == "" {
		return nil, ErrMissing
	}
	w := d.way(script)
	if q.Plain {
		w = d.plain()
	}
	r, err := d.look(ctx, script, q, w)
	plays := func() bool { return err == nil && (q.Plays == nil || q.Plays(r)) }
	if plays() || !r.Quick || ctx.Err() != nil || err == ErrTimeout || errors.Is(err, context.Canceled) {
		return r, err
	}
	slog.Info("asking ani-cli again, without shortcuts", "id", q.ID, "ep", q.Ep, "err", err)
	d.shelf().forget(q.ID)
	r, err = d.look(ctx, script, q, d.plain())
	if plays() {
		d.shelf().distrust(script)
	}
	return r, err
}

// way is how ani-cli is run.
type way struct {
	quick  bool // Serifu answers for some of what it asks
	within bool // its script runs in this process
	proven bool // as it did before
}

// way is the quickest one that works. When being quick has not worked out, that was the shell's fault as
// long as it had not proven itself with this script.
func (d *Driver) way(script string) way {
	if os.Getenv("SERIFU_PLAIN") == "1" {
		return d.plain()
	}
	w := way{quick: d.quick(script), within: within(script)}
	w.proven = w.within && d.shelf().trusts(script)
	w.within = w.within && (w.quick || w.proven || inside)
	return w
}

// plain leaves everything to ani-cli and the system's programs. On a phone there are none.
func (d *Driver) plain() way { return way{within: inside, proven: inside} }

// quick says whether Serifu may answer for some of what ani-cli asks.
func (d *Driver) quick(script string) bool {
	return os.Getenv("SERIFU_PLAIN") != "1" && !d.shelf().distrusts(script)
}

// shed is where stand-ins are kept that are not made anew for each run.
func (d *Driver) shed() string { return filepath.Join(d.Store.Dir(), StandIns) }

func (d *Driver) shelf() shelf { return shelf{filepath.Join(d.Store.Dir(), Pages)} }

// look waits for a place and searches once. The result is never nil: it may hold the list of
// episodes even when the episode itself was not found.
func (d *Driver) look(ctx context.Context, script string, q Query, w way) (*Result, error) {
	r := &Result{}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	leave, err := d.enter(ctx, q.Urgent, cancel)
	if err != nil {
		return r, err
	}
	defer leave()
	ctx, stop := context.WithTimeoutCause(ctx, runLimit, ErrTimeout)
	defer stop()
	if err := d.search(ctx, script, q, w, r); err != nil {
		if errors.Is(context.Cause(ctx), ErrTimeout) {
			err = ErrTimeout
		}
		return r, err
	}
	_, r.Agent = Script(script)
	return r, nil
}

// search retries with the next likeliest candidate, or the next name, when ani-cli turns out to
// have picked another show.
func (d *Driver) search(ctx context.Context, script string, q Query, way way, r *Result) error {
	w := want{Names: q.Names, Ep: q.Ep}
	names := q.Names
	if p, ok := d.Store.Pick(q.ID); ok && p.Title != "" {
		w.Learned, w.Nth = p.Title, p.Nth
		names = append([]string{p.Query}, names...)
	}
	queries := searchable(names)
	a := runArgs{mode: q.Mode, env: []string{"ANI_CLI_PLAYER=debug"}, quick: way.quick, stand: way.quick, within: way.within, proven: way.proven, spotted: q.Spotted, shed: d.shed()}
	if way.quick {
		a.env = append(a.env, "LC_ALL=C") // sed and grep are slow with anything else, and the bytes are the same
		if !q.Fresh {
			a.pages = d.shelf().pages(q)
		}
	}
	var last error = ErrNoMatch
	for try := 0; try < maxTries && len(queries) > 0; try++ {
		a.query, a.want = queries[0], w
		o, err := run(ctx, script, a)
		if err != nil {
			return err
		}
		r.Quick = r.Quick || o.old || o.fresh || o.stood && (o.id == 0 || o.id == q.ID) // which show it was has nothing to do with the servers
		_, score := choose(o.menu, w)
		certain := o.picked != "" && score >= sure
		switch {
		case o.err == nil && len(o.links) > 0 && (o.id == q.ID || o.id == 0 && certain):
			r.Eps = o.eps
			if o.picked != "" {
				_, title, _ := strings.Cut(o.picked, " ")
				d.Store.LearnPick(q.ID, store.Pick{Query: queries[0], Title: title, Nth: nth(o.menu, o.picked)})
			}
			d.shelf().keep(q.ID, o)
			if o.fresh {
				d.shelf().trust(script)
			}
			if len(o.eps) == 1 && o.eps[0] != q.Ep { // the lone episode was not the one asked for
				return ErrNotOut
			}
			r.Links = o.links
			return nil
		case o.err == nil && len(o.links) == 0:
			return model.Err("unknown", "ani-cli's answer made no sense.", "It may have changed. Update ani-cli and Serifu.")
		case o.err == ErrNoMatch:
			queries = queries[1:]
			continue
		case o.err == ErrNotOut && certain:
			r.Eps = o.eps
			return ErrNotOut
		case o.err != nil && o.err != ErrNotOut:
			return o.err
		}
		// Either the id says it is another show, or the episode is missing from a show we were not
		// sure about.
		slog.Debug("ani-cli picked another show", "want", q.ID, "got", o.id, "line", o.picked)
		if o.err == ErrNotOut {
			last = ErrNotOut
		}
		if o.picked == "" {
			queries = queries[1:]
			continue
		}
		w.Skip = append(w.Skip, o.picked)
		if _, next := choose(o.menu, w); next < plausible {
			queries, w.Skip = queries[1:], nil
		}
		if p := o.pages[0]; p.key != "" {
			a.pages = []page{p} // the same search again, seconds later
		}
	}
	return last
}

// searchable keeps the names ani-cli's source can search by, without near duplicates.
func searchable(names []string) []string {
	var out []string
	for _, n := range names {
		n = cleanQuery(n)
		if !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, n) }) {
			out = append(out, n)
		}
	}
	return out
}
