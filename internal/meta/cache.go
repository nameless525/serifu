// Package meta fetches and caches everything known about a show: AniList, ani.zip, AniSkip, Jikan.
package meta

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"serifu/internal/fsx"
)

const maxInMemory = 256

// Cache serves what it has at once and refreshes behind the caller's back when it is old.
type Cache struct {
	dir string
	// Fresh is called with the key after a background refresh brought new data.
	Fresh func(key string)

	mu     sync.Mutex
	items  map[string]*item
	flying map[string]*flight
}

type item struct {
	at   time.Time
	val  any
	used time.Time
}

type flight struct {
	done chan struct{}
	val  any
	err  error
}

type onDisk[T any] struct {
	At int64 `json:"at"`
	V  T     `json:"v"`
}

func NewCache(dir string) *Cache {
	return &Cache{dir: dir, items: map[string]*item{}, flying: map[string]*flight{}}
}

func (c *Cache) path(key string) string {
	exact := true
	name := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.':
			return r
		case r != '/':
			exact = false
		}
		return '_'
	}, key)
	if !exact || len(name) > 60 {
		h := fnv.New64a()
		h.Write([]byte(key))
		name = name[:min(len(name), 20)] + "-" + strconv.FormatUint(h.Sum64(), 36)
	}
	return filepath.Join(c.dir, name+".json")
}

// Peek returns what is cached, however old, without touching the network.
func Peek[T any](c *Cache, key string) (v T, at time.Time, ok bool) {
	c.mu.Lock()
	it := c.items[key]
	if it != nil {
		it.used = time.Now()
	}
	c.mu.Unlock()
	if it == nil {
		var d onDisk[T]
		if fsx.ReadJSON(c.path(key), &d) != nil {
			return v, at, false
		}
		it = c.put(key, d.V, time.Unix(d.At, 0))
	}
	v, ok = it.val.(T)
	return v, it.at, ok
}

func (c *Cache) put(key string, v any, at time.Time) *item {
	it := &item{at: at, val: v, used: time.Now()}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.items) >= maxInMemory {
		oldest := ""
		for k, i := range c.items {
			if oldest == "" || i.used.Before(c.items[oldest].used) {
				oldest = k
			}
		}
		delete(c.items, oldest)
	}
	c.items[key] = it
	return it
}

// Get returns the cached value if there is one, refreshing it in the background when older than
// ttl, or always when ttl is 0. With nothing cached it waits for load. Callers asking for the same key share one load.
func Get[T any](ctx context.Context, c *Cache, key string, ttl time.Duration, load func(context.Context) (T, error)) (T, error) {
	v, at, ok := Peek[T](c, key)
	if ok {
		if old(at, ttl) {
			start(c, key, load, true)
		}
		return v, nil
	}
	f := start(c, key, load, false)
	select {
	case <-f.done:
		if f.err != nil {
			return v, f.err
		}
		return f.val.(T), nil
	case <-ctx.Done():
		return v, ctx.Err()
	}
}

// old says whether something needs refreshing. A time in the future comes from a clock that was
// wrong, and says nothing.
func old(at time.Time, ttl time.Duration) bool {
	age := time.Since(at)
	return age >= ttl || age < 0 // two looks at a clock may see the same time
}

// start loads in its own time, so a caller who leaves does not waste the work.
func start[T any](c *Cache, key string, load func(context.Context) (T, error), announce bool) *flight {
	c.mu.Lock()
	if f := c.flying[key]; f != nil {
		c.mu.Unlock()
		return f
	}
	f := &flight{done: make(chan struct{})}
	c.flying[key] = f
	c.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		v, err := load(ctx)
		f.val, f.err = v, err
		if err == nil {
			now := time.Now()
			c.put(key, v, now)
			if data, merr := json.Marshal(onDisk[T]{now.Unix(), v}); merr == nil {
				_ = fsx.WriteAtomic(c.path(key), data, 0o600)
			}
		}
		c.mu.Lock()
		delete(c.flying, key)
		c.mu.Unlock()
		close(f.done)
		if err == nil && announce && c.Fresh != nil {
			c.Fresh(key)
		}
	}()
	return f
}

// Prune deletes files nobody has refreshed for a while.
func (c *Cache) Prune(older time.Duration) {
	entries, _ := os.ReadDir(c.dir)
	for _, e := range entries {
		if i, err := e.Info(); err == nil && e.Name() != CardsFile && time.Since(i.ModTime()) > older {
			_ = os.Remove(filepath.Join(c.dir, e.Name()))
		}
	}
}
