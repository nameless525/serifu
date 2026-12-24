package downloads

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"serifu/internal/model"
)

type fake struct {
	mu   sync.Mutex
	most int
	now  int
}

func (f *fake) Run(ctx context.Context, j Job, progress func(Update)) (Saved, error) {
	f.mu.Lock()
	f.now++
	f.most = max(f.most, f.now)
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.now--; f.mu.Unlock() }()
	pct := 50.0
	progress(Update{State: "downloading", Pct: &pct, Speed: "1 MB/s"})
	switch j.Ep {
	case "9":
		<-ctx.Done()
		return Saved{}, ctx.Err()
	case "8":
		return Saved{}, model.Err("no_sources", "Nothing there.", "")
	}
	file := filepath.Join(j.Dir, "Show", "Episode "+j.Ep+".mp4")
	os.MkdirAll(filepath.Dir(file), 0o755)
	err := os.WriteFile(file, []byte("12345"), 0o600)
	if j.Ep == "7" { // finishes in the moment it is stopped
		<-ctx.Done()
	}
	return Saved{File: file}, err
}

func job(ep string) Job { return Job{Download: model.Download{ID: 1, Ep: ep, Mode: model.Sub}} }

func wait(t *testing.T, q *Queue, key, state string) model.Download {
	t.Helper()
	for range 200 {
		for _, d := range q.List() {
			if d.Key == key && d.State == state {
				return d
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s never became %s: %+v", key, state, q.List())
	return model.Download{}
}

func TestQueue(t *testing.T) {
	dir := t.TempDir()
	f, file := &fake{}, filepath.Join(dir, "Show", "Episode 1.mp4")
	path := filepath.Join(dir, "downloads.json")
	in := func() string { return dir }
	q := Open(path, f, in)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { q.Start(ctx); close(done) }()
	for _, ep := range []string{"1", "2", "8", "9"} {
		q.Add(job(ep))
	}
	q.Add(job("1")) // twice is once
	if d := wait(t, q, "1-1-sub", "done"); d.Bytes != 5 || *d.Pct != 100 || d.File != file || d.Speed != "" {
		t.Errorf("%+v", d)
	}
	if d := wait(t, q, "1-8-sub", "failed"); d.Error != "Nothing there." {
		t.Errorf("%+v", d)
	}
	wait(t, q, "1-9-sub", "downloading")
	q.Remove("1-9-sub", false)
	wait(t, q, "1-9-sub", "cancelled")
	q.Retry("1-9-sub")
	wait(t, q, "1-9-sub", "downloading")
	if len(q.List()) != 4 || f.most != 1 {
		t.Errorf("%d in the list, %d at once", len(q.List()), f.most)
	}
	q.Remove("1-1-sub", false)
	if _, err := os.Stat(file); err != nil || len(q.List()) != 3 {
		t.Error("removing an entry must leave its file")
	}
	stop()
	<-done

	// The one that was running when Serifu closed goes back in the queue.
	again := Open(path, f, in)
	states := map[string]string{}
	for _, d := range again.List() {
		states[d.Key] = d.State
	}
	if states["1-9-sub"] != "queued" || states["1-2-sub"] != "done" {
		t.Errorf("%v", states)
	}
	if again.Remove("nope", true) == nil || again.Retry("nope") == nil || again.Reveal("nope") == nil {
		t.Error("an unknown key should be refused")
	}
}
