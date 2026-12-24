// Package downloads runs one download at a time and remembers them all.
package downloads

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"serifu/internal/fsx"
	"serifu/internal/host"
	"serifu/internal/model"

	"encoding/json"
)

// Job is a download and what is needed to run it again.
type Job struct {
	model.Download
	Names   []string `json:"names"`
	Seconds float64  `json:"seconds,omitempty"` // expected length, for progress
	// Show lets the episode be played with no network and nothing cached. Its Names are the ones above.
	Show *model.Show `json:"show,omitempty"`

	Dir  string `json:"dir,omitempty"`  // the download folder as it was then; File is inside
	Subs string `json:"subs,omitempty"` // a subtitle file next to File
	Film *Film  `json:"film,omitempty"` // nil while nobody has looked
}

// Update is progress from a runner. Zero values mean unknown.
type Update struct {
	State      string // "finding" or "downloading"
	Pct        *float64
	Speed, ETA string
	Held       bool // the server sends nothing right now, and is being left alone for a moment
}

// Saved is what a finished download left in the folder.
type Saved struct {
	File string
	Subs string // "" when they are inside File, or there are none
	Film *Film  // nil when it is not known
}

// Runner downloads one episode into j.Dir.
type Runner interface {
	Run(ctx context.Context, j Job, progress func(Update)) (Saved, error)
}

// List is the name of the file with the list, in the library.
const List = "downloads.json"

type Queue struct {
	path   string
	runner Runner
	dir    func() string // where new downloads go
	notify func(key string, d *model.Download)

	mu     sync.Mutex
	jobs   []*Job
	active string
	cancel context.CancelFunc
	wake   chan struct{}
}

func Open(path string, r Runner, dir func() string) *Queue {
	q := &Queue{path: path, runner: r, dir: dir, notify: func(string, *model.Download) {}, wake: make(chan struct{}, 1)}
	if err := fsx.ReadJSON(path, &q.jobs); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("set aside an unreadable file", "file", path, "err", err)
		_ = os.Rename(path, path+".bad")
		q.jobs = nil
	}
	seen := map[string]bool{}
	q.jobs = slices.DeleteFunc(q.jobs, func(j *Job) bool {
		if j == nil || j.ID <= 0 || !model.ValidEp(j.Ep) || !j.Mode.Valid() {
			return true
		}
		j.Key = Key(j.ID, j.Ep, j.Mode) // it names a directory that gets emptied, so it is not read from the file
		again := seen[j.Key]
		seen[j.Key] = true
		return again
	})
	newest := map[string]*Job{}
	for _, j := range q.jobs {
		if j.State == "finding" || j.State == "downloading" { // Serifu closed in the middle
			j.State, j.Pct, j.Speed, j.ETA, j.Held = "queued", nil, "", "", false
		}
		// Sub and dub once had the same name, so the later one is what the file holds.
		if old := newest[j.File]; j.File != "" && (old == nil || j.At >= old.At) {
			newest[j.File] = j
		}
	}
	for _, j := range newest {
		q.own(j)
	}
	return q
}

// Notify sets who hears about changes. Call it before Start. f is called with the queue locked, so
// that news arrives in order; it must not wait or call back.
func (q *Queue) Notify(f func(key string, d *model.Download)) { q.notify = f }

func Key(id int, ep string, mode model.Mode) string { return fmt.Sprintf("%d-%s-%s", id, ep, mode) }

// save writes the list. The caller holds the lock.
func (q *Queue) save() {
	if data, err := json.Marshal(q.jobs); err == nil {
		if err := fsx.WriteAtomic(q.path, data, 0o600); err != nil {
			slog.Error("could not save", "file", q.path, "err", err)
		}
	}
}

func (q *Queue) find(key string) *Job {
	for _, j := range q.jobs {
		if j.Key == key {
			return j
		}
	}
	return nil
}

// own makes a file belong to one download only. The caller holds the lock.
func (q *Queue) own(j *Job) {
	for _, x := range q.jobs {
		if x != j && j.File != "" && x.File == j.File {
			x.forget()
		}
	}
}

// view is a download as the page sees it.
func (j *Job) view() model.Download {
	d := j.Download
	d.Missing = j.State == "done" && !j.here()
	return d
}

// tell sends a download to the page. The caller holds the lock.
func (q *Queue) tell(j *Job) {
	d := j.view()
	q.notify(d.Key, &d)
}

func (q *Queue) List() []model.Download {
	jobs := q.all()
	out := make([]model.Download, len(jobs))
	for i := range jobs {
		out[i] = jobs[i].view() // asks the disk, which may be slow, so not under the lock
	}
	return out
}

func (q *Queue) all() []Job {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]Job, len(q.jobs))
	for i, j := range q.jobs {
		out[i] = *j
	}
	return out
}

func (q *Queue) nudge() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// Add queues an episode. One that is already waiting, running or here is left alone.
func (q *Queue) Add(j Job) {
	j.Key, j.State, j.At = Key(j.ID, j.Ep, j.Mode), "queued", time.Now().Unix()
	q.mu.Lock()
	if old := q.find(j.Key); old != nil {
		if !old.again() {
			q.mu.Unlock()
			return
		}
		q.jobs = slices.DeleteFunc(q.jobs, func(x *Job) bool { return x == old })
	}
	q.jobs = append(q.jobs, &j)
	q.save()
	q.tell(&j)
	q.mu.Unlock()
	q.nudge()
}

// again says whether a download may start over.
func (j *Job) again() bool {
	return j.State == "failed" || j.State == "cancelled" || j.State == "done" && !j.here()
}

// Remove cancels a running or waiting download, and forgets any other. A finished file stays, unless
// file is set: then it is deleted for good, and when that can't be done nothing is forgotten either.
func (q *Queue) Remove(key string, file bool) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	j := q.find(key)
	if j == nil {
		return errGone
	}
	if q.active == key {
		q.cancel()
	}
	if j.waits() {
		j.State, j.Pct, j.Speed, j.ETA, j.Held = "cancelled", nil, "", "", false
		q.save()
		q.tell(j)
		return nil
	}
	if file && j.File != "" {
		if err := j.erase(q.dir()); err != nil {
			return err
		}
	}
	q.jobs = slices.DeleteFunc(q.jobs, func(x *Job) bool { return x == j })
	q.save()
	q.notify(key, nil)
	return nil
}

func (q *Queue) Retry(key string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	j := q.find(key)
	if j == nil {
		return errGone
	}
	if !j.again() {
		return nil
	}
	j.forget()
	j.State, j.Pct, j.Error, j.At = "queued", nil, "", time.Now().Unix()
	q.save()
	q.tell(j)
	q.nudge()
	return nil
}

// Reveal shows a finished file in the system's file manager.
func (q *Queue) Reveal(key string) error {
	q.mu.Lock()
	j := q.find(key)
	file := ""
	if j != nil {
		file = j.File
	}
	q.mu.Unlock()
	if file == "" {
		return model.Err("not_found", "That download has no file yet.", "")
	}
	if _, err := os.Stat(file); err != nil {
		return errMoved
	}
	return host.Reveal(file)
}

// Busy is how many downloads are under way or waiting.
func (q *Queue) Busy() (n int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		if j.waits() {
			n++
		}
	}
	return n
}

func (j *Job) waits() bool {
	return j.State == "queued" || j.State == "finding" || j.State == "downloading"
}

// Start works through the queue until ctx ends.
func (q *Queue) Start(ctx context.Context) {
	for {
		q.mu.Lock()
		i := slices.IndexFunc(q.jobs, func(j *Job) bool { return j.State == "queued" })
		if i < 0 {
			q.mu.Unlock()
			select {
			case <-q.wake:
				continue
			case <-ctx.Done():
				return
			}
		}
		j := q.jobs[i]
		run, cancel := context.WithCancel(ctx)
		q.active, q.cancel = j.Key, cancel
		j.State, j.Dir = "finding", q.dir()
		job := *j
		q.tell(j)
		q.mu.Unlock()
		q.work(run, j, job)
		cancel()
		if ctx.Err() != nil {
			return
		}
	}
}

func (q *Queue) work(ctx context.Context, j *Job, job Job) {
	var sent time.Time
	saved, err := q.runner.Run(ctx, job, func(u Update) {
		q.mu.Lock()
		defer q.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		moved := u.State != j.State || u.Held != j.Held
		j.State, j.Pct, j.Speed, j.ETA, j.Held = u.State, u.Pct, u.Speed, u.ETA, u.Held
		if moved || time.Since(sent) > 250*time.Millisecond { // yt-dlp prints far more often than anyone reads
			sent = time.Now()
			q.tell(j)
		}
	})
	q.mu.Lock()
	defer q.mu.Unlock()
	q.active = ""
	if ctx.Err() != nil { // cancelled by Remove, or Serifu is closing and will pick it up next time
		if err == nil && j.State == "cancelled" { // at the very last moment, with the file already in place
			job.File, job.Subs = saved.File, saved.Subs
			_ = job.erase(job.Dir)
		}
		q.save()
		return
	}
	j.Speed, j.ETA, j.Held, j.At = "", "", false, time.Now().Unix()
	if err != nil {
		j.State, j.Pct, j.Error = "failed", nil, model.AsError(err).Message
		slog.Warn("download failed", "key", j.Key, "err", err)
	} else {
		full := 100.0
		j.State, j.Pct, j.Error = "done", &full, ""
		j.File, j.Subs, j.Film = saved.File, saved.Subs, saved.Film
		if i, err := os.Stat(j.File); err == nil {
			j.Bytes = i.Size()
		}
		q.own(j)
	}
	q.save()
	q.tell(j)
}
