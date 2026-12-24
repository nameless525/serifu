package anicli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"serifu/internal/downloads"
	"serifu/internal/model"
)

const fetchName = "yt-dlp"

// ani-cli has yt-dlp ask for 16 pieces at once and for every refused piece again at once, for ever: a
// server that says "too many requests" then gets hundreds more each second, and the download never
// ends. So a download moves on to another server as the player does, and only when no other has the
// episode does it wait for this one, with few requests and longer pauses each time.

const (
	askedFile = "asked" // the host the video is fetched from
	calmFile  = "calm"  // there when the server has refused before
	maxLeft   = 3       // servers to leave before waiting for one
)

// manners go after what ani-cli asks of yt-dlp, and the last word counts. The pauses double up to half
// a minute, so it is over after some four minutes of nothing but refusals.
func manners(calm bool) []string {
	atOnce := "8"
	if calm {
		atOnce = "2"
	}
	return []string{"-N", atOnce, "--fragment-retries", "12", "--retry-sleep", "fragment:exp=1:30", "--retry-sleep", "http:exp=1:30"}
}

// fetch is yt-dlp with manners.
func fetch(dir string, args []string, errs io.Writer) int {
	for i, a := range args {
		if u, err := url.Parse(web(a)); err == nil && u.Host != "" && (i == 0 || args[i-1] != "--referer") {
			_ = os.WriteFile(filepath.Join(dir, askedFile), []byte(u.Host), 0o600)
			break
		}
	}
	_, err := os.Lstat(filepath.Join(dir, calmFile))
	real := ""
	for _, e := range pastUs(dir) {
		if path, ok := strings.CutPrefix(e, "PATH="); ok {
			real = lookIn(path, fetchName)
		}
	}
	if real == "" {
		fmt.Fprintln(errs, "serifu: yt-dlp is gone")
		return 127
	}
	return become(dir, real, fetchName, append(args[:len(args):len(args)], manners(err == nil)...), errs)
}

// lookIn finds a program in a PATH.
func lookIn(path, name string) string {
	for _, d := range filepath.SplitList(path) {
		p := filepath.Join(d, name)
		if i, err := os.Stat(p); filepath.IsAbs(d) && err == nil && i.Mode().IsRegular() && i.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

var (
	pieceRe  = regexp.MustCompile(`\(frag (\d+)/\d+\)`)
	refuseRe = regexp.MustCompile(`HTTP Error (?:403|429|503)\b`)
	answerRe = regexp.MustCompile(`HTTP Error [45]\d\d\b`)
)

// patience is how long no new piece may come before a refusal is taken seriously.
var patience = 3 * time.Second

var (
	errRefused = model.Err("no_sources", "The server is turning downloads away for now.", "Give it a while, then try again.")
	errLeave   = errors.New("this server refuses, and another may not")
	errNobody  = errors.New("no other server has this quality")
	errStopped = model.Err("no_sources", "The server stopped sending.", "Try again, or choose another quality.")
)

// follower turns what a download prints into progress. ani-cli's two outputs are read side by side.
type follower struct {
	seconds  float64
	progress func(downloads.Update)
	calm     bool // stay with the server, whatever it says
	picky    bool // stop when the chosen quality is not to be had
	quit     context.CancelFunc
	now      func() time.Time

	mu      sync.Mutex
	started bool
	held    bool
	pieces  int
	pct     *float64
	moved   time.Time
	over    error
}

func (f *follower) line(l string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.over != nil {
		return
	}
	if f.picky && strings.Contains(l, " not found, defaulting to best") {
		f.over = errNobody
		f.quit()
		return
	}
	if u, ok := progressOf(l, f.seconds); ok {
		n := f.pieces + 1 // what doesn't count its pieces always moves
		if m := pieceRe.FindStringSubmatch(l); m != nil {
			n, _ = strconv.Atoi(m[1])
		}
		if n > f.pieces || !f.started {
			f.pieces, f.moved, f.held = n, f.now(), false
		}
		f.started = true
		if f.held { // yt-dlp goes on printing the old speed
			return
		}
		f.pct = u.Pct
		f.progress(u)
		return
	}
	if !strings.Contains(l, "Got error:") && !strings.Contains(l, "Giving up after") {
		return
	}
	switch {
	case strings.Contains(l, "Giving up after"):
		// ani-cli would go on with ffmpeg, which leaves out the pieces it can't get and calls it done.
		f.over = errStopped
		if refuseRe.MatchString(l) {
			f.over = errRefused
		}
		f.quit()
	case f.now().Sub(f.moved) <= patience:
	case !f.calm && answerRe.MatchString(l):
		f.over = errLeave
		f.quit()
	case !f.held:
		f.held = true
		f.progress(downloads.Update{State: "downloading", Pct: f.pct, Held: true})
	}
}

func (f *follower) end() (started bool, over error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.started, f.over
}
