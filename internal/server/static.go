package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"serifu/internal/data"
	"serifu/internal/host"
	"serifu/internal/model"
)

const bootMark = `<script id="boot" type="application/json">null</script>`

const unbuilt = `<!doctype html><title>Serifu</title><p>The page has not been built yet. Run <code>make</code>.</p>` + bootMark

// assets is the built front end. Files stay where they are; only index.html is held.
type assets struct {
	fs      fs.FS
	files   map[string]string // path → ETag
	index   *page
	pair    *page // what a phone sees before it is let in, nil when there is none
	started time.Time
	packed  sync.Map // path → the file as gzip. Only phones get those
}

// page is one that the server puts data into.
type page struct {
	before []byte // up to the boot data
	after  []byte // nil when there is no place for it
	csp    string
}

func newPage(html []byte, csp string) *page {
	p := &page{csp: csp}
	var ok bool
	if p.before, p.after, ok = bytes.Cut(html, []byte(bootMark)); !ok {
		p.before, p.after = html, nil
	}
	return p
}

func (p *page) with(boot any) ([]byte, error) {
	out := make([]byte, 0, len(p.before)+len(p.after)+64<<10)
	out = append(out, p.before...)
	if p.after != nil {
		// json.Marshal escapes <, >, & and U+2028/9, so the data cannot close the script element.
		data, err := json.Marshal(boot)
		if err != nil {
			return nil, err
		}
		out = append(out, `<script id="boot" type="application/json">`...)
		out = append(out, data...)
		out = append(out, `</script>`...)
		out = append(out, p.after...)
	}
	return out, nil
}

func (p *page) head(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", p.csp)
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
}

// hashes allow what matches, and nothing else that is inline.
func hashes(re *regexp.Regexp, html []byte) (src string) {
	for _, m := range re.FindAllSubmatch(html, -1) {
		sum := sha256.Sum256(m[1])
		src += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	return
}

var (
	pairScriptRe = regexp.MustCompile(`(?s)<script(?: type="module")?>(.*?)</script>`)
	pairStyleRe  = regexp.MustCompile(`(?s)<style>(.*?)</style>`)

	inlineRe = regexp.MustCompile(`(?s)<script>(.*?)</script>`)
	hashedRe = regexp.MustCompile(`[-.][A-Za-z0-9_-]{8,}\.[a-z0-9]+$`)
)

func loadAssets(f fs.FS) (*assets, error) {
	a := &assets{fs: f, files: map[string]string{}, started: time.Now()}
	err := fs.WalkDir(f, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			return err
		}
		file, err := f.Open(p)
		if err != nil {
			return err
		}
		defer file.Close()
		h := sha256.New()
		if _, err := io.Copy(h, file); err != nil {
			return err
		}
		a.files[p] = `"` + base64.RawURLEncoding.EncodeToString(h.Sum(nil)[:12]) + `"`
		return nil
	})
	if err != nil {
		return nil, err
	}
	index, err := fs.ReadFile(f, "index.html")
	if errors.Is(err, fs.ErrNotExist) { // `go build` must work before the front end ever has
		index, err = []byte(unbuilt), nil
	}
	if err != nil {
		return nil, err
	}
	// The page has a small inline script that sets the theme before the first paint. It is allowed
	// by its hash, so any other inline script stays blocked.
	src := "'self'" + hashes(inlineRe, index)
	a.index = newPage(index, "default-src 'none'; script-src "+src+"; style-src 'self' 'unsafe-inline'; img-src 'self' https: data: blob:; "+
		"media-src 'self' blob:; connect-src 'self'; font-src 'self'; worker-src 'self' blob:; manifest-src 'self'; "+
		"base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	if pair, err := fs.ReadFile(f, "pair.html"); err == nil {
		// Its pictures may come over http because it tries another address of this computer with one.
		a.pair = newPage(pair, "default-src 'none'; script-src 'self'"+hashes(pairScriptRe, pair)+"; style-src 'self'"+hashes(pairStyleRe, pair)+
			"; img-src 'self' http:; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return a, nil
}

func (a *assets) read(name string) ([]byte, error) { return fs.ReadFile(a.fs, name) }

func (s *Server) boot(r *http.Request) model.Boot {
	b := model.Boot{Version: s.Version, App: s.App, Demo: s.Demo, Window: s.window(), Settings: s.settings(r), Doctor: s.Doctor.Last(), Home: s.cachedHome()}
	if g := guest(r); g != nil {
		b.Window, b.Doctor, b.Guest = nil, doctorForPhone(b.Doctor), &model.Guest{Computer: s.Door.Computer(), Name: g.Name}
	}
	return b
}

func (s *Server) getPage(w http.ResponseWriter, r *http.Request) error {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return model.Err("not_found", "There is nothing here.", "")
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	g := guest(r)
	if name != "" && name != "index.html" {
		if g != nil && "/"+name == manifestPath {
			return s.getManifest(w, r, g)
		}
		if _, ok := s.assets.files[name]; ok {
			return s.serveFile(w, r, name)
		}
		if strings.HasPrefix(name, "assets/") || strings.HasPrefix(name, "stills/") {
			return model.Err("not_found", "No such file.", "")
		}
	}
	if name == "titles.txt" { // whoever gets Serifu may have the catalogue too, as its licence says
		return s.serveTitles(w, r)
	}
	if name == "licences.txt" && s.App != "" { // on a computer it is a file next to the program
		return s.serveLicences(w, r)
	}
	s.assets.index.head(w)
	h := w.Header()
	h.Set("Cache-Control", "no-cache")
	s.loadHome()
	page, err := s.assets.index.with(s.boot(r))
	if err != nil {
		return err
	}
	if g != nil {
		setKey(w, r, g.Token) // for another 400 days
		h.Set("Cache-Control", "no-store")
		sendPacked(w, r, withKey(page, r, g))
		return nil
	}
	h.Set("Content-Length", fmt.Sprint(len(page)))
	w.Write(page)
	return nil
}

func takesGzip(r *http.Request) bool {
	for _, v := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		if name, q, _ := strings.Cut(strings.TrimSpace(v), ";"); name == "gzip" && strings.Trim(q, " ") != "q=0" {
			return true
		}
	}
	return false
}

func pack(data []byte, level int) []byte {
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, level) // only fails for a level that doesn't exist
	z.Write(data)
	z.Close()
	return b.Bytes()
}

// sendPacked sends a page to a phone, which may be far away.
func sendPacked(w http.ResponseWriter, r *http.Request, data []byte) {
	h := w.Header()
	h.Set("Vary", "Accept-Encoding")
	if takesGzip(r) {
		data = pack(data, gzip.BestSpeed)
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}

// serveFile sends a file as it is when it only goes from one program on this computer to another: packing
// it would cost time and save none. Phones get it packed, which is done once.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, name string) error {
	h := w.Header()
	kind := mime.TypeByExtension(path.Ext(name))
	switch path.Ext(name) {
	case ".js", ".mjs":
		kind = "text/javascript; charset=utf-8"
	case ".webmanifest":
		kind = "application/manifest+json"
	case ".woff2":
		kind = "font/woff2"
	case "":
		kind = "application/octet-stream"
	}
	h.Set("Content-Type", kind)
	switch {
	case strings.HasPrefix(name, "assets/") || hashedRe.MatchString(name):
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	case strings.HasPrefix(name, "fonts/"):
		h.Set("Cache-Control", "public, max-age=604800")
	default:
		h.Set("Cache-Control", "no-cache")
	}
	h.Set("ETag", s.assets.files[name])
	body, err := fs.ReadFile(s.assets.fs, name)
	if err != nil {
		return err
	}
	if guest(r) != nil && contains([]string{".js", ".css", ".svg", ".html"}, path.Ext(name)) {
		h.Set("Vary", "Accept-Encoding")
		if takesGzip(r) && r.Header.Get("Range") == "" {
			small, ok := s.assets.packed.Load(name)
			if !ok {
				small, _ = s.assets.packed.LoadOrStore(name, pack(body, gzip.BestCompression))
			}
			body = small.([]byte)
			h.Set("Content-Encoding", "gzip")
			h.Set("Content-Length", strconv.Itoa(len(body)))
			h.Set("ETag", strings.TrimSuffix(s.assets.files[name], `"`)+`-gz"`)
		}
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(body))
	return nil
}

func (s *Server) serveLicences(w http.ResponseWriter, r *http.Request) error {
	for _, dir := range host.ToolDirs() {
		if text, err := os.ReadFile(filepath.Join(dir, "licences.txt")); err == nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			http.ServeContent(w, r, "licences.txt", time.Time{}, bytes.NewReader(text))
			return nil
		}
	}
	return model.Err("not_found", "The licences are missing.", "")
}

func (s *Server) serveTitles(w http.ResponseWriter, r *http.Request) error {
	list, err := data.Titles()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "titles.txt", time.Time{}, bytes.NewReader(list))
	return nil
}
