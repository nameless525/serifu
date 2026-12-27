// Package server is the HTTP face of Serifu: the API, the relay, and the page itself.
package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"serifu/internal/anicli"
	"serifu/internal/door"
	"serifu/internal/downloads"
	"serifu/internal/meta"
	"serifu/internal/model"
	"serifu/internal/relay"
	"serifu/internal/store"
	"serifu/internal/subs"
)

// Finder turns an episode into links. ani-cli does it, or the demo does.
type Finder interface {
	Find(ctx context.Context, q anicli.Query) (*anicli.Result, error)
}

// Doctor knows which tools are here.
type Doctor interface {
	Last() model.Doctor
	Check(ctx context.Context) model.Doctor
	Install(ctx context.Context) error
}

// Players opens an episode in a program outside the browser.
type Players interface {
	Play(p External) error
}

// External is one episode handed to another player.
type External struct {
	Player string
	Link   model.Link
	Title  string
	Pos    float64
	// Report is called as playback moves. state is "playing", "paused" or "closed".
	Report func(state string, pos, dur float64)
}

type Options struct {
	Version string
	Demo    bool
	Port    int
	// Window says that the page is in a window of ours that can't save pictures or choose folders.
	Window bool
	// ChooseFolder asks for a folder. nil where there is nothing to ask with.
	ChooseFolder func(ctx context.Context, dir string) (string, error)
	// App is "android" or "ios" when the page is in the app for that.
	App string
	// Key has to come with every request, "" for none. On a phone any app can reach our port, so ours
	// opens the page with ?key=, and from then on a cookie has it.
	Key string
	// Door lets phones in. nil in the apps for phones, which are the only ones to use their Serifu.
	Door *door.Door
	// ExtraPorts are other local ports the page may be served from, for a Vite proxy.
	ExtraPorts []int

	Store     *store.Store
	Meta      *meta.Client
	Relay     *relay.Relay
	Subs      *subs.Library
	Finder    Finder
	Doctor    Doctor
	Downloads *downloads.Queue
	Players   Players
	Assets    fs.FS
	// Titles is the catalogue that search knows. nil leaves it with the shows met so far.
	Titles func() ([]byte, error)
	// FFmpeg finds the program that reads subtitles out of downloads. "" when it is missing.
	FFmpeg func() string
	// Skips answers before AniSkip is asked. Only the demo sets it.
	Skips func(id int, ep string) ([]model.Skip, bool)
}

type Server struct {
	Options
	hosts  map[string]bool
	events *hub
	assets *assets
	mux    *http.ServeMux
	routed map[string]access // every pattern in mux

	telling sync.Mutex // while the pages hear about phones

	mu      sync.Mutex
	flights map[model.PlayRequest]*flight
	played  map[model.PlayRequest]*played

	base    context.Context // ends when Serifu closes, and every search with it
	running sync.WaitGroup
	closed  bool // under mu: nothing is looked for any more

	seek     seeker
	homeSoon *time.Timer
	loading  sync.Mutex // one background home load at a time
}

func New(o Options) (*Server, error) {
	s := &Server{Options: o, hosts: map[string]bool{}, events: newHub(), mux: http.NewServeMux(), routed: map[string]access{}, base: context.Background(),
		flights: map[model.PlayRequest]*flight{}, played: map[model.PlayRequest]*played{}}
	for _, p := range append([]int{o.Port}, o.ExtraPorts...) {
		s.hosts["127.0.0.1:"+strconv.Itoa(p)] = true
		s.hosts["localhost:"+strconv.Itoa(p)] = true
	}
	a, err := loadAssets(o.Assets)
	if err != nil {
		return nil, err
	}
	s.assets = a
	o.Meta.Fresh = func(key string) {
		if key == "home" || key == meta.WeekKey(monday(time.Now())) {
			s.homeChanged()
		}
	}
	s.seek.ready = make(chan struct{})
	o.Meta.Met, o.Meta.Lost, o.Meta.MetEpisodes = s.meet, s.lost, s.meetEpisodes
	s.routes()
	return s, nil
}

type handler func(w http.ResponseWriter, r *http.Request) error

// access says who a route is for.
type access int

const (
	forComputer access = iota // only this computer's own page
	forPhones                 // the phones that were let in, too
)

func (s *Server) handle(pattern string, who access, f handler) {
	s.routed[pattern] = who
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		phone := guest(r) != nil
		err := error(errClosed)
		if !phone || who == forPhones {
			err = f(w, r)
		}
		switch {
		case err == nil || r.Context().Err() != nil:
		case phone && err == errClosed:
			replyCode(w, http.StatusForbidden, map[string]any{"error": errClosed})
		case phone:
			fail(w, forPhone(err))
		default:
			fail(w, err)
		}
	})
}

// routes registers everything there is. h is for this computer only. What a phone may do as well has to say
// so with both, and must not open, start, install, choose or show anything here, nor name a path.
func (s *Server) routes() {
	h := func(pattern string, f handler) { s.handle(pattern, forComputer, f) }
	both := func(pattern string, f handler) { s.handle(pattern, forPhones, f) }
	both("GET /api/health", s.getHealth)
	both("GET /api/boot", func(w http.ResponseWriter, r *http.Request) error { return reply(w, s.boot(r)) })
	both("GET /api/home", s.getHome)
	both("GET /api/search", s.getSearch)
	both("GET /api/find", s.getFind)
	both("GET /api/media/{id}", s.getMedia)
	both("GET /api/media/{id}/chain", s.getChain)
	both("GET /api/week", s.getWeek)
	both("POST /api/play", s.postPlay)
	both("POST /api/prefetch", s.postPrefetch)
	both("GET /api/cues/{sid}", s.getCues)
	both("GET /api/skips", s.getSkips)
	both("POST /api/progress", s.postProgress)
	both("POST /api/mark", s.postMark)
	both("PUT /api/still/{id}/{ep}", s.putStill)
	both("GET /stills/{name}", s.getStill)
	both("GET /api/library", s.getLibrary)
	both("PUT /api/library/{id}", s.putLibrary)
	both("DELETE /api/library/{id}", s.deleteLibrary)
	both("POST /api/library/import", s.postImport)
	both("GET /api/quotes", s.getQuotes)
	both("GET /api/saved", func(w http.ResponseWriter, r *http.Request) error { return reply(w, s.Store.Saved()) })
	both("POST /api/saved", s.postSaved)
	both("DELETE /api/saved", s.deleteSaved)
	both("GET /api/downloads", func(w http.ResponseWriter, r *http.Request) error { return reply(w, s.downloads(r)) })
	both("POST /api/downloads", s.postDownloads)
	both("DELETE /api/downloads/{key...}", s.deleteDownload)
	both("POST /api/downloads/{key...}", s.postDownloadAction)
	both("GET /api/downloads/space", s.getSpace)
	h("POST /api/downloads-folder/open", s.postOpenFolder)
	both("GET /api/file/{key}", s.getFile)
	h("POST /api/external", s.postExternal)
	both("GET /api/settings", func(w http.ResponseWriter, r *http.Request) error { return reply(w, s.settings(r)) })
	both("PUT /api/settings", s.putSettings)
	both("GET /api/doctor", func(w http.ResponseWriter, r *http.Request) error { return reply(w, s.doctor(r)) })
	h("POST /api/ani-cli/install", s.postInstall)
	both("GET /api/events", s.getEvents)
	if s.Window {
		h("POST /api/pictures", s.postPicture)
		h("POST /api/folder", s.postFolder)
	}
	if s.Door != nil {
		h("GET /api/phones", s.getPhones)
		h("PUT /api/phones", s.putPhones)
		h("POST /api/phones/code", s.postPhonesCode)
		h("DELETE /api/phones/{id}", s.deletePhone)
		h("GET /api/phones/watching", s.getWatching)
	}
	h("/api/", func(w http.ResponseWriter, r *http.Request) error {
		return model.Err("not_found", "There is nothing here.", "")
	})
	both("GET /relay/", func(w http.ResponseWriter, r *http.Request) error { return s.Relay.Serve(s.toPhone(w, r), r) })
	both("/", s.getPage)
}

// ServeHTTP admits only this computer's own page. Checking Host defeats DNS rebinding; checking
// Origin and Sec-Fetch-Site keeps other sites from sending commands.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	secure(w)
	if !s.hosts[r.Host] {
		http.Error(w, "Serifu answers only on this computer.", http.StatusForbidden)
		return
	}
	if s.Key != "" && !s.admit(w, r) {
		return
	}
	if !s.sameSite(w, r, s.ownOrigin(r.Header.Get("Origin"))) {
		return
	}
	defer rescue(w, r)
	s.mux.ServeHTTP(w, r)
}

func secure(w http.ResponseWriter) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
}

// sameSite refuses what another site has caused. own says whether the Origin is ours, or missing.
func (s *Server) sameSite(w http.ResponseWriter, r *http.Request, own bool) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		// A link from elsewhere may open the page, but nothing else.
		away := site == "cross-site" || site == "same-site"
		if away && (r.Header.Get("Sec-Fetch-Mode") != "navigate" || !isPage(r.URL.Path)) || !own {
			http.Error(w, "Refused.", http.StatusForbidden)
			return false
		}
	} else if !own || site != "" && site != "same-origin" {
		fail(w, &model.Error{Code: "bad_request", Message: "That request came from another site."})
		return false
	}
	return true
}

// rescue has to be deferred itself.
func rescue(w http.ResponseWriter, r *http.Request) {
	if e := recover(); e != nil {
		if e == http.ErrAbortHandler {
			panic(e)
		}
		slog.Error("handler failed", "path", r.URL.Path, "err", e)
		fail(w, errors.New("internal error"))
	}
}

func (s *Server) getHealth(w http.ResponseWriter, r *http.Request) error {
	return reply(w, map[string]string{"app": "serifu", "version": s.Version})
}

const keyCookie = "serifu"

// admit lets in who has the key. The relay's addresses can't be guessed either, and what plays them may
// not bring cookies along.
func (s *Server) admit(w http.ResponseWriter, r *http.Request) bool {
	right := func(key string) bool { return subtle.ConstantTimeCompare([]byte(key), []byte(s.Key)) == 1 }
	c, err := r.Cookie(keyCookie)
	known := err == nil && right(c.Value)
	// The key leaves the address in any case: the app reads there where the page is.
	if q := r.URL.Query(); r.Method == http.MethodGet && isPage(r.URL.Path) && q.Has("key") && (known || right(q.Get("key"))) {
		http.SetCookie(w, &http.Cookie{Name: keyCookie, Value: s.Key, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		leaveOut(w, r, q, "key")
		return false
	}
	if known || strings.HasPrefix(r.URL.Path, "/relay/") {
		return true
	}
	http.Error(w, "Serifu answers only to its own app.", http.StatusForbidden)
	return false
}

// leaveOut goes on to the same address without one part of its query.
func leaveOut(w http.ResponseWriter, r *http.Request, q url.Values, name string) {
	q.Del(name)
	to := url.URL{Path: "/" + strings.TrimLeft(r.URL.Path, "/"), RawQuery: q.Encode()}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, to.String(), http.StatusSeeOther)
}

// isPage says whether a path is one of the page's own, and not data.
func isPage(path string) bool {
	return !slices.ContainsFunc([]string{"/api/", "/relay/", "/stills/"}, func(p string) bool { return strings.HasPrefix(path, p) })
}

func (s *Server) ownOrigin(o string) bool {
	if o == "" { // not a browser, or a same-origin request that needs no Origin
		return true
	}
	u, err := url.Parse(o)
	return err == nil && u.Scheme == "http" && s.hosts[u.Host]
}

// ---- small helpers

func reply(w http.ResponseWriter, v any) error { return replyCode(w, http.StatusOK, v) }

func replyCode(w http.ResponseWriter, code int, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(code)
	w.Write(data)
	return nil
}

func fail(w http.ResponseWriter, err error) {
	e := model.AsError(err)
	replyCode(w, e.Status(), map[string]any{"error": e})
}

func read(r *http.Request, limit int64, v any) error {
	data, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, limit))
	if err != nil {
		return model.BadRequest("That request is too large.")
	}
	if json.Unmarshal(data, v) != nil {
		return model.BadRequest("That request isn't valid.")
	}
	return nil
}

func pathID(r *http.Request) (int, error) { return parseID(r.PathValue("id")) }

func parseID(s string) (int, error) {
	id, err := strconv.Atoi(s)
	if err != nil || id <= 0 {
		return 0, model.BadRequest("That isn't a title number.")
	}
	return id, nil
}

func (s *Server) checkEp(id int, ep string) error {
	if id <= 0 || !model.ValidEp(ep) {
		return model.BadRequest("That isn't an episode.")
	}
	return nil
}

func cards(st *store.Store, shows []model.Show) []model.Card {
	out := make([]model.Card, len(shows))
	for i, x := range shows {
		out[i] = st.Decorate(x.Card)
	}
	return out
}

// Start runs the background work: warming caches, watching ani-cli's history, prefetching. Call it
// before serving.
func (s *Server) Start(ctx context.Context) {
	s.base = ctx
	s.loadHome()
	go func() {
		s.Meta.Prune(45 * 24 * time.Hour)
		s.refreshLibrary(ctx)
		s.warm(ctx)
		if s.Store.Settings().Prefetch && s.Doctor.Last().Ready {
			s.prefetchResumes(ctx)
		}
	}()
	go s.watchHistory(ctx)
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				s.refreshLibrary(ctx)
			case <-ctx.Done():
				return
			}
		}
	}()
}

// Wait returns once every search has stopped, so that no ani-cli outlives Serifu.
func (s *Server) Wait() {
	s.mu.Lock()
	s.closed = true // launch starts no more, now that somebody waits for the last
	s.mu.Unlock()
	s.running.Wait()
}

func contains[T comparable](l []T, v T) bool { return slices.Contains(l, v) }
