// Serifu is a local front end for ani-cli.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"serifu/internal/anicli"
	"serifu/internal/demo"
	"serifu/internal/doctor"
	"serifu/internal/downloads"
	"serifu/internal/external"
	"serifu/internal/meta"
	"serifu/internal/relay"
	"serifu/internal/server"
	"serifu/internal/store"
	"serifu/internal/subs"
	"serifu/web"
)

var version = "dev"

type config struct {
	port, devPort int
	noOpen, demo  bool
	app           bool
	state, aniCli string
	fault         string
	showVersion   bool
}

func main() {
	if anicli.IsBridge() {
		os.Exit(anicli.Bridge(os.Getenv("SERIFU_RUN"), os.Args[1:], os.Stdin, os.Stdout))
	}
	var c config
	flag.IntVar(&c.port, "port", usualPort, "port to listen on, on this computer only")
	flag.BoolVar(&c.noOpen, "no-open", false, "do not open the browser")
	flag.StringVar(&c.state, "state", "", "directory for the library and settings")
	flag.StringVar(&c.aniCli, "ani-cli", "", "path of the ani-cli to use")
	flag.BoolVar(&c.demo, "demo", false, "try the app with openly licensed films and a made-up library")
	flag.StringVar(&c.fault, "demo-fault", os.Getenv("SERIFU_DEMO_FAULT"), "make the demo misbehave: "+strings.Join(demo.Faults, ", "))
	flag.IntVar(&c.devPort, "dev-port", 0, "also accept pages served from this local port")
	flag.BoolVar(&c.app, "app", false, "for Serifu.app: say where the page is as JSON, and stop when standard input ends")
	flag.BoolVar(&c.showVersion, "version", false, "print the version")
	flag.Parse()
	if c.showVersion {
		fmt.Println(version)
		return
	}
	if flag.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "serifu takes no arguments, only flags. Try --help.")
		os.Exit(2)
	}
	if c.fault != "" && !slices.Contains(demo.Faults, c.fault) {
		fmt.Fprintln(os.Stderr, "--demo-fault is one of "+strings.Join(demo.Faults, ", ")+".")
		os.Exit(2)
	}
	if err := run(&c); err != nil {
		fmt.Fprintln(os.Stderr, "serifu: "+err.Error())
		os.Exit(1)
	}
}

func run(c *config) (err error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	ready := false
	if c.app {
		c.noOpen = true
		go func() { io.Copy(io.Discard, os.Stdin); stop() }()
		// The app may be gone while the library is still being saved. Without this, one line in the
		// log would end us there. (Ignoring the signal instead would pass on to ani-cli's pipes.)
		signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
		defer func() {
			if err != nil && !ready {
				say(map[string]any{"error": err.Error()})
			}
		}()
	}

	cleanup, err := c.place()
	defer cleanup()
	if err != nil {
		return err
	}
	lib, other, err := claim(ctx, c.state)
	if ctx.Err() != nil {
		return nil // told to stop while it waited
	}
	if err != nil {
		return err
	}
	if other != nil {
		return c.join(*other)
	}
	defer lib.release()

	ln, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(c.port))
	if err != nil && c.app {
		ln, err = net.Listen("tcp4", "127.0.0.1:0")
	}
	if err != nil {
		return fmt.Errorf("port %d is taken. Try --port with another number", c.port)
	}
	c.port = ln.Addr().(*net.TCPAddr).Port
	defer ln.Close()

	o := server.Options{Version: version, Demo: c.demo, Port: c.port, Assets: web.Files()}
	if c.devPort > 0 {
		o.ExtraPorts = []int{c.devPort}
	}
	build := realOptions
	if c.demo {
		build = demoOptions
	}
	if err = build(c, &o); err != nil {
		return err
	}
	s, err := server.New(o)
	if err != nil {
		return err
	}
	o.Downloads.Notify(s.DownloadEvent)

	hs := &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	tools, _ := o.Doctor.(*doctor.Doctor)
	if tools != nil {
		tools.OnChange = s.DoctorEvent
	}
	s.Start(ctx)
	failed := make(chan error, 1)
	go func() { failed <- hs.Serve(ln) }()
	lib.publish(c.port)
	ready = true
	if url := address(c.port); c.app {
		say(map[string]any{"url": url, "joined": false, "version": version})
	} else {
		fmt.Println("Serifu is at " + url)
		c.open(url)
	}
	if tools != nil {
		go tools.Check(ctx) // versions take a moment, so they follow later
	}
	idle := make(chan struct{})
	go func() { o.Downloads.Start(ctx); close(idle) }()

	select {
	case err = <-failed:
		stop() // the rest still has to be closed and saved
	case <-ctx.Done():
	}
	lib.publish(0) // whoever comes now waits for the library instead
	quit, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	hs.Shutdown(quit)
	<-idle
	s.Wait()
	return cmp.Or(err, o.Store.Flush())
}

// say prints the one line that the app waits for.
func say(v map[string]any) {
	json.NewEncoder(os.Stdout).Encode(v)
}

// join uses the copy that already has the library.
func (c *config) join(other running) error {
	same := other.version == version
	switch {
	case c.app && same:
		say(map[string]any{"url": other.url, "joined": true, "version": version})
	case c.app:
		say(map[string]any{"error": "older", "url": other.url, "version": other.version})
		os.Exit(1)
	case same:
		fmt.Println("Serifu is already running at " + other.url)
		c.open(other.url)
	default:
		fmt.Printf("Serifu %s is already running at %s. Close it first to use %s.\n", other.version, other.url, version)
		c.open(other.url)
	}
	return nil
}

func (c *config) open(url string) {
	if c.noOpen {
		return
	}
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	if err := exec.Command(name, url).Start(); err != nil {
		fmt.Println("Open that address in your browser.")
	}
}

// place decides where the library is. The demo leaves nothing behind.
func (c *config) place() (cleanup func(), err error) {
	cleanup = func() {}
	switch {
	case c.state != "":
	case c.demo:
		if c.state, err = os.MkdirTemp("", "serifu-demo-"); err == nil {
			cleanup = func() { os.RemoveAll(c.state) }
		}
	default:
		var base string
		if base, err = os.UserConfigDir(); err == nil {
			c.state = filepath.Join(base, "serifu")
		}
	}
	return
}

func realOptions(c *config, o *server.Options) (err error) {
	dir := c.state
	if o.Store, err = store.Open(dir); err != nil {
		return
	}
	d := &doctor.Doctor{Dir: filepath.Join(dir, "bin"), Flag: c.aniCli, Setting: func() string { return o.Store.Settings().AniCliPath }}
	driver := &anicli.Driver{Path: d.AniCli, Store: o.Store}
	o.Subs = subs.OpenLibrary(filepath.Join(dir, "cues"))
	o.Meta = meta.NewClient(filepath.Join(dir, "meta"), version)
	o.Relay = relay.New(relay.Options{})
	o.Finder, o.Doctor, o.Players = driver, d, external.Players{Find: d.Tool}
	o.FFmpeg = func() string { return d.Tool("ffmpeg") }
	o.Downloads = openDownloads(o, &anicli.Downloader{Driver: driver, FFmpeg: o.FFmpeg, Subtitles: o.Relay.Subtitles})
	return
}

func openDownloads(o *server.Options, r downloads.Runner) *downloads.Queue {
	return downloads.Open(filepath.Join(o.Store.Dir(), "downloads.json"), r, func() string { return o.Store.Settings().DownloadDir })
}

// demoOptions builds a made-up world. Only catalogue answers are kept between runs, in the
// temporary directory, to be gentle on AniList.
func demoOptions(c *config, o *server.Options) (err error) {
	dir := c.state
	if o.Store, err = store.Open(dir); err != nil {
		return
	}
	o.Subs = subs.OpenLibrary(filepath.Join(dir, "cues"))
	if err = demo.Seed(o.Store, o.Subs); err != nil {
		return
	}
	d := demo.New(c.fault)
	o.Meta = meta.NewClient(filepath.Join(os.TempDir(), "serifu-demo-cache"), version)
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
