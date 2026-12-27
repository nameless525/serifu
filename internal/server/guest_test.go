package server

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"serifu/internal/door"
	"serifu/internal/downloads"
	"serifu/internal/host"
	"serifu/internal/model"
)

const (
	iPhone = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.5 Mobile/15E148 Safari/604.1"
	pixel  = "Mozilla/5.0 (Linux; Android 14; Pixel 8 Build/AP1A) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36"
)

// flat has two doors, and the second one is only open to this computer.
type flat struct {
	*shelf
	url  string // of the second door
	host string
}

// talkative is a doctor that knows where everything is.
type talkative struct{ dir string }

func (d talkative) Last() model.Doctor {
	return model.Doctor{Ready: true, Tools: []model.Tool{
		{ID: "ani-cli", Name: "ani-cli", Found: true, Path: filepath.Join(d.dir, "bin", "ani-cli"), Version: "5.2.4", Need: "required", Why: "x", Managed: true},
		{ID: "mpv", Name: "mpv", Need: "optional", Install: "brew install mpv"}}}
}
func (d talkative) Check(context.Context) model.Doctor { panic("a phone made the doctor look") }
func (d talkative) Install(context.Context) error      { panic("a phone installed something") }

func newFlat(t *testing.T) *flat {
	t.Helper()
	f := &flat{shelf: newShelf(t, known, nil)}
	d := door.Open(door.Config{Dir: f.Store.Dir(), Host: "127.0.0.1", Port: -1, Names: func() (string, string) { return "tea-kettle", "The Tea Kettle" },
		Awake: func() func() { return func() {} }})
	o := f.Options
	o.Door, o.Doctor, o.Window = d, talkative{f.Store.Dir()}, true
	o.ChooseFolder = func(context.Context, string) (string, error) { panic("a phone opened a window here") }
	files := maps.Clone(o.Assets.(fstest.MapFS))
	files["index.html"] = &fstest.MapFile{Data: []byte(`<html><link rel="manifest" href="/manifest.webmanifest"><script>go()</script>` + bootMark + "</html>")}
	files["pair.html"] = &fstest.MapFile{Data: []byte(`<!doctype html><style>b{color:red}</style>` + bootMark + `<script>pair()</script>`)}
	files["icon-192.png"] = &fstest.MapFile{Data: []byte(png)}
	files["assets/big-1234abcd.js"] = &fstest.MapFile{Data: bytes.Repeat([]byte("let kettle = 1;\n"), 1000)}
	files["manifest.webmanifest"] = &fstest.MapFile{Data: []byte(`{"name":"Serifu","start_url":"/","icons":[{"src":"/icon.svg"}]}`)}
	o.Assets = files
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	s.base = f.base
	f.Server = s
	d.Changed = s.PhonesEvent
	d.Start(s.base, s.Guests())
	d.Set(true)
	t.Cleanup(func() { d.Stop(context.Background()) })
	f.url = d.Phones().Ways[0].URL
	f.host = strings.TrimPrefix(f.url, "http://")
	return f
}

// ask comes through the second door. Redirects are not followed.
func (f *flat) ask(t *testing.T, method, path, body, token string, head ...string) (*http.Response, string) {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), method, f.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		r.AddCookie(&http.Cookie{Name: keyCookie, Value: token})
	}
	for i := 0; i+1 < len(head); i += 2 {
		if head[i] == "Host" {
			r.Host = head[i+1]
		} else {
			r.Header.Set(head[i], head[i+1])
		}
	}
	resp, err := (&http.Transport{DisableKeepAlives: true}).RoundTrip(r)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, string(data)
}

// code asks for one the way this computer's page does.
func (f *flat) code(t *testing.T) (secret, digits string) {
	t.Helper()
	c := get[model.PhoneCode](t, f.do("POST", "/api/phones/code", `{}`))
	_, secret, _ = strings.Cut(c.URL, "#")
	return secret, c.Code
}

// let brings in a phone and returns its token.
func (f *flat) let(t *testing.T, agent string) string {
	t.Helper()
	secret, _ := f.code(t)
	resp, body := f.ask(t, "POST", "/api/pair", `{"secret":"`+secret+`"}`, "", "User-Agent", agent)
	if resp.StatusCode != 200 || body != `{"next":"/"}` || len(resp.Cookies()) != 1 {
		t.Fatalf("%d %s %v", resp.StatusCode, body, resp.Cookies())
	}
	return resp.Cookies()[0].Value
}

func TestLettingAPhoneIn(t *testing.T) {
	f := newFlat(t)
	events := f.events.join("")
	defer f.events.leave(events)

	resp, body := f.ask(t, "GET", "/pair", "", "")
	csp := resp.Header.Get("Content-Security-Policy")
	if resp.StatusCode != 200 || !strings.Contains(body, `>{"computer":"The Tea Kettle","local":""}</script>`) || !strings.HasPrefix(csp, "default-src 'none'; script-src 'self' 'sha256-") ||
		!strings.Contains(csp, "style-src 'self' 'sha256-") || strings.Contains(csp, "unsafe") || !strings.Contains(csp, "img-src 'self' http:; connect-src 'self';") {
		t.Errorf("%d %s\n%s", resp.StatusCode, csp, body)
	}

	_, digits := f.code(t)
	resp, body = f.ask(t, "POST", "/api/pair", `{"code":"`+digits[:3]+` `+digits[3:]+`"}`, "", "User-Agent", iPhone, "Origin", f.url)
	if resp.StatusCode != 200 || body != `{"next":"/"}` {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	c := resp.Cookies()[0]
	if c.Name != keyCookie || len(c.Value) != 43 || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Secure || c.Path != "/" || c.Domain != "" || c.MaxAge != 400*24*3600 {
		t.Errorf("%+v", c)
	}
	if said := <-events; !strings.Contains(string(said), `"joined":"iPhone"`) || strings.Contains(string(said), c.Value) {
		t.Errorf("%s", said)
	}

	resp, body = f.ask(t, "GET", "/library", "", c.Value, "User-Agent", iPhone)
	_, rest, _ := strings.Cut(body, `<script id="boot" type="application/json">`)
	data, _, _ := strings.Cut(rest, "</script>")
	var b model.Boot
	if err := json.Unmarshal([]byte(data), &b); err != nil || b.Guest == nil || *b.Guest != (model.Guest{Computer: "The Tea Kettle", Name: "iPhone"}) || b.Window != nil {
		t.Errorf("%v %s", err, data)
	}
	if !strings.Contains(body, `<link rel="manifest" href="/manifest.webmanifest?key=`+c.Value+`">`) || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("%v\n%s", resp.Header, body)
	}
	// Chrome on Android would send the key to Google, also when it says that it is a computer.
	for agent, wants := range map[string]bool{
		"Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/149.0.0.0 Mobile Safari/537.36":       false,
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/149.0.0.0 Safari/537.36":                 false,
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/149.0.0.0 Safari/537.36":       false,
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/149.0.0.0 Safari/537.36": false,
		"": false,
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.3 Safari/605.1.15": true,
		"Mozilla/5.0 (iPad; CPU OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/149.0 Mobile/15E148":      true,
		iPhone: true,
	} {
		if _, body := f.ask(t, "GET", "/", "", c.Value, "User-Agent", agent); strings.Contains(body, c.Value) != wants || strings.Contains(body, `href="/manifest.webmanifest">`) == wants {
			t.Errorf("%s: %s", agent, body)
		}
	}
	if resp, body := f.ask(t, "GET", "/manifest.webmanifest", "", ""); resp.StatusCode != 200 || !strings.Contains(body, `"start_url":"/"`) {
		t.Errorf("%d %s", resp.StatusCode, body)
	}
	// This computer's own page is as it was.
	if r := f.do("GET", "/", ""); !strings.Contains(r.Body.String(), `href="/manifest.webmanifest">`) || strings.Contains(r.Body.String(), `"guest"`) || r.Header().Get("Set-Cookie") != "" {
		t.Errorf("%s", r.Body)
	}
	for _, wrong := range []string{`{}`, `{"code":"  "}`, `{"code":"` + digits + `"}`, `{"secret":"x"}`, `nonsense`} {
		if resp, body := f.ask(t, "POST", "/api/pair", wrong, ""); resp.StatusCode != 400 || !strings.Contains(body, `"bad_request"`) || len(resp.Cookies()) != 0 {
			t.Errorf("%s: %d %s", wrong, resp.StatusCode, body)
		}
	}
}

// The icon on an iPhone's Home Screen starts without any cookie.
func TestTheKeyInTheAddress(t *testing.T) {
	f := newFlat(t)
	key := f.let(t, iPhone)
	resp, body := f.ask(t, "GET", "/manifest.webmanifest?key="+key, "", "")
	var m struct {
		ID    string `json:"id"`
		Start string `json:"start_url"`
		Name  string `json:"name"`
		Icons []any  `json:"icons"`
	}
	if err := json.Unmarshal([]byte(body), &m); err != nil || m.Start != "/?key="+key || m.ID != "/" || m.Name != "Serifu" || len(m.Icons) != 1 || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("%v %s %v", err, body, resp.Header)
	}
	for _, q := range []string{"?key=", "?key=x", "?key=" + key + "x"} {
		if resp, body := f.ask(t, "GET", "/manifest.webmanifest"+q, "", ""); resp.StatusCode != 401 || strings.Contains(body, "start_url") {
			t.Errorf("%s: %d %s", q, resp.StatusCode, body)
		}
	}

	resp, _ = f.ask(t, "GET", "/title/1?a=b+c&key="+key, "", "")
	if to := resp.Header.Get("Location"); resp.StatusCode != 303 || to != "/title/1?a=b+c" || len(resp.Cookies()) != 1 || resp.Cookies()[0].Value != key {
		t.Errorf("%d %s %v", resp.StatusCode, to, resp.Cookies())
	}
	resp, _ = f.ask(t, "GET", "/?key=stale", "", key) // the cookie is newer than the icon
	if to := resp.Header.Get("Location"); to != "/" || resp.Cookies()[0].Value != key {
		t.Errorf("%s %v", to, resp.Cookies())
	}
	for path, to := range map[string]string{"/": "/pair", "/?key=x": "/pair", "/library": "/pair", "//evil.example/?key=" + key: "/evil.example/"} {
		if resp, _ := f.ask(t, "GET", path, "", ""); resp.StatusCode != 303 || resp.Header.Get("Location") != to {
			t.Errorf("%s: %d to %s", path, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
	if resp, body := f.ask(t, "GET", "/api/library?key="+key, "", ""); resp.StatusCode != 401 {
		t.Errorf("the key opens more than pages: %s", body)
	}
}

// Behind tailscale serve the phone sees HTTPS. From anywhere else that is only a claim.
func TestCookieOverHTTPS(t *testing.T) {
	f := newFlat(t)
	key := f.let(t, iPhone)
	const name = "tea-kettle.tail1234.ts.net"
	resp, body := f.ask(t, "GET", "/?key="+key, "", "", "Host", name, "X-Forwarded-Proto", "https", "X-Forwarded-For", "100.100.1.2")
	if resp.StatusCode != 303 || !resp.Cookies()[0].Secure {
		t.Errorf("%d %v %s", resp.StatusCode, resp.Cookies(), body)
	}
	if resp, body := f.ask(t, "PUT", "/api/settings", `{}`, key, "Host", name, "X-Forwarded-Proto", "https", "Origin", "https://"+name); resp.StatusCode != 200 {
		t.Errorf("%d %s", resp.StatusCode, body)
	}
	// Tailscale's funnel would bring in the whole internet. Nobody is told that there is something.
	r, _ := http.NewRequest("GET", f.url+"/pair", nil)
	r.Host = name
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	if resp, err := (&http.Transport{DisableKeepAlives: true}).RoundTrip(r); err == nil {
		resp.Body.Close()
		t.Errorf("an answer: %d", resp.StatusCode)
	}
}

func TestStrangersAtTheSecondDoor(t *testing.T) {
	f := newFlat(t)
	key := f.let(t, iPhone)
	secret, _ := f.code(t)
	pair := `{"secret":"` + secret + `"}`
	for what, c := range map[string]struct {
		method, path, body, key string
		head                    []string
		code                    int
	}{
		"rebound":                        {"GET", "/api/home", "", key, []string{"Host", "evil.example:4650"}, 403},
		"rebound page":                   {"GET", "/", "", key, []string{"Host", "evil.example"}, 403},
		"rebound pairing":                {"POST", "/api/pair", pair, "", []string{"Host", "evil.example", "Origin", "http://evil.example"}, 403},
		"rebound icon":                   {"GET", "/icon.svg", "", "", []string{"Host", "evil.example"}, 403},
		"rebound health":                 {"GET", "/api/health", "", "", []string{"Host", "evil.example"}, 403},
		"the first door's name":          {"GET", "/api/home", "", key, []string{"Host", "127.0.0.1:4649"}, 403},
		"localhost":                      {"GET", "/api/home", "", key, []string{"Host", "localhost:" + f.host[strings.Index(f.host, ":")+1:]}, 403},
		"another site pairs":             {"POST", "/api/pair", pair, "", []string{"Origin", "https://evil.example"}, 400},
		"another site pairs, no origin":  {"POST", "/api/pair", pair, "", []string{"Sec-Fetch-Site", "cross-site"}, 400},
		"a page of the first door pairs": {"POST", "/api/pair", pair, "", []string{"Origin", "http://127.0.0.1:4649"}, 400},
		"another site writes":            {"PUT", "/api/settings", `{"mode":"dub"}`, key, []string{"Origin", "https://evil.example"}, 400},
		"null origin":                    {"PUT", "/api/settings", `{"mode":"dub"}`, key, []string{"Origin", "null"}, 400},
		"https self":                     {"PUT", "/api/settings", `{"mode":"dub"}`, key, []string{"Origin", "https://" + f.host}, 400},
		"another site reads":             {"GET", "/api/library", "", key, []string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "no-cors"}, 403},
		"another site reads, old":        {"GET", "/api/library", "", key, []string{"Origin", "https://evil.example"}, 403},
		"another site shows a file":      {"GET", "/assets/big-1234abcd.js", "", key, []string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "no-cors"}, 403},
		"a link from elsewhere":          {"GET", "/title/1", "", key, []string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate"}, 200},
		"nobody reads":                   {"GET", "/api/library", "", "", nil, 401},
		"nobody streams":                 {"GET", "/relay/x/0/file", "", "", nil, 401},
		"nobody saves":                   {"GET", "/api/file/1-1-sub?save", "", "", nil, 401},
		"nobody sees stills":             {"GET", "/stills/1-1.jpg", "", "", nil, 401},
		"nobody sees the page's files":   {"GET", "/assets/big-1234abcd.js", "", "", nil, 401},
		"nobody listens":                 {"GET", "/api/events", "", "", nil, 401},
		"nobody asks who is in":          {"GET", "/api/phones", "", "", nil, 401},
		"nobody turns it off":            {"PUT", "/api/phones", `{"on":false}`, "", nil, 401},
		"a guess":                        {"GET", "/api/library", "", strings.Repeat("A", 43), nil, 401},
		"the hash of the key":            {"GET", "/api/library", "", keptHash(t, f), nil, 401},
		"anybody's health":               {"GET", "/api/health", "", "", nil, 200},
		"by name":                        {"GET", "/pair", "", "", []string{"Host", "tea-kettle.local:" + f.host[strings.Index(f.host, ":")+1:]}, 200},
	} {
		resp, body := f.ask(t, c.method, c.path, c.body, c.key, c.head...)
		if resp.StatusCode != c.code || c.code >= 400 && len(resp.Cookies()) > 0 {
			t.Errorf("%s: %d, want %d: %.200s", what, resp.StatusCode, c.code, body)
		}
	}
	if n := len(f.Door.Phones().Phones); n != 1 {
		t.Errorf("%d phones are in", n)
	}
	if f.Store.Settings().Mode != model.Sub {
		t.Error("another site changed a setting")
	}
	// None of that has used up the code.
	if resp, body := f.ask(t, "POST", "/api/pair", pair, ""); resp.StatusCode != 200 {
		t.Errorf("%d %s", resp.StatusCode, body)
	}
}

func keptHash(t *testing.T, f *flat) string {
	data, err := os.ReadFile(filepath.Join(f.Store.Dir(), door.File))
	if err != nil {
		t.Fatal(err)
	}
	return regexp.MustCompile(`"token":"([0-9a-f]+)"`).FindStringSubmatch(string(data))[1]
}

// The page on /pair loads a picture from the other name of this computer, and that is all it may load.
func TestIconsAreForEverybody(t *testing.T) {
	f := newFlat(t)
	resp, _ := f.ask(t, "GET", "/icon-192.png?1", "", "", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "no-cors")
	if resp.StatusCode != 200 || resp.Header.Get("Cross-Origin-Resource-Policy") != "cross-origin" || resp.Header.Get("Content-Type") != "image/png" {
		t.Errorf("%d %v", resp.StatusCode, resp.Header)
	}
	key := f.let(t, iPhone)
	for _, path := range []string{"/icon-999.png", "/icon.png", "/icon-192.png/../api/boot", "/iconx.svg", "/pair", "/"} {
		if resp, body := f.ask(t, "GET", path, "", key); resp.Header.Get("Cross-Origin-Resource-Policy") != "same-origin" || strings.Contains(body, f.Store.Dir()) {
			t.Errorf("%s: %v", path, resp.Header)
		}
		if _, body := f.ask(t, "GET", path, "", ""); strings.Contains(body, `"settings"`) {
			t.Errorf("%s gives the page away", path)
		}
	}
	if r := f.do("GET", "/icon.svg", "", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "no-cors"); r.Code != 403 {
		t.Errorf("the first door has changed: %d", r.Code)
	}
}

// Everything a phone may use. What is not in here has to answer 403, so a new route is closed until somebody
// has thought about it.
var forAPhone = []string{
	"/", "GET /relay/", "GET /stills/{name}", "GET /api/health", "GET /api/boot", "GET /api/events",
	"GET /api/home", "GET /api/search", "GET /api/find", "GET /api/media/{id}", "GET /api/media/{id}/chain", "GET /api/week",
	"POST /api/play", "POST /api/prefetch", "GET /api/cues/{sid}", "GET /api/skips",
	"POST /api/progress", "POST /api/mark", "PUT /api/still/{id}/{ep}",
	"GET /api/library", "PUT /api/library/{id}", "DELETE /api/library/{id}", "POST /api/library/import",
	"GET /api/quotes", "GET /api/saved", "POST /api/saved", "DELETE /api/saved",
	"GET /api/downloads", "POST /api/downloads", "DELETE /api/downloads/{key...}", "POST /api/downloads/{key...}", "GET /api/downloads/space", "GET /api/file/{key}",
	"GET /api/settings", "PUT /api/settings", "GET /api/doctor",
}

func TestWhatAPhoneMayDo(t *testing.T) {
	f := newFlat(t)
	key := f.let(t, iPhone)
	for _, p := range forAPhone {
		if _, there := f.routed[p]; !there {
			t.Errorf("%s is no route", p)
		}
	}
	if len(f.routed) < 45 {
		t.Errorf("only %d routes", len(f.routed))
	}
	wild := regexp.MustCompile(`\{[^}]*\}`)
	for pattern := range f.routed {
		method, path, both := strings.Cut(pattern, " ")
		if !both {
			method, path = "GET", pattern
		}
		path = wild.ReplaceAllString(path, "1")
		if pattern == "GET /api/events" {
			continue // it doesn't end, and has a test of its own
		}
		if pattern == "/api/" {
			path = "/api/nothing"
		}
		resp, body := f.ask(t, method, path, "", key, "Origin", f.url)
		if closed := resp.StatusCode == 403; closed == slices.Contains(forAPhone, pattern) {
			t.Errorf("%s: %d %.200s", pattern, resp.StatusCode, body)
		}
	}
	// One route has several things to do.
	for action, code := range map[string]int{"retry": 404, "reveal": 403, "open": 403, "share": 403, "x": 403} {
		if resp, body := f.ask(t, "POST", "/api/downloads/1-1-sub/"+action, "", key); resp.StatusCode != code {
			t.Errorf("%s: %d %s", action, resp.StatusCode, body)
		}
	}
	for _, path := range []string{"/api/phones", "/api/phones/watching"} { // here they are open
		if r := f.do("GET", path, ""); r.Code != 200 {
			t.Errorf("%s: %d", path, r.Code)
		}
	}
}

// An app for a phone has nobody to let in.
func TestNoSecondDoor(t *testing.T) {
	w := newWorld(t)
	for _, path := range []string{"/api/phones", "/api/phones/watching"} {
		if r := w.do("GET", path, ""); r.Code != 404 {
			t.Errorf("%s: %d", path, r.Code)
		}
	}
}

// listen reads what a phone is told, until ctx ends.
func (f *flat) listen(t *testing.T, key string) (said chan string, gone chan bool) {
	t.Helper()
	r, _ := http.NewRequestWithContext(t.Context(), "GET", f.url+"/api/events", nil)
	r.AddCookie(&http.Cookie{Name: keyCookie, Value: key})
	resp, err := (&http.Transport{}).RoundTrip(r)
	if err != nil || resp.StatusCode != 200 {
		t.Fatal(resp, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	said, gone = make(chan string, 1000), make(chan bool)
	go func() {
		defer close(gone)
		lines := bufio.NewReader(resp.Body)
		for {
			line, err := lines.ReadString('\n')
			if err != nil {
				return
			}
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				said <- data
			}
		}
	}()
	return
}

// No answer and no event names a folder of this computer.
func TestNoPathGoesToAPhone(t *testing.T) {
	f := newFlat(t)
	key := f.let(t, iPhone)
	home, _ := host.Home()
	secrets := []string{f.Store.Dir(), f.dir, home, filepath.Dir(f.Store.Dir()), "queue.json", "brew install"}
	f.do("PUT", "/api/settings", `{"aniCliPath":`+string(must(json.Marshal(filepath.Join(home, "ani-cli"))))+`}`)
	clean := func(what, text string) {
		t.Helper()
		for _, s := range secrets {
			escaped := strings.Trim(string(must(json.Marshal(s))), `"`)
			if strings.Contains(text, s) || strings.Contains(text, escaped) {
				t.Errorf("%s has %q in it: %.400s", what, s, text)
			}
		}
	}
	said, _ := f.listen(t, key)
	f.ask(t, "POST", "/api/downloads", `{"id":1,"eps":["1","2"],"mode":"sub"}`, key)
	f.wait(t, "1-1-sub", "done")
	file := f.wait(t, "1-2-sub", "done").File
	f.DoctorEvent(f.Doctor.Last())
	f.libraryChanged()

	// One that has failed with the system's own words, and a file that can't be opened.
	failed := model.Download{Key: "1-3-sub", ID: 1, Ep: "3", State: "failed", Error: "open " + file + ": permission denied"}
	f.DownloadEvent(failed.Key, &failed)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}

	for pattern := range f.routed {
		method, path, both := strings.Cut(pattern, " ")
		if !both {
			method, path = "GET", pattern
		}
		if pattern == "GET /api/events" {
			continue
		}
		for _, v := range []string{"1", "1-1-sub", "1-2-sub"} {
			at := regexp.MustCompile(`\{[^}]*\}`).ReplaceAllString(path, v)
			for _, body := range []string{"", `{"id":1,"eps":["1"],"ep":"2","mode":"sub","quality":"720"}`} {
				if method == "DELETE" && body == "" {
					continue // the rest still needs it
				}
				_, text := f.ask(t, method, at, body, key)
				clean(method+" "+at, text)
			}
		}
	}
	for {
		select {
		case s := <-said:
			clean("an event", s)
			if strings.Contains(s, `"library"`) && strings.Contains(s, "phones") {
				t.Error(s)
			}
			continue
		case <-time.After(200 * time.Millisecond):
		}
		break
	}

	for _, err := range []error{errors.New("open " + file + ": x"), model.Err("unknown", "The file can't be deleted.", "remove "+file), model.Err("offline", "x "+file, "'"+file+"'"),
		model.Err("bad_request", `C:\Users\me\x`, `\\server\share`), model.Err("bad_request", "~/Movies is missing", "")} {
		e := forPhone(err)
		clean("an error", e.Message+e.Hint)
		if strings.ContainsAny(e.Message+e.Hint, `\~`) || e.Message == "" {
			t.Errorf("%v became %+v", err, e)
		}
	}
	if e := forPhone(model.Err("no_sources", "No server has this episode right now.", "Try again in a while, or switch between sub/dub. See https://x.example/a")); e.Message[0] != 'N' || e.Hint == "" {
		t.Errorf("%+v", e)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestEventsForPhones(t *testing.T) {
	f := newFlat(t)
	key := f.let(t, iPhone)
	here := f.events.join("")
	defer f.events.leave(here)
	hears := func(what string) {
		t.Helper()
		for end := time.After(3 * time.Second); ; {
			select {
			case s := <-here:
				if strings.Contains(string(s), what) {
					return
				}
			case <-end:
				t.Fatalf("nobody here was told %s", what)
			}
		}
	}
	if n := f.Viewers(); n != 1 {
		t.Errorf("%d viewers", n)
	}
	said, gone := f.listen(t, key)
	hears(`"here":true`)
	if n := f.Viewers(); n != 1 {
		t.Errorf("a phone holds Serifu open: %d", n)
	}
	f.events.send(externalEvent{Type: "external"}, nil)
	f.PhonesEvent("")
	f.libraryChanged()
	if s := <-said; s != `{"type":"library"}`+"\n" {
		t.Errorf("the phone heard %s", s)
	}
	id := f.Door.Phones().Phones[0].ID
	if v := get[model.Phones](t, f.do("DELETE", "/api/phones/"+id, "")); len(v.Phones) != 0 || !v.On {
		t.Errorf("%+v", v)
	}
	select {
	case <-gone:
	case <-time.After(3 * time.Second):
		t.Error("the stream of a removed phone goes on")
	}
	if resp, _ := f.ask(t, "GET", "/api/home", "", key); resp.StatusCode != 401 {
		t.Errorf("a removed phone still gets %d", resp.StatusCode)
	}
	if resp, _ := f.ask(t, "GET", "/?key="+key, "", ""); resp.Header.Get("Location") != "/pair" {
		t.Errorf("its icon leads to %q", resp.Header.Get("Location"))
	}
}

func TestSettingsOfAPhone(t *testing.T) {
	f := newFlat(t)
	f.do("PUT", "/api/settings", `{"player":"mpv","speed":1.5,"syncHistory":false,"keepAniCli":false,"prefetch":false,"subs":{"size":1.3}}`)
	a, b := f.let(t, iPhone), f.let(t, pixel)
	of := func(key string) model.Settings {
		_, body := f.ask(t, "GET", "/api/settings", "", key)
		var v model.Settings
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatal(body)
		}
		return v
	}
	if v := of(a); v.Player != "app" || v.Speed != 1.5 || v.Subs.Size != 1.3 || v.DownloadDir != "" || v.AniCliPath != "" || !v.SyncHistory || !v.Prefetch || !v.KeepAniCli {
		t.Errorf("at first: %+v", v)
	}
	before := f.Store.Settings()
	resp, body := f.ask(t, "PUT", "/api/settings", `{"theme":"light","quality":"480","speed":99,"nightAudio":true,"subs":{"lift":12,"color":"plaid"},
		"mode":"dub","autoSkip":{"op":true},"downloadQuality":"720",
		"player":"vlc","downloadDir":"/tmp/x","DownloadDir":"/tmp/x","aniCliPath":"/tmp/x","ANICLIPATH":"/tmp/x","prefetch":true,"syncHistory":true,"keepAniCli":true}`, a)
	var v model.Settings
	if json.Unmarshal([]byte(body), &v); resp.StatusCode != 200 || v != of(a) {
		t.Errorf("%d %s", resp.StatusCode, body)
	}
	if v.Theme != "light" || v.Quality != "480" || v.Speed != 3 || !v.NightAudio || v.Subs.Lift != 12 || v.Subs.Color != "yellow" || v.Subs.Size != 1.3 || v.Mode != "dub" || !v.AutoSkip.Op || v.Player != "app" {
		t.Errorf("%+v", v)
	}
	want := before
	want.Mode, want.AutoSkip.Op, want.DownloadQuality = "dub", true, "720"
	if got := f.Store.Settings(); got != want {
		t.Errorf("the computer has\n%+v, not\n%+v", got, want)
	}
	if v := of(b); v.Theme != before.Theme || v.Speed != 1.5 || v.Mode != "dub" {
		t.Errorf("another phone has %+v", v)
	}
	f.ask(t, "PUT", "/api/settings", `{"subs":{"size":0.8}}`, a)
	f.do("PUT", "/api/settings", `{"subs":{"font":"interface"},"speed":2}`)
	if v := of(a); v.Subs.Size != 0.8 || v.Subs.Lift != 12 || v.Subs.Font != "interface" || v.Speed != 3 {
		t.Errorf("%+v", v)
	}
	for _, bad := range []string{``, `[]`, `"x"`, `{"speed":"fast"}`, `{"mode":7}`} {
		if resp, body := f.ask(t, "PUT", "/api/settings", bad, a); resp.StatusCode != 400 {
			t.Errorf("%q: %d %s", bad, resp.StatusCode, body)
		}
	}
	if resp, body := f.ask(t, "GET", "/api/boot", "", a); resp.StatusCode != 200 || !strings.Contains(body, `"theme":"light"`) || !strings.Contains(body, `"ready":true`) || !strings.Contains(body, "5.2.4") {
		t.Errorf("%s", body)
	}
}

func TestSavingADownload(t *testing.T) {
	f := newFlat(t)
	key := f.let(t, iPhone)
	f.do("POST", "/api/downloads", `{"id":1,"eps":["2"],"mode":"sub"}`)
	f.wait(t, "1-2-sub", "done")
	resp, body := f.ask(t, "GET", "/api/file/1-2-sub?save", "", key)
	if d := resp.Header.Get("Content-Disposition"); body != video || d != `attachment; filename="Boat (-script) Song Episode 2.mp4"; filename*=UTF-8''Boat%20%28-script%29%20Song%20Episode%202.mp4` {
		t.Errorf("%s %s", d, body)
	}
	if resp, _ := f.ask(t, "GET", "/api/file/1-2-sub", "", key); resp.Header.Get("Content-Disposition") != "" {
		t.Error("it can't be played any more")
	}
	if v := get[map[string][]string](t, f.do("GET", "/api/phones/watching", "")); !slices.Equal(v["names"], []string{"iPhone"}) {
		t.Errorf("%v", v)
	}
	_, body = f.ask(t, "POST", "/api/play", `{"id":1,"ep":"2","mode":"sub"}`, key)
	if !strings.Contains(body, `"label":"Your computer"`) {
		t.Error(body)
	}
	for name, want := range map[string]string{
		"台詞 Episode 1.mp4": `attachment; filename="__ Episode 1.mp4"; filename*=UTF-8''%E5%8F%B0%E8%A9%9E%20Episode%201.mp4`,
		"a\"b\r\nc%d+e":    `attachment; filename="a_b__c_d+e"; filename*=UTF-8''a%22b%0D%0Ac%25d%2Be`,
	} {
		if got := attachment(name); got != want {
			t.Errorf("%s", got)
		}
	}
	film := downloads.Job{Download: model.Download{Title: model.Title{Main: "Road: What/If?"}, Ep: "1"}, Show: &model.Show{Card: model.Card{Format: "MOVIE"}}}
	if got := saveName(film, ".mp4"); got != "Road - What-If.mp4" {
		t.Error(got)
	}
}

func TestPackedForPhones(t *testing.T) {
	f := newFlat(t)
	key := f.let(t, iPhone)
	const path = "/assets/big-1234abcd.js"
	open := func(body string) string {
		z, err := gzip.NewReader(strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(z)
		return string(data)
	}
	_, plain := f.ask(t, "GET", path, "", key, "Accept-Encoding", "identity")
	var tag string
	for range 2 {
		resp, body := f.ask(t, "GET", path, "", key, "Accept-Encoding", "br, gzip")
		if tag = resp.Header.Get("ETag"); resp.Header.Get("Content-Encoding") != "gzip" || len(body) > len(plain)/5 || open(body) != plain || resp.ContentLength != int64(len(body)) || resp.Header.Get("Vary") == "" {
			t.Errorf("%v, %d bytes", resp.Header, len(body))
		}
	}
	if resp, body := f.ask(t, "GET", path, "", key, "Accept-Encoding", "gzip", "If-None-Match", tag); resp.StatusCode != 304 || body != "" {
		t.Errorf("%d", resp.StatusCode)
	}
	if resp, body := f.ask(t, "GET", "/", "", key, "Accept-Encoding", "gzip"); resp.Header.Get("Content-Encoding") != "gzip" || !strings.Contains(open(body), `"guest"`) {
		t.Errorf("%v", resp.Header)
	}
	if r := f.do("GET", path, "", "Accept-Encoding", "gzip"); r.Header().Get("Content-Encoding") != "" || r.Body.String() != plain {
		t.Errorf("this computer's own page: %v", r.Header())
	}
}

func TestNamesOfPhones(t *testing.T) {
	for agent, want := range map[string]string{
		iPhone: "iPhone",
		"Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X) AppleWebKit/605.1.15": "iPad",
		pixel: "Pixel 8",
		"Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36": "Android phone",
		"Mozilla/5.0 (Android 14; Mobile; rv:127.0) Gecko/127.0 Firefox/127.0":                                            "Android phone",
		"Mozilla/5.0 (Linux; U; Android 13; de-de; SM-S911B Build/TP1A) AppleWebKit/537.36":                               "SM-S911B",
		"Mozilla/5.0 (Linux; Android 13; SM-S911B; wv) AppleWebKit/537.36":                                                "SM-S911B",
		"Mozilla/5.0 (Linux; Android 13; " + strings.Repeat("x", 200) + ") AppleWebKit":                                   "Android phone",
		"Mozilla/5.0 (Linux; Android 13; a\x00\x1b[31mb) AppleWebKit":                                                     "a [31mb",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15":                                            "Mac",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36":                                                    "Windows PC",
		"Mozilla/5.0 (X11; Linux x86_64)":                                                                                 "Another device",
		"":                                                                                                                "Another device",
	} {
		if got := nameOf(agent); got != want {
			t.Errorf("%q for %s", got, agent)
		}
	}
}

func TestThePageSwitchesPhones(t *testing.T) {
	f := newFlat(t)
	key := f.let(t, iPhone)
	for _, bad := range []string{``, `{}`, `{"on":"yes"}`} {
		if r := f.do("PUT", "/api/phones", bad); r.Code != 400 {
			t.Errorf("%q: %d", bad, r.Code)
		}
	}
	if r := f.do("POST", "/api/phones/code", `{"way":"tailscale"}`); r.Code != 400 {
		t.Errorf("a way that isn't there: %d", r.Code)
	}
	if v := get[model.PhoneCode](t, f.do("POST", "/api/phones/code", "")); !strings.HasPrefix(v.URL, f.url+"/pair#") {
		t.Errorf("%+v", v)
	}
	if v := get[model.Phones](t, f.do("PUT", "/api/phones", `{"on":false}`)); v.On || len(v.Phones) != 1 {
		t.Errorf("%+v", v)
	}
	if resp, err := http.Get(f.url + "/api/health"); err == nil {
		resp.Body.Close()
		t.Error("still open")
	}
	get[model.Phones](t, f.do("PUT", "/api/phones", `{"on":true}`))
	if resp, _ := f.ask(t, "GET", "/api/settings", "", key); resp.StatusCode != 200 {
		t.Errorf("the phone has to come in anew: %d", resp.StatusCode)
	}
}

// The checks come before the server's own page is ever thought of, even without a listener in front.
func TestARequestThatNobodyVouchesFor(t *testing.T) {
	f := newFlat(t)
	r := httptest.NewRequest("GET", "/api/boot", nil)
	r.Host = f.host
	rec := httptest.NewRecorder()
	f.Guests().ServeHTTP(rec, r)
	if rec.Code != 403 {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

// Who has no token can't hold on to a connection, and who has one can.
func TestNobodyLingers(t *testing.T) {
	was := brief
	brief = 300 * time.Millisecond
	f := newFlat(t)
	token := f.let(t, iPhone)
	t.Cleanup(func() { brief = was })

	dial := func(ask string) net.Conn {
		c, err := net.Dial("tcp4", f.host)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		if _, err := io.WriteString(c, ask); err != nil {
			t.Fatal(err)
		}
		return c
	}
	for name, ask := range map[string]string{
		"a body that never comes":  "POST /api/pair HTTP/1.1\r\nHost: " + f.host + "\r\nContent-Type: application/json\r\nContent-Length: 4000\r\n\r\n",
		"one nobody asked for":     "GET /pair HTTP/1.1\r\nHost: " + f.host + "\r\nContent-Length: 4000\r\n\r\n",
		"one for a closed route":   "POST /api/boot HTTP/1.1\r\nHost: " + f.host + "\r\nContent-Length: 4000\r\n\r\n",
		"under another name":       "POST /api/pair HTTP/1.1\r\nHost: evil.example\r\nContent-Length: 4000\r\n\r\n",
		"from another site":        "POST /api/pair HTTP/1.1\r\nHost: " + f.host + "\r\nOrigin: http://evil.example\r\nContent-Length: 4000\r\n\r\n",
		"staying after the answer": "GET /pair HTTP/1.1\r\nHost: " + f.host + "\r\n\r\n",
		"asking what there is":     "OPTIONS * HTTP/1.1\r\nHost: " + f.host + "\r\n\r\n",
	} {
		c := dial(ask)
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if data, err := io.ReadAll(c); errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("%s: still connected, after %q", name, data)
		} else if name == "asking what there is" && strings.HasPrefix(string(data), "HTTP/1.1 200") {
			t.Errorf("%s: %q", name, data)
		}
	}

	// A film that takes long to send, on a connection that somebody else could have had first.
	const size = 16 << 20
	if err := os.MkdirAll(filepath.Join(f.Store.Dir(), "stills"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.Store.Dir(), "stills", "1-1.jpg"), make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	film := dial("GET /stills/1-1.jpg HTTP/1.1\r\nHost: " + f.host + "\r\nCookie: " + keyCookie + "=" + token + "\r\n\r\n")
	time.Sleep(3 * brief)
	_ = film.SetReadDeadline(time.Now().Add(20 * time.Second))
	if resp, err := http.ReadResponse(bufio.NewReader(film), nil); err != nil {
		t.Error(err)
	} else if n, err := io.Copy(io.Discard, resp.Body); n != size {
		t.Errorf("a film ended after %d bytes: %v", n, err)
	}

	c := dial("GET /api/events HTTP/1.1\r\nHost: " + f.host + "\r\nCookie: " + keyCookie + "=" + token + "\r\n\r\n")
	time.Sleep(3 * brief)
	f.events.send(map[string]string{"type": "tea"}, map[string]string{"type": "tea"})
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	got, buf := "", make([]byte, 4096)
	for !strings.Contains(got, "data:") {
		n, err := c.Read(buf)
		if got += string(buf[:n]); err != nil {
			t.Fatalf("a phone's events ended: %v, after %q", err, got)
		}
	}
}

// A phone can't leave pictures of what nobody watched.
func TestPhoneStills(t *testing.T) {
	f := newFlat(t)
	token := f.let(t, iPhone)
	jpeg := "\xff\xd8\xff\xe0 a kettle"
	if resp, _ := f.ask(t, "PUT", "/api/still/999999991/1", jpeg, token); resp.StatusCode != 404 {
		t.Errorf("of a show that isn't in the library: %d", resp.StatusCode)
	}
	if left, _ := filepath.Glob(filepath.Join(f.Store.Dir(), "stills", "*")); len(left) != 0 {
		t.Errorf("%v", left)
	}
	f.Store.Report(model.Show{Card: model.Card{ID: 1}}, model.ProgressReport{ID: 1, Ep: "1", Pos: 60, Dur: 1400}, nil)
	for ep, want := range map[string]int{"1": 204, "2": 404} {
		if resp, body := f.ask(t, "PUT", "/api/still/1/"+ep, jpeg, token); resp.StatusCode != want {
			t.Errorf("episode %s: %d %s", ep, resp.StatusCode, body)
		}
	}
}
