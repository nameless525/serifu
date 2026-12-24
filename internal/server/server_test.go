package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"serifu/internal/anicli"
	"serifu/internal/downloads"
	"serifu/internal/host/hosttest"
	"serifu/internal/meta"
	"serifu/internal/model"
	"serifu/internal/relay"
	"serifu/internal/store"
	"serifu/internal/subs"
)

func TestMain(m *testing.M) {
	hosttest.Main()
	os.Exit(m.Run())
}

const vtt = "WEBVTT\n\n00:10.000 --> 00:12.000\nThe kettle is still broken.\n\n00:20.000 --> 00:22.000\nIt whistles at the wrong time.\n\n01:30.000 --> 01:32.000\nThen it fits right in.\n"

// finder stands in for ani-cli and counts how often it is asked.
type finder struct {
	mu    sync.Mutex
	calls int
	wait  time.Duration
	err   error
	up    string
	last  anicli.Query
	// quick, when set, is a server that is tried first, as the driver does.
	quick string
}

func (f *finder) Find(ctx context.Context, q anicli.Query) (*anicli.Result, error) {
	f.mu.Lock()
	f.calls++
	f.last = q
	wait, err := f.wait, f.err
	f.mu.Unlock()
	select {
	case <-time.After(wait):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	eps := []string{"1", "2", "2.5", "3"}
	if err != nil {
		return &anicli.Result{Eps: eps}, err
	}
	if f.quick != "" && !q.Plain {
		l := model.Link{Server: "Q", URL: f.quick, HLS: true, Sub: f.up + "/s.vtt"}
		q.Spotted("", model.Link{URL: f.quick, HLS: true})
		if r := (&anicli.Result{Eps: eps, Links: []model.Link{l}, Quick: true}); q.Plays(r) {
			return r, nil
		}
	}
	return &anicli.Result{Eps: eps, Links: []model.Link{{Server: "A", Height: 720, URL: f.up + "/v.m3u8", HLS: true, Sub: f.up + "/s.vtt"}}}, nil
}

func (f *finder) count() int { f.mu.Lock(); defer f.mu.Unlock(); return f.calls }

type doc struct{}

func (doc) Last() model.Doctor                 { return model.Doctor{Ready: true, Tools: []model.Tool{}} }
func (doc) Check(context.Context) model.Doctor { return doc{}.Last() }
func (doc) Install(context.Context) error      { return nil }

type players struct{ got External }

func (p *players) Play(e External) error { p.got = e; return nil }

type idleRunner struct{}

func (idleRunner) Run(context.Context, downloads.Job, func(downloads.Update)) (downloads.Saved, error) {
	return downloads.Saved{}, errors.New("not in this test")
}

type world struct {
	*Server
	finder  *finder
	players *players
	hist    string
	up      *httptest.Server // everybody else on the internet
}

const media = `{"id":%d,"idMal":7,"title":{"romaji":"Funa <b>Uta</b>","english":"Boat </script> Song"},"coverImage":{"color":"#e45d5d"},"status":"FINISHED","episodes":3,"duration":24,"popularity":9000,"genres":["Drama"]}`

func newWorld(t testing.TB) *world {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v.m3u8":
			io.WriteString(w, "#EXTM3U\n#EXTINF:100,\nseg.ts\n#EXT-X-ENDLIST\n")
		case r.URL.Path == "/seg.ts":
			w.Write(bytes.Repeat([]byte{0x47}, 1000))
		case r.URL.Path == "/s.vtt":
			io.WriteString(w, vtt)
		case r.Method == "POST": // AniList
			body, _ := io.ReadAll(r.Body)
			var q struct {
				Variables struct {
					ID  int   `json:"id"`
					Ids []int `json:"ids"`
				}
			}
			json.Unmarshal(body, &q)
			one := fmt.Sprintf(media, max(q.Variables.ID, 1))
			var many []string
			for _, id := range q.Variables.Ids {
				many = append(many, fmt.Sprintf(media, id))
			}
			page := `{"media":[` + one + `]}`
			fmt.Fprintf(w, `{"data":{"Media":%s,"Page":{"media":[%s]},"season":%s,"trending":%s,"top":%s,"upcoming":%s,"a":{},"b":{}}}`, one, strings.Join(many, ","), page, page, page, page)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(up.Close)
	hist := t.TempDir()
	t.Setenv("ANI_CLI_HIST_DIR", hist)
	// Not t.TempDir, which fails a test when a cache is still being written as it ends.
	dir, err := os.MkdirTemp("", "serifu-test-")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	base, stop := context.WithCancel(context.Background())
	m := meta.NewClient(filepath.Join(dir, "meta"), "test")
	m.AniListURL, m.ZipURL, m.SkipURL, m.JikanURL = up.URL, up.URL, up.URL, up.URL
	w := &world{finder: &finder{up: up.URL}, players: &players{}, hist: filepath.Join(hist, "ani-hsts"), up: up}
	w.Server, err = New(Options{Version: "test", Port: 4649, Store: st, Meta: m, Relay: relay.New(relay.Options{AllowPrivate: true}), Subs: subs.OpenLibrary(filepath.Join(dir, "cues")),
		Finder: w.finder, Doctor: doc{}, Players: w.players, Downloads: downloads.Open(filepath.Join(dir, "d.json"), idleRunner{}, func() string { return st.Settings().DownloadDir }),
		Assets: fstest.MapFS{
			"index.html":             {Data: []byte("<html><script>go()</script>" + bootMark + "</html>")},
			"assets/app-1234abcd.js": {Data: []byte("plain")}, "assets/app-1234abcd.js.br": {Data: []byte("br")}, "assets/app-1234abcd.js.gz": {Data: []byte("gz")},
			"icon.svg": {Data: []byte("<svg/>")},
		}})
	if err != nil {
		t.Fatal(err)
	}
	w.base = base
	t.Cleanup(func() {
		stop()
		w.Wait()
		st.Flush()
		time.Sleep(50 * time.Millisecond)
		os.RemoveAll(dir)
	})
	return w
}

func (w *world) do(method, path, body string, head ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "127.0.0.1:4649"
	for i := 0; i+1 < len(head); i += 2 {
		if head[i] == "Host" {
			r.Host = head[i+1]
		} else {
			r.Header.Set(head[i], head[i+1])
		}
	}
	rec := httptest.NewRecorder()
	w.ServeHTTP(rec, r)
	return rec
}

func get[T any](t *testing.T, r *httptest.ResponseRecorder) (v T) {
	t.Helper()
	if r.Code/100 != 2 {
		t.Fatalf("status %d: %s", r.Code, r.Body)
	}
	if err := json.Unmarshal(r.Body.Bytes(), &v); err != nil {
		t.Fatalf("%v in %s", err, r.Body)
	}
	return v
}

func TestOnlyThisComputersPage(t *testing.T) {
	w := newWorld(t)
	put := func(h ...string) int { return w.do("PUT", "/api/settings", `{}`, h...).Code }
	for name, c := range map[string][2]int{
		"plain":            {put(), 200},
		"own page":         {put("Origin", "http://127.0.0.1:4649", "Sec-Fetch-Site", "same-origin"), 200},
		"localhost":        {put("Host", "localhost:4649", "Origin", "http://localhost:4649"), 200},
		"other site":       {put("Origin", "https://evil.example"), 400},
		"other local port": {put("Origin", "http://127.0.0.1:8000"), 400},
		"null origin":      {put("Origin", "null"), 400},
		"https self":       {put("Origin", "https://127.0.0.1:4649"), 400},
		"same-site":        {put("Sec-Fetch-Site", "same-site"), 400},
		"cross-site":       {put("Sec-Fetch-Site", "cross-site"), 400},
		"rebound name":     {put("Host", "evil.example:4649"), 403},
		"rebound no port":  {put("Host", "127.0.0.1"), 403},
		"read elsewhere":   {w.do("GET", "/api/library", "", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "no-cors").Code, 403},
		"followed a link":  {w.do("GET", "/", "", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate").Code, 200},
	} {
		if c[0] != c[1] {
			t.Errorf("%s: %d, want %d", name, c[0], c[1])
		}
	}
}

func TestPage(t *testing.T) {
	w := newWorld(t)
	w.Meta.Shelves(t.Context())
	r := w.do("GET", "/title/1", "")
	csp := r.Header().Get("Content-Security-Policy")
	if r.Code != 200 || r.Header().Get("Cache-Control") != "no-cache" || !strings.Contains(csp, "script-src 'self' 'sha256-") || strings.Contains(csp, "unsafe-eval") {
		t.Errorf("%d %v", r.Code, r.Header())
	}
	if n := strings.Count(r.Body.String(), "</script>"); n != 2 {
		t.Fatalf("a title broke out of the boot data:\n%s", r.Body)
	}
	_, rest, _ := strings.Cut(r.Body.String(), `<script id="boot" type="application/json">`)
	data, _, _ := strings.Cut(rest, "</script>")
	var b model.Boot
	if err := json.Unmarshal([]byte(data), &b); err != nil || b.Version != "test" || b.Home == nil || b.Home.Shelves[0].Items[0].Title.Main != "Boat </script> Song" {
		t.Errorf("%v %+v", err, b)
	}

	for enc, want := range map[string]string{"gzip, deflate, br": "br", "gzip": "gz", "": "plain", "br;q=0, gzip": "gz"} {
		r := w.do("GET", "/assets/app-1234abcd.js", "", "Accept-Encoding", enc)
		if r.Body.String() != want || !strings.Contains(r.Header().Get("Cache-Control"), "immutable") || !strings.HasPrefix(r.Header().Get("Content-Type"), "text/javascript") {
			t.Errorf("%q: %q %v", enc, r.Body, r.Header())
		}
	}
	icon := w.do("GET", "/icon.svg", "")
	if again := w.do("GET", "/icon.svg", "", "If-None-Match", icon.Header().Get("ETag")); icon.Code != 200 || again.Code != 304 {
		t.Errorf("%d then %d", icon.Code, again.Code)
	}
	for path, code := range map[string]int{"/assets/gone-1234abcd.js": 404, "/api/gone": 404, "/../../etc/passwd": 307, "/etc/passwd": 200, "/stills/..%2f..%2flibrary.jpg": 404} {
		if r := w.do("GET", path, ""); r.Code != code {
			t.Errorf("%s: %d", path, r.Code)
		}
	}
}

func TestPlay(t *testing.T) {
	w := newWorld(t)
	w.finder.wait = 50 * time.Millisecond
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() { w.do("POST", "/api/play", `{"id":1,"ep":"2","mode":"sub"}`) })
	}
	wg.Wait()
	s := get[model.Session](t, w.do("POST", "/api/play", `{"id":1,"ep":"2","mode":"sub"}`))
	if w.finder.count() != 1 || !s.Cached || s.Prev != "1" || s.Next != "2.5" || s.NextInfo == nil || s.ResumeAt != 0 {
		t.Errorf("%d runs, %+v", w.finder.count(), s)
	}
	if len(s.Servers) != 1 || !s.Servers[0].OK || s.Servers[0].Qualities[0] != 720 {
		t.Errorf("%+v", s.Servers)
	}
	if r := w.do("GET", s.Servers[0].Src, ""); r.Code != 200 || !strings.HasPrefix(r.Body.String(), "#EXTM3U") {
		t.Errorf("%d %s", r.Code, r.Body)
	}
	cues := get[model.CueTrack](t, w.do("GET", s.Cues, ""))
	if len(cues.Cues) != 3 || cues.Source != "vtt" || cues.Signs == nil {
		t.Errorf("%+v", cues)
	}
	if n := get[model.Session](t, w.do("POST", "/api/play", `{"id":1,"ep":"2","mode":"sub","fresh":true}`)); n.SID == s.SID || w.finder.count() != 2 {
		t.Error("fresh should ask again")
	}
	m := get[model.Media](t, w.do("GET", "/api/media/1", ""))
	if len(m.Eps) != 4 || m.Eps[2].N != "2.5" || m.Eps[1].Ribbon == nil || m.Eps[1].Ribbon.Len != 100 || m.Has == nil || len(m.Has.Sub) != 4 {
		t.Errorf("%+v", m)
	}

	w.finder.err = anicli.ErrNotOut
	r := w.do("POST", "/api/play", `{"id":2,"ep":"9","mode":"sub"}`)
	if r.Code != 409 || !strings.Contains(r.Body.String(), `"code":"not_out"`) || w.Store.Has(2) == nil {
		t.Errorf("%d %s", r.Code, r.Body)
	}
	for _, bad := range []string{`{`, `{"id":1,"ep":"../x"}`, `{"id":0,"ep":"1"}`, `{"id":1,"ep":"1","mode":"raw"}`, `{"id":1,"ep":"-1"}`} {
		if r := w.do("POST", "/api/play", bad); r.Code != 400 {
			t.Errorf("%s: %d", bad, r.Code)
		}
	}
}

func TestQuickAnswers(t *testing.T) {
	w := newWorld(t)
	w.finder.quick = w.finder.up + "/gone.m3u8"
	s := get[model.Session](t, w.do("POST", "/api/play", `{"id":1,"ep":"2","mode":"sub"}`))
	if len(s.Servers) != 1 || s.Servers[0].Name != "A" || !s.Servers[0].OK {
		t.Errorf("a quick answer that does not play: %+v", s.Servers)
	}
	w.finder.quick = w.finder.up + "/v.m3u8"
	play := func(body string) string {
		return get[model.Session](t, w.do("POST", "/api/play", body)).Servers[0].Name
	}
	if n := play(`{"id":1,"ep":"3","mode":"sub"}`); n != "Q" || !w.finder.last.Over || w.finder.last.Fresh {
		t.Errorf("%s, %+v", n, w.finder.last)
	}
	if c := get[model.CueTrack](t, w.do("GET", get[model.Session](t, w.do("POST", "/api/play", `{"id":1,"ep":"3","mode":"sub"}`)).Cues, "")); len(c.Cues) != 3 {
		t.Errorf("%+v", c)
	}
	// The page only asks again right away when nothing would play after all.
	if n := play(`{"id":1,"ep":"3","mode":"sub","fresh":true}`); n != "A" || !w.finder.last.Fresh || !w.finder.last.Plain {
		t.Errorf("%s, %+v", n, w.finder.last)
	}
	if n := play(`{"id":1,"ep":"3","mode":"sub","fresh":true}`); n != "Q" || !w.finder.last.Fresh || w.finder.last.Plain {
		t.Errorf("%s, %+v", n, w.finder.last)
	}
}

func TestPrefetch(t *testing.T) {
	w := newWorld(t)
	w.finder.wait = 30 * time.Second
	for _, ep := range []string{"1", "2"} { // the second guess replaces the first
		if r := w.do("POST", "/api/prefetch", `{"id":1,"ep":"`+ep+`","mode":"sub"}`); r.Code != 202 {
			t.Fatal(r.Code)
		}
		for w.finder.count() == 0 {
			time.Sleep(time.Millisecond)
		}
	}
	for range 200 {
		w.mu.Lock()
		n := len(w.flights)
		_, second := w.flights[model.PlayRequest{ID: 1, Ep: "2", Mode: model.Sub}]
		w.mu.Unlock()
		if n == 1 && second {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	w.mu.Lock()
	if len(w.flights) != 1 {
		t.Errorf("%d in flight", len(w.flights))
	}
	w.mu.Unlock()
	w.do("PUT", "/api/settings", `{"prefetch":false}`)
	before := w.finder.count()
	w.do("POST", "/api/prefetch", `{"id":1,"ep":"3","mode":"sub"}`)
	time.Sleep(50 * time.Millisecond)
	if w.finder.count() != before {
		t.Error("prefetch is switched off")
	}
}

func TestProgressHomeAndLines(t *testing.T) {
	w := newWorld(t)
	s := get[model.Session](t, w.do("POST", "/api/play", `{"id":1,"ep":"1","mode":"sub"}`))
	w.do("GET", s.Cues, "")
	if r := w.do("POST", "/api/progress", `{"id":1,"ep":"1","pos":25,"dur":100,"mode":"sub"}`, "Content-Type", "text/plain"); r.Code != 204 {
		t.Fatal(r.Code, r.Body)
	}
	frame := "\xff\xd8\xff\xe0picture"
	if r := w.do("PUT", "/api/still/1/1", frame); r.Code != 204 {
		t.Fatal(r.Code)
	}
	h := get[model.Home](t, w.do("GET", "/api/home", ""))
	if len(h.Resume) != 1 {
		t.Fatalf("%+v", h.Resume)
	}
	r := h.Resume[0]
	if r.Kind != "paused" || r.Pos != 25 || r.Line != "It whistles at the wrong time." || r.StillKind != "frame" || r.Ribbon == nil || r.NextEp != "2" {
		t.Errorf("%+v", r)
	}
	if p := w.do("GET", r.Still, ""); p.Body.String() != frame || p.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("%v", p.Header())
	}

	if q := get[[]model.Quote](t, w.do("GET", "/api/quotes?q=kettle", "")); len(q) != 1 || q[0].Key != "1/1/10" || q[0].After == "" {
		t.Errorf("%+v", q)
	}
	if q := get[[]model.Quote](t, w.do("GET", "/api/quotes?q=fits+right", "")); len(q) != 0 {
		t.Error("a line that has not been heard yet was given away")
	}
	get[model.Quote](t, w.do("POST", "/api/saved", `{"id":1,"ep":"1","s":10}`))
	if q := get[[]model.Quote](t, w.do("GET", "/api/saved", "")); len(q) != 1 || q[0].SavedAt == 0 {
		t.Errorf("%+v", q)
	}
	w.do("DELETE", "/api/saved?key=1/1/10", "")
	if q := get[[]model.Quote](t, w.do("GET", "/api/saved", "")); len(q) != 0 {
		t.Errorf("%+v", q)
	}

	w.do("POST", "/api/progress", `{"id":1,"ep":"1","pos":95,"dur":100,"mode":"sub"}`)
	if data, _ := os.ReadFile(w.hist); string(data) != "1\tal:1\tBoat </script> Song\n" {
		t.Errorf("ani-cli's history: %q", data)
	}
	h = get[model.Home](t, w.do("GET", "/api/home", ""))
	if h.Resume[0].Kind != "next" || h.Resume[0].Ep != "2" {
		t.Errorf("%+v", h.Resume[0])
	}

	for path, body := range map[string]string{"/api/still/1/1": "GIF89a", "/api/still/1/2": "\xff\xd8\xff" + strings.Repeat("x", maxStill)} {
		if r := w.do("PUT", path, body); r.Code != 400 {
			t.Errorf("%s: %d", path, r.Code)
		}
	}
}

func TestLibraryAndMark(t *testing.T) {
	w := newWorld(t)
	e := get[model.Entry](t, w.do("PUT", "/api/library/1", `{"status":"planned","score":70}`))
	if e.Status != "planned" || e.Score != 70 {
		t.Errorf("%+v", e)
	}
	if r := w.do("PUT", "/api/library/1", `{"status":"loved"}`); r.Code != 400 {
		t.Error(r.Code)
	}
	w.do("POST", "/api/mark", `{"id":1,"upTo":"3"}`)
	c := get[struct{ Items []model.Card }](t, w.do("GET", "/api/library", "")).Items[0]
	if c.Entry.Status != "completed" || c.Entry.Ep != "3" {
		t.Errorf("%+v", c.Entry)
	}
	w.do("POST", "/api/mark", `{"id":1,"ep":"3","done":false}`)
	m := get[model.Media](t, w.do("GET", "/api/media/1", ""))
	if m.Entry.NextEp != "3" || len(m.Progress) != 3 || m.Resume == nil || m.Resume.Ep != "3" {
		t.Errorf("%+v %+v", m.Entry, m.Resume)
	}
	w.do("DELETE", "/api/library/1", "")
	if c := get[struct{ Items []model.Card }](t, w.do("GET", "/api/library", "")).Items; len(c) != 0 {
		t.Errorf("%+v", c)
	}
}

func TestExternal(t *testing.T) {
	w := newWorld(t)
	events := w.events.join()
	if r := w.do("POST", "/api/external", `{"id":1,"ep":"1","mode":"sub","player":"mpv","pos":12}`); r.Code != 202 {
		t.Fatal(r.Code, r.Body)
	}
	if g := w.players.got; g.Pos != 12 || g.Title != "Boat </script> Song Episode 1" || !strings.HasSuffix(g.Link.URL, "/v.m3u8") {
		t.Errorf("%+v", g)
	}
	w.players.got.Report("paused", 40, 100)
	if x, _ := w.Store.Title(1); x.Eps["1"].Pos != 40 {
		t.Errorf("%+v", x.Eps["1"])
	}
	// The subtitles are read for an outside player too, so Home knows the last line.
	line := func() string { return get[model.Home](t, w.do("GET", "/api/home", "")).Resume[0].Line }
	for end := time.Now().Add(5 * time.Second); line() == "" && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if line() == "" {
		t.Error("no last line after an outside player")
	}
	for {
		select {
		case e := <-events:
			if strings.Contains(string(e), `"type":"external"`) {
				if !strings.Contains(string(e), `"state":"paused","pos":40,"dur":100`) {
					t.Errorf("%s", e)
				}
				return
			}
		case <-time.After(time.Second):
			t.Fatal("no event")
		}
	}
}

func TestHistoryIsRead(t *testing.T) {
	w := newWorld(t)
	os.WriteFile(w.hist, []byte("2\tal:42\tBoat Song\n"), 0o644)
	w.readHistory(t.Context(), w.hist, time.Now())
	if x, ok := w.Store.Title(42); !ok || x.Last != "2" || x.Status != model.Watching {
		t.Errorf("%+v", x)
	}
}

func TestEvents(t *testing.T) {
	w := newWorld(t)
	srv := httptest.NewUnstartedServer(w)
	srv.Start()
	defer srv.Close()
	w.hosts[strings.TrimPrefix(srv.URL, "http://")] = true
	resp, err := http.Get(srv.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	in := bufio.NewScanner(resp.Body)
	in.Scan()
	w.libraryChanged()
	for in.Scan() {
		if d, ok := strings.CutPrefix(in.Text(), "data: "); ok {
			if d != `{"type":"library"}` {
				t.Error(d)
			}
			return
		}
	}
	t.Error("the stream ended early")
}

func TestRunsBeforeThePageIsBuilt(t *testing.T) {
	a, err := loadAssets(fstest.MapFS{".keep": {}})
	if err != nil || !strings.Contains(string(a.before), "has not been built") || a.after == nil {
		t.Errorf("%v %+v", err, a)
	}
}
