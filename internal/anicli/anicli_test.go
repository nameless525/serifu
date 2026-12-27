package anicli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"serifu/internal/downloads"
	"serifu/internal/host"
	"serifu/internal/host/hosttest"
	"serifu/internal/model"
	"serifu/internal/store"
)

// The bridge is this binary under another name, in tests as in life.
func TestMain(m *testing.M) {
	hosttest.Main()
	if IsBridge() {
		os.Exit(Bridge(os.Getenv(runEnv), os.Args[1:], os.Stdin, os.Stdout))
	}
	os.Setenv("GORACE", "atexit_sleep_ms=0") // or every bridge would linger for a second under -race
	os.Exit(m.Run())
}

func driver(t *testing.T) (d *Driver, log string) {
	t.Helper()
	hosttest.NeedsShell(t)
	script, err := filepath.Abs("testdata/ani-cli")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Flush() }) // or it writes while the folder is being deleted
	log = filepath.Join(t.TempDir(), "runs")
	t.Setenv("FAKE_LOG", log)
	t.Setenv("ANI_CLI_DEFAULT_SOURCE", "history") // the person's own settings must not leak in
	return prove(&Driver{Path: func() string { return script }, Store: st}), log
}

// prove spares a driver the second, plain run that a failure takes with a script our own shell has not run yet.
func prove(d *Driver) *Driver {
	if !inside && within(d.Path()) {
		d.shelf().trust(d.Path())
	}
	return d
}

// needsProcesses skips what is about the processes of a run where there are none.
func needsProcesses(t *testing.T) {
	if within("") {
		t.Skip("everything is in this process")
	}
}

func query(id int, ep string, names ...string) Query {
	u := &atomic.Bool{}
	u.Store(true)
	return Query{ID: id, Names: names, Ep: ep, Mode: model.Sub, Urgent: u}
}

func runs(t *testing.T, log string) []string {
	t.Helper()
	data, err := os.ReadFile(log)
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func TestFindOneRunGivesEverything(t *testing.T) {
	d, log := driver(t)
	r, err := d.Find(t.Context(), query(101, "12.5", "Lantern Road", "Tourou no Michi"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"1", "2", "3", "12.5", "13"}; !slices.Equal(r.Eps, want) {
		t.Errorf("episodes = %v, want %v", r.Eps, want)
	}
	if r.Agent != "FakeBrowser/1.0" {
		t.Errorf("agent = %q", r.Agent)
	}
	want := []model.Link{
		{Height: 1080, Server: "Some Server 2", URL: "https://one.example/101/sub/12.5/1080.m3u8?a=1&b=2", Referer: "https://refer.example/", Origin: "https://refer.example", HLS: true, Audio: "https://one.example/audio.m3u8", Sub: "https://one.example/s.vtt"},
		{Height: 720, Server: "Some Server 2", URL: "https://one.example/101/sub/12.5/720.m3u8", Referer: "https://refer.example/", Origin: "https://refer.example", HLS: true, Audio: "https://one.example/audio.m3u8", Sub: "https://one.example/s.vtt"},
		{Server: "Plain", URL: "https://two.example/12.5.m3u8", HLS: true},
		{Height: 480, Server: "File-Host", URL: "https://three.example/12.5.mp4", Referer: "https://refer.example/"},
	}
	if !slices.Equal(r.Links, want) {
		t.Errorf("links = %+v", r.Links)
	}
	if n := len(runs(t, log)); n != 1 {
		t.Errorf("ran ani-cli %d times", n)
	}
}

func TestFindRightShow(t *testing.T) {
	for _, c := range []struct {
		name  string
		id    int
		names []string
		runs  int
	}{
		{"sequel by its own name", 102, []string{"Lantern Road Season 2", "Lantern Road"}, 2}, // the first search finds nothing
		{"film", 103, []string{"Lantern Road", "Lantern Road: The Movie"}, 2},
		{"straight and curly quotes", 202, []string{"Paper Kingdom's End"}, 1},
		{"shared name, second", 302, []string{"Twin Stars"}, 2},
		{"shared name, third", 303, []string{"Twin Stars"}, 3},
		{"lone result", 401, []string{"Only Film"}, 1},
		{"found under its other name", 502, []string{"Odd Name", "Kimyou na Namae"}, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, log := driver(t)
			r, err := d.Find(t.Context(), query(c.id, "1", c.names...))
			if err != nil {
				t.Fatalf("%v after %q", err, runs(t, log))
			}
			if !strings.Contains(r.Links[0].URL, "/"+strconv.Itoa(c.id)+"/") {
				t.Errorf("wrong show: %s", r.Links[0].URL)
			}
			if n := len(runs(t, log)); n != c.runs {
				t.Errorf("ran %d times, want %d: %q", n, c.runs, runs(t, log))
			}
		})
	}
}

func TestWinningChoiceIsRemembered(t *testing.T) {
	d, log := driver(t)
	for range 2 {
		if _, err := d.Find(t.Context(), query(303, "1", "Twin Stars")); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(runs(t, log)); n != 4 {
		t.Errorf("ran %d times, want three to learn and one to use it", n)
	}
}

func TestTitleCannotBecomeAnOption(t *testing.T) {
	d, log := driver(t)
	if _, err := d.Find(t.Context(), query(901, "1", "-dashed-")); err != nil {
		t.Fatal(err)
	}
	if got := runs(t, log)[0]; got != "dashed-" {
		t.Errorf("ani-cli was given %q", got)
	}
	for in, want := range map[string]string{"--dub": "dub", "-": "untitled", " - -v ": "v", "a\n b": "a b"} {
		if got := cleanQuery(in); got != want {
			t.Errorf("cleanQuery(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestErrors(t *testing.T) {
	for _, c := range []struct {
		title, ep string
		want      *model.Error
	}{
		{"nobody has heard of this", "1", ErrNoMatch},
		{"Not Yet", "1", ErrNotOut},
		{"Lantern Road", "9", ErrNotOut},
		{"Only Film", "2", ErrNotOut},
		{"Silent Show", "1", ErrNoSources},
		{"blocked", "1", ErrBlocked},
		{"offline", "1", ErrOffline},
	} {
		d, _ := driver(t)
		id := map[string]int{"Not Yet": 601, "Lantern Road": 101, "Only Film": 401, "Silent Show": 701}[c.title]
		if _, err := d.Find(t.Context(), query(id, c.ep, c.title)); err != c.want {
			t.Errorf("%s episode %s: got %v, want %v", c.title, c.ep, err, c.want)
		}
	}
	d, _ := driver(t)
	for title, code := range map[string]string{"broken": "offline", "garbled": "unknown", "noffmpeg": "no_ani_cli"} {
		_, err := d.Find(t.Context(), query(1, "1", title))
		var e *model.Error
		if !errors.As(err, &e) || e.Code != code {
			t.Errorf("%s: got %v, want code %s", title, err, code)
		} else if strings.Contains(e.Message+e.Hint, "source.example") {
			t.Errorf("%s: an outside address leaked: %+v", title, e)
		}
	}
	d.Path = func() string { return "" }
	if _, err := d.Find(t.Context(), query(1, "1", "x")); err != ErrMissing {
		t.Errorf("missing ani-cli: %v", err)
	}
}

func TestMissingEpisodeStillGivesTheList(t *testing.T) {
	d, _ := driver(t)
	r, err := d.Find(t.Context(), query(101, "99", "Lantern Road"))
	if err != ErrNotOut || r == nil || len(r.Eps) != 5 {
		t.Fatalf("got %+v, %v", r, err)
	}
}

func TestDub(t *testing.T) {
	d, _ := driver(t)
	q := query(101, "1", "Lantern Road")
	q.Mode = model.Dub
	r, err := d.Find(t.Context(), q)
	if err != nil || !strings.Contains(r.Links[0].URL, "/dub/") {
		t.Fatalf("%+v %v", r, err)
	}
}

func waitPid(t *testing.T, log string) int {
	t.Helper()
	for range 100 {
		if data, err := os.ReadFile(log + ".pid"); err == nil && len(data) > 1 {
			pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
			return pid
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("the script never started")
	return 0
}

func gone(pid int) bool {
	if within("") { // it never had one
		return true
	}
	return died(pid)
}

func died(pid int) bool {
	for range 100 {
		if !host.Alive(pid) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func TestPersonPushesPrefetchAside(t *testing.T) {
	d, log := driver(t)
	guess := func() Query { q := query(1, "1", "hang"); q.Urgent.Store(false); return q }
	first := make(chan error, 1)
	go func() { _, err := d.Find(t.Context(), guess()); first <- err }()
	pid := waitPid(t, log)

	busy, cancel := context.WithCancel(t.Context())
	defer cancel()
	go d.Find(busy, query(1, "1", "hang")) // a person takes the second place
	time.Sleep(200 * time.Millisecond)
	if _, err := d.Find(t.Context(), query(101, "1", "Lantern Road")); err != nil {
		t.Fatal(err)
	}
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Errorf("the prefetch ended with %v", err)
	}
	if !gone(pid) {
		t.Error("its child process is still running")
	}
}

func TestDownload(t *testing.T) {
	d, log := driver(t)
	dir := t.TempDir()
	dl := &Downloader{Driver: d}
	job := downloads.Job{Names: []string{"Lantern Road"}, Dir: dir, Seconds: 1440, Download: model.Download{Key: "101-2-sub", ID: 101, Ep: "2", Mode: model.Sub, Quality: "720", Title: model.Title{Main: "Lantern Road: What/If?"}}}
	var states []string
	var pcts []float64
	got, err := dl.Run(t.Context(), job, func(u downloads.Update) {
		if len(states) == 0 || states[len(states)-1] != u.State {
			states = append(states, u.State)
		}
		if u.Pct != nil {
			pcts = append(pcts, *u.Pct)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "Lantern Road - What-If", "Lantern Road Episode 2.mp4"); got.File != want || got.Subs != strings.TrimSuffix(want, "mp4")+"vtt" {
		t.Errorf("got %+v, want %s", got, want)
	}
	if data, _ := os.ReadFile(got.File); string(data) != "video 720" {
		t.Errorf("content = %q", data)
	}
	if !slices.Equal(states, []string{"finding", "downloading"}) || !slices.Equal(pcts, []float64{12.3, 100}) {
		t.Errorf("progress = %v %v", states, pcts)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".serifu-*")); len(left) > 0 {
		t.Errorf("left behind %v", left)
	}
	if got := runs(t, log); len(got) != 2 || got[1] != "-d -q 720 Lantern Road" {
		t.Errorf("runs = %q", got)
	}
}

func TestCancelDownloadKillsTheGroup(t *testing.T) {
	needsProcesses(t)
	d, log := driver(t)
	d.Store.LearnPick(801, store.Pick{Query: "Slow Show", Title: "Slow Show"})
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := (&Downloader{Driver: d}).Run(ctx, downloads.Job{Names: []string{"Slow Show"}, Dir: dir,
			Download: model.Download{Key: "801-1-sub", ID: 801, Ep: "1", Mode: model.Sub, Quality: "best", Title: model.Title{Main: "Slow Show"}}}, func(downloads.Update) {})
		done <- err
	}()
	pid := waitPid(t, log)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("ended with %v", err)
	}
	if !gone(pid) {
		t.Error("its child process is still running")
	}
	if left, _ := os.ReadDir(dir); len(left) > 0 {
		t.Errorf("left behind %v", left)
	}
}

func TestProgressLines(t *testing.T) {
	u, ok := progressOf("[download]  45.6% of ~ 310.02MiB at    3.20MiB/s ETA 01:02 (frag 120/300)", 0)
	if !ok || *u.Pct != 45.6 || u.Speed != "3.4 MB/s" || u.ETA != "1 min" {
		t.Errorf("yt-dlp: %+v", u)
	}
	u, ok = progressOf("[download]   0.1% of ~ 310.02MiB at  Unknown B/s ETA Unknown", 0)
	if !ok || u.Speed != "" || u.ETA != "" {
		t.Errorf("yt-dlp unknown: %+v", u)
	}
	u, ok = progressOf("frame= 100 fps=0.0 q=-1.0 size=  1024kB time=00:06:00.00 bitrate= 139.8kbits/s speed=12.0x", 1440)
	if !ok || *u.Pct != 25 || u.Speed != "" || u.ETA != "2 min" {
		t.Errorf("ffmpeg: %+v", u)
	}
	if _, ok = progressOf("[download] Destination: x.mp4", 0); ok {
		t.Error("a file name is not progress")
	}
}

func TestChoose(t *testing.T) {
	menu := []string{"1 Paper Kingdom’s End", "2 Paper Kingdom’s End Season 2", "3 Kami no Oukoku 3rd Season", "4 Kami no Oukoku: ●● no Mahou", "5 Café, au lait!", "6 Hero II"}
	for _, c := range []struct {
		names []string
		skip  []string
		want  string
	}{
		{[]string{"Paper Kingdom's End"}, nil, "1"},
		{[]string{"PAPER KINGDOM'S END: Season 2"}, nil, "2"},
		{[]string{"Paper Kingdoms End 2nd Season", "Kami no Oukoku 2nd Season"}, nil, "2"},
		{[]string{"Paper Kingdom's End Season 3", "Kami no Oukoku 3rd Season"}, nil, "3"},
		{[]string{"Cafe au Lait"}, nil, "5"},
		{[]string{"Hero 2"}, nil, "6"},
		{[]string{"Paper Kingdom's End"}, []string{"1 Paper Kingdom’s End"}, "2"},
	} {
		got, _ := choose(menu, want{Names: c.names, Skip: c.skip})
		if n, _, _ := strings.Cut(got, " "); n != c.want {
			t.Errorf("%v chose %q, want line %s", c.names, got, c.want)
		}
	}
	if line, s := choose(menu, want{Names: []string{"Zzyzx"}}); s >= plausible {
		t.Errorf("a stranger matched %q at %.2f", line, s)
	}
}

func TestBridgeOtherPromptsQuit(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, wantFile), []byte(`{"names":["x"],"ep":"1"}`), 0o600)
	var out bytes.Buffer
	if code := Bridge(dir, []string{"-dmenu", "-p", "Playing episode 1 of x... "}, strings.NewReader("next\nquit\n"), &out); code != 0 || out.String() != "quit\n" {
		t.Errorf("%d %q", code, out.String())
	}
}

func TestParseLinksDropsAnythingOdd(t *testing.T) {
	out := "\x1b[A\x1b[K\x1b7\x1b[2K\rAll links:\n" +
		"1080p ok >https://a.example/x.m3u8|javascript:alert(1)|file:///etc/passwd|1|--script=x|ftp://a\n" +
		"720p bad >http:///nohost|||1||\n" +
		"nonsense\n" +
		"360p  >https://b.example/y.mp4\n" +
		"Selected link:\n480p late >https://c.example/z.m3u8|||1||\n"
	got := parseLinks(out)
	want := []model.Link{{Height: 1080, Server: "ok", URL: "https://a.example/x.m3u8", HLS: true}, {Height: 360, Server: "Unnamed", URL: "https://b.example/y.mp4"}}
	if !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
}
