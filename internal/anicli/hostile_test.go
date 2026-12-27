package anicli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"serifu/internal/downloads"
	"serifu/internal/model"
	"serifu/internal/store"
)

// another is a driver for a script written on the spot.
func another(t *testing.T, script string) (*Driver, string) {
	t.Helper()
	d, log := driver(t)
	path := filepath.Join(t.TempDir(), "ani-cli")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	d.Path = func() string { return path }
	return prove(d), log
}

const answer = "printf 'All links:\\n1080p A >https://a.example/x.m3u8|||1||\\nSelected link:\\n'\n" +
	"printf '1\\tal:1\\tX\\n' >>\"$ANI_CLI_HIST_DIR/ani-hsts\"\n"

// Something ani-cli left in the background must neither outlive the run nor spoil its answer.
func TestLeftoverChildren(t *testing.T) {
	needsProcesses(t)
	d, log := another(t, "sleep 300 &\necho $! >\"$FAKE_LOG.pid\"\n"+answer)
	r, err := d.Find(t.Context(), query(1, "1", "X"))
	if err != nil || len(r.Links) != 1 {
		t.Errorf("%+v %v", r, err)
	}
	if !gone(waitPid(t, log)) {
		t.Error("a child outlived the run")
	}
}

// Episode numbers become file names, addresses and later arguments, so only numbers are kept.
func TestOddEpisodesAreDropped(t *testing.T) {
	d, _ := another(t, "ep=$(printf '1\\n../../x\\n2\\n<b>\\n-1\\n12.5\\n' | dmenu -l 20 -p 'Select episode: ')\n"+answer)
	r, err := d.Find(t.Context(), query(1, "1", "X"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(r.Eps, " "); got != "1 2 12.5" {
		t.Errorf("episodes = %q", got)
	}
}

// Every server is probed at once, so an endless list would open endless connections.
func TestLinksAreLimited(t *testing.T) {
	var b strings.Builder
	b.WriteString("All links:\n")
	for i := range 20_000 {
		fmt.Fprintf(&b, "1080p s%d >https://victim.example/%d|||1||\n", i, i)
	}
	if n := len(parseLinks(b.String())); n > 200 {
		t.Errorf("%d links", n)
	}
}

func downloadJob(dir string, id int, ep, title string) downloads.Job {
	return downloads.Job{Names: []string{title}, Dir: dir, Download: model.Download{Key: downloads.Key(id, ep, model.Sub), ID: id, Ep: ep, Mode: model.Sub, Quality: "best", Title: model.Title{Main: title}}}
}

// ani-cli takes a lone episode without asking, so it may not be the one that was wanted.
func TestDownloadOfTheWrongLoneEpisode(t *testing.T) {
	d, _ := driver(t)
	d.Store.LearnPick(401, store.Pick{Query: "Only Film", Title: "Only Film"})
	dir := t.TempDir()
	got, err := (&Downloader{Driver: d}).Run(t.Context(), downloadJob(dir, 401, "2", "Only Film"), func(downloads.Update) {})
	if err != ErrNotOut {
		t.Errorf("episode 2 gave %q, %v", filepath.Base(got.File), err)
	}
}

// Light novel titles are long, and a name cut short loses its episode number and its ending.
func TestLongTitlesKeepTheirEpisodes(t *testing.T) {
	title := strings.TrimSpace(strings.Repeat("Reborn as a Lighthouse ", 6)) // 137 bytes
	d, _ := another(t, "ep=$(printf '1\\n2\\n' | dmenu -l 20 -p 'Select episode: ')\nn=\"$ANI_CLI_DOWNLOAD_DIR/"+title+" Episode $ep\"\n"+
		"printf 'video %s' $ep >\"$n.mp4\"\nprintf 'WEBVTT, which is longer than the video' >\"$n.vtt\"\nprintf '%s\\tal:1\\tX\\n' $ep >>\"$ANI_CLI_HIST_DIR/ani-hsts\"\n")
	d.Store.LearnPick(1, store.Pick{Query: "X", Title: "X"})
	dir := t.TempDir()
	files := map[string]string{}
	for _, ep := range []string{"1", "2"} {
		f, err := (&Downloader{Driver: d}).Run(t.Context(), downloadJob(dir, 1, ep, title), func(downloads.Update) {})
		if err != nil {
			t.Fatal(err)
		}
		files[ep] = f.File
	}
	for ep, f := range files {
		if data, _ := os.ReadFile(f); string(data) != "video "+ep || filepath.Ext(f) != ".mp4" {
			t.Errorf("episode %s is %q holding %q", ep, filepath.Base(f), data)
		}
	}
}

// Output and complaints arrive on two pipes at once, and progress must be told one line at a time.
func TestProgressFromBothPipes(t *testing.T) {
	d, _ := another(t, "for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do printf '[download] %s%%\\n' $i; printf '[download] %s%%\\n' $i >&2; done\n"+
		"printf x >\"$ANI_CLI_DOWNLOAD_DIR/X Episode 1.mp4\"\n"+answer)
	d.Store.LearnPick(1, store.Pick{Query: "X", Title: "X"})
	dir := t.TempDir()
	q := downloads.Open(filepath.Join(t.TempDir(), "d.json"), &Downloader{Driver: d}, func() string { return dir })
	go q.Start(t.Context())
	q.Add(downloadJob(dir, 1, "1", "X"))
	for range 200 {
		if l := q.List(); l[0].State == "done" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("%+v", q.List())
}

// Damaged state must not bring the whole app down, again at every start.
func TestJobWithoutNames(t *testing.T) {
	d, _ := driver(t)
	d.Store.LearnPick(401, store.Pick{Title: "Only Film"})
	dir := t.TempDir()
	j := downloadJob(dir, 401, "1", "Only Film")
	j.Names = nil
	if _, err := (&Downloader{Driver: d}).Run(t.Context(), j, func(downloads.Update) {}); err == nil {
		t.Error("what was downloaded?")
	}
}

func FuzzOutput(f *testing.F) {
	f.Add("\x1b[1;31mNo results found!\x1b[0m\nAll links:\n1080p A b >https://a.example/x|https://r/|https://r|1|https://a|https://s\nSelected link:\n")
	f.Add("[download]  12.3% of ~ 300.00MiB at    5.20MiB/s ETA 00:51\rtime=01:02:03.4 speed=1.2x")
	f.Fuzz(func(t *testing.T, s string) {
		for _, l := range parseLinks(s) {
			for _, u := range []string{l.URL, l.Referer, l.Origin, l.Audio, l.Sub} {
				if u != "" && !strings.HasPrefix(strings.ToLower(u), "http") || strings.ContainsAny(u, "\r\n\x00") {
					t.Errorf("address %q", u)
				}
			}
		}
		explain(s)
		if u, ok := progressOf(s, 1440); ok && u.Pct != nil && !(*u.Pct >= 0 && *u.Pct <= 100) {
			t.Errorf("%q is %v%%", s, *u.Pct)
		}
		choose(strings.Split(s, "\n"), want{Names: []string{s, "A"}, Learned: "A"})
		if strings.HasPrefix(cleanQuery(s), "-") || strings.ContainsAny(cleanQuery(s), "\n\t") {
			t.Errorf("query %q", cleanQuery(s))
		}
	})
}

// ani-cli writes "_" for all that no file name may have. People see these names.
func TestNamesReadNaturally(t *testing.T) {
	const title = `Frieren: Beyond "Journey's" End?`
	d, _ := another(t, "ep=$(printf '1\\n2\\n' | dmenu -l 20 -p 'Select episode: ')\nt='Frieren: Beyond \"Journey'\"'\"'s\" End?'\n"+
		"n=\"$ANI_CLI_DOWNLOAD_DIR/$(printf '%s' \"$t Episode $ep\" | tr '<>:\"/\\\\|?*' '_')\"\nprintf 'video %s' $ep >\"$n.mp4\"\nprintf WEBVTT >\"$n.vtt\"\n"+
		"printf '%s\\tal:1\\t%s\\n' $ep \"$t\" >>\"$ANI_CLI_HIST_DIR/ani-hsts\"\n")
	d.Store.LearnPick(1, store.Pick{Query: "X", Title: "X"})
	run := func(dir, ep, title string) string {
		t.Helper()
		got, err := (&Downloader{Driver: d}).Run(t.Context(), downloadJob(dir, 1, ep, title), func(downloads.Update) {})
		if err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(got.File); string(data) != "video "+ep || got.Subs != strings.TrimSuffix(got.File, ".mp4")+".vtt" {
			t.Errorf("%+v holds %q, %v", got, data, err)
		}
		at, err := filepath.Rel(dir, got.File)
		if err != nil {
			t.Fatal(err)
		}
		return filepath.ToSlash(at)
	}
	dir := t.TempDir()
	const name = "Frieren - Beyond 'Journey's' End"
	if got := run(dir, "1", title); got != name+"/"+name+" Episode 1.mp4" {
		t.Error(got)
	}
	// Another show may get the same name. Neither loses its episode.
	if got := run(dir, "1", title+"?"); got != name+"/"+name+" Episode 1 (2).mp4" {
		t.Error(got)
	}
	// A folder from an earlier Serifu goes on being the show's, and what is in it stays.
	dir = t.TempDir()
	old := filepath.Join(dir, "Frieren_ Beyond _Journey's_ End_")
	before := filepath.Join(old, "Frieren_ Beyond _Journey's_ End_ Episode 1.mp4")
	if err := errors.Join(os.Mkdir(old, 0o755), os.WriteFile(before, []byte("before"), 0o600)); err != nil {
		t.Fatal(err)
	}
	if got := run(dir, "2", title); got != filepath.Base(old)+"/"+name+" Episode 2.mp4" {
		t.Error(got)
	}
	if data, _ := os.ReadFile(before); string(data) != "before" {
		t.Error("the older episode was touched")
	}
}
