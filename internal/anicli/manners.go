package anicli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"serifu/internal/downloads"
	films "serifu/internal/fetch"
	"serifu/internal/host"
	"serifu/internal/model"
)

// ani-cli has yt-dlp ask for 16 pieces at once and for every refused piece again at once, for ever: a
// server that says "too many requests" then gets hundreds more each second, and the download never
// ends. Serifu stands in for it and fetches the film itself (internal/fetch), politely. A download moves
// on to another server as the player does, and only when no other has the episode does it wait for this
// one, with few requests at once.

const (
	fetchName = "yt-dlp"
	fetchFile = "fetch.json"
	askedFile = "asked" // the host the video is fetched from
	calmly    = 2       // pieces at once, where 8 were too many
	maxLeft   = 3       // servers to leave before waiting for one
)

// filmNames is where ani-cli 5.2.4 looks for ffmpeg. It gives that an address when the sound is separate.
var filmNames = []string{"ffmpeg", "ffmpeg9", "ffmpeg8", "ffmpeg7"}

// order is what a run tells the two that fetch for it.
type order struct {
	Calm   bool   `json:"calm"`
	Agent  string `json:"agent"` // ani-cli's own, which it does not tell yt-dlp
	FFmpeg string `json:"ffmpeg"`
}

// fetching writes that down, and returns the names to answer to. Without an ffmpeg nobody answers for
// it, and ani-cli says that it is missing.
func (a runArgs) fetching(dir, script string) (names []string, err error) {
	f := order{Calm: a.calm, FFmpeg: a.ffmpeg}
	_, f.Agent = Script(script)
	if f.FFmpeg == "" {
		for _, n := range filmNames {
			f.FFmpeg = cmp.Or(f.FFmpeg, host.Find(n, filepath.SplitList(searchPath())))
		}
	}
	names = []string{fetchName}
	if f.FFmpeg != "" {
		names = append(names, filmNames...)
	}
	data, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	return names, os.WriteFile(filepath.Join(dir, fetchFile), data, 0o600)
}

// fetchClient is what the two ask with. nil reaches public addresses only.
var fetchClient *http.Client

// tool reads the order, and leaves a note of who is asked.
func tool(dir string, args []string) films.Tool {
	var o order
	data, _ := os.ReadFile(filepath.Join(dir, fetchFile))
	_ = json.Unmarshal(data, &o)
	for i, a := range args {
		if u, err := url.Parse(web(a)); err == nil && u.Host != "" && (i == 0 || !strings.HasSuffix(args[i-1], "-referer")) {
			_ = os.WriteFile(filepath.Join(dir, askedFile), []byte(u.Host), 0o600)
			break
		}
	}
	t := films.Tool{FFmpeg: o.FFmpeg, Agent: o.Agent, Client: fetchClient}
	if o.Calm {
		t.AtOnce = calmly
	}
	return t
}

func interrupted() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// fetch answers as yt-dlp.
func fetch(dir string, args []string, out, errs io.Writer) int {
	ctx, stop := interrupted()
	defer stop()
	return tool(dir, args).YtDlp(ctx, args, out, errs)
}

// film answers as ffmpeg.
func film(dir, _ string, args []string, out, errs io.Writer) int {
	ctx, stop := interrupted()
	defer stop()
	return tool(dir, args).Run(ctx, args, out, errs)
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
		if f.held { // the pieces that were already on their way
			return
		}
		f.pct = u.Pct
		f.progress(u)
		return
	}
	what, why, failed := strings.Cut(strings.TrimPrefix(l, "ERROR: ["), "] ")
	failed = failed && strings.HasPrefix(l, "ERROR: [")
	if !strings.Contains(l, "Got error:") && !failed {
		return
	}
	switch {
	case failed && what == "disk":
		f.over = model.Err("unknown", "The video can't be saved.", why)
		f.quit()
	case failed && what == "serifu": // asking again would change nothing, but another server may do better
		f.over = errLeave
		if f.calm {
			f.over = model.Err("no_sources", why, "Try again, or choose another quality.")
		}
		f.quit()
	case strings.Contains(l, "Giving up after"):
		switch { // ani-cli would only begin again with ffmpeg
		case !f.calm:
			f.over = errLeave
		case refuseRe.MatchString(l):
			f.over = errRefused
		default:
			f.over = errStopped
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
