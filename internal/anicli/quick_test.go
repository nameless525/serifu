package anicli

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"serifu/internal/downloads"
	"serifu/internal/host"
	"serifu/internal/host/hosttest"
	"serifu/internal/model"
)

// quick is a driver for testdata/quick-cli. asked returns what has reached the real curl since it was
// last called.
func quick(t *testing.T) (d *Driver, asked func() []string) {
	t.Helper()
	d, _ = driver(t)
	at, _ := filepath.Abs("testdata")
	log := filepath.Join(t.TempDir(), "curl")
	t.Setenv("CURL_LOG", log)
	t.Setenv("PATH", hosttest.Path(filepath.Dir(curlTwo(t))))
	d.Path = func() string { return filepath.Join(at, "quick-cli") }
	return prove(d), func() []string {
		data, _ := os.ReadFile(log)
		os.Remove(log)
		return strings.Fields(string(data))
	}
}

func curlTwo(t *testing.T) string {
	t.Helper()
	text, err := os.ReadFile("testdata/bin/curl_two")
	if err != nil {
		t.Fatal(err)
	}
	return hosttest.Program(t, filepath.Join(t.TempDir(), "curl_two"), string(text))
}

const (
	searched = "https://site.example/search?q=Lantern" // the rest of the title is another field
	listed   = "https://site.example/show/8?ep=1"
)

func find(t *testing.T, d *Driver, q Query) *Result {
	t.Helper()
	r, err := d.Find(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func same(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	got = slices.DeleteFunc(got, func(s string) bool { return s == "Road" })
	if !slices.Equal(got, want) {
		t.Errorf("%s: asked for\n  %s\nand not\n  %s", what, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestServersAreLeftToTheRelay(t *testing.T) {
	d, asked := quick(t)
	var mu sync.Mutex
	var spotted []string
	q := query(8, "2", "Lantern Road")
	q.Spotted = func(agent string, l model.Link) {
		mu.Lock()
		defer mu.Unlock()
		spotted = append(spotted, fmt.Sprint(agent, " ", l.URL, " ", l.Referer, " ", l.Origin, " ", l.HLS))
	}
	r := find(t, d, q)
	same(t, "new show", asked(), searched, listed, "https://site.example/show/8?ep=2")
	link := model.Link{Server: "BigOne", URL: "https://bigone.example/3/2.m3u8?token=1", Referer: "https://refer.example/", Origin: "https://refer.example", HLS: true, Sub: "https://subs.example/s.vtt"}
	other := link
	other.Server, other.URL = "Two", "https://two.example/3/2.m3u8?token=1"
	if !r.Quick || !slices.Equal(r.Links, []model.Link{link, other}) || strings.Join(r.Eps, " ") != "1 2 2.5" {
		t.Errorf("%+v", r)
	}
	tail := " https://refer.example/ https://refer.example true"
	if want := []string{"FakeBrowser/1.0 " + link.URL + tail, "FakeBrowser/1.0 " + other.URL + tail}; !slices.Equal(spotted, want) {
		t.Errorf("spotted %q", spotted)
	}
}

func TestKnownShowTakesOneRequest(t *testing.T) {
	d, asked := quick(t)
	find(t, d, query(8, "2", "Lantern Road"))
	asked()
	find(t, d, query(8, "2.5", "Lantern Road"))
	same(t, "known show", asked(), "https://site.example/show/8?ep=2.5")

	// The first episode has the same address as the list. Its links must be new all the same.
	r := find(t, d, query(8, "1", "Lantern Road"))
	same(t, "first episode", asked(), listed)
	if u := r.Links[0].URL; u != "https://bigone.example/1/1.m3u8?token=1" {
		t.Errorf("links from an earlier page: %s", u)
	}

	q := query(8, "1", "Lantern Road")
	q.Fresh = true
	find(t, d, q)
	same(t, "fresh", asked(), searched, listed, listed)

	// An episode that is not in the list we have may be new, so the list is asked for again.
	if _, err := d.Find(t.Context(), query(8, "3", "Lantern Road")); err != ErrNotOut {
		t.Error(err)
	}
	same(t, "an episode not out yet", asked(), searched, listed)

	files, _ := filepath.Glob(filepath.Join(d.Store.Dir(), "pages", "*.gz"))
	if len(files) != 2 {
		t.Errorf("kept %v", files)
	}
	for _, f := range files {
		if i, err := os.Stat(f); err != nil || host.OS != "windows" && i.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v", f, i.Mode())
		}
		os.WriteFile(f, []byte("not what it was"), 0o600)
	}
	find(t, d, query(8, "2", "Lantern Road"))
	same(t, "damaged files", asked(), searched, listed, "https://site.example/show/8?ep=2")
}

func TestHowLongPagesAreKept(t *testing.T) {
	s := shelf{t.TempDir()}
	put := func(n int, age time.Duration, eps string) {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		z.ModTime, z.Name, z.Comment = time.Now().Add(-age), "ab"+fmt.Sprint(n), eps
		z.Write([]byte("page"))
		z.Close()
		os.WriteFile(s.path(1, n), b.Bytes(), 0o600)
	}
	const day = 24 * time.Hour
	for _, c := range []struct {
		search, list time.Duration
		over         bool
		ep, want     string
	}{
		{time.Hour, time.Hour, false, "2", "ab1 ab2"},
		{day, day, false, "2", "ab1"}, // the list of a running show grows
		{day, day, true, "2", "ab1 ab2"},
		{8 * day, day, true, "2", "ab2"},
		{8 * day, 8 * day, true, "2", ""},
		{-day, -day, true, "2", ""}, // the clock was wrong
		{time.Hour, time.Hour, true, "3", ""},
	} {
		put(1, c.search, "1 2")
		put(2, c.list, "1 2")
		var got []string
		for _, p := range s.pages(Query{ID: 1, Ep: c.ep, Over: c.over}) {
			got = append(got, p.key)
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%+v: %q", c, g)
		}
	}
	for id := range maxKept + 50 {
		s.save(id+10, 1, page{key: "ab", body: []byte("x")}, nil)
	}
	if files, _ := filepath.Glob(filepath.Join(s.dir, "*.gz")); len(files) > maxKept {
		t.Errorf("%d files", len(files))
	}
}

func TestQuickFailsSafe(t *testing.T) {
	d, asked := quick(t)
	q := query(8, "2", "Lantern Road")
	tries := 0
	q.Plays = func(r *Result) bool { tries++; return !r.Quick }
	r := find(t, d, q)
	if r.Quick || tries != 2 || len(r.Links) != 2 || r.Links[0].Height != 720 || r.Links[1].Height != 360 {
		t.Errorf("%d tries, %+v", tries, r)
	}
	if n := len(asked()); n != 3+5+2 { // two of them have a second word
		t.Errorf("%d requests", n)
	}

	// Plain worked where quick did not, so quick is off for a day, but only for this very script.
	if r := find(t, d, query(8, "2", "Lantern Road")); r.Quick {
		t.Error("still quick")
	}
	script := d.Path()
	text, _ := os.ReadFile(script)
	newer := filepath.Join(t.TempDir(), "ani-cli")
	os.WriteFile(newer, append(text, "# a new version\n"...), 0o755)
	d.Path = func() string { return newer }
	if r := find(t, d, query(8, "2", "Lantern Road")); !r.Quick {
		t.Error("another version is not quick")
	}
	d.Path = func() string { return script }
	past := time.Now().Add(-25 * time.Hour)
	os.Chtimes(d.shelf().plainFile(), past, past)
	if r := find(t, d, query(8, "2", "Lantern Road")); !r.Quick {
		t.Error("not quick a day later")
	}
	t.Setenv("SERIFU_PLAIN", "1")
	if r := find(t, d, query(8, "2", "Lantern Road")); r.Quick {
		t.Error("SERIFU_PLAIN=1 is quick")
	}
}

// When nothing plays either way, that says nothing about being quick.
func TestQuickIsNotBlamedForTheServers(t *testing.T) {
	d, _ := quick(t)
	q := query(8, "2", "Lantern Road")
	q.Plays = func(r *Result) bool { return false }
	find(t, d, q)
	if d.shelf().distrusts(d.Path()) {
		t.Error("quick was switched off")
	}
}

// A page from earlier may lead nowhere. The person must not hear of it.
func TestKeptPagesFailSafe(t *testing.T) {
	d, asked := quick(t)
	find(t, d, query(8, "1", "Lantern Road"))
	asked()
	t.Setenv("CURL_SAYS", "empty")
	if _, err := d.Find(t.Context(), query(8, "2", "Lantern Road")); err != ErrNoSources {
		t.Error(err)
	}
	same(t, "once with the kept pages and once without", asked(), "https://site.example/show/8?ep=2", searched, listed, "https://site.example/show/8?ep=2")
	if p := d.shelf().pages(Query{ID: 8, Ep: "1"}); p != nil {
		t.Error("they are still there")
	}
}

// Errors that quick had no part in are final: asking again would only cost requests.
func TestRealErrorsAreNotRepeated(t *testing.T) {
	for says, n := range map[string]int{"moved": 2, "empty": 3} {
		d, asked := quick(t)
		t.Setenv("CURL_SAYS", says)
		if _, err := d.Find(t.Context(), query(8, "2", "Lantern Road")); err == nil {
			t.Error("no error")
		}
		if got := asked(); len(got) != n+1 {
			t.Errorf("%s: %q", says, got)
		}
	}
	t.Setenv("CURL_SAYS", "")
	d, asked := quick(t)
	if _, err := d.Find(t.Context(), query(999, "2", "Lantern Road")); err != ErrNoMatch {
		t.Error(err)
	}
	// Two candidates, each with its list and its page, but the search is not repeated in between.
	if got := asked(); len(slices.DeleteFunc(got, func(s string) bool { return !strings.Contains(s, "search") })) != 1 {
		t.Errorf("%q", got)
	}
}

func TestCancelKillsCurl(t *testing.T) {
	if inside {
		t.Skip("there is no other curl")
	}
	d, _ := quick(t)
	t.Setenv("CURL_SAYS", "hang")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { _, err := d.Find(ctx, query(8, "2", "Lantern Road")); done <- err }()
	pid := waitPid(t, os.Getenv("CURL_LOG"))
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if !died(pid) {
		t.Error("curl is still running")
	}
}

func TestDownloadsReadTheRealPlaylists(t *testing.T) {
	d, asked := quick(t)
	find(t, d, query(8, "2", "Lantern Road"))
	asked()
	dir := t.TempDir()
	dl := &Downloader{Driver: d}
	got, err := dl.Run(t.Context(), downloadJob(dir, 8, "2.5", "Lantern Road"), func(downloads.Update) {})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "download", asked(), "https://site.example/show/8?ep=2.5", "https://bigone.example/1/2.5.m3u8?token=1", "https://two.example/1/2.5.m3u8?token=1")
	if data, _ := os.ReadFile(got.File); !strings.HasPrefix(string(data), "720p BigOne") {
		t.Errorf("%s", data)
	}
	t.Setenv("CURL_SAYS", "empty")
	if _, err := dl.Run(t.Context(), downloadJob(dir, 8, "2", "Lantern Road"), func(downloads.Update) {}); err != ErrNoSources {
		t.Error(err)
	}
	same(t, "failed download", asked(), "https://site.example/show/8?ep=2", searched, listed, "https://site.example/show/8?ep=2")
}

// ani-cli may change in any way. What it asks that we do not understand must reach the real curl
// untouched, and so must its answer.
func TestStandInIsTransparent(t *testing.T) {
	dir := t.TempDir()
	real := hosttest.Program(t, filepath.Join(dir, "real"), "#!/bin/sh\nprintf '%s|' \"$@\"\nprintf 'a\\0b\\377\\n\\n'\ncat\necho \"to stderr, PATH $PATH\" >&2\nfor a; do case $a in exit*) exit ${a#exit};; kill) kill -9 $$;; esac; done\n")
	self, _ := os.Executable()
	bin, err := stands(self, dir, "", []string{"curl_x"})
	if err != nil {
		t.Fatal(err)
	}
	us := filepath.Join(bin, "curl_x"+host.Exe)
	setCurl(t, dir, errand{Real: map[string]string{"curl_x": real}, Stand: true})
	call := func(program, path string, args []string) string {
		cmd := exec.Command(program, args...)
		cmd.Env = append(os.Environ(), "PATH="+path, runEnv+"="+dir, "BB_GLOBBING=0")
		cmd.Stdin = strings.NewReader("from stdin")
		var out, errs bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errs
		err := cmd.Run()
		return fmt.Sprintf("%q %q %v", out.String(), errs.String(), err)
	}
	const site, w = "https://site.example/x", " %{http_code}"
	for _, args := range [][]string{
		{"-sL", "-w", w, site, "--get", "--data-urlencode", "q=a b&c"}, // the first one says which host is the site
		{"-sL", "-w", w, site, "-d", "post"},
		{"-sL", "-w", w, site},
		{"-sL", "-w", w, site},
		{"-sL", "-w", w, "https://site.example/list.m3u8"},
		{"-sL", "-w", w, "https://other.example/page"},
		{"-sL", "-w", w, "-d", "x=1", "https://other.example/list.m3u8"},
		{"-sL", "-w", w, "-X", "POST", "https://other.example/list.m3u8"},
		{"-sL", "-w", w, "-I", "https://other.example/list.m3u8"},
		{"-sL", "-w", w, "-o", "file", "https://other.example/list.m3u8"},
		{"-sL", "-w", "%{json}", "https://other.example/list.m3u8"},
		{"-sL", "-w", w, "https://other.example/list.m3u8", "https://other.example/b.m3u8"},
		{"-sL", "-H", "@file", "https://other.example/list.m3u8"},
		{"file:///x.m3u8"}, {"other.example/list.m3u8"}, {"-w"}, {"--version"}, {}, {"exit22"}, {"", "a\nb", "ü"},
		{"-sL", site, "exit7"},
	} {
		want := call(real, os.Getenv("PATH"), args)
		if got := call(us, hosttest.Path(bin), args); got != want {
			t.Errorf("%q:\n got %s\nwant %s", args, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, stoodFile)); err == nil {
		t.Error("one of them was answered for")
	}
	got := call(us, "", []string{"-sL", "-w", w + `|`, "-H", "Range: x", "https://other.example/a/LIST.M3U8?x"})
	if want := fmt.Sprintf("%q \"\" <nil>", lone+" 200|"); got != want {
		t.Errorf("a playlist: %s", got)
	}
}

// Whether it answered or died, curl's exit status must come through, also for the pages we keep.
func TestExitStatusComesThrough(t *testing.T) {
	for script, want := range map[string]int{"exit 0": 0, "exit 28": 28, "kill -9 $$": 137} {
		if want > 128 && host.OS == "windows" { // nothing there ends by a signal
			continue
		}
		dir := t.TempDir()
		setCurl(t, dir, errand{Real: map[string]string{"c": hosttest.Program(t, filepath.Join(dir, "real"), "#!/bin/sh\nprintf 'half 200'\n"+script+"\n")}})
		var out, errs bytes.Buffer
		if code := here(t).curl(dir, "c", []string{"-w", " %{http_code}", "https://site.example/"}, &out, &errs); code != want || out.String() != "half 200" {
			t.Errorf("%s: %d %q", script, code, out.String())
		}
		if data, _ := os.ReadFile(filepath.Join(dir, pageFile+"1")); want == 0 != (len(data) > 0) {
			t.Errorf("%s: kept %q", script, data)
		}
	}
}

// If the first request is one we cannot read, we do not know the source from the servers.
func TestUnknownFirstRequest(t *testing.T) {
	d, _ := another(t, `dep_ch_failover "curl_two,curl"
curl_two --new-option https://a.example/search >/dev/null 2>&1
text=$(curl_two -sL -w ' %{http_code}' https://b.example/x.m3u8 2>/dev/null)
echo "$text" >"$FAKE_LOG.text"
`+answer)
	t.Setenv("PATH", hosttest.Path(filepath.Dir(curlTwo(t))))
	t.Setenv("CURL_LOG", filepath.Join(t.TempDir(), "log"))
	r := find(t, d, query(1, "1", "X"))
	if data, _ := os.ReadFile(os.Getenv("CURL_LOG")); r.Quick || !strings.Contains(string(data), "b.example") {
		t.Errorf("%+v %q", r, data)
	}
}

func TestCurlNames(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"curl_a", "curl", "curl_firefox135"} {
		os.WriteFile(filepath.Join(dir, n+host.Exe), nil, 0o755)
	}
	os.WriteFile(filepath.Join(dir, "curl_b"), nil, 0o644) // not a program
	for script, want := range map[string]string{
		`curl_exe=$(dep_ch_failover "curl_b,curl_a,curl")`: "curl curl_a",
		`x=$(dep_ch_failover "curl_a,$curl_exe")`:          "curl curl_firefox135", // not a list we can read
		``:                             "curl curl_firefox135",
		`dep_ch_failover "dmenu,curl"`: "curl",
	} {
		var got []string
		for n := range curls([]byte(script), "relative"+string(filepath.ListSeparator)+dir) {
			got = append(got, n)
		}
		slices.Sort(got)
		if g := strings.Join(got, " "); g != want {
			t.Errorf("%s: %q", script, g)
		}
	}
}

func setCurl(t *testing.T, dir string, e errand) {
	t.Helper()
	data, _ := json.Marshal(e)
	if err := os.WriteFile(filepath.Join(dir, curlFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
}
