package relay

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"serifu/internal/model"
)

// serving puts a relay behind a real HTTP server, as in life.
func serving(t testing.TB, r *Relay) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if err := r.Serve(w, q); err != nil {
			w.WriteHeader(model.AsError(err).Status())
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// A segment whose upstream dies half way must not look complete, or the browser keeps it for an hour.
func TestCutSegmentIsNotPassedOffAsWhole(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(make([]byte, 100<<10)) // no length, so chunked
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}))
	defer up.Close()
	r := New(Options{AllowPrivate: true})
	s := r.Open("", []model.Link{{Server: "a", URL: up.URL + "/x.mp4"}}, nil)
	resp, err := http.Get(serving(t, r).URL + "/relay/" + s.ID + "/0/file")
	if err != nil {
		return // refused before anything was sent, which is as good
	}
	defer resp.Body.Close()
	if n, err := io.Copy(io.Discard, resp.Body); err == nil {
		t.Errorf("a cut segment arrived as a complete answer of %d bytes, status %d", n, resp.StatusCode)
	}
}

// Nothing at all from upstream is a failure, not an empty film.
func TestDeadBodyIsAnError(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			http.ReadRequest(bufio.NewReader(c))
			io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 1000\r\n\r\n")
			c.Close()
		}
	}()
	r := New(Options{AllowPrivate: true})
	s := r.Open("", []model.Link{{Server: "a", URL: "http://" + l.Addr().String() + "/x.mp4"}}, nil)
	if w := do(r, "/relay/"+s.ID+"/0/file"); w.Code != 502 {
		t.Errorf("status %d", w.Code)
	}
}

// Players end lines at more characters than "\n" and read attributes loosely, so an address can
// hide where a strict reader does not look.
func TestNoAddressSlipsThroughAPlaylist(t *testing.T) {
	base, _ := url.Parse("https://cdn.example/a/list.m3u8")
	for name, in := range map[string]string{
		"after a carriage return":     "#EXTM3U\n#EXTINF:5,\rhttps://evil.example/s.ts\n",
		"after a line separator":      "#EXTM3U\n#EXTINF:5,\u2028https://evil.example/s.ts\n",
		"after a paragraph separator": "#EXTM3U\n#EXTINF:5,\u2029https://evil.example/s.ts\n",
		"no quotes":                   "#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=https://evil.example/k\n",
		"space before the sign":       "#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI =\"https://evil.example/k\"\n",
		"no-break space":              "#EXTM3U\n#EXT-X-MAP:URI\u00a0=\"https://evil.example/k\"\n",
		"right after the length":      "#EXTM3U\n#EXTINF:5 https://evil.example/s.ts\n",
		"no length at all":            "#EXTM3U\n#EXTINF:https://evil.example/s.ts\n",
		"open quote":                  "#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"https://evil.example/k\n",
		"one of each":                 "#EXTM3U\n#EXT-X-MEDIA:URI=\"a.m3u8\",TYPE=AUDIO,URI=https://evil.example/k\n",
	} {
		if got := string(rewrite([]byte(in), base, func(string) string { return "/r" })); strings.Contains(got, "evil") {
			t.Errorf("%s:\n%q", name, got)
		}
	}
	got := string(rewrite([]byte("#EXTM3U\n#EXTINF:4,A title: URI and all\ns.ts\n"), base, func(string) string { return "/r" }))
	if want := "#EXTM3U\n#EXTINF:4,\n/r\n"; got != want {
		t.Errorf("an honest playlist became\n%s", got)
	}
}

// A long base address is repeated for every short line, so a small playlist could fill the memory.
func TestShortLinesCannotFillTheMemory(t *testing.T) {
	for _, c := range []struct{ base, lines int }{{60 << 10, 3000}, {7 << 10, 30_000}} { // 180 and 210 MB if all of it were kept
		long := "/" + strings.Repeat("a", c.base) + "/x.m3u8"
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/x.m3u8" {
				http.Redirect(w, r, long, http.StatusFound)
				return
			}
			io.WriteString(w, "#EXTM3U\n")
			for i := range c.lines {
				fmt.Fprintf(w, "%d\n", i)
			}
		}))
		r := New(Options{AllowPrivate: true})
		s := r.Open("", []model.Link{{Server: "a", URL: up.URL + "/x.m3u8", HLS: true}}, nil)
		do(r, lines(do(r, "/relay/"+s.ID+"/0/master.m3u8").Body.String())[0])
		total := 0
		for _, x := range s.targets {
			total += len(x.url)
		}
		if total > maxHeld {
			t.Errorf("%d short lines hold %d MB", c.lines, total>>20)
		}
		up.Close()
	}
}

func TestEmbeddedPrivateAddresses(t *testing.T) {
	for _, a := range []string{
		"::127.0.0.1", "::10.0.0.1", // IPv4-compatible
		"64:ff9b:1::7f00:1", "64:ff9b:1:a00:0:100::", // NAT64 with a local prefix
		"2002:7f00:1::1", "2002:c0a8:101::1", // 6to4
		"fec0::1", // site-local
	} {
		if public(netip.MustParseAddr(a)) {
			t.Errorf("%s counts as public", a)
		}
	}
	for _, a := range []string{"2001:4860:4860::8888", "2a00:1450:4001:80b::200e", "64:ff9b::808:808", "1.1.1.1"} {
		if !public(netip.MustParseAddr(a)) {
			t.Errorf("%s counts as private", a)
		}
	}
}

// The environment must not be able to send the relay through a proxy on this computer.
func TestProxyVariablesAreIgnored(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("ALL_PROXY", "socks5://127.0.0.1:1")
	if Transport(false).Proxy != nil {
		t.Error("the relay's transport takes a proxy")
	}
}

// Whatever upstream says, the browser is never given something it would run as a page.
func TestActiveContentIsNeverLabelledAsSuch(t *testing.T) {
	ok := map[string]bool{"video/mp4": true, "video/mp2t": true, "audio/aac": true, "text/vtt": true, "application/octet-stream": true, "application/vnd.apple.mpegurl": true}
	for _, body := range []string{"<!doctype html><script>alert(1)</script>", "<svg xmlns='http://www.w3.org/2000/svg' onload='alert(1)'/>", "%PDF-1.7", "GIF89a", "{}", "",
		"\x00\x00\x00\x20ftyp<html>", "WEBVTT\n<script>", "#EXTM3U\n<script>alert(1)</script>"} {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Set-Cookie", "a=b")
			w.Header().Set("Content-Disposition", "inline")
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Refresh", "0;url=https://evil.example")
			io.WriteString(w, body)
		}))
		r := New(Options{AllowPrivate: true})
		s := r.Open("", []model.Link{{Server: "a", URL: up.URL, HLS: true}, {Server: "b", URL: up.URL}}, nil)
		for _, path := range []string{lines(do(r, "/relay/"+s.ID+"/0/master.m3u8").Body.String())[0], "/relay/" + s.ID + "/1/file"} {
			w := do(r, path)
			if refused := w.Code >= 400 && w.Body.Len() == 0; !refused && !ok[w.Header().Get("Content-Type")] {
				t.Errorf("%.20q was sent as %q", body, w.Header().Get("Content-Type"))
			}
			for _, k := range []string{"Set-Cookie", "Content-Disposition", "Access-Control-Allow-Origin", "Refresh"} {
				if w.Header().Get(k) != "" {
					t.Errorf("%s came through", k)
				}
			}
		}
		up.Close()
	}
}

// Starting and leaving many streams at every stage leaves nothing behind.
func TestAbandonedStreamsLeaveNothing(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/never":
			<-r.Context().Done()
		case "/drip":
			for r.Context().Err() == nil {
				w.Write([]byte{0x47})
				w.(http.Flusher).Flush()
				time.Sleep(time.Millisecond)
			}
		case "/endless":
			for b := make([]byte, 64<<10); r.Context().Err() == nil; {
				if _, err := w.Write(b); err != nil {
					return
				}
			}
		}
	}))
	defer up.Close()
	r := New(Options{AllowPrivate: true})
	front := serving(t, r)
	s := r.Open("", []model.Link{{Server: "a", URL: up.URL + "/never"}, {Server: "b", URL: up.URL + "/drip"}, {Server: "c", URL: up.URL + "/endless"}}, nil)
	client := &http.Client{Transport: &http.Transport{}}
	goroutines, fds := runtime.NumGoroutine(), descriptors(t)
	file, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	line, err := net.Dial("tcp", up.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if n := descriptors(t); n < fds+2 {
		t.Fatalf("%d descriptors, and with a file and a connection more it is %d", fds, n)
	}
	file.Close()
	line.Close()
	const rounds = 600
	slots := make(chan bool, 40)
	for i := range rounds {
		slots <- true
		go func() {
			defer func() { <-slots }()
			req, _ := http.NewRequest("GET", fmt.Sprintf("%s/relay/%s/%d/file", front.URL, s.ID, i%3), nil)
			ctx, cancel := context.WithTimeout(t.Context(), time.Duration(5+i%20)*time.Millisecond)
			defer cancel()
			if resp, err := client.Do(req.WithContext(ctx)); err == nil {
				io.CopyN(io.Discard, resp.Body, 200<<10)
				resp.Body.Close()
			}
		}()
	}
	for range cap(slots) {
		slots <- true
	}
	client.CloseIdleConnections()
	var g, f int
	for range 100 {
		r.client.CloseIdleConnections()
		if g, f = runtime.NumGoroutine(), descriptors(t); g <= goroutines+3 && f <= fds+3 {
			t.Logf("%d abandoned streams: goroutines %d to %d, descriptors %d to %d", rounds, goroutines, g, fds, f)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Errorf("after %d abandoned streams: goroutines %d to %d, descriptors %d to %d", rounds, goroutines, g, fds, f)
}

// A steering manifest is JSON that may name another host for every address, so it is not offered.
func TestSteeringIsDropped(t *testing.T) {
	base, _ := url.Parse("https://a.example/m.m3u8")
	got := string(rewrite([]byte("#EXTM3U\n#EXT-X-CONTENT-STEERING:SERVER-URI=\"/steer\",PATHWAY-ID=\"A\"\n#EXT-X-STREAM-INF:BANDWIDTH=1\nv.m3u8\n"), base, func(string) string { return "/r" }))
	if got != "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\n/r\n" {
		t.Errorf("%q", got)
	}
}

func FuzzPlaylist(f *testing.F) {
	f.Add("#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"https://evil.example/k\"\n#EXTINF:4,x\nhttps://evil.example/s.ts\n")
	f.Add("#EXTM3U\r\n#EXT-X-MAP: URI = https://evil.example/i,BYTERANGE=\"1@0\"\u2028a.ts\n#EXT-X-STREAM-INF:BANDWIDTH=1,RESOLUTION=1x1\nv.m3u8\n")
	base, _ := url.Parse("https://evil.example/a/b.m3u8")
	f.Fuzz(func(t *testing.T, body string) {
		if _, dur := inspect([]byte(body), base); !(dur >= 0 && dur < 1e12) {
			t.Errorf("%q lasts %v", body, dur)
		}
		for _, l := range unfold([]byte(body), base, model.Link{}) {
			for _, u := range []string{l.URL, l.Audio} {
				if u != "" && !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") || strings.ContainsAny(u, "\r\n\x00 ") {
					t.Errorf("%q unfolds to %q", body, u)
				}
			}
		}
		out := string(rewrite([]byte(body), base, func(string) string { return "/r" }))
		for line := range strings.Lines(lineEnds.Replace(out)) {
			if line = strings.TrimSpace(line); line != "" && line[0] != '#' && line != "/r" && line != "data:," {
				t.Errorf("%q gave the line %q", body, line)
			}
			for _, m := range uriRe.FindAllStringSubmatch(line, -1) {
				if m[1] != `"/r"` && !strings.HasPrefix(m[1], `"data:`) {
					t.Errorf("%q gave the address %q", body, m[1])
				}
			}
		}
	})
}

func BenchmarkSegment(b *testing.B) {
	seg := make([]byte, 4<<20)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(seg)))
		w.Write(seg)
	}))
	defer up.Close()
	r := New(Options{AllowPrivate: true})
	s := r.Open("", []model.Link{{Server: "a", URL: up.URL + "/x.mp4"}}, nil)
	srv := serving(b, r)
	b.SetBytes(int64(len(seg)))
	b.ReportAllocs()
	for b.Loop() {
		resp, err := http.Get(srv.URL + "/relay/" + s.ID + "/0/file")
		if err != nil {
			b.Fatal(err)
		}
		if n, _ := io.Copy(io.Discard, resp.Body); n != int64(len(seg)) {
			b.Fatal(n)
		}
		resp.Body.Close()
	}
}

// Some hosts answer a blocked request with status 200 and a page.
func TestPageInsteadOfVideo(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page.m3u8":
			io.WriteString(w, "#EXTM3U\n#EXTINF:4,\n/page\n#EXT-X-ENDLIST\n")
		case "/good.m3u8":
			io.WriteString(w, "#EXTM3U\n#EXTINF:4,\n/encrypted\n#EXT-X-ENDLIST\n")
		case "/page":
			io.WriteString(w, "\ufeff\n <!DOCTYPE html><title>Not here</title>")
		case "/encrypted":
			time.Sleep(50 * time.Millisecond) // slower, so order alone cannot make it first
			io.WriteString(w, "<\x8f\x02 not a page, only bytes that begin like one")
		}
	}))
	defer up.Close()
	r := New(Options{AllowPrivate: true})
	s := r.Open("", []model.Link{link("Page", up.URL+"/page.m3u8", 1080), link("Good", up.URL+"/good.m3u8", 1080)}, nil)
	s.Race(t.Context(), time.Second)
	if v := s.Servers(); v[0].Name != "Good" || !v[0].OK || v[1].OK {
		t.Errorf("servers = %+v", v)
	}
	// The same answer in the middle of an episode has to be an error, or the player never moves on.
	if err := r.Serve(httptest.NewRecorder(), httptest.NewRequest("GET", s.link(0)(up.URL+"/page"), nil)); err == nil {
		t.Error("a page was passed on as video")
	}
}
