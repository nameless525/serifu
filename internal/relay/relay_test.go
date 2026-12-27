package relay

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"serifu/internal/model"
)

func TestRewrite(t *testing.T) {
	base, _ := url.Parse("https://cdn.example/a/b/list.m3u8?k=1")
	in := "\ufeff#EXTM3U\r\n#EXT-X-VERSION:3\r\n# made by https://tool.example\r\n" +
		"#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin\",IV=0x1\n" +
		"#EXT-X-KEY:METHOD=AES-128,URI=\"data:text/plain;base64,AAAA\"\n" +
		"#EXT-X-MAP:URI=\"/init.mp4\"\n" +
		"#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"a\",URI=\"//other.example/audio.m3u8\"\n" +
		"#EXT-X-DATERANGE:ID=\"x\",X-ASSET-URI=\"https://ads.example/\"\n" +
		"#EXTINF:4.0,\nseg1.ts?t=2\n#EXTINF:4.0,\n../up.ts\n#EXTINF:4,\nhttps://else.example/z.ts\n#EXTINF:4,\n//proto.example/q.ts\n#EXTINF:4,\nfile:///etc/passwd\n#EXT-X-ENDLIST"
	var asked []string
	got := string(rewrite([]byte(in), base, func(abs string) string { asked = append(asked, abs); return "/r" }))
	want := []string{"https://cdn.example/a/b/key.bin", "https://cdn.example/init.mp4", "https://other.example/audio.m3u8",
		"https://cdn.example/a/b/seg1.ts?t=2", "https://cdn.example/a/up.ts", "https://else.example/z.ts", "https://proto.example/q.ts"}
	if strings.Join(asked, "\n") != strings.Join(want, "\n") {
		t.Errorf("addresses:\n%s", strings.Join(asked, "\n"))
	}
	if strings.Contains(got, ".example") || strings.Contains(got, "passwd") {
		t.Errorf("an outside address is left:\n%s", got)
	}
	if !strings.Contains(got, `METHOD=AES-128,URI="/r",IV=0x1`) || !strings.Contains(got, "data:text/plain;base64,AAAA") || !strings.HasSuffix(got, "#EXT-X-ENDLIST\n") {
		t.Errorf("rewritten:\n%s", got)
	}
}

func TestPublicAddresses(t *testing.T) {
	for a, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true,
		"127.0.0.1": false, "10.1.2.3": false, "192.168.1.1": false, "172.16.0.1": false, "169.254.169.254": false, "0.0.0.0": false,
		"100.64.0.1": false, "224.0.0.1": false, "255.255.255.255": false, "::1": false, "::": false, "fe80::1": false, "fd00::1": false,
		"ff02::1": false, "::ffff:127.0.0.1": false, "::ffff:10.0.0.1": false, "64:ff9b::7f00:1": false, "0.1.2.3": false,
	} {
		if got := public(netip.MustParseAddr(a)); got != want {
			t.Errorf("public(%s) = %v", a, got)
		}
	}
}

func do(r *Relay, path string, head ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	for i := 0; i+1 < len(head); i += 2 {
		req.Header.Set(head[i], head[i+1])
	}
	w := httptest.NewRecorder()
	if err := r.Serve(w, req); err != nil {
		w.Code = model.AsError(err).Status()
	}
	return w
}

func lines(body string) (out []string) {
	for l := range strings.Lines(body) {
		if l = strings.TrimSpace(l); l != "" && l[0] != '#' {
			out = append(out, l)
		}
	}
	return
}

func TestRefusesPrivateAddresses(t *testing.T) {
	hit := false
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer up.Close()
	_, port, _ := strings.Cut(strings.TrimPrefix(up.URL, "http://"), ":")
	r := New(Options{})
	for _, u := range []string{up.URL + "/x.mp4", "http://localhost:" + port + "/x.mp4", "http://[::ffff:127.0.0.1]:" + port + "/x.mp4"} {
		s := r.Open("", []model.Link{{Server: "a", URL: u}}, nil)
		if w := do(r, "/relay/"+s.ID+"/0/file"); w.Code != 502 {
			t.Errorf("%s: %d", u, w.Code)
		}
	}
	if hit {
		t.Error("the relay reached a private address")
	}
}

func TestRedirectToPrivateAddressIsRefused(t *testing.T) {
	secret := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("followed a redirect inside") }))
	defer secret.Close()
	r := New(Options{Wrap: func(next http.RoundTripper) http.RoundTripper {
		return tripper(func(q *http.Request) (*http.Response, error) {
			if q.URL.Host != "public.example" {
				return next.RoundTrip(q)
			}
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {secret.URL}}, Body: http.NoBody, Request: q}, nil
		})
	}})
	s := r.Open("", []model.Link{{Server: "a", URL: "https://public.example/x"}}, nil)
	if w := do(r, "/relay/"+s.ID+"/0/file"); w.Code != 502 {
		t.Errorf("code %d", w.Code)
	}
}

type tripper func(*http.Request) (*http.Response, error)

func (f tripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// upstream is a small video server that insists on its headers and lies about its content types.
func upstream(t *testing.T) *httptest.Server {
	ts := bytes.Repeat(append([]byte{0x47}, make([]byte, 187)...), 1000)
	mux := http.NewServeMux()
	list := func(w http.ResponseWriter, s string) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, s)
	}
	mux.HandleFunc("/v/1080.m3u8", func(w http.ResponseWriter, r *http.Request) {
		list(w, "#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"k\"\n#EXTINF:6.5,\ns1.jpg\n#EXTINF:3.5,\ns2.jpg\n#EXT-X-ENDLIST\n")
	})
	mux.HandleFunc("/v/master.m3u8", func(w http.ResponseWriter, r *http.Request) {
		list(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1,RESOLUTION=640x360\n1080.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=2,RESOLUTION=1280x720\n1080.m3u8\n")
	})
	mux.HandleFunc("/v/s1.jpg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(ts))
	})
	mux.HandleFunc("/v/film.mp4", func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader("\x00\x00\x00\x20ftypisom"+strings.Repeat("x", 5000)))
	})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/slow") {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
			return
		}
		if r.Header.Get("Referer") != "https://ref.example/" || r.Header.Get("Origin") != "https://ref.example" || r.UserAgent() != "Agent/1" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func link(name, u string, height int) model.Link {
	return model.Link{Server: name, URL: u, Height: height, HLS: !strings.HasSuffix(u, ".mp4"), Referer: "https://ref.example/", Origin: "https://ref.example"}
}

func TestStreaming(t *testing.T) {
	up := upstream(t)
	r := New(Options{AllowPrivate: true})
	hd := link("One", up.URL+"/v/1080.m3u8", 1080)
	hd.Audio = up.URL + "/v/1080.m3u8"
	sd := hd
	sd.Height, sd.URL = 480, up.URL+"/v/1080.m3u8?sd"
	s := r.Open("Agent/1", []model.Link{sd, hd, link("Nested", up.URL+"/v/master.m3u8", 0), link("File", up.URL+"/v/film.mp4", 0)}, nil)
	s.Race(t.Context(), time.Second)

	servers := s.Servers()
	if len(servers) != 3 || !servers[0].OK || servers[0].Ms == nil || s.Length() != 10 {
		t.Fatalf("servers = %+v, length %v", servers, s.Length())
	}
	for _, v := range servers {
		if v.Name == "Nested" && (len(v.Qualities) != 2 || v.Qualities[0] != 720) {
			t.Errorf("qualities of a nested master = %v", v.Qualities)
		}
	}

	w := do(r, "/relay/"+s.ID+"/0/master.m3u8")
	if !strings.Contains(w.Body.String(), "RESOLUTION=1920x1080,AUDIO=\"a0\"") || strings.Contains(w.Body.String(), "http") {
		t.Errorf("master:\n%s", w.Body)
	}
	variants := lines(w.Body.String())
	if len(variants) != 2 {
		t.Fatalf("variants = %v", variants)
	}
	child := do(r, variants[0])
	if child.Header().Get("Content-Type") != "application/vnd.apple.mpegurl" || strings.Contains(child.Body.String(), "127.0.0.1") {
		t.Errorf("child: %v\n%s", child.Header(), child.Body)
	}
	seg := do(r, lines(child.Body.String())[0])
	if seg.Code != 200 || seg.Header().Get("Content-Type") != "video/mp2t" || seg.Body.Len() != 188000 || seg.Header().Get("Content-Length") != "188000" {
		t.Errorf("segment: %d %v %d bytes", seg.Code, seg.Header(), seg.Body.Len())
	}

	n := do(r, "/relay/"+s.ID+"/1/master.m3u8")
	if v := lines(n.Body.String()); len(v) != 2 || !strings.Contains(n.Body.String(), "RESOLUTION=1280x720") || !strings.Contains(do(r, v[0]).Body.String(), "#EXTINF") {
		t.Errorf("a master playlist must be unfolded, not nested:\n%s", n.Body)
	}

	part := do(r, "/relay/"+s.ID+"/2/file", "Range", "bytes=100-199")
	if part.Code != 206 || part.Header().Get("Content-Range") != "bytes 100-199/5012" || part.Body.Len() != 100 || part.Header().Get("Content-Type") != "video/mp4" {
		t.Errorf("range: %d %v", part.Code, part.Header())
	}
	if w := do(r, "/relay/"+s.ID+"/2/file", "Range", "bytes=9999-"); w.Code != 416 {
		t.Errorf("bad range: %d", w.Code)
	}
}

func TestTokensCannotBeForged(t *testing.T) {
	up := upstream(t)
	r := New(Options{AllowPrivate: true})
	links := []model.Link{link("One", up.URL+"/v/1080.m3u8", 1080)}
	a, b := r.Open("Agent/1", links, nil), r.Open("Agent/1", links, nil)
	good := lines(do(r, "/relay/"+a.ID+"/0/master.m3u8").Body.String())[0]
	do(r, "/relay/"+b.ID+"/0/master.m3u8")
	if do(r, good).Code != 200 {
		t.Fatal("the real token does not work")
	}
	token := good[strings.LastIndex(good, "/")+1:]
	flipped := []byte(token)
	flipped[len(flipped)-3] ^= 1
	for name, path := range map[string]string{
		"changed":           "/relay/" + a.ID + "/u/" + string(flipped),
		"from another show": "/relay/" + b.ID + "/u/" + token,
		"next number":       "/relay/" + a.ID + "/u/AAAAAQ" + token[6:],
		"empty":             "/relay/" + a.ID + "/u/",
		"an address":        "/relay/" + a.ID + "/u/aHR0cDovLzEyNy4wLjAuMQ",
		"no session":        "/relay/none/u/" + token,
		"no server":         "/relay/" + a.ID + "/7/master.m3u8",
		"negative server":   "/relay/" + a.ID + "/-1/master.m3u8",
	} {
		if w := do(r, path); w.Code != 404 {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if w := do(New(Options{AllowPrivate: true}), good); w.Code != 404 {
		t.Errorf("another process accepted it: %d", w.Code)
	}
}

func TestRaceDoesNotWaitForSlowServers(t *testing.T) {
	up := upstream(t)
	r := New(Options{AllowPrivate: true})
	s := r.Open("Agent/1", []model.Link{link("Slow", up.URL+"/slow.m3u8", 1080), link("Gone", up.URL+"/v/missing.m3u8", 1080), link("Good", up.URL+"/v/1080.m3u8", 1080)}, nil)
	began := time.Now()
	s.Race(t.Context(), 100*time.Millisecond)
	if d := time.Since(began); d > time.Second {
		t.Errorf("took %v", d)
	}
	v := s.Servers()
	if v[0].Name != "Good" || !v[0].OK || v[1].Name != "Slow" || v[1].Ms != nil || v[2].Name != "Gone" || v[2].OK {
		t.Errorf("order = %+v", v)
	}
	if s.Dead() {
		t.Error("not dead")
	}
	dead := r.Open("Agent/1", []model.Link{link("Gone", up.URL+"/v/missing.m3u8", 1080)}, nil)
	dead.Race(t.Context(), time.Second)
	if !dead.Dead() {
		t.Error("every server said no")
	}
}

func TestLeavingStopsUpstream(t *testing.T) {
	stopped := make(chan bool, 1)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes.Repeat([]byte{0x47}, 4096))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		stopped <- true
	}))
	defer up.Close()
	r := New(Options{AllowPrivate: true})
	s := r.Open("", []model.Link{{Server: "a", URL: up.URL}}, nil)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)
	r.Serve(httptest.NewRecorder(), httptest.NewRequest("GET", "/relay/"+s.ID+"/0/file", nil).WithContext(ctx))
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Error("the upstream request went on")
	}
}

func TestSessionsAreBounded(t *testing.T) {
	r := New(Options{})
	first := r.Open("", []model.Link{{Server: "a", URL: "https://a.example/"}}, nil)
	for range maxSessions + 5 {
		r.Open("", []model.Link{{Server: "a", URL: "https://a.example/"}}, nil)
	}
	if len(r.sessions) > maxSessions || r.Session(first.ID) != nil {
		t.Errorf("%d sessions kept", len(r.sessions))
	}
}

func TestChoose(t *testing.T) {
	l := []model.Link{{Height: 1080}, {Height: 720}, {Height: 360}}
	for q, want := range map[string]int{"auto": 1080, "best": 1080, "worst": 360, "720": 720, "480": 360} {
		if got := Choose(l, q).Height; got != want {
			t.Errorf("%s = %d, want %d", q, got, want)
		}
	}
}

func TestHugePlaylistIsRefused(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "#EXTM3U\n")
		for range maxPlaylist/1024 + 1 {
			io.WriteString(w, strings.Repeat("x", 1023)+"\n")
		}
	}))
	defer up.Close()
	r := New(Options{AllowPrivate: true})
	s := r.Open("", []model.Link{{Server: "a", URL: up.URL, HLS: true}}, nil)
	child := lines(do(r, "/relay/"+s.ID+"/0/master.m3u8").Body.String())[0]
	if w := do(r, child); w.Code != 502 {
		t.Errorf("code %d", w.Code)
	}
}

// ani-cli may be told that a master playlist is an ordinary one, and passes on its address. What
// comes out must be what ani-cli would have made of it by reading it.
// A player that is told of a variant without a picture may choose it, and then shows none.
func TestVariantsThatAreOnlySoundAreLeftOut(t *testing.T) {
	base, _ := url.Parse("https://a.example/x/master.m3u8")
	got := unfold([]byte(`#EXTM3U
#EXT-X-STREAM-INF:BANDWIDTH=932000,CODECS="mp4a.40.2,avc1.66.30",RESOLUTION=448x200
200.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=136000,CODECS="mp4a.40.2"
sound.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=2000000,CODECS="mp4a.40.2,avc1.66.30"
nosize.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=2000000
unknown.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=68000,CODECS="mp4a.40.2",SUPPLEMENTAL-CODECS="dvh1.08.07/db4h"
sound2.m3u8
`), base, model.Link{})
	var names []string
	for _, l := range got {
		names = append(names, path.Base(l.URL))
	}
	if want := []string{"200.m3u8", "nosize.m3u8", "unknown.m3u8"}; !slices.Equal(names, want) {
		t.Errorf("%q, not %q", names, want)
	}
}

func TestMasterIsUnfolded(t *testing.T) {
	base, _ := url.Parse("https://cdn.example/a/master.m3u8?t=1")
	l := model.Link{Server: "A", URL: base.String(), Referer: "https://ref.example/", HLS: true, Sub: "https://sub.example/s.vtt"}
	for name, c := range map[string]struct{ body, audio string }{
		"plain":          {"", ""},
		"default sound":  {"#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"a\",NAME=\"X\",URI=\"x.m3u8\"\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"a\",DEFAULT=YES,URI=\"/y.m3u8\"\n#EXT-X-MEDIA:TYPE=AUDIO,DEFAULT=YES,URI=\"z.m3u8\"\n", "https://cdn.example/y.m3u8"},
		"first sound":    {"#EXT-X-MEDIA:TYPE=AUDIO,URI=\"//else.example/x.m3u8\"\n#EXT-X-MEDIA:TYPE=AUDIO,URI=\"y.m3u8\"\n", "https://else.example/x.m3u8"},
		"sound included": {"#EXT-X-MEDIA:TYPE=AUDIO,DEFAULT=YES,NAME=\"main\"\n#EXT-X-MEDIA:TYPE=AUDIO,NAME=\"comments\",URI=\"y.m3u8\"\n", ""},
		"other media":    {"#EXT-X-MEDIA:TYPE=SUBTITLES,DEFAULT=YES,URI=\"s.m3u8\"\n", ""},
		"not the web":    {"#EXT-X-MEDIA:TYPE=AUDIO,DEFAULT=YES,URI=\"file:///etc/passwd\"\n", ""},
	} {
		got := unfold([]byte("#EXTM3U\r\n"+c.body+"#EXT-X-STREAM-INF:BANDWIDTH=1,RESOLUTION=1280x720,CODECS=\"a,b\"\r\n#EXT-X-SOMETHING\r\n720.m3u8\r\n"+
			"#EXT-X-I-FRAME-STREAM-INF:BANDWIDTH=1,RESOLUTION=640x360,URI=\"i.m3u8\"\n#EXT-X-STREAM-INF:BANDWIDTH=9\nhttps://b.example/any.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=9\njavascript:1\n"), base, l)
		want := []model.Link{l, l}
		want[0].URL, want[0].Height, want[0].Audio = "https://cdn.example/a/720.m3u8", 720, c.audio
		want[1].URL, want[1].Audio = "https://b.example/any.m3u8", c.audio
		if !slices.Equal(got, want) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// The same servers, once as ani-cli reads them and once left for the relay, must look the same.
func TestQuickLinksGiveTheSameServers(t *testing.T) {
	up := upstream(t)
	r := New(Options{AllowPrivate: true})
	v := func(name string, height int) model.Link { return link(name, up.URL+"/v/1080.m3u8", height) }
	read := r.Open("Agent/1", []model.Link{v("One", 720), v("Two", 0), v("One", 360)}, nil)
	quick := r.Open("Agent/1", []model.Link{link("Refused", up.URL+"/v/none.m3u8", 0), link("One", up.URL+"/v/master.m3u8", 0), v("Two", 0), link("One", up.URL+"/v/none.m3u8?2", 0)}, nil)
	shape := func(s *Session) string {
		s.Race(t.Context(), time.Second)
		if !s.Plays() || s.Dead() {
			t.Error("nothing plays")
		}
		all := s.Servers()
		slices.SortFunc(all, func(a, b model.Server) int { return strings.Compare(a.Label, b.Label) })
		out := ""
		for _, x := range all {
			out += fmt.Sprintln(x.Label, x.Name, x.Kind, x.OK, x.Qualities, strings.Count(do(r, x.Src).Body.String(), "#EXT-X-STREAM-INF"))
		}
		return out
	}
	if a, b := shape(read), shape(quick); a != b {
		t.Errorf("read by ani-cli:\n%sleft for the relay:\n%s", a, b)
	}
	for _, s := range []*Session{read, quick} {
		s.mu.Lock()
		s.servers[len(s.servers)-1].ms = 1 << 40 // so that server One is the best
		s.mu.Unlock()
		for q, h := range map[string]int{"best": 720, "480": 360, "worst": 360} {
			if l, ok := s.Best(q); !ok || l.Height != h || !strings.HasSuffix(l.URL, "/v/1080.m3u8") || l.Referer == "" {
				t.Errorf("quality %s: %+v", q, l)
			}
		}
	}
}

// Someone who closes the page while a playlist is on its way must not spoil the server for others.
func TestLeavingWhilePlaylistsAreRead(t *testing.T) {
	up := upstream(t)
	r := New(Options{AllowPrivate: true})
	s := r.Open("Agent/1", []model.Link{link("One", up.URL+"/v/master.m3u8", 0)}, nil)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	r.Serve(httptest.NewRecorder(), httptest.NewRequest("GET", "/relay/"+s.ID+"/0/master.m3u8", nil).WithContext(gone))
	if v := lines(do(r, "/relay/"+s.ID+"/0/master.m3u8").Body.String()); len(v) != 2 {
		t.Errorf("%d qualities", len(v))
	}
}

// What was fetched while ani-cli was still busy must not be fetched again, and must not change the
// outcome of the race.
func TestAheadSavesRequests(t *testing.T) {
	var mu sync.Mutex
	asked := map[string]int{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/a.m3u8":
			io.WriteString(w, "#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"a\",NAME=\"x\",DEFAULT=YES,URI=\"/sound.m3u8\"\n"+
				"#EXT-X-STREAM-INF:BANDWIDTH=1,RESOLUTION=640x360,AUDIO=\"a\"\n/360.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=2,RESOLUTION=1920x1080,AUDIO=\"a\"\n/1080.m3u8\n")
		case "/1080.m3u8", "/360.m3u8", "/sound.m3u8", "/b.m3u8":
			io.WriteString(w, "#EXTM3U\n#EXTINF:4,\n"+r.URL.Path+".ts\n#EXT-X-ENDLIST\n")
		case "/gone.m3u8":
			w.WriteHeader(403)
		default:
			io.WriteString(w, "video")
		}
	}))
	defer up.Close()
	r := New(Options{AllowPrivate: true})
	links := []model.Link{link("A", up.URL+"/a.m3u8", 0), link("B", up.URL+"/b.m3u8", 0), link("C", up.URL+"/gone.m3u8", 0)}
	ahead := r.Ahead()
	for _, l := range links {
		ahead.Spot("x", l)
	}
	s := r.Open("x", links, ahead)
	s.Race(t.Context(), time.Second)
	if v := s.Servers(); len(v) != 2 || !v[0].OK || !v[1].OK {
		t.Errorf("%+v", v)
	}
	if l, _ := s.Best("best"); l.Height != 1080 && l.URL != up.URL+"/b.m3u8" {
		t.Errorf("%+v", l)
	}
	mu.Lock()
	defer mu.Unlock()
	for range 1000 { // the race doesn't wait for the sound
		if asked["/sound.m3u8.ts"] > 0 {
			break
		}
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
	}
	for _, p := range []string{"/a.m3u8", "/b.m3u8", "/1080.m3u8", "/sound.m3u8", "/1080.m3u8.ts", "/sound.m3u8.ts", "/b.m3u8.ts"} {
		if asked[p] != 1 {
			t.Errorf("%s was asked for %d times", p, asked[p])
		}
	}
	if asked["/360.m3u8"] != 0 {
		t.Error("a quality nobody asked for was fetched")
	}
}
