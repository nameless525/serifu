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
	s := &Server{Options: o, hosts: map[string]bool{}, events: newHub(), mux: http.NewServeMux(), base: context.Background(),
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

func (s *Server) routes() {
	h := func(pattern string, f handler) {
		s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := f(w, r); err != nil {
				if r.Context().Err() == nil {
					fail(w, err)
				}
			}
		})
	}
	h("GET /api/health", func(w http.ResponseWriter, r *http.Request) error {
		return reply(w, map[string]string{"app": "serifu", "version": s.Version})
	})
	h("GET /api/boot", func(w http.ResponseWriter, r *http.Request) error { return reply(w, s.boot()) })
	h("GET /api/home", s.getHome)
	h("GET /api/search", s.getSearch)
	h("GET /api/find", s.getFind)
	h("GET /api/media/{id}", s.getMedia)
	h("GET /api/media/{id}/chain", s.getChain)
	h("GET /api/week", s.getWeek)
	h("POST /api/play", s.postPlay)
	h("POST /api/prefetch", s.postPrefetch)
	h("GET /api/cues/{sid}", s.getCues)
	h("GET /api/skips", s.getSkips)
	h("POST /api/progress", s.postProgress)
	h("POST /api/mark", s.postMark)
	h("PUT /api/still/{id}/{ep}", s.putStill)
	h("GET /stills/{name}", s.getStill)
	h("GET /api/library", s.getLibrary)
	h("PUT /api/library/{id}", s.putLibrary)
	h("DELETE /api/library/{id}", s.deleteLibrary)
	h("POST /api/library/import", s.postImport)
	h("GET /api/quotes", s.getQuotes)
	h("GET /api/saved", func(w http.ResponseWriter, r *http.Request) error { return reply(w, s.Store.Saved()) })
	h("POST /api/saved", s.postSaved)
	h("DELETE /api/saved", s.deleteSaved)
	h("GET /api/downloads", func(w http.ResponseWriter, r *http.Request) error { return reply(w, s.Downloads.List()) })
	h("POST /api/downloads", s.postDownloads)
	h("DELETE /api/downloads/{key...}", s.deleteDownload)
	h("POST /api/downloads/{key...}", s.postDownloadAction)
	h("GET /api/downloads/space", s.getSpace)
	h("POST /api/downloads-folder/open", s.postOpenFolder)
	h("GET /api/file/{key}", s.getFile)
	h("POST /api/external", s.postExternal)
	h("GET /api/settings", func(w http.ResponseWriter, r *http.Request) error { return reply(w, s.Store.Settings()) })
	h("PUT /api/settings", s.putSettings)
	h("GET /api/doctor", func(w http.ResponseWriter, r *http.Request) error { return reply(w, s.Doctor.Check(r.Context())) })
	h("POST /api/ani-cli/install", s.postInstall)
	h("GET /api/events", s.getEvents)
	if s.Window {
		h("POST /api/pictures", s.postPicture)
		h("POST /api/folder", s.postFolder)
	}
	h("/api/", func(w http.ResponseWriter, r *http.Request) error {
		return model.Err("not_found", "There is nothing here.", "")
	})
	h("GET /relay/", s.Relay.Serve)
	h("/", s.getPage)
}

// ServeHTTP admits only this computer's own page. Checking Host defeats DNS rebinding; checking
// Origin and Sec-Fetch-Site keeps other sites from sending commands.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	if !s.hosts[r.Host] {
		http.Error(w, "Serifu answers only on this computer.", http.StatusForbidden)
		return
	}
	if s.Key != "" && !s.admit(w, r) {
		return
	}
	site := r.Header.Get("Sec-Fetch-Site")
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		// A link from elsewhere may open the page, but nothing else.
		away := site == "cross-site" || site == "same-site"
		if away && (r.Header.Get("Sec-Fetch-Mode") != "navigate" || !isPage(r.URL.Path)) || !s.ownOrigin(r.Header.Get("Origin")) {
			http.Error(w, "Refused.", http.StatusForbidden)
			return
		}
	} else if !s.ownOrigin(r.Header.Get("Origin")) || site != "" && site != "same-origin" {
		fail(w, &model.Error{Code: "bad_request", Message: "That request came from another site."})
		return
	}
	defer func() {
		if e := recover(); e != nil {
			if e == http.ErrAbortHandler {
				panic(e)
			}
			slog.Error("handler failed", "path", r.URL.Path, "err", e)
			fail(w, errors.New("internal error"))
		}
	}()
	s.mux.ServeHTTP(w, r)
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
		q.Del("key")
		http.SetCookie(w, &http.Cookie{Name: keyCookie, Value: s.Key, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		to := url.URL{Path: "/" + strings.TrimLeft(r.URL.Path, "/"), RawQuery: q.Encode()}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, to.String(), http.StatusSeeOther)
		return false
	}
	if known || strings.HasPrefix(r.URL.Path, "/relay/") {
		return true
	}
	http.Error(w, "Serifu answers only to its own app.", http.StatusForbidden)
	return false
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
