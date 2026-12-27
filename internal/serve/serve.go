// Package serve is Serifu without a window: the server, and everything behind it. Every way to start
// Serifu goes through here.
package serve

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"serifu/internal/anicli"
	"serifu/internal/data"
	"serifu/internal/demo"
	"serifu/internal/doctor"
	"serifu/internal/door"
	"serifu/internal/downloads"
	"serifu/internal/external"
	"serifu/internal/host"
	"serifu/internal/meta"
	"serifu/internal/model"
	"serifu/internal/relay"
	"serifu/internal/server"
	"serifu/internal/store"
	"serifu/internal/subs"
)

// UsualPort is where Serifu answers unless it is told otherwise. What the page keeps in the browser
// belongs to this address.
const UsualPort = 4649

// Bridge is the first thing in every main. When ani-cli started this process, as its menu or under the
// name of another program, it does what was asked and exits.
func Bridge() {
	if anicli.IsBridge() {
		host.Std()
		os.Exit(anicli.Bridge(os.Getenv("SERIFU_RUN"), os.Args[1:], os.Stdin, os.Stdout))
	}
}

type Config struct {
	Port    int  // 0 means the usual one, and less than that any free one
	DevPort int  // pages from this local port are accepted too
	AnyPort bool // take any free port when Port is taken
	State   string
	AniCli  string // the one to use, "" to look for it
	Demo    bool
	Fault   string
	Version string
	App     string // "android" or "ios", see server.Options
	Key     string // has to come with every request, "" for none. See server.Options
	// OnDownload hears of what is waiting at the start, and then of every change to a download. It has to
	// return at once. d is nil for one that is deleted.
	OnDownload func(key string, d *model.Download)
	PhonesAt   string // address and port to let phones in at, "" for all addresses and the usual port. Port 0 is any free one
	Window     bool   // the page is in a window of ours that can't save pictures or choose folders itself
}

// Older says that a copy with another version has the library.
type Older struct{ URL, Version string }

func (e *Older) Error() string { return "Serifu " + e.Version + " is already running at " + e.URL }

type Server struct {
	url    string
	joined bool
	ln     *sturdy
	face   *server.Server
	queue  *downloads.Queue
	door   *door.Door
	done   chan struct{}
	err    error
}

// Start returns as soon as the page can be opened. ctx ends the server.
func Start(ctx context.Context, c Config) (*Server, error) {
	cleanup, err := c.place()
	if err != nil {
		return nil, err
	}
	lib, other, err := claim(ctx, c.State, c.Version)
	if err != nil {
		cleanup()
		return nil, err
	}
	if other != nil {
		cleanup()
		if other.version != c.Version {
			return nil, &Older{other.url, other.version}
		}
		s := &Server{url: other.url, joined: true, done: make(chan struct{})}
		go func() { defer close(s.done); released(ctx, c.State) }()
		return s, nil
	}
	s, err := c.start(ctx, lib, cleanup)
	if err != nil {
		lib.release()
		cleanup()
	}
	return s, err
}

func (c *Config) start(ctx context.Context, lib *library, cleanup func()) (*Server, error) {
	port := max(cmp.Or(c.Port, UsualPort), 0)
	ln, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil && c.AnyPort {
		ln, err = net.Listen("tcp4", "127.0.0.1:0")
	}
	if err != nil {
		return nil, fmt.Errorf("port %d is taken. Try --port with another number", port)
	}
	port = ln.Addr().(*net.TCPAddr).Port
	hardy := &sturdy{ln: ln, again: host.OnPhone()}

	o := server.Options{Version: c.Version, Demo: c.Demo, Port: port, Assets: data.Page(), Titles: data.Titles, Window: c.Window, App: c.App, Key: c.Key}
	if !host.OnPhone() {
		o.ChooseFolder = host.Chooser()
	}
	if c.DevPort > 0 {
		o.ExtraPorts = []int{c.DevPort}
	}
	build := c.real
	if c.Demo {
		build = c.demo
	}
	if err = build(&o); err == nil && !host.OnPhone() && c.App == "" {
		o.Door, err = c.door()
	}
	if err != nil {
		ln.Close()
		return nil, err
	}
	face, err := server.New(o)
	if err != nil {
		ln.Close()
		return nil, err
	}
	if o.Door != nil {
		o.Door.Changed = face.PhonesEvent
	}
	o.Downloads.Notify(func(key string, d *model.Download) {
		face.DownloadEvent(key, d)
		if c.OnDownload != nil {
			c.OnDownload(key, d)
		}
	})
	tools, _ := o.Doctor.(*doctor.Doctor)
	if tools != nil {
		tools.OnChange = face.DoctorEvent
	}

	if c.OnDownload != nil {
		for _, d := range o.Downloads.List() {
			c.OnDownload(d.Key, &d)
		}
	}

	ctx, stop := context.WithCancel(ctx)
	hs := &http.Server{Handler: face, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	face.Start(ctx)
	failed := make(chan error, 1)
	go func() { failed <- hs.Serve(hardy) }()
	if o.Door != nil {
		o.Door.Start(ctx, face.Guests())
	}
	lib.publish(port)
	if tools != nil {
		go tools.Watch(ctx) // versions take a moment, so they follow later
	}
	idle := make(chan struct{})
	go func() { o.Downloads.Start(ctx); close(idle) }()

	s := &Server{url: address(port), ln: hardy, face: face, queue: o.Downloads, door: o.Door, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		defer cleanup()
		defer lib.release()
		select {
		case err := <-failed:
			s.err = err
		case <-ctx.Done():
		}
		stop()         // the rest still has to be closed and saved
		lib.publish(0) // whoever comes now waits for the library instead
		quit, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if o.Door != nil {
			o.Door.Stop(quit)
		}
		hs.Shutdown(quit)
		<-idle
		face.Wait()
		o.Meta.Flush()
		s.err = cmp.Or(s.err, o.Store.Flush())
	}()
	return s, nil
}

// door is where phones come in. It stays closed until somebody turns it on.
func (c *Config) door() (*door.Door, error) {
	d := door.Config{Dir: c.State}
	if c.PhonesAt != "" {
		at, port, err := net.SplitHostPort(c.PhonesAt)
		n, perr := strconv.ParseUint(cmp.Or(port, "x"), 10, 16)
		if err != nil || perr != nil || at != "" && net.ParseIP(at).To4() == nil {
			return nil, fmt.Errorf("%q is no address with a port, like 192.168.1.5:%d", c.PhonesAt, door.UsualPort)
		}
		d.Port = cmp.Or(int(n), -1)
		if at != "0.0.0.0" {
			d.Host = at
		}
	}
	return door.Open(d), nil
}

func (s *Server) URL() string { return s.url }

// Port is the one that Serifu answers on.
func (s *Server) Port() int { return s.ln.Addr().(*net.TCPAddr).Port }

// Reopen listens anew. A phone that has put its app to sleep may take the port away without a word.
func (s *Server) Reopen() error { return s.ln.reopen() }

// Joined says that another copy has the library, and that this is its page.
func (s *Server) Joined() bool { return s.joined }

// Downloading is how many downloads are under way or waiting.
func (s *Server) Downloading() int {
	if s.joined {
		return 0
	}
	return s.queue.Busy()
}

// Watching is the names of the phones that are being sent an episode.
func (s *Server) Watching() []string {
	if s.joined || s.door == nil {
		return nil
	}
	return s.door.Watching()
}

// Viewers is how many pages are open on this computer.
func (s *Server) Viewers() int {
	if s.joined {
		return 0
	}
	return s.face.Viewers()
}

// Wait returns when ctx is done and all is saved. For one that has joined it returns when the other copy
// is gone too, and then Start would get the library.
func (s *Server) Wait() error {
	<-s.done
	return s.err
}

// place decides where the library is. The demo leaves nothing behind.
func (c *Config) place() (cleanup func(), err error) {
	cleanup = func() {}
	switch {
	case c.State != "":
	case c.Demo:
		if c.State, err = os.MkdirTemp("", "serifu-demo-"); err == nil {
			dir := c.State
			cleanup = func() { os.RemoveAll(dir) }
		}
	default:
		c.State, err = host.LibraryDir()
	}
	return
}

func (c *Config) real(o *server.Options) (err error) {
	dir := c.State
	if host.OnPhone() {
		videos, _ := host.VideosDir()
		if err = follow(dir, videos); err != nil {
			return
		}
	}
	if o.Store, err = store.Open(dir); err != nil {
		return
	}
	d := &doctor.Doctor{Dir: filepath.Join(dir, "bin"), Flag: c.AniCli, Settings: o.Store.Settings}
	driver := &anicli.Driver{Path: d.AniCli, Store: o.Store}
	o.Subs = subs.OpenLibrary(filepath.Join(dir, "cues"))
	o.Meta = meta.NewClient(filepath.Join(dir, "meta"), c.Version)
	o.Relay = relay.New(relay.Options{})
	o.Finder, o.Doctor, o.Players = driver, d, external.Players{Find: d.Tool}
	o.FFmpeg = func() string { return d.Tool("ffmpeg") }
	o.Downloads = openDownloads(o, &anicli.Downloader{Driver: driver, FFmpeg: o.FFmpeg, Subtitles: o.Relay.Subtitles})
	return
}

func openDownloads(o *server.Options, r downloads.Runner) *downloads.Queue {
	return downloads.Open(filepath.Join(o.Store.Dir(), downloads.List), r, func() string { return o.Store.Settings().DownloadDir })
}

// demo builds a made-up world. Only catalogue answers are kept between runs, in the temporary
// directory, to be gentle on AniList.
func (c *Config) demo(o *server.Options) (err error) {
	dir := c.State
	if o.Store, err = store.Open(dir); err != nil {
		return
	}
	o.Subs = subs.OpenLibrary(filepath.Join(dir, "cues"))
	if err = demo.Seed(o.Store, o.Subs); err != nil {
		return
	}
	d := demo.New(c.Fault)
	o.Meta = meta.NewClient(filepath.Join(os.TempDir(), "serifu-demo-cache"), c.Version)
	o.Relay = relay.New(relay.Options{Wrap: d.Wrap})
	o.Finder, o.Doctor, o.Players, o.Skips = d, d.Doctor(), d, d.Skips
	if o.Store.Settings().DownloadDir == store.Defaults().DownloadDir { // the real one is not ours to write to
		own, _ := json.Marshal(map[string]string{"downloadDir": filepath.Join(dir, "downloads")})
		if _, err = o.Store.Patch(own); err != nil {
			return
		}
	}
	o.FFmpeg = func() string { return new(doctor.Doctor).Tool("ffmpeg") }
	o.Downloads = openDownloads(o, demo.Runner{FFmpeg: o.FFmpeg})
	slog.Info("demo mode", "state", dir)
	return
}

// Faults are the ways the demo can misbehave.
var Faults = demo.Faults

var errBusy = errors.New("another Serifu is using the library")
