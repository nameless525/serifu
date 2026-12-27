//go:build !windows

package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"serifu/internal/host"
)

// browser is one that can show the page in a window of its own: Chrome or one of its relatives.
type browser struct {
	name    string
	command []string
	profile string // ours alone, so nothing in it is the person's, and all its windows are Serifu
}

// family is one browser with the names it can have.
type family struct{ commands, snaps, flatpaks []string }

// Chromium is the last, because some systems have it without the formats that most video is in.
var families = []family{
	{commands: []string{"google-chrome-stable", "google-chrome"}, flatpaks: []string{"com.google.Chrome"}},
	{commands: []string{"brave-browser", "brave-browser-stable", "brave"}, snaps: []string{"brave"}, flatpaks: []string{"com.brave.Browser"}},
	{commands: []string{"microsoft-edge-stable", "microsoft-edge"}, flatpaks: []string{"com.microsoft.Edge"}},
	{commands: []string{"vivaldi-stable", "vivaldi"}, snaps: []string{"vivaldi"}, flatpaks: []string{"com.vivaldi.Vivaldi"}},
	{commands: []string{"chromium", "chromium-browser"}, snaps: []string{"chromium"},
		flatpaks: []string{"org.chromium.Chromium", "io.github.ungoogled_software.ungoogled_chromium"}},
}

// places is where to look. Tests look elsewhere.
type places struct {
	dirs     []string // with programs
	snaps    []string // with the programs of snaps
	flatpaks []string // with a folder for each Flatpak
	home     string
	profile  string
}

func usualPlaces(profile string) places {
	home, _ := os.UserHomeDir()
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(home, ".local/share")
	}
	return places{dirs: host.SearchDirs(), snaps: []string{"/snap/bin", "/var/lib/snapd/snap/bin"},
		flatpaks: []string{"/var/lib/flatpak/app", filepath.Join(data, "flatpak/app")}, home: home, profile: profile}
}

// browsers finds the ones that are installed, the best first.
func (p places) browsers() (out []browser) {
	flatpak := host.Find("flatpak", p.dirs)
	for _, f := range families {
		// A snap may not look into hidden folders at home, so its profile goes to its own place. Ubuntu's
		// chromium-browser only starts the snap, which is why snaps come before commands.
		snap := false
		for _, name := range f.snaps {
			if path := host.Find(name, p.snaps); path != "" {
				out = append(out, browser{name + " (snap)", []string{path}, filepath.Join(p.home, "snap", name, "common/serifu")})
				snap = true
			}
		}
		for _, name := range f.commands {
			if path := host.Find(name, p.dirs); path != "" && !snap && !strings.Contains(path, "/snap/bin/") {
				out = append(out, browser{name, []string{path}, p.profile})
				break
			}
		}
		for _, id := range f.flatpaks {
			if flatpak != "" && isThere(p.flatpaks, id) {
				out = append(out, browser{id, []string{flatpak, "run", id}, filepath.Join(p.home, ".var/app", id, "data/serifu")})
			}
		}
	}
	return out
}

func isThere(dirs []string, name string) bool {
	for _, d := range dirs {
		if i, err := os.Stat(filepath.Join(d, name)); err == nil && i.IsDir() {
			return true
		}
	}
	return false
}

// What every browser is started with. A build for tests adds to it.
var browserArgs = []string{
	"--class=serifu", // the desktop finds our icon by it
	"--no-first-run", "--no-default-browser-check", "--disable-background-mode", "--hide-crash-restore-bubble",
	"--password-store=basic", // or a new profile asks for the password of the key ring
	"--disable-features=Translate",
	"--autoplay-policy=no-user-gesture-required",
}

func (b browser) args(url string) []string {
	args := append(b.command[1:len(b.command):len(b.command)], "--app="+url, "--user-data-dir="+b.profile)
	// It keeps the size from the last time, unless it is told one.
	if prefs, err := os.ReadFile(filepath.Join(b.profile, "Default/Preferences")); err != nil || !bytes.Contains(prefs, []byte(`"app_window_placement"`)) {
		args = append(args, "--window-size=1280,820")
	}
	return append(args, browserArgs...)
}

// face is the server as the window needs it.
type face interface {
	URL() string
	Joined() bool
	Viewers() int
	Downloading() int
	Watching() []string
	Wait() error
}

// patience is how long things are waited for. Tests have less of it.
type patience struct{ look, handover, failure, closing, arrival, lonely time.Duration }

var usualPatience = patience{
	look:     250 * time.Millisecond,
	handover: 15 * time.Second, // until a page has to be there when the browser went at once
	failure:  2 * time.Second,  // the same when it ended with an error
	closing:  2 * time.Second,  // a page that comes back within this was only reloaded
	arrival:  20 * time.Second, // until the person's own browser has to have opened the page: a first start can be slow
	lonely:   time.Minute,      // without any page, when it is a tab in the person's own browser
}

// window shows the page and returns when its window is closed. It answers false when this browser
// never showed it.
func (b browser) window(ctx context.Context, now func() face, w patience) bool {
	if err := os.MkdirAll(b.profile, 0o700); err != nil {
		slog.Warn("the browser's profile", "browser", b.name, "err", err)
		return false
	}
	joined := now().Joined()
	cmd := exec.CommandContext(ctx, b.command[0], b.args(now().URL())...)
	host.Group(cmd)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) } // it still has to save its profile
	cmd.WaitDelay = 3 * time.Second
	if tracing() {
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	}
	began := time.Now()
	if err := host.Start(cmd); err != nil {
		slog.Warn("the browser", "browser", b.name, "err", err)
		return false
	}
	defer host.EndGroup(cmd) // only at the end, because the program we started may have left the work to a child
	trace("browser started", "browser", b.name)
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	tick := time.NewTicker(w.look)
	defer tick.Stop()
	var ended, last time.Time // when the program ended, and when a page was last open
	limit := w.handover
	for {
		select {
		case err := <-exited:
			if ctx.Err() != nil {
				return true
			}
			trace("browser ended", "browser", b.name, "err", err)
			if joined { // another Serifu has the page, so there is nothing to stay for
				return err == nil || time.Since(began) > w.handover
			}
			ended = time.Now()
			if err != nil {
				limit = w.failure
			}
		case <-tick.C:
		}
		if now().Viewers() > 0 {
			last = time.Now()
		}
		switch {
		case ended.IsZero(): // its window is open
		case ctx.Err() != nil:
			return true
		case last.IsZero() && time.Since(ended) >= limit:
			return false
		case !last.IsZero() && time.Since(last) >= w.closing:
			return true
		}
	}
}

// tab is for when there is no such browser. The page is a tab in the one the person uses, and nobody
// tells us when that is closed, so it is over when no page has been open for a while.
//
// What opens it says nothing when there is no browser at all. So when no page comes, tell says that,
// until it is closed or its context ends, because a browser may only have been slow.
func tab(ctx context.Context, now func() face, w patience, open func(string) error, tell func(context.Context, string)) error {
	if err := open(now().URL()); err != nil {
		slog.Warn("the usual browser", "err", err)
		return errors.New(noBrowser)
	}
	if now().Joined() {
		return nil
	}
	trace("opened in the usual browser")
	tick := time.NewTicker(w.look)
	defer tick.Stop()
	telling, enough := context.WithCancel(ctx)
	defer enough()
	came := false
	var told chan struct{} // there once the person is being told, and closed when they have read it
	var toldAt time.Time
	var giveUp <-chan time.Time // a little after that
	began := time.Now()
	for last := began; !came || time.Since(last) < w.lonely; {
		select {
		case <-ctx.Done():
			return nil
		case <-told:
			// A notification is over at once, and nobody has closed anything: the browser may still be coming.
			wait := w.arrival / 3
			if time.Since(toldAt) < time.Second {
				wait = w.lonely
			}
			told, giveUp = nil, time.After(wait)
		case <-giveUp:
			trace("no page came")
			return errTold
		case <-tick.C:
		}
		f := now()
		if f.Viewers() > 0 {
			came, told, giveUp = true, nil, nil
			enough()
		}
		if f.Viewers() > 0 || f.Downloading() > 0 || len(f.Watching()) > 0 {
			last = time.Now()
		}
		if !came && told == nil && giveUp == nil && time.Since(began) >= w.arrival {
			done := make(chan struct{})
			told, toldAt = done, time.Now()
			go func() { defer close(done); tell(telling, noBrowser) }()
		}
	}
	return nil
}

const noBrowser = "Serifu shows its page in a browser, and none was found. Install Chrome, Chromium or Firefox, then try again."

// errTold is an end with an error that the person knows about.
var errTold = errors.New("no browser opened the page")
