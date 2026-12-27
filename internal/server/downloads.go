package server

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"serifu/internal/downloads"
	"serifu/internal/fsx"
	"serifu/internal/host"
	"serifu/internal/model"
	"serifu/internal/subs"
)

// localPatience is how long a downloaded episode waits for the details of its show, when nothing on
// this computer has them.
const localPatience = 1500 * time.Millisecond

func (s *Server) postDownloads(w http.ResponseWriter, r *http.Request) error {
	var q struct {
		ID      int        `json:"id"`
		Eps     []string   `json:"eps"`
		Mode    model.Mode `json:"mode"`
		Quality string     `json:"quality"`
	}
	if err := read(r, 256<<10, &q); err != nil {
		return err
	}
	if q.Mode == "" {
		q.Mode = s.settings(r).Mode
	}
	if q.Quality == "" || q.Quality == "auto" {
		q.Quality = s.settings(r).DownloadQuality
	}
	if !q.Mode.Valid() || !contains([]string{"best", "1080", "720", "480", "worst"}, q.Quality) || len(q.Eps) == 0 || len(q.Eps) > 2000 {
		return model.BadRequest("Choose which episodes to download.")
	}
	for _, ep := range q.Eps {
		if err := s.checkEp(q.ID, ep); err != nil {
			return err
		}
	}
	show, err := s.show(r.Context(), q.ID)
	if err != nil {
		return err
	}
	s.fetchInfo(q.ID) // so that the episodes have their names later, without a network
	names := show.AllNames()
	show.Names, show.Entry = nil, nil
	for _, ep := range q.Eps {
		s.Downloads.Add(downloads.Job{Names: names, Show: &show, Seconds: float64(show.Minutes) * 60, Download: model.Download{ID: q.ID, Title: show.Title, Cover: show.CoverSmall, Ep: ep, Mode: q.Mode, Quality: q.Quality}})
	}
	return replyCode(w, http.StatusAccepted, s.downloads(r))
}

func (s *Server) deleteDownload(w http.ResponseWriter, r *http.Request) error {
	if err := s.Downloads.Remove(r.PathValue("key"), r.URL.Query().Get("file") == "1"); err != nil {
		return err
	}
	return noContent(w)
}

func (s *Server) postDownloadAction(w http.ResponseWriter, r *http.Request) error {
	key := r.PathValue("key")
	i := strings.LastIndex(key, "/")
	if i < 0 {
		return model.Err("not_found", "There is nothing here.", "")
	}
	key, action := key[:i], key[i+1:]
	if guest(r) != nil && action != "retry" {
		return errClosed
	}
	var err error
	switch action {
	case "retry":
		err = s.Downloads.Retry(key)
	case "reveal":
		err = s.Downloads.Reveal(key)
	default:
		err = model.Err("not_found", "There is nothing here.", "")
	}
	if err != nil {
		return err
	}
	return noContent(w)
}

func (s *Server) getSpace(w http.ResponseWriter, r *http.Request) error {
	v, err := s.Downloads.Space()
	if err != nil {
		return err
	}
	if guest(r) != nil {
		v.Dir = ""
	}
	return reply(w, v)
}

// openFolder shows a folder in the system's file manager. Tests replace it.
var openFolder = host.Open

func (s *Server) postOpenFolder(w http.ResponseWriter, r *http.Request) error {
	dir := s.Store.Settings().DownloadDir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return model.Err("unknown", "The download folder can't be made.", err.Error())
	}
	if err := openFolder(dir); err != nil {
		return model.Err("unknown", "The download folder can't be opened.", err.Error())
	}
	return noContent(w)
}

// getFile serves a finished download. There is no way to name a file, only a download. With ?save the
// browser keeps it, under a name that says what it is.
func (s *Server) getFile(w http.ResponseWriter, r *http.Request) error {
	key := r.PathValue("key")
	f, i, err := s.Downloads.OpenFile(key)
	if errors.Is(err, fs.ErrNotExist) {
		return model.Err("not_found", "The file has been moved or deleted.", "")
	}
	if err != nil {
		return err
	}
	defer f.Close()
	h := w.Header()
	if strings.EqualFold(filepath.Ext(i.Name()), ".mp4") {
		h.Set("Content-Type", "video/mp4")
	}
	if r.URL.Query().Has("save") {
		if j, ok := s.Downloads.Finished(key); ok {
			h.Set("Content-Disposition", attachment(saveName(j, filepath.Ext(i.Name()))))
		}
	}
	w = s.toPhone(w, r)
	// The same address may hold another file tomorrow, and a copy in the browser's cache helps nobody.
	h.Set("Cache-Control", "no-store")
	h.Set("ETag", `"`+strconv.FormatInt(i.ModTime().UnixNano(), 36)+"-"+strconv.FormatInt(i.Size(), 36)+`"`)
	// A paused player keeps the connection open, which must not hold Serifu up when it closes.
	defer context.AfterFunc(r.Context(), func() { _ = http.NewResponseController(w).SetWriteDeadline(time.Now()) })()
	http.ServeContent(w, r, "", i.ModTime(), f)
	return nil
}

// saveName is what a copy of a download is called outside of its show's folder.
func saveName(j downloads.Job, ext string) string {
	name := j.Title.Main
	if j.Show == nil || j.Show.Format != "MOVIE" {
		name += " Episode " + j.Ep
	}
	return fsx.Shorten(fsx.SafeName(name)+ext, 200)
}

// attachment names a file in a header, once for every browser and once with all its letters (RFC 6266).
func attachment(name string) string {
	plain := strings.Map(func(c rune) rune {
		if c < ' ' || c > '~' || strings.ContainsRune(`"\%`, c) {
			return '_'
		}
		return c
	}, name)
	return `attachment; filename="` + plain + `"; filename*=UTF-8''` + strings.ReplaceAll(url.QueryEscape(name), "+", "%20")
}

// ---- playing them

func (s *Server) isHere(req model.PlayRequest) bool {
	_, ok := s.Downloads.Finished(downloads.Key(req.ID, req.Ep, req.Mode))
	return ok
}

func (s *Server) ffmpeg() string {
	if s.FFmpeg == nil {
		return ""
	}
	return s.FFmpeg()
}

// local returns an episode that is on this computer in the language asked for, or nil.
func (s *Server) local(req model.PlayRequest) *played {
	j, ok := s.Downloads.Finished(downloads.Key(req.ID, req.Ep, req.Mode))
	if !ok {
		return nil
	}
	if j.Film == nil { // from before Serifu looked, or ffmpeg wasn't there then
		if f, ok := downloads.Look(s.base, s.ffmpeg(), j.File); ok {
			s.Downloads.Learn(j.Key, j.File, f)
			j.Film = &f
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.played[req]; old != nil && old.file != nil && old.file.File == j.File && old.file.At == j.At {
		old.at = time.Now()
		return old
	}
	p := &played{sid: rand.Text(), req: req, file: &j, at: time.Now()}
	s.keep(req, p)
	go s.cueTrack(p) // for an outside player too, so that Home knows the last line
	return p
}

// showFor is show, but a downloaded episode plays whether or not anybody answers.
func (s *Server) showFor(ctx context.Context, p *played) (model.Show, error) {
	if p.file == nil {
		return s.show(ctx, p.req.ID)
	}
	ctx, cancel := context.WithTimeout(ctx, localPatience)
	defer cancel()
	return s.show(ctx, p.req.ID)
}

func (p *played) servers() []model.Server {
	if p.file == nil {
		return p.sess.Servers()
	}
	v := model.Server{Name: "file", Label: host.Computer(), Kind: "mp4", Local: true, OK: true, Ms: new(int64), Qualities: []int{}, Src: "/api/file/" + p.file.Key}
	if f := p.file.Film; f != nil && f.Height > 0 {
		v.Qualities = append(v.Qualities, f.Height)
	}
	return []model.Server{v}
}

// best is what another player should open.
func (p *played) best(quality string) (model.Link, bool) {
	if p.file == nil {
		return p.sess.Best(quality)
	}
	return model.Link{URL: p.file.File}, true
}

// order lists the episodes there are to go to, before and after this one.
func (s *Server) order(p *played, eps []model.Episode) []string {
	var out []string
	if p.file == nil {
		out = p.res.Eps
	} else if h := s.Store.Has(p.req.ID); h != nil && p.req.Mode == model.Dub {
		out = slices.Clone(h.Dub) // fewer than have aired
	}
	if len(out) == 0 {
		for _, e := range eps {
			if e.Aired {
				out = append(out, e.N)
			}
		}
	}
	if p.file != nil { // the others that are here can be played whatever else is known
		out = append(out, s.Downloads.Eps(p.req.ID, p.req.Mode)...)
		slices.SortFunc(out, cmpEp)
		out = slices.Compact(out)
	}
	return out
}

func (s *Server) hasCues(p *played) bool {
	if p.file == nil {
		return len(p.sess.Subs()) > 0 || p.res.Track != nil
	}
	if j := p.file; j.Subs != "" || j.Film != nil && j.Film.Text && s.ffmpeg() != "" {
		return true
	}
	_, ok := s.Subs.Track(subs.Key{ID: p.req.ID, Ep: p.req.Ep}, p.req.Mode)
	return ok
}

// fileTrack returns the subtitles of a download. Ones kept from streaming are as good or better: the
// file has lost where on the picture they belong.
func (s *Server) fileTrack(j *downloads.Job) *model.CueTrack {
	k := subs.Key{ID: j.ID, Ep: j.Ep}
	if t, ok := s.Subs.Track(k, j.Mode); ok {
		return &t
	}
	var data []byte
	f, err := j.OpenSubs()
	if err == nil {
		data, err = io.ReadAll(io.LimitReader(f, maxSubFile))
		f.Close()
	} else if j.Film != nil && j.Film.Text {
		data, err = downloads.Text(s.base, s.ffmpeg(), j.File)
	}
	if err != nil {
		return nil
	}
	t, err := subs.Parse(data)
	if err != nil || len(t.Cues)+len(t.Signs) == 0 {
		return nil
	}
	length := 0.0
	if j.Film != nil {
		length = j.Film.Seconds
	}
	s.Subs.Save(k, j.Mode, t, length)
	if length > 0 {
		go s.markSkips(j.ID, j.Ep, length)
	}
	return &t
}

// readDownload makes the ribbon, the script and line search know an episode that has just arrived.
func (s *Server) readDownload(key string) {
	if j, ok := s.Downloads.Finished(key); ok && s.fileTrack(&j) != nil {
		s.libraryChanged()
	}
}
