package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"serifu/internal/downloads"
	"serifu/internal/host"
	"serifu/internal/host/hosttest"
	"serifu/internal/model"
	"serifu/internal/subs"
)

const (
	video = "0123456789"
	look  = "Input #0, mov,mp4,m4a,3gp,3g2,mj2, from 'x.mp4':\n  Duration: 00:01:40.00, start: 0.0\n" +
		"  Stream #0:0[0x1](und): Video: h264 (High) (avc1 / 0x31637661), yuv420p, 1280x720, 24 fps\n  Stream #0:2[0x3](eng): Subtitle: mov_text (tx3g / 0x67337874)\n"
)

// saver downloads the same small file for every episode, except 9, which takes until it is stopped.
type saver struct{ film *downloads.Film }

func (r saver) Run(ctx context.Context, j downloads.Job, _ func(downloads.Update)) (downloads.Saved, error) {
	if j.Ep == "9" {
		<-ctx.Done()
		return downloads.Saved{}, ctx.Err()
	}
	file := filepath.Join(j.Dir, "Boat", "Episode "+j.Ep+" "+string(j.Mode)+".mp4")
	return downloads.Saved{File: file, Film: r.film}, errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte(video), 0o600))
}

type shelf struct {
	*world
	dir string
}

var known = &downloads.Film{Seconds: 100, Height: 720, Text: true}

// newShelf is a world with a download folder, and an ffmpeg that finds subtitles in every file. old
// writes the list as an earlier Serifu left it.
func newShelf(t *testing.T, film *downloads.Film, old func(dir string) string) *shelf {
	t.Helper()
	w := &shelf{world: newWorld(t), dir: t.TempDir()}
	script := "#!/bin/sh\nfor a; do last=$a; done\nif [ \"$last\" = - ]; then cat <<'END'\n" + vtt + "END\nelse cat >&2 <<'END'\n" + look + "END\nexit 1\nfi\n"
	ffmpeg := hosttest.Program(t, filepath.Join(t.TempDir(), "ffmpeg"), script)
	w.FFmpeg = func() string { return ffmpeg }
	w.downloadTo(t, w.dir)
	list := filepath.Join(w.Store.Dir(), "queue.json")
	if old != nil {
		os.WriteFile(list, []byte(old(w.dir)), 0o600)
	}
	w.Downloads = downloads.Open(list, saver{film}, func() string { return w.Store.Settings().DownloadDir })
	q := w.Downloads
	q.Notify(func(key string, d *model.Download) { w.DownloadEvent(key, d) }) // whichever server w has by then
	ctx, stop := context.WithCancel(w.base)
	ended := make(chan struct{})
	go func() { q.Start(ctx); close(ended) }()
	t.Cleanup(func() { stop(); <-ended })
	return w
}

func (w *world) downloadTo(t *testing.T, dir string) {
	t.Helper()
	if got := get[model.Settings](t, w.do("PUT", "/api/settings", `{"downloadDir":`+hosttest.JSON(dir)+`}`)); got.DownloadDir != dir {
		t.Fatalf("downloads go to %q instead of %q", got.DownloadDir, dir)
	}
}

func (w *shelf) wait(t *testing.T, key, state string) model.Download {
	t.Helper()
	for range 1000 {
		for _, d := range w.Downloads.List() {
			if d.Key == key && d.State == state {
				return d
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s never became %s: %+v", key, state, w.Downloads.List())
	return model.Download{}
}

func (w *shelf) play(t *testing.T, body string) model.Session {
	t.Helper()
	return get[model.Session](t, w.do("POST", "/api/play", body))
}

func (w *shelf) offline() {
	w.up.Close()
	w.finder.mu.Lock()
	w.finder.err = model.Err("offline", "No network.", "")
	w.finder.mu.Unlock()
}

func TestPlayingADownload(t *testing.T) {
	w := newShelf(t, known, nil)
	list := get[[]model.Download](t, w.do("POST", "/api/downloads", `{"id":1,"eps":["2","3"],"mode":"sub"}`))
	if len(list) != 2 || list[0].Quality != "best" {
		t.Fatalf("%+v", list)
	}
	w.wait(t, "1-2-sub", "done")
	w.wait(t, "1-3-sub", "done")
	k := subs.Key{ID: 1, Ep: "2"}
	for end := time.Now().Add(5 * time.Second); w.Subs.Ribbon(k) == nil && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if r := w.Subs.Ribbon(k); r == nil || r.Len != 100 {
		t.Errorf("the ribbon is not known before it is played: %+v", r)
	}
	w.do("POST", "/api/progress", `{"id":1,"ep":"2","pos":25,"dur":100,"mode":"sub"}`)

	w.offline()
	before := w.finder.count()
	s := w.play(t, `{"id":1,"ep":"2","mode":"sub"}`)
	want := map[string]string{"darwin": "This Mac", "windows": "This PC"}[host.OS]
	if want == "" {
		want = "This computer"
	}
	if len(s.Servers) != 1 {
		t.Fatalf("%+v", s.Servers)
	}
	v := s.Servers[0]
	if v.Name != "file" || v.Label != want || v.Kind != "mp4" || !v.Local || !v.OK || v.Ms == nil || *v.Ms != 0 || v.Src != "/api/file/1-2-sub" || !slices.Equal(v.Qualities, []int{720}) {
		t.Errorf("%+v", v)
	}
	if !s.Cached || s.ResumeAt != 25 || s.Prev != "1" || s.Next != "3" || s.NextInfo == nil || s.NextInfo.N != "3" || s.Title.Main != "Boat </script> Song" {
		t.Errorf("%+v", s)
	}
	if again := w.play(t, `{"id":1,"ep":"2","mode":"sub"}`); again.SID != s.SID {
		t.Error("the same episode got another session")
	}
	if c := get[model.CueTrack](t, w.do("GET", s.Cues, "")); len(c.Cues) != 3 || c.Cues[0].T != "The kettle is still broken." {
		t.Errorf("%+v", c)
	}
	w.do("POST", "/api/prefetch", `{"id":1,"ep":"3","mode":"sub"}`)
	time.Sleep(50 * time.Millisecond)
	if n := w.finder.count(); n != before {
		t.Errorf("ani-cli was asked %d times", n-before)
	}
	// Another language, and asking past the file, both go to the internet.
	if r := w.do("POST", "/api/play", `{"id":1,"ep":"2","mode":"dub"}`); r.Code != 502 {
		t.Errorf("a dub came back: %s", r.Body)
	}
	if r := w.do("POST", "/api/play", `{"id":1,"ep":"2","mode":"sub","fresh":true}`); r.Code != 502 || w.finder.count() != before+2 {
		t.Errorf("fresh gave %s", r.Body)
	}
	// Without the file there is nothing local about it.
	os.Remove(filepath.Join(w.dir, "Boat", "Episode 2 sub.mp4"))
	if r := w.do("POST", "/api/play", `{"id":1,"ep":"2","mode":"sub"}`); r.Code != 502 {
		t.Errorf("a missing file gave %s", r.Body)
	}
}

func TestFreshGoesPastAndComesBack(t *testing.T) {
	w := newShelf(t, known, nil)
	w.do("POST", "/api/downloads", `{"id":1,"eps":["2"],"mode":"sub"}`)
	w.wait(t, "1-2-sub", "done")
	local := func(s model.Session) bool { return s.Servers[0].Local }
	const ask, fresh = `{"id":1,"ep":"2","mode":"sub"}`, `{"id":1,"ep":"2","mode":"sub","fresh":true}`
	if !local(w.play(t, ask)) || local(w.play(t, fresh)) || local(w.play(t, fresh)) || !local(w.play(t, ask)) {
		t.Error("fresh is for the internet, everything else for the file")
	}
}

// Nothing is cached, nobody answers, and the list is from a Serifu that kept little.
func TestPlayingAnOldDownloadOffline(t *testing.T) {
	w := newShelf(t, nil, func(dir string) string {
		file := filepath.Join(dir, "Boat", "1.mp4")
		os.MkdirAll(filepath.Dir(file), 0o755)
		os.WriteFile(file, []byte(video), 0o600)
		return `[{"id":5,"ep":"1","mode":"sub","state":"done","title":{"main":"Old Boat"},"file":` + hosttest.JSON(file) + `,"names":["Old Boat"]}]`
	})
	w.offline()
	s := w.play(t, `{"id":5,"ep":"1","mode":"sub"}`)
	if s.Title.Main != "Old Boat" || !s.Servers[0].Local || !slices.Equal(s.Servers[0].Qualities, []int{720}) {
		t.Errorf("%+v", s)
	}
	if c := get[model.CueTrack](t, w.do("GET", s.Cues, "")); len(c.Cues) != 3 {
		t.Errorf("read when asked for: %+v", c)
	}
	if r := w.do("POST", "/api/progress", `{"id":5,"ep":"1","pos":25,"dur":100,"mode":"sub"}`); r.Code != 204 {
		t.Errorf("the place was not kept: %s", r.Body)
	}
	if s := w.play(t, `{"id":5,"ep":"1","mode":"sub"}`); s.ResumeAt != 25 {
		t.Errorf("%+v", s)
	}
	if m := get[model.Media](t, w.do("GET", "/api/media/5", "")); m.Title.Main != "Old Boat" {
		t.Errorf("%+v", m)
	}
	if n := w.finder.count(); n != 0 {
		t.Errorf("ani-cli was asked %d times", n)
	}
}

func TestPlayingWithoutFFmpeg(t *testing.T) {
	w := newShelf(t, nil, nil)
	w.FFmpeg = nil
	w.do("POST", "/api/downloads", `{"id":1,"eps":["2"],"mode":"sub"}`)
	w.wait(t, "1-2-sub", "done")
	if s := w.play(t, `{"id":1,"ep":"2","mode":"sub"}`); !s.Servers[0].Local || s.Cues != "" || s.Servers[0].Qualities == nil {
		t.Errorf("%+v", s)
	}
}

func TestDownloadedEpisodeInAnotherPlayer(t *testing.T) {
	w := newShelf(t, known, nil)
	w.do("POST", "/api/downloads", `{"id":1,"eps":["2"],"mode":"sub"}`)
	d := w.wait(t, "1-2-sub", "done")
	if r := w.do("POST", "/api/external", `{"id":1,"ep":"2","mode":"sub","player":"mpv","pos":12}`); r.Code != 202 {
		t.Fatal(r.Body)
	}
	if l := w.players.got.Link; l != (model.Link{URL: d.File}) || w.finder.count() != 0 {
		t.Errorf("%+v", l)
	}
}

func TestServingAFile(t *testing.T) {
	w := newShelf(t, known, nil)
	w.do("POST", "/api/downloads", `{"id":1,"eps":["2","9"],"mode":"sub"}`)
	w.wait(t, "1-2-sub", "done")
	const at = "/api/file/1-2-sub"
	r := w.do("GET", at, "")
	if r.Code != 200 || r.Body.String() != video || r.Header().Get("Content-Type") != "video/mp4" || r.Header().Get("Cache-Control") != "no-store" || r.Header().Get("Accept-Ranges") != "bytes" {
		t.Errorf("%d %v %q", r.Code, r.Header(), r.Body)
	}
	if r := w.do("GET", at, "", "Range", "bytes=2-4"); r.Code != 206 || r.Body.String() != "234" || r.Header().Get("Content-Range") != "bytes 2-4/10" {
		t.Errorf("%d %v %q", r.Code, r.Header(), r.Body)
	}
	if r := w.do("GET", at, "", "Range", "bytes=50-"); r.Code != 416 {
		t.Error(r.Code)
	}
	// After a new download a player in the middle of the old one must not be given the rest of it.
	if r := w.do("GET", at, "", "Range", "bytes=2-4", "If-Range", `"another"`); r.Code != 200 {
		t.Error(r.Code)
	}
	if r := w.do("HEAD", at, ""); r.Code != 200 || r.Body.Len() != 0 || r.Header().Get("Content-Length") != "10" {
		t.Errorf("%d %v", r.Code, r.Header())
	}
	for _, bad := range []string{"/api/file/1-9-sub", "/api/file/1-2-dub", "/api/file/..%2f..%2fetc%2fpasswd", "/api/file/" + strings.ReplaceAll(filepath.Join(w.dir, "Boat"), "/", "%2f")} {
		if r := w.do("GET", bad, ""); r.Code != 404 {
			t.Errorf("%s: %d %s", bad, r.Code, r.Body)
		}
	}
	for name, h := range map[string][]string{"other host": {"Host", "evil.example"}, "other site": {"Origin", "https://evil.example"},
		"a link from elsewhere": {"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate"}, "a tag elsewhere": {"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "no-cors"}} {
		if r := w.do("GET", at, "", h...); r.Code != 403 {
			t.Errorf("%s: %d", name, r.Code)
		}
	}
	file := filepath.Join(w.dir, "Boat", "Episode 2 sub.mp4")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if r := w.do("GET", at, ""); r.Code != 404 {
		t.Errorf("a file that is gone: %d", r.Code)
	}
	// Neither the file nor its folder may lead somewhere else. The second kind anybody can make on Windows.
	away := t.TempDir()
	secret := filepath.Join(away, filepath.Base(file))
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	show := filepath.Dir(file)
	if err := os.Remove(show); err != nil {
		t.Fatal(err)
	}
	hosttest.Junction(t, away, show)
	if data, err := os.ReadFile(file); string(data) != "secret" {
		t.Fatalf("the folder leads nowhere: %q %v", data, err)
	}
	if r := w.do("GET", at, ""); r.Code != 404 {
		t.Errorf("a folder that leads elsewhere was followed: %d %s", r.Code, r.Body)
	}
	if r := w.do("DELETE", "/api/downloads/1-2-sub?file=1", ""); r.Code != 400 {
		t.Errorf("deleting through it: %d %s", r.Code, r.Body)
	}
	if err := os.Remove(show); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(show, 0o755); err != nil {
		t.Fatal(err)
	}
	hosttest.Link(t, secret, file)
	if data, err := os.ReadFile(file); string(data) != "secret" {
		t.Fatalf("the link leads nowhere: %q %v", data, err)
	}
	if r := w.do("GET", at, ""); r.Code != 404 {
		t.Errorf("a link was followed: %d %s", r.Code, r.Body)
	}
	if data, _ := os.ReadFile(secret); string(data) != "secret" {
		t.Error("a stranger's file was touched")
	}
}

// A paused player leaves its connection open and reads nothing. Closing must not wait for it.
func TestClosingWhileAPlayerIsPaused(t *testing.T) {
	w := newShelf(t, known, nil)
	w.do("POST", "/api/downloads", `{"id":1,"eps":["2"],"mode":"sub"}`)
	d := w.wait(t, "1-2-sub", "done")
	if err := os.Truncate(d.File, 64<<20); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	up := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.getFile(rw, func() *http.Request { r := r.WithContext(ctx); r.SetPathValue("key", "1-2-sub"); return r }())
		close(ended)
	}))
	defer up.Close()
	r, err := http.Get(up.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	cancel()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("still sending")
	}
}

func TestDeletingADownload(t *testing.T) {
	w := newShelf(t, known, nil)
	w.do("POST", "/api/downloads", `{"id":1,"eps":["1","2","9"],"mode":"sub"}`)
	one, two := w.wait(t, "1-1-sub", "done"), w.wait(t, "1-2-sub", "done")
	if v := get[model.Space](t, w.do("GET", "/api/downloads/space", "")); v.Dir != w.dir || v.Used != 20 || v.Free <= 0 {
		t.Errorf("%+v", v)
	}
	if r := w.do("DELETE", "/api/downloads/1-1-sub", ""); r.Code != 204 {
		t.Fatal(r.Body)
	}
	if _, err := os.Stat(one.File); err != nil {
		t.Error("forgetting a download must leave its file")
	}
	if r := w.do("DELETE", "/api/downloads/1-2-sub?file=1", ""); r.Code != 204 {
		t.Fatal(r.Body)
	}
	if _, err := os.Stat(two.File); err == nil {
		t.Error("the file is still there")
	}
	if v := get[model.Space](t, w.do("GET", "/api/downloads/space", "")); v.Used != 0 {
		t.Errorf("%+v", v)
	}
	w.wait(t, "1-9-sub", "finding")
	if r := w.do("DELETE", "/api/downloads/1-9-sub?file=1", ""); r.Code != 204 {
		t.Fatal(r.Body)
	}
	w.wait(t, "1-9-sub", "cancelled")
	if r := w.do("DELETE", "/api/downloads/1-2-sub?file=1", ""); r.Code != 404 {
		t.Error(r.Code)
	}
}

func TestDownloadQuality(t *testing.T) {
	w := newShelf(t, known, nil)
	quality := func(body string) string {
		return get[model.Settings](t, w.do("PUT", "/api/settings", body)).DownloadQuality
	}
	if quality(`{}`) != "best" || quality(`{"downloadQuality":"720"}`) != "720" || quality(`{"mode":"sub"}`) != "720" || quality(`{"downloadQuality":"worst"}`) != "best" {
		t.Error("best by default, and only what can be chosen")
	}
	quality(`{"downloadQuality":"480"}`)
	for _, c := range [][3]string{{"1", ``, "480"}, {"2", `,"quality":"1080"`, "1080"}, {"3", `,"quality":"worst"`, "worst"}} {
		w.do("POST", "/api/downloads", `{"id":1,"eps":["`+c[0]+`"],"mode":"sub"`+c[1]+`}`)
		if d := w.wait(t, "1-"+c[0]+"-sub", "done"); d.Quality != c[2] {
			t.Errorf("%+v", d)
		}
	}
}

func TestOpeningTheFolder(t *testing.T) {
	w := newShelf(t, known, nil)
	real := openFolder
	defer func() { openFolder = real }()
	var opened string
	openFolder = func(dir string) error { opened = dir; _, err := os.Stat(dir); return err }
	dir := filepath.Join(w.dir, "new", "folder")
	w.downloadTo(t, dir)
	if r := w.do("POST", "/api/downloads-folder/open", ""); r.Code != 204 || opened != dir {
		t.Errorf("%d %s, opened %q", r.Code, r.Body, opened)
	}
	if r := w.do("POST", "/api/downloads-folder/open", "", "Origin", "https://evil.example"); r.Code != 400 {
		t.Error(r.Code)
	}
}
