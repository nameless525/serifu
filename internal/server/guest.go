package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"serifu/internal/door"
	"serifu/internal/model"
	"serifu/internal/store"
)

// What a phone gets that came through the second door. docs/SPEC.md, section 18.

const (
	pairPath     = "/pair"
	manifestPath = "/manifest.webmanifest"
	keyFor       = 400 * 24 * time.Hour // browsers keep no cookie for longer
)

// brief is how long all may take that somebody without a token asks and is told.
var brief = 20 * time.Second

// guest is the phone that a request comes from, nil for this computer's own page.
func guest(r *http.Request) *door.Guest { return door.From(r.Context()) }

// Guests answers what comes through the second door. The listener has already hung up on whoever is far
// away. What gets past here goes on with the phone it comes from in its context, and each route decides by
// that: see routes.
func (s *Server) Guests() http.Handler { return http.HandlerFunc(s.serveGuest) }

func (s *Server) serveGuest(w http.ResponseWriter, r *http.Request) {
	defer rescue(w, r)
	if door.Far(r) {
		panic(http.ErrAbortHandler) // hangs up
	}
	// Until it is known who this is, nobody gets to hold on to a connection: not by sending slowly, not by
	// never reading the answer.
	conn, until := http.NewResponseController(w), time.Now().Add(brief)
	_, _ = conn.SetReadDeadline(until), conn.SetWriteDeadline(until)
	w.Header().Set("Connection", "close")
	icon := s.isIcon(r)
	secure(w)
	if icon { // the page on /pair tries whether the .local address answers by loading one from there
		w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	}
	if !s.Door.Named(r) {
		http.Error(w, "Serifu doesn't answer to this name.", http.StatusForbidden)
		return
	}
	if !icon && !s.sameSite(w, r, door.SameOrigin(r)) {
		return
	}

	// Without a token there is only this. It doesn't go through the mux, where a request without a phone is
	// taken for one from this computer.
	var open handler
	q := r.URL.Query()
	switch at := r.Method + " " + r.URL.Path; {
	case icon, at == "GET "+manifestPath && !q.Has("key"): // which says no more than the icon does
		open = func(w http.ResponseWriter, r *http.Request) error { return s.serveFile(w, r, r.URL.Path[1:]) }
	case at == "GET /api/health":
		open = s.getHealth
	case at == "GET "+pairPath, at == "HEAD "+pairPath:
		open = s.getPairPage
	case at == "POST /api/pair":
		open = s.postPair
	}
	if open != nil {
		if err := open(w, r); err != nil {
			fail(w, forPhone(err))
		}
		return
	}

	key := ""
	if c, err := r.Cookie(keyCookie); err == nil {
		key = c.Value
	}
	g := s.Door.Know(key)
	// Manifests are fetched without cookies, so the key is in the address, and stays there.
	if r.URL.Path == manifestPath {
		g = s.Door.Know(q.Get("key"))
	} else if r.Method == http.MethodGet && isPage(r.URL.Path) && q.Has("key") {
		if named := s.Door.Know(q.Get("key")); named != nil {
			g = named
		}
		if g != nil {
			setKey(w, r, g.Token)
			leaveOut(w, r, q, "key")
			return
		}
	}
	if g == nil {
		if _, file := s.assets.files[strings.TrimPrefix(path.Clean(r.URL.Path), "/")]; isPage(r.URL.Path) && !file && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, pairPath, http.StatusSeeOther)
			return
		}
		replyCode(w, http.StatusUnauthorized, map[string]any{"error": model.Err("bad_request", "This phone isn't let in.", "Make a code on your computer, in Settings under Your phone.")})
		return
	}
	// Video and events take as long as they take.
	_, _ = conn.SetReadDeadline(time.Time{}), conn.SetWriteDeadline(time.Time{})
	w.Header().Del("Connection")
	r, done := g.Hold(r)
	defer done()
	s.mux.ServeHTTP(w, r)
}

var iconRe = regexp.MustCompile(`^/icon(-\d+)?\.(png|svg)$`)

func (s *Server) isIcon(r *http.Request) bool {
	return iconRe.MatchString(r.URL.Path) && s.assets.files[r.URL.Path[1:]] != "" && (r.Method == http.MethodGet || r.Method == http.MethodHead)
}

// setKey gives a phone its token, in a cookie that no script can read and no other site can send.
func setKey(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{Name: keyCookie, Value: token, Path: "/", MaxAge: int(keyFor / time.Second),
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: door.Secure(r)})
}

// errClosed is the answer to a phone at every route that doesn't say it is for phones.
var errClosed = model.Err("bad_request", "Only the Serifu on your computer can do that.", "")

// pathRe finds what looks like the path of a file: "/Users/…", "~/…", "C:\…", "\\server\…".
var pathRe = regexp.MustCompile("(^|[\\s\"'`(\\[<=:,;])(~?/[^\\s/]|[A-Za-z]:[\\\\/][^/]|\\\\\\\\\\S)")

// forPhone is an error without what only means something on this computer.
func forPhone(err error) *model.Error {
	e := *model.AsError(err)
	if !errors.As(err, new(*model.Error)) || pathRe.MatchString(e.Message) {
		e.Message = "Something went wrong on your computer."
	}
	if e.Code == "unknown" || pathRe.MatchString(e.Hint) { // then it is what some program or the system said
		e.Hint = ""
	}
	return &e
}

func doctorForPhone(d model.Doctor) model.Doctor {
	tools := make([]model.Tool, len(d.Tools))
	for i, t := range d.Tools {
		tools[i] = model.Tool{ID: t.ID, Name: t.Name, Found: t.Found, Version: t.Version, Need: t.Need, Why: t.Why, Bundled: t.Bundled}
	}
	d.Tools = tools
	return d
}

func downloadForPhone(d model.Download) model.Download {
	d.File = ""
	if pathRe.MatchString(d.Error) {
		d.Error = "The download failed. Your computer says why."
	}
	return d
}

// downloads lists them for whoever asks.
func (s *Server) downloads(r *http.Request) []model.Download {
	list := s.Downloads.List()
	if guest(r) != nil {
		for i := range list {
			list[i] = downloadForPhone(list[i])
		}
	}
	return list
}

func (s *Server) doctor(r *http.Request) model.Doctor {
	if guest(r) != nil { // looking again starts programs
		return doctorForPhone(s.Doctor.Last())
	}
	return s.Doctor.Check(r.Context())
}

// ---- settings

// own are the settings that every phone has for itself. What is nil is as on the computer.
type own struct {
	Theme      *string  `json:"theme,omitempty"`
	Quality    *string  `json:"quality,omitempty"`
	Speed      *float64 `json:"speed,omitempty"`
	NightAudio *bool    `json:"nightAudio,omitempty"`
	Subs       *struct {
		Shown *bool    `json:"shown,omitempty"`
		Size  *float64 `json:"size,omitempty"`
		Color *string  `json:"color,omitempty"`
		Font  *string  `json:"font,omitempty"`
		Lift  *float64 `json:"lift,omitempty"`
		Delay *float64 `json:"delay,omitempty"`
		Signs *bool    `json:"signs,omitempty"`
	} `json:"subs,omitempty"`
}

// shared are the ones that a phone may change for everybody.
var shared = []string{"mode", "titleLang", "autoNext", "autoSkip", "hideSpoilers", "episodeLabels", "downloadQuality"}

// settings are the ones of whoever asks. A phone doesn't see what is none of its business.
func (s *Server) settings(r *http.Request) model.Settings {
	v := s.Store.Settings()
	g := guest(r)
	if g == nil {
		return v
	}
	return seenBy(v, s.Door.Own(g.ID))
}

func seenBy(v model.Settings, own json.RawMessage) model.Settings {
	d := store.Defaults()
	if len(own) > 0 {
		_ = json.Unmarshal(own, &v) // written by change, below
	}
	v = store.Clean(v)
	v.Player, v.Prefetch, v.KeepAniCli, v.SyncHistory = "app", d.Prefetch, d.KeepAniCli, d.SyncHistory
	v.DownloadDir, v.AniCliPath = "", ""
	return v
}

var errSettings = model.BadRequest("That is not a valid settings change.")

// putGuestSettings keeps what is the phone's own, and passes on what is shared. The rest is left out.
func (s *Server) putGuestSettings(g *door.Guest, body []byte) error {
	var all map[string]json.RawMessage
	if json.Unmarshal(body, &all) != nil {
		return errSettings
	}
	common := map[string]json.RawMessage{}
	for _, k := range shared {
		if v, ok := all[k]; ok {
			common[k] = v
		}
	}
	mine := map[string]json.RawMessage{}
	for _, k := range []string{"theme", "quality", "speed", "nightAudio", "subs"} {
		if v, ok := all[k]; ok {
			mine[k] = v
		}
	}
	change := func(old json.RawMessage) (json.RawMessage, error) {
		var o own
		if len(old) > 0 {
			_ = json.Unmarshal(old, &o)
		}
		patch, err := json.Marshal(mine)
		if err != nil || json.Unmarshal(patch, &o) != nil {
			return nil, errSettings
		}
		o.clean(s.Store.Settings())
		return json.Marshal(o)
	}
	if len(mine) > 0 {
		if err := s.Door.SetOwn(g.ID, change); err != nil {
			return err
		}
	}
	if len(common) > 0 {
		patch, err := json.Marshal(common)
		if err != nil {
			return errSettings
		}
		if _, err = s.Store.Patch(patch); err != nil {
			return err
		}
	}
	return nil
}

// clean puts what is set back in range, as the store does with its own.
func (o *own) clean(v model.Settings) {
	data, err := json.Marshal(o)
	if err != nil || json.Unmarshal(data, &v) != nil {
		*o = own{}
		return
	}
	v = store.Clean(v)
	put(o.Theme, v.Theme)
	put(o.Quality, v.Quality)
	put(o.Speed, v.Speed)
	if o.Subs != nil {
		put(o.Subs.Size, v.Subs.Size)
		put(o.Subs.Color, v.Subs.Color)
		put(o.Subs.Font, v.Subs.Font)
		put(o.Subs.Lift, v.Subs.Lift)
		put(o.Subs.Delay, v.Subs.Delay)
	}
}

func put[T any](to *T, v T) {
	if to != nil {
		*to = v
	}
}

// ---- pages

// getManifest puts the key into the address that the icon on the Home Screen opens: an iPhone gives that
// page a cookie jar of its own, which is empty.
func (s *Server) getManifest(w http.ResponseWriter, r *http.Request, g *door.Guest) error {
	data, err := s.assets.read(strings.TrimPrefix(manifestPath, "/"))
	if err != nil {
		return err
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	if m["id"] == nil { // or the browser takes the address for it, and that changes with the key
		m["id"] = "/"
	}
	m["start_url"] = "/?" + url.Values{"key": {g.Token}}.Encode()
	return reply(w, m)
}

// getPairPage is all that a phone sees which isn't in yet.
func (s *Server) getPairPage(w http.ResponseWriter, r *http.Request) error {
	if s.assets.pair == nil {
		return model.Err("not_found", "The page for phones has not been built yet.", "")
	}
	page, err := s.assets.pair.with(map[string]string{"computer": s.Door.Computer(), "local": s.Door.Local(r)})
	if err != nil {
		return err
	}
	s.assets.pair.head(w)
	w.Header().Set("Cache-Control", "no-store")
	sendPacked(w, r, page)
	return nil
}

var manifestLink = []byte(`href="` + manifestPath + `"`)

// withKey makes the page ask for a manifest of its own. Only on Apple's devices, where the icon needs it.
// Elsewhere it has the browser's cookies, and Chrome on Android sends that address to Google, which makes an
// app of it. An iPad says it is a Mac, and Chrome on Android may say it is a computer.
func withKey(page []byte, r *http.Request, g *door.Guest) []byte {
	ua := r.UserAgent()
	if !strings.Contains(ua, "iPhone") && !strings.Contains(ua, "iPad") && (!strings.Contains(ua, "Macintosh") || strings.Contains(ua, "Chrome/")) {
		return page
	}
	return bytes.Replace(page, manifestLink, []byte(`href="`+manifestPath+`?`+url.Values{"key": {g.Token}}.Encode()+`"`), 1)
}
