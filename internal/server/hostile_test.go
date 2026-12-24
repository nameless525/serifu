package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"serifu/internal/model"
)

// A link from another site may open the page. It may not call the API, which costs requests to
// AniList and starts programs, or hold a stream open.
func TestOtherSitesOpenOnlyThePage(t *testing.T) {
	w := newWorld(t)
	for path, code := range map[string]int{"/": 200, "/title/1": 200, "/watch/1/2?t=3": 200,
		"/api/home": 403, "/api/doctor": 403, "/api/search?q=x": 403, "/api/events": 403, "/stills/1-1.jpg": 403, "/relay/x/0/file": 403} {
		for _, site := range []string{"cross-site", "same-site"} {
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			r := httptest.NewRequest("GET", path, nil).WithContext(ctx)
			r.Host = "127.0.0.1:4649"
			r.Header.Set("Sec-Fetch-Site", site)
			r.Header.Set("Sec-Fetch-Mode", "navigate")
			rec := httptest.NewRecorder()
			w.ServeHTTP(rec, r)
			cancel()
			if rec.Code != code {
				t.Errorf("%s from a %s link: %d, want %d", path, site, rec.Code, code)
			}
		}
	}
	for _, method := range []string{"GET", "POST"} { // without Sec-Fetch headers, as from an older browser
		if r := w.do(method, "/api/library", "{}", "Origin", "https://evil.example"); r.Code/100 != 4 {
			t.Errorf("%s from another origin: %d", method, r.Code)
		}
	}
}

// Seeing an early episode again must not move the place ani-cli remembers back to it.
func TestMarkingAnEarlierEpisodeKeepsThePlace(t *testing.T) {
	w := newWorld(t)
	w.do("POST", "/api/mark", `{"id":1,"upTo":"3"}`)
	w.do("POST", "/api/mark", `{"id":1,"ep":"1","done":true}`)
	if data, _ := os.ReadFile(w.hist); !strings.HasPrefix(string(data), "3\tal:1\t") {
		t.Errorf("ani-cli's history: %q", data)
	}
}

// A person who gives up before the answer comes reads nothing of it. This is for the race detector.
func TestLeavingBeforeTheAnswer(t *testing.T) {
	w := newWorld(t)
	w.show(t.Context(), 1) // so that the search below shares nothing with the network
	w.finder.wait = 100 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if p, _, err := w.resolve(ctx, model.PlayRequest{ID: 1, Ep: "1", Mode: model.Sub}, true); p != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v %v", p, err)
	}
	w.Wait()
}

// One person closing the page must not take the answer from another who asked for the same.
func TestOneLeavesTheOtherStays(t *testing.T) {
	w := newWorld(t)
	w.finder.wait = 200 * time.Millisecond
	req := model.PlayRequest{ID: 1, Ep: "1", Mode: model.Sub}
	ctx, cancel := context.WithCancel(t.Context())
	left := make(chan error, 1)
	go func() { _, _, err := w.resolve(ctx, req, true); left <- err }()
	stayed := make(chan error, 1)
	go func() { _, _, err := w.resolve(t.Context(), req, true); stayed <- err }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	if err := <-left; !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	w.do("POST", "/api/prefetch", `{"id":1,"ep":"2","mode":"sub"}`) // and a guess must not push it aside
	if err := <-stayed; err != nil {
		t.Error("the one who stayed got", err)
	}
	if n := w.finder.count(); n > 2 {
		t.Errorf("ani-cli was asked %d times", n)
	}
}

// Numbers no JSON can hold, from a playlist or subtitles, must not take the home page down.
func TestAbsurdNumbersDoNotBreakThePage(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v.m3u8":
			io.WriteString(w, "#EXTM3U\n#EXTINF:"+strings.Repeat("9", 400)+",\nseg.ts\n#EXT-X-ENDLIST\n")
		case "/s.vtt":
			io.WriteString(w, "WEBVTT\n\nNaN:00 --> NaN:05\nHello.\n\n00:10.000 --> 00:12.000\nThe kettle.\n")
		default:
			w.Write(make([]byte, 1000))
		}
	}))
	defer up.Close()
	w := newWorld(t)
	w.finder.up = up.URL
	s := get[model.Session](t, w.do("POST", "/api/play", `{"id":1,"ep":"1","mode":"sub"}`))
	get[model.CueTrack](t, w.do("GET", s.Cues, ""))
	w.do("POST", "/api/progress", `{"id":1,"ep":"1","pos":25,"dur":100,"mode":"sub"}`)
	get[model.Home](t, w.do("GET", "/api/home", ""))
	get[model.Media](t, w.do("GET", "/api/media/1", ""))
	if r := w.do("GET", "/", ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"version"`) {
		t.Errorf("the page: %d", r.Code)
	}
}

// An empty catalogue is still an answer.
func TestEmptyHomeIsAHome(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"data":{}}`) }))
	defer up.Close()
	w := newWorld(t)
	w.Meta.AniListURL = up.URL
	r := w.do("GET", "/api/home", "")
	var v map[string]json.RawMessage
	if json.Unmarshal(r.Body.Bytes(), &v); string(v["resume"]) != "[]" || string(v["today"]) != "[]" || string(v["shelves"]) != "[]" {
		t.Errorf("%d %q", r.Code, r.Body)
	}
}

func inside(name string) int {
	b := make([]byte, 4<<20)
	return strings.Count(string(b[:runtime.Stack(b, true)]), name+"(")
}

// A page that stops reading must not hold its connection for ever.
func TestSleepingPageIsLetGo(t *testing.T) {
	patience := eventPatience
	eventPatience = 200 * time.Millisecond
	defer func() { eventPatience = patience }()
	w := newWorld(t)
	srv := httptest.NewServer(w)
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	w.hosts[host] = true
	c, err := net.Dial("tcp", host)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "GET /api/events HTTP/1.1\r\nHost: %s\r\n\r\n", host)
	for inside("getEvents") == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	for range 100 { // more than any socket buffer, and more than the queue
		w.events.send(map[string]string{"type": "library", "x": strings.Repeat("x", 256<<10)})
		time.Sleep(time.Millisecond)
	}
	for range 100 {
		if inside("getEvents") == 0 {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Error("its handler is still there")
}

// ani-cli's history names shows only AniList can describe. If that fails, it is tried again.
func TestHistoryIsReadOnceAniListIsBack(t *testing.T) {
	look, retry := historyLook, historyRetry
	historyLook, historyRetry = 10*time.Millisecond, 100*time.Millisecond
	defer func() { historyLook, historyRetry = look, retry }()
	w := newWorld(t)
	good, _ := url.Parse(w.Meta.AniListURL)
	var asked atomic.Int32
	proxy := httputil.NewSingleHostReverseProxy(good)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) <= 2 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	defer up.Close()
	w.Meta.AniListURL = up.URL
	os.WriteFile(w.hist, []byte("2\tal:42\tBoat Song\n"), 0o644)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan bool)
	go func() { w.watchHistory(ctx); close(done) }()
	defer func() { stop(); <-done }()
	for range 100 {
		if _, ok := w.Store.Title(42); ok {
			if n := asked.Load(); n != 3 {
				t.Errorf("AniList was asked %d times", n)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("it waits for the file to change")
}
