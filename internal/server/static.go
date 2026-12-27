package server

import (
	"bytes"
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
	"strings"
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
	before  []byte            // index.html up to the boot data
	after   []byte
	csp     string
	started time.Time
}

var (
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
	var ok bool
	if a.before, a.after, ok = bytes.Cut(index, []byte(bootMark)); !ok {
		a.before, a.after = index, nil
	}
	// The page has a small inline script that sets the theme before the first paint. It is allowed
	// by its hash, so any other inline script stays blocked.
	src := "'self'"
	for _, m := range inlineRe.FindAllSubmatch(index, -1) {
		sum := sha256.Sum256(m[1])
		src += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	a.csp = "default-src 'none'; script-src " + src + "; style-src 'self' 'unsafe-inline'; img-src 'self' https: data: blob:; " +
		"media-src 'self' blob:; connect-src 'self'; font-src 'self'; worker-src 'self' blob:; manifest-src 'self'; " +
		"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
	return a, nil
}

func (s *Server) boot() model.Boot {
	return model.Boot{Version: s.Version, App: s.App, Demo: s.Demo, Window: s.window(), Settings: s.Store.Settings(), Doctor: s.Doctor.Last(), Home: s.cachedHome()}
}

func (s *Server) getPage(w http.ResponseWriter, r *http.Request) error {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return model.Err("not_found", "There is nothing here.", "")
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name != "" && name != "index.html" {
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
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Content-Security-Policy", s.assets.csp)
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	s.loadHome()
	page := make([]byte, 0, len(s.assets.before)+len(s.assets.after)+64<<10)
	page = append(page, s.assets.before...)
	if s.assets.after != nil {
		// json.Marshal escapes <, >, & and U+2028/9, so the data cannot close the script element.
		boot, err := json.Marshal(s.boot())
		if err != nil {
			return err
		}
		page = append(page, `<script id="boot" type="application/json">`...)
		page = append(page, boot...)
		page = append(page, `</script>`...)
		page = append(page, s.assets.after...)
	}
	h.Set("Content-Length", fmt.Sprint(len(page)))
	w.Write(page)
	return nil
}

// serveFile sends a file as it is. It only goes from one program on this computer to another, so packing
// it would cost time and save none.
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
