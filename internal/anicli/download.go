package anicli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"serifu/internal/downloads"
	"serifu/internal/fsx"
	"serifu/internal/host"
	"serifu/internal/model"
	"serifu/internal/subs"
)

// Downloader runs `ani-cli -d` for the download queue.
type Downloader struct {
	Driver *Driver
	FFmpeg func() string // its path, "" when it is missing. nil leaves files as ani-cli made them
	// Subtitles gets the subtitle file of a link. With nil a video without subtitles stays without.
	Subtitles func(ctx context.Context, agent string, l model.Link) ([]byte, error)
}

var (
	ytRe     = regexp.MustCompile(`^\[download\]\s+([0-9.]+)%(?:.*? at\s+(\S+))?(?:.*? ETA\s+(\S+))?`)
	ffRe     = regexp.MustCompile(`time=(\d+):(\d+):(\d+(?:\.\d+)?)`)
	ffRateRe = regexp.MustCompile(`speed=\s*([0-9.]+)x`)
)

// progressOf reads a line of yt-dlp or ffmpeg output. seconds is the episode's length, which
// ffmpeg's position is measured against.
func progressOf(line string, seconds float64) (downloads.Update, bool) {
	line = strings.TrimSpace(plain(line))
	if m := ytRe.FindStringSubmatch(line); m != nil {
		pct, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return downloads.Update{}, false
		}
		pct = min(pct, 100)
		return downloads.Update{State: "downloading", Pct: &pct, Speed: downloads.Rate(ytRate(m[2])), ETA: downloads.Left(clock(m[3]))}, true
	}
	if m := ffRe.FindStringSubmatch(line); m != nil {
		h, _ := strconv.ParseFloat(m[1], 64)
		mi, _ := strconv.ParseFloat(m[2], 64)
		s, _ := strconv.ParseFloat(m[3], 64)
		u := downloads.Update{State: "downloading"}
		at := h*3600 + mi*60 + s
		if seconds > 0 {
			pct := min(at/seconds*100, 99)
			u.Pct = &pct
		}
		if r := ffRateRe.FindStringSubmatch(line); r != nil {
			// Its speed is in seconds of video per second, which only helps to say how long it takes.
			if x, _ := strconv.ParseFloat(r[1], 64); x > 0 && seconds > at {
				u.ETA = downloads.Left((seconds - at) / x)
			}
		}
		return u, true
	}
	return downloads.Update{}, false
}

var units = map[string]float64{"B": 1, "KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30, "KB": 1e3, "MB": 1e6, "GB": 1e9}

// ytRate reads "3.20MiB/s" as bytes per second, and anything else as 0.
func ytRate(s string) float64 {
	s = strings.TrimSuffix(s, "/s")
	i := strings.LastIndexAny(s, "0123456789.") + 1
	n, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return 0
	}
	return n * units[s[i:]]
}

// clock reads "01:02" or "1:02:03" as seconds, and anything else as -1.
func clock(s string) float64 {
	total := 0
	for _, p := range strings.Split(s, ":") {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return -1
		}
		total = total*60 + int(n)
	}
	return float64(total)
}

// Run downloads into a staging directory and moves the finished files out, so a cancelled or
// failed download leaves nothing behind.
func (d *Downloader) Run(ctx context.Context, j downloads.Job, progress func(downloads.Update)) (downloads.Saved, error) {
	var none downloads.Saved
	progress(downloads.Update{State: "finding"})
	script := d.Driver.Path()
	if script == "" {
		return none, ErrMissing
	}
	// ani-cli only reveals which show it picked after the download, so make sure beforehand.
	p, ok := d.Driver.Store.Pick(j.ID)
	if !ok || p.Title == "" {
		urgent := &atomic.Bool{}
		urgent.Store(true)
		if _, err := d.Driver.Find(ctx, Query{ID: j.ID, Names: j.Names, Ep: j.Ep, Mode: j.Mode, Urgent: urgent}); err != nil {
			return none, err
		}
		p, _ = d.Driver.Store.Pick(j.ID)
	}
	if p.Query == "" && len(j.Names) == 0 {
		return none, ErrNoMatch
	}
	query := p.Query
	if query == "" {
		query = j.Names[0]
	}

	dest := filepath.Join(j.Dir, folderOf(j.Dir, j.Title.Main))
	stage := filepath.Join(j.Dir, ".serifu-"+j.Key)
	tmp := filepath.Join(stage, "tmp")
	clean := func() error { return errors.Join(os.RemoveAll(stage), os.MkdirAll(tmp, 0o755)) }
	if err := clean(); err != nil {
		return none, model.Err("unknown", "The download folder can't be written to.", err.Error())
	}
	defer os.RemoveAll(stage)

	host, way := "", d.Driver.way(script)
	a := runArgs{
		query: query, mode: j.Mode, flags: []string{"-d", "-q", j.Quality},
		want: want{Names: j.Names, Ep: j.Ep, Learned: p.Title, Nth: p.Nth},
		// It looks for a player even to download, and gives up without one. "-d" puts the download in its place.
		env:   []string{"ANI_CLI_DOWNLOAD_DIR=" + stage, "ANI_CLI_TMP_DIR=" + tmp, "ANI_CLI_PLAYER=debug"},
		fetch: true,
		shed:  d.Driver.shed(),
		quick: way.quick, within: way.within, proven: way.proven,
		asked: &host,
	}
	if d.FFmpeg != nil {
		a.ffmpeg = d.FFmpeg()
	}
	if a.quick {
		a.pages = d.Driver.shelf().pages(Query{ID: j.ID, Ep: j.Ep})
	}
	attempt := func() (o *outcome, started bool, err error) {
		a.calm = a.calm || !a.quick // without our curl no server can be skipped
		running, quit := context.WithCancel(ctx)
		defer quit()
		f := &follower{seconds: j.Seconds, progress: progress, calm: a.calm, picky: len(a.skip) > 0, quit: quit, now: time.Now}
		a.lines = f.line
		o, err = run(running, script, a)
		started, over := f.end()
		if over != nil && ctx.Err() == nil {
			return nil, started, over
		}
		return o, started, err
	}
	o, started, err := attempt()
	if err == nil && o.err != nil && (o.old || o.fresh) && !started { // it may be the kept pages, so once more without them
		d.Driver.shelf().forget(j.ID)
		way = d.Driver.plain()
		a.quick, a.within, a.proven, a.pages = way.quick, way.within, way.proven, nil
		o, _, err = attempt()
	}
elsewhere:
	for !a.calm {
		switch {
		case err == errLeave && host != "" && !slices.Contains(a.skip, host) && len(a.skip) < maxLeft:
			a.skip = append(a.skip, host)
		case err == errLeave, err == errNobody, len(a.skip) > 0 && err == nil && o.err != nil: // no other server has it
			a.skip, a.calm = nil, true
		default:
			break elsewhere
		}
		slog.Info("a server refuses a download", "key", j.Key, "left", len(a.skip), "waiting", a.calm)
		if err := clean(); err != nil {
			return none, model.Err("unknown", "The download folder can't be written to.", err.Error())
		}
		progress(downloads.Update{State: "finding"})
		o, _, err = attempt()
	}
	switch {
	case err != nil:
		return none, err
	case o.err != nil:
		if strings.Contains(o.err.Message, "ffmpeg") {
			return none, model.Err("no_ani_cli", "Downloads need ffmpeg, and it isn't installed.", "Install it, then try again.")
		}
		return none, o.err
	case o.id != 0 && o.id != j.ID:
		return none, ErrNoMatch
	case len(o.eps) == 1 && o.eps[0] != j.Ep: // the lone episode was not the one asked for
		return none, ErrNotOut
	}
	d.Driver.shelf().keep(j.ID, o)
	if o.fresh {
		d.Driver.shelf().trust(script)
	}
	_ = os.RemoveAll(tmp)
	got, err := collect(stage)
	if err == nil {
		err = rename(&got, len(dest), j.Mode, append([]string{o.title, p.Title, j.Title.Main}, j.Names...))
	}
	if err != nil {
		return none, err
	}
	if d.FFmpeg != nil {
		got.Film = downloads.Fit(ctx, d.FFmpeg(), got.File)
	}
	if j.Mode == model.Sub && got.Subs == "" && got.Film != nil && !got.Film.Text && d.Subtitles != nil {
		got.Subs = d.subtitles(ctx, j, got.File)
	}
	if ctx.Err() != nil {
		return none, ctx.Err()
	}
	return place(got, dest)
}

// subtitles puts the subtitles of another server next to a video that came without. The player does the
// same: it reads them from whichever server has them. It returns "" when none has, which usually means
// that they are in the picture.
func (d *Downloader) subtitles(ctx context.Context, j downloads.Job, video string) string {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	r, err := d.Driver.Find(ctx, Query{ID: j.ID, Names: j.Names, Ep: j.Ep, Mode: j.Mode, Urgent: &atomic.Bool{}})
	if err != nil {
		slog.Warn("no subtitles for a download", "key", j.Key, "err", err)
		return ""
	}
	var asked []string
	for _, l := range r.Links {
		if l.Sub == "" || slices.Contains(asked, l.Sub) || len(asked) == 4 {
			continue
		}
		asked = append(asked, l.Sub)
		one, done := context.WithTimeout(ctx, 8*time.Second)
		data, err := d.Subtitles(one, r.Agent, l)
		done()
		if t, perr := subs.Parse(data); err != nil || perr != nil || len(t.Cues)+len(t.Signs) == 0 {
			continue
		}
		ext := ".srt"
		switch head := string(data[:min(len(data), 512)]); {
		case strings.Contains(head, "WEBVTT"):
			ext = ".vtt"
		case strings.Contains(head, "[Script Info]"):
			ext = ".ass"
		}
		file := strings.TrimSuffix(video, filepath.Ext(video)) + ext
		if os.WriteFile(file, data, 0o644) == nil {
			return file
		}
	}
	return ""
}

func isSubs(name string) bool {
	ext := filepath.Ext(name)
	return ext == ".vtt" || ext == ".ass" || ext == ".srt"
}

// collect finds the video among what was downloaded, and the subtitles that ani-cli leaves next to
// it when it can't put them inside.
func collect(stage string) (got downloads.Saved, err error) {
	entries, err := os.ReadDir(stage)
	if err != nil {
		return got, err
	}
	size := int64(0)
	for _, e := range entries {
		i, err := e.Info()
		switch path := filepath.Join(stage, e.Name()); {
		case err != nil || !i.Mode().IsRegular():
		case isSubs(path):
			got.Subs = path
		case i.Size() > size:
			got.File, size = path, i.Size()
		}
	}
	if got.File == "" {
		return got, model.Err("no_sources", "ani-cli finished without saving a file.", "Try another quality.")
	}
	return got, nil
}

// folderOf is the name of a show's folder. One that has it from an earlier Serifu keeps it.
func folderOf(dir, title string) string {
	names := []string{fsx.OldName(title), fsx.SafeName(title)}
	for n, name := range names {
		if host.MaxPath > 0 { // leave room for the names of the episodes
			name = fsx.Shorten(name, 60)
		}
		if i, err := os.Lstat(filepath.Join(dir, name)); n == len(names)-1 || err == nil && i.IsDir() {
			return name
		}
	}
	return ""
}

// natural undoes what ani-cli does to the title in a file's name, a "_" for all that is not allowed there.
func natural(name string, titles []string) string {
	underscored := strings.NewReplacer("<", "_", ">", "_", ":", "_", `"`, "_", "/", "_", `\`, "_", "|", "_", "?", "_", "*", "_")
	for _, t := range titles {
		if rest, ok := strings.CutPrefix(name, underscored.Replace(t)); ok && t != "" && strings.HasPrefix(rest, " Episode ") {
			return cmp.Or(fsx.Natural(t), "untitled") + rest
		}
	}
	return name
}

// rename gives the files the names they will keep in a folder whose path is this long.
func rename(got *downloads.Saved, folder int, mode model.Mode, titles []string) error {
	room := 240 // of the 255 that disks allow, with something left for endings
	if host.MaxPath > 0 {
		room = max(min(room, host.MaxPath-folder-10), 40)
	}
	for _, p := range []*string{&got.File, &got.Subs} {
		if *p == "" {
			continue
		}
		name := natural(filepath.Base(*p), titles)
		name = cmp.Or(strings.TrimLeft(name, " ."), name)
		if mode == model.Dub { // ani-cli gives both languages the same name, and one would replace the other
			ext := filepath.Ext(name)
			name = strings.TrimSuffix(name, ext) + " (Dub)" + ext
		}
		to := filepath.Join(filepath.Dir(*p), fsx.Shorten(name, room))
		if to == *p {
			continue
		}
		if err := host.Replace(*p, to); err != nil {
			return err
		}
		*p = to
	}
	return nil
}

// place moves the files into the show's folder. What is there already stays: it may be of another show,
// whose name only differs in what no file name may have.
func place(got downloads.Saved, dest string) (downloads.Saved, error) {
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return got, err
	}
	taken := func(path string) bool { _, err := os.Lstat(path); return err == nil }
	name := strings.TrimSuffix(filepath.Base(got.File), filepath.Ext(got.File))
	free := name
	for n := 2; taken(filepath.Join(dest, free+filepath.Ext(got.File))) || got.Subs != "" && taken(filepath.Join(dest, free+filepath.Ext(got.Subs))); n++ {
		free = fmt.Sprintf("%s (%d)", name, n)
	}
	for _, p := range []*string{&got.File, &got.Subs} {
		if *p == "" {
			continue
		}
		to := filepath.Join(dest, free+filepath.Ext(*p))
		if err := host.Replace(*p, to); err != nil {
			return got, err
		}
		*p = to
	}
	return got, nil
}
