package anicli

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"serifu/internal/fsx"
)

const (
	keepPages  = 7 * 24 * time.Hour
	keepAiring = 3 * time.Hour // the episode list of a show that is not over
	maxKept    = 400           // files, some 30 KB each
	distrust   = 24 * time.Hour
)

// page is one answer from ani-cli's source.
type page struct {
	key  string // the command line that asked for it
	body []byte
	old  bool // from an earlier search, so it may no longer hold
}

// shelf keeps the search and the episode list that led to a show, so that its next episode takes
// one request instead of three. Whatever is wrong with a file, it is as if it were not there.
type shelf struct{ dir string }

func (s shelf) path(id, n int) string {
	return filepath.Join(s.dir, strconv.Itoa(id)+"-"+strconv.Itoa(n)+".gz")
}

// save keeps page n of a show. A gzip header has room for the rest: when, the command line, and
// which episodes were listed.
func (s shelf) save(id, n int, p page, eps []string) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	z.ModTime, z.Name, z.Comment = time.Now(), p.key, strings.Join(eps, " ")
	z.Write(p.body)
	if z.Close() == nil && fsx.WriteAtomic(s.path(id, n), b.Bytes(), 0o600) == nil {
		s.prune()
	}
}

func (s shelf) load(id, n int) (p page, at time.Time, eps []string) {
	f, err := os.Open(s.path(id, n))
	if err != nil {
		return
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return
	}
	body, err := io.ReadAll(io.LimitReader(z, maxPage+1))
	if err != nil || len(body) > maxPage || strings.Trim(z.Name, "0123456789abcdef") != "" {
		return
	}
	return page{z.Name, body, true}, z.ModTime, strings.Fields(z.Comment)
}

// prune drops the oldest files beyond a fixed number.
func (s shelf) prune() {
	files, _ := filepath.Glob(filepath.Join(s.dir, "*.gz"))
	if len(files) <= maxKept {
		return
	}
	age := map[string]int64{}
	for _, f := range files {
		if i, err := os.Stat(f); err == nil {
			age[f] = i.ModTime().UnixNano()
		}
	}
	slices.SortFunc(files, func(a, b string) int { return cmp.Compare(age[a], age[b]) })
	for _, f := range files[:len(files)-maxKept*9/10] {
		_ = os.Remove(f)
	}
}

// pages is what may be used again to find an episode. When the episode is not in the list we have,
// that is nothing: the show may have moved, so the search starts over.
func (s shelf) pages(q Query) []page {
	list, listAt, eps := s.load(q.ID, 2)
	if !slices.Contains(eps, q.Ep) {
		return nil
	}
	young := func(at time.Time, limit time.Duration) bool { a := time.Since(at); return a >= 0 && a < limit }
	limit := keepAiring
	if q.Over {
		limit = keepPages
	}
	var out []page
	if search, at, _ := s.load(q.ID, 1); search.key != "" && young(at, keepPages) {
		out = append(out, search)
	}
	if list.key != "" && young(listAt, limit) {
		out = append(out, list)
	}
	return out
}

// keep puts away what led a run to the right show.
func (s shelf) keep(id int, o *outcome) {
	for n, p := range o.pages {
		if p.key != "" {
			s.save(id, n+1, p, o.eps)
		}
	}
}

func (s shelf) forget(id int) {
	_ = os.Remove(s.path(id, 1))
	_ = os.Remove(s.path(id, 2))
}

// ---- when being quick does not work out

func (s shelf) plainFile() string { return filepath.Join(s.dir, "plain") }
func (s shelf) shellFile() string { return filepath.Join(s.dir, "shell") }

// distrust turns quick runs off for a day, for this very script.
func (s shelf) distrust(script string) { note(s.plainFile(), script) }

// trust remembers that our own shell has found an episode with this very script. What it doesn't find after
// that isn't there.
func (s shelf) trust(script string)       { note(s.shellFile(), script) }
func (s shelf) trusts(script string) bool { return noted(s.shellFile(), script) }

func note(file, script string) {
	if text, err := os.ReadFile(script); err == nil {
		_ = fsx.WriteAtomic(file, []byte(sum("", []string{string(text)})), 0o600)
	}
}

func noted(file, script string) bool {
	which, _ := os.ReadFile(file)
	text, err := os.ReadFile(script)
	return err == nil && string(which) == sum("", []string{string(text)})
}

func (s shelf) distrusts(script string) bool {
	i, err := os.Stat(s.plainFile())
	if err != nil || time.Since(i.ModTime()) > distrust {
		return false
	}
	return noted(s.plainFile(), script)
}
