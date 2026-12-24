// Package demo is the whole app without ani-cli: real catalogue data, made-up history, original
// dialogue, and two openly licensed films (Big Buck Bunny and Tears of Steel) for every episode.
package demo

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"serifu/internal/anicli"
	"serifu/internal/downloads"
	"serifu/internal/fsx"
	"serifu/internal/meta"
	"serifu/internal/model"
	"serifu/internal/server"
	"serifu/internal/store"
	"serifu/internal/subs"
)

type film struct {
	url    string
	small  string // its lightest version, relative to url, for downloads
	length float64
}

var films = []film{
	{"https://test-streams.mux.dev/x36xhzz/x36xhzz.m3u8", "url_2/193039199_mp4_h264_aac_ld_7.m3u8", 634.6},
	{"https://demo.unified-streaming.com/k8s/features/stable/video/tears-of-steel/tears-of-steel.ism/.m3u8", "tears-of-steel-audio_eng=64008-video_eng=401000.m3u8", 734.2},
}

// filmFor gives odd episodes one film and even ones the other.
func filmFor(id int, ep string) film { return films[(id+int(model.EpNum(ep)))%len(films)] }

// Faults that can be switched on to see how the app copes. See Faults.
const (
	FaultServer  = "server"  // the fastest server dies a few segments in
	FaultServers = "servers" // every server refuses
	FaultPlay    = "play"    // ani-cli finds nothing
	FaultMissing = "missing" // ani-cli is not installed until the person installs it
	FaultSlow    = "slow"    // ani-cli takes nine seconds
)

var Faults = []string{FaultServer, FaultServers, FaultPlay, FaultMissing, FaultSlow}

type Demo struct {
	fault     string
	installed atomic.Bool
}

func New(fault string) *Demo {
	d := &Demo{fault: fault}
	d.installed.Store(fault != FaultMissing)
	return d
}

// Find stands in for ani-cli, including the wait.
func (d *Demo) Find(ctx context.Context, q anicli.Query) (*anicli.Result, error) {
	if !d.installed.Load() {
		return nil, anicli.ErrMissing
	}
	wait := 2500 * time.Millisecond
	if d.fault == FaultSlow {
		wait = 9 * time.Second
	}
	select {
	case <-time.After(wait):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if d.fault == FaultPlay {
		return nil, anicli.ErrNoSources
	}
	f := filmFor(q.ID, q.Ep)
	track, _ := episode(q.ID, q.Ep, f.length)
	res := &anicli.Result{Track: &track}
	for _, name := range []string{"Meadow", "Hillside", "Riverbank"} {
		res.Links = append(res.Links, model.Link{Server: name, URL: f.url, HLS: true, Referer: "https://demo.invalid/" + name})
	}
	return res, nil
}

func (d *Demo) Skips(id int, ep string) ([]model.Skip, bool) {
	_, k := episode(id, ep, filmFor(id, ep).length)
	return k, true
}

// Wrap makes servers fail on purpose when a fault asks for it.
func (d *Demo) Wrap(next http.RoundTripper) http.RoundTripper {
	var mu sync.Mutex
	served := 0
	return roundTripper(func(r *http.Request) (*http.Response, error) {
		segment := !strings.HasSuffix(r.URL.Path, ".m3u8")
		switch {
		case d.fault == FaultServers:
			return refuse(r), nil
		case d.fault == FaultServer && strings.HasSuffix(r.Header.Get("Referer"), "/Meadow"):
			mu.Lock()
			if segment {
				served++
			}
			dead := served > 5
			mu.Unlock()
			if dead {
				return refuse(r), nil
			}
		case d.fault == FaultServer && r.Header.Get("Range") != "":
			// Only the race asks for part of a segment. Losing it puts Meadow in front.
			select {
			case <-time.After(400 * time.Millisecond):
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		return next.RoundTrip(r)
	})
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func refuse(r *http.Request) *http.Response {
	return &http.Response{StatusCode: 503, Status: "503 Service Unavailable", Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: r}
}

// ---- a made-up library

//go:embed shows.json
var showsJSON []byte

type seed struct {
	id     int
	status string
	last   int     // last finished episode
	paused int     // episode left in the middle, 0 for none
	at     float64 // how far into it, 0-1
	ago    time.Duration
	score  int
}

var seeds = []seed{
	{154587, model.Watching, 13, 14, 0.53, 40 * time.Minute, 92},
	{101348, model.Watching, 5, 6, 0.27, 20 * time.Hour, 0},
	{130003, model.Watching, 3, 4, 0.81, 27 * time.Hour, 0},
	{5114, model.Watching, 21, 22, 0.12, 3 * 24 * time.Hour, 95},
	{21507, model.Watching, 7, 0, 0, 4 * 24 * time.Hour, 0},
	{140960, model.Watching, 2, 0, 0, 9 * 24 * time.Hour, 0},
	{1, model.Completed, 26, 0, 0, 40 * 24 * time.Hour, 90},
	{16498, model.Paused, 11, 12, 0.4, 70 * 24 * time.Hour, 0},
	{9253, model.Planned, 0, 0, 0, 12 * 24 * time.Hour, 0},
	{457, model.Planned, 0, 0, 0, 13 * 24 * time.Hour, 0},
	{20954, model.Planned, 0, 0, 0, 30 * 24 * time.Hour, 0},
}

// Seed fills an empty state with shows in progress, finished episodes and saved lines.
func Seed(st *store.Store, lib *subs.Library) error {
	if len(st.Titles()) > 0 {
		return nil
	}
	shows, err := meta.DecodeShows(showsJSON)
	if err != nil {
		return err
	}
	byID := map[int]model.Show{}
	for _, s := range shows {
		byID[s.ID] = s
	}
	now := time.Now()
	for _, sd := range seeds {
		show, ok := byID[sd.id]
		if !ok {
			return errors.New("demo: no metadata for " + strconv.Itoa(sd.id))
		}
		seen := now.Add(-sd.ago)
		t := &store.Title{Show: show, ShowAt: now.Unix(), Status: sd.status, Score: sd.score, UpdatedAt: seen.Unix(), Eps: map[string]*store.Ep{}}
		add := func(n int, e *store.Ep) {
			ep := strconv.Itoa(n)
			f := filmFor(sd.id, ep)
			e.Dur, e.Mode = f.length, model.Sub
			t.Eps[ep] = e
			// The last few are enough for ribbons and line search, and keep the start quick.
			if n > sd.last-6 {
				track, skips := episode(sd.id, ep, f.length)
				k := subs.Key{ID: sd.id, Ep: ep}
				lib.Save(k, model.Sub, track, f.length)
				lib.Mark(k, skips)
				if !e.Done {
					e.Line = subs.LineAt(track.Cues, e.Pos)
				}
			}
		}
		for n := 1; n <= sd.last; n++ {
			at := seen.Add(-time.Duration(sd.last-n)*22*time.Hour - 25*time.Minute)
			add(n, &store.Ep{Done: true, At: at.Unix()})
			t.Eps[strconv.Itoa(n)].Pos = t.Eps[strconv.Itoa(n)].Dur
			t.Last = strconv.Itoa(n)
		}
		if sd.paused > 0 {
			pos := filmFor(sd.id, strconv.Itoa(sd.paused)).length * sd.at
			add(sd.paused, &store.Ep{Pos: pos, At: seen.Unix()})
		}
		st.Seed(t)
	}
	for i, q := range []struct {
		id   int
		line string
	}{{154587, "forgets to breathe out"}, {101348, "driftwood"}, {1, "confident caramel"}} {
		var heard []subs.Heard
		if t, ok := st.Title(q.id); ok {
			for ep := range t.Eps {
				heard = append(heard, subs.Heard{Key: subs.Key{ID: q.id, Ep: ep}, All: true})
			}
			if hits := lib.Find(q.line, heard, 1); len(hits) > 0 {
				st.Save(server.Quote(t, hits[0], now.Add(-time.Duration(i+1)*30*time.Hour).Unix()))
			}
		}
	}
	return st.Flush()
}

// ---- tools, players and downloads

// Doctor pretends every tool the demo can show off is here.
type Doctor struct{ demo *Demo }

func (d *Demo) Doctor() Doctor { return Doctor{d} }

func (d Doctor) Last() model.Doctor {
	have := d.demo.installed.Load()
	t := []model.Tool{
		{ID: "ani-cli", Name: "ani-cli", Found: have, Need: "required", Why: "Finds the video. Nothing plays without it.", Install: "brew tap pystardust/ani-cli https://github.com/pystardust/ani-cli.git && brew trust pystardust/ani-cli && brew install ani-cli", Managed: true},
		{ID: "mpv", Name: "mpv", Found: true, Path: "/opt/homebrew/bin/mpv", Version: "0.40.0", Need: "optional", Why: "Plays outside the browser and keeps your place.", Install: "brew install mpv"},
		{ID: "iina", Name: "IINA", Need: "optional", Why: "Plays outside the browser and keeps your place.", Install: "brew install --cask iina"},
		{ID: "vlc", Name: "VLC", Need: "optional", Why: "Plays outside the browser.", Install: "brew install --cask vlc"},
		{ID: "syncplay", Name: "Syncplay", Need: "optional", Why: "Watches in step with friends.", Install: "brew install --cask syncplay"},
		{ID: "ffmpeg", Name: "ffmpeg", Found: true, Path: "/opt/homebrew/bin/ffmpeg", Version: "8.0", Need: "downloads", Why: "Puts downloads together.", Install: "brew install ffmpeg"},
		{ID: "yt-dlp", Name: "yt-dlp", Need: "optional", Why: "Makes downloads faster.", Install: "brew install yt-dlp"},
		{ID: "curl-impersonate", Name: "curl-impersonate", Need: "optional", Why: "Helps when the source blocks ani-cli.", Install: "brew install curl-impersonate"},
	}
	if have {
		t[0].Path, t[0].Version = "/opt/homebrew/bin/ani-cli", "5.2.4"
	}
	return model.Doctor{Ready: have, Tools: t, CheckedAt: time.Now().Unix()}
}

func (d Doctor) Check(context.Context) model.Doctor { return d.Last() }

func (d Doctor) Install(ctx context.Context) error {
	select {
	case <-time.After(1500 * time.Millisecond):
		d.demo.installed.Store(true)
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Play pretends to watch a minute in mpv, at four times the speed.
func (d *Demo) Play(p server.External) error {
	if p.Player != "mpv" {
		return model.Err("no_player", "That player isn't installed.", "Install it, then check again in Settings.")
	}
	go func() {
		length := films[0].length
		for i := range 15 {
			p.Report("playing", min(p.Pos+float64(i*4), length), length)
			time.Sleep(time.Second)
		}
		p.Report("paused", min(p.Pos+60, length), length)
		time.Sleep(3 * time.Second)
		p.Report("closed", min(p.Pos+60, length), length)
	}()
	return nil
}

// Runner downloads the light version of a film, and takes long enough over it for the page to show
// how that looks. The subtitles are the made-up ones, in a file next to it.
type Runner struct{ FFmpeg func() string }

func (r Runner) Run(ctx context.Context, j downloads.Job, progress func(downloads.Update)) (got downloads.Saved, err error) {
	progress(downloads.Update{State: "finding"})
	step := func(d time.Duration) error {
		select {
		case <-time.After(d):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := step(2 * time.Second); err != nil {
		return got, err
	}
	if model.EpNum(j.Ep) == 13 {
		return got, anicli.ErrNoSources // so a failed download can be seen too
	}
	ffmpeg := r.FFmpeg()
	if ffmpeg == "" {
		return got, model.Err("no_ani_cli", "Downloads need ffmpeg, and it isn't installed.", "Install it, then try again.")
	}
	stage := filepath.Join(j.Dir, ".serifu-"+j.Key)
	defer os.RemoveAll(stage)
	if err := errors.Join(os.RemoveAll(stage), os.MkdirAll(stage, 0o755)); err != nil {
		return got, err
	}
	f := filmFor(j.ID, j.Ep)
	name := fmt.Sprintf("%s Episode %s (%s)", fsx.SafeName(j.Title.Main), j.Ep, j.Mode)
	video, text := filepath.Join(stage, name+".mp4"), filepath.Join(stage, name+".vtt")
	var problem error
	var size, seconds atomic.Int64
	fetched := make(chan struct{})
	fetch := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-stats_period", "0.2", "-progress", "-", "-i", f.url[:strings.LastIndex(f.url, "/")+1]+f.small, "-c", "copy", "-movflags", "+faststart", video)
	fetch.Stdout = lines(func(name, value string) {
		n, _ := strconv.ParseInt(value, 10, 64)
		switch name {
		case "total_size":
			size.Store(n)
		case "out_time_us":
			seconds.Store(n / 1e6)
		}
	})
	go func() { problem = fetch.Run(); close(fetched) }()
	defer func() { <-fetched }() // before the folder it writes to goes
	began := time.Now()
	for n := 1; ; n++ {
		if err := step(140 * time.Millisecond); err != nil {
			return got, err
		}
		pct := min(float64(n), 99, float64(seconds.Load())/f.length*100) // as fast as it goes, but not so fast that nobody sees it
		took := time.Since(began).Seconds()
		u := downloads.Update{State: "downloading", Pct: &pct, Speed: downloads.Rate(float64(size.Load()) / took)}
		if pct > 0 {
			u.ETA = downloads.Left(took * (100 - pct) / pct)
		}
		progress(u)
		select {
		case <-fetched:
			if problem != nil {
				return got, model.Err("offline", "The film can't be fetched.", "Check your connection, then try again.")
			}
		default:
			continue
		}
		if n >= 100 {
			break
		}
	}
	track, _ := episode(j.ID, j.Ep, f.length)
	if err := os.WriteFile(text, writeVTT(track), 0o644); err != nil {
		return got, err
	}
	if film, ok := downloads.Look(ctx, ffmpeg, video); ok {
		got.Film = &film
	}
	dest := filepath.Join(j.Dir, fsx.SafeName(j.Title.Main))
	got.File, got.Subs = filepath.Join(dest, name+".mp4"), filepath.Join(dest, name+".vtt")
	return got, errors.Join(os.MkdirAll(dest, 0o755), os.Rename(video, got.File), os.Rename(text, got.Subs))
}

// lines reads ffmpeg's progress, which is a name=value a line.
type lines func(name, value string)

func (f lines) Write(p []byte) (int, error) {
	for l := range strings.Lines(string(p)) { // it writes whole blocks
		if name, value, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			f(name, value)
		}
	}
	return len(p), nil
}

func writeVTT(t model.CueTrack) []byte {
	at := func(s float64) string {
		ms := int(math.Round(s * 1000))
		return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
	}
	b := bytes.NewBufferString("WEBVTT\n")
	for _, c := range append(slices.Clone(t.Cues), t.Signs...) {
		place, text := "", c.T
		if c.Top {
			place = " line:5%"
		}
		if c.I {
			text = "<i>" + text + "</i>"
		}
		fmt.Fprintf(b, "\n%s --> %s%s\n%s\n", at(c.S), at(c.E), place, text)
	}
	return b.Bytes()
}
