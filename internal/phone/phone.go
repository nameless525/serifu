// Package phone is Serifu inside an app of a phone or tablet: how the app starts it and hears from it.
// The app shows the page in a web view and does what only the system can do. See docs/SPEC.md, section 17.
package phone

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
	_ "time/tzdata" // a phone's own list isn't always where Go looks

	"serifu/internal/host"
	"serifu/internal/model"
	"serifu/internal/serve"
)

// Config comes from the app. All folders are the app's own.
type Config struct {
	State    string `json:"state"`    // the library and the settings
	Tools    string `json:"tools"`    // ani-cli, as it came with the app
	Videos   string `json:"videos"`   // downloads
	Pictures string `json:"pictures"` // saved ones, until the app has taken them
	Temp     string `json:"temp"`     // emptied at the start
	System   string `json:"system"`   // "android" or "ios"
	Name     string `json:"name"`     // "This phone" or "This tablet"
	Zone     string `json:"zone"`     // like "Europe/Berlin"
	Version  string `json:"version"`
	Port     int    `json:"port,omitempty"` // 0 is the usual one
	Demo     bool   `json:"demo,omitempty"`
}

// Phone is one Serifu. An app has one for as long as it runs.
type Phone struct {
	mu     sync.Mutex
	ready  bool
	key    string
	port   int
	server *serve.Server
	stop   context.CancelFunc

	news chan []byte // for Next

	jobsMu sync.Mutex
	jobs   map[string]*model.Download // the ones that are not finished
}

func New() *Phone {
	return &Phone{key: rand.Text(), news: make(chan []byte, 64), jobs: map[string]*model.Download{}}
}

// Start starts Serifu, or makes sure that it still answers. The app calls it at the start and whenever it
// comes back to the front. The answer is the address to open, and the same for as long as Serifu runs.
func (p *Phone) Start(c Config) (address string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.server != nil {
		if p.answers() {
			return p.address(), nil
		}
		if err := p.server.Reopen(); err == nil && p.answers() {
			return p.address(), nil
		}
		p.end()
	}
	if !p.ready {
		if err := p.prepare(c); err != nil {
			return "", err
		}
		p.ready = true
	}
	ctx, stop := context.WithCancel(context.Background())
	s, err := serve.Start(ctx, serve.Config{Port: cmp.Or(p.port, c.Port), AnyPort: true, State: c.State, Demo: c.Demo, Version: c.Version,
		Window: true, App: c.System, Key: p.key, OnDownload: p.download})
	if err != nil {
		stop()
		return "", err
	}
	p.server, p.stop, p.port = s, stop, s.Port()
	return p.address(), nil
}

// prepare is for what holds as long as the app runs.
func (p *Phone) prepare(c Config) error {
	for _, dir := range []string{c.State, c.Tools, c.Videos, c.Pictures, c.Temp} {
		if !filepath.IsAbs(dir) {
			return errors.New("a folder is missing")
		}
	}
	empty(c.Temp)
	for _, dir := range []string{c.State, c.Videos, c.Pictures, c.Temp} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	serve.OpenLog(c.State)
	setZone(c.Zone)
	// Nothing else here goes by these two.
	os.Setenv("TMPDIR", c.Temp)
	os.Setenv("HOME", c.State)
	host.SetPhone(host.Phone{Name: cmp.Or(c.Name, "This phone"), Tools: c.Tools, Videos: c.Videos, Pictures: c.Pictures,
		Open:   func(target string) error { return p.tell(map[string]any{"type": "open", "target": target}) },
		Reveal: func(file string) error { return p.tell(map[string]any{"type": "file", "file": file}) },
	})
	return nil
}

func (p *Phone) address() string { return p.server.URL() + "/?key=" + p.key }

// answers says whether the server can be reached.
func (p *Phone) answers() bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, p.server.URL()+"/api/health", nil)
	if err != nil {
		return false
	}
	r.AddCookie(&http.Cookie{Name: "serifu", Value: p.key})
	resp, err := (&http.Transport{DisableKeepAlives: true}).RoundTrip(r)
	if err != nil {
		slog.Info("does not answer", "err", err)
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

const farewell = 4 * time.Second // the server itself takes no more than half of it

// Stop saves everything and ends Serifu.
func (p *Phone) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.server != nil {
		p.end()
	}
}

func (p *Phone) end() {
	p.stop()
	done := make(chan struct{})
	go func(s *serve.Server) { defer close(done); s.Wait() }(p.server)
	select {
	case <-done:
	case <-time.After(farewell):
		slog.Warn("did not end in time")
	}
	p.server, p.stop = nil, nil
}

// Next waits for something the app should know, and returns it as JSON:
//
//	{"type":"open","target":"https://..."}     show this address, or folder
//	{"type":"file","file":"/..."}              offer what can be done with it
//	{"type":"downloads","n":2,"title":"...","ep":"3","pct":41.5,"held":false}
//	                                           how many are under way or waiting, and the one at work or next.
//	                                           The app stays awake until n is 0
//	{"type":"downloaded","key":"...","title":"...","ep":"3"}
//	{"type":"undownloaded","key":"...","title":"...","ep":"3","error":"..."}
func (p *Phone) Next() []byte { return <-p.news }

var errDeaf = errors.New("the app doesn't listen")

func (p *Phone) tell(v map[string]any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	select {
	case p.news <- data:
		return nil
	default: // it is stuck, and nothing here may wait for it
		return errDeaf
	}
}

// download follows the queue. It is called under the queue's lock.
func (p *Phone) download(key string, d *model.Download) {
	p.jobsMu.Lock()
	defer p.jobsMu.Unlock()
	was := p.jobs[key]
	delete(p.jobs, key)
	if was == nil && (d == nil || d.State != "queued" && d.State != "finding" && d.State != "downloading") {
		return // nothing that anybody is waiting for
	}
	switch {
	case d == nil:
	case d.State == "done":
		p.tell(map[string]any{"type": "downloaded", "key": key, "title": d.Title.Main, "ep": d.Ep})
	case d.State == "failed":
		p.tell(map[string]any{"type": "undownloaded", "key": key, "title": d.Title.Main, "ep": d.Ep, "error": d.Error})
	case d.State != "cancelled":
		copied := *d
		p.jobs[key] = &copied
	}
	p.tell(p.progress())
}

func (p *Phone) progress() map[string]any {
	v := map[string]any{"type": "downloads", "n": len(p.jobs)}
	for _, d := range p.jobs {
		if d.State == "queued" && v["title"] != nil {
			continue
		}
		v["title"], v["ep"], v["held"] = d.Title.Main, d.Ep, d.Held
		if d.Pct != nil {
			v["pct"] = *d.Pct
		}
		if d.State != "queued" {
			break
		}
	}
	return v
}

// empty deletes what an earlier run left when the system ended it.
func empty(dir string) {
	left, _ := filepath.Glob(filepath.Join(dir, "serifu-*"))
	for _, f := range left {
		os.RemoveAll(f)
	}
}

// setZone tells Go where the phone is. Go only finds that out by itself on a computer.
func setZone(name string) {
	if name == "" || name == time.Local.String() {
		return
	}
	if l, err := time.LoadLocation(name); err == nil {
		time.Local = l
	}
}
