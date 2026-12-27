package server

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"serifu/internal/fsx"
	"serifu/internal/host"
	"serifu/internal/model"
)

// What the app does by itself on a Mac and on Windows, the server does for a page in a browser's window.

func (s *Server) window() *model.Window {
	if !s.Window {
		return nil
	}
	return &model.Window{Folder: s.ChooseFolder != nil}
}

const maxPicture = 64 << 20

// postPicture keeps a PNG in the pictures folder, under a name that nothing has yet.
func (s *Server) postPicture(w http.ResponseWriter, r *http.Request) error {
	data, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, maxPicture))
	if err != nil || !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return model.BadRequest("That isn't a picture.")
	}
	dir := os.Getenv("SERIFU_PICTURES")
	if dir == "" {
		if dir, err = host.PicturesDir(); err != nil {
			return err
		}
		if !host.OnPhone() { // there it is ours alone
			dir = filepath.Join(dir, "Serifu")
		}
	}
	unsaved := func(err error) error { return model.Err("unknown", "The picture couldn't be saved.", err.Error()) }
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return unsaved(err)
	}
	stem := fsx.SafeName(strings.TrimSuffix(r.URL.Query().Get("name"), ".png"))
	for n := 1; ; n++ {
		name := stem
		if n > 1 {
			name += " " + strconv.Itoa(n)
		}
		f, err := os.OpenFile(filepath.Join(dir, name+".png"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, fs.ErrExist) && n < 10_000 {
			continue
		}
		if err != nil {
			return unsaved(err)
		}
		_, err = f.Write(data)
		if err = errors.Join(err, f.Close()); err != nil {
			_ = os.Remove(f.Name())
			return unsaved(err)
		}
		return reply(w, map[string]string{"file": f.Name()})
	}
}

var choosing sync.Mutex // one question at a time

// postFolder asks for a folder. The answer is "" when nobody chose one.
func (s *Server) postFolder(w http.ResponseWriter, r *http.Request) error {
	var q struct {
		Dir string `json:"dir"`
	}
	if err := read(r, 64<<10, &q); err != nil {
		return err
	}
	if s.ChooseFolder == nil {
		return model.Err("not_found", "There is nothing here to choose a folder with.", "Type where it is.")
	}
	if !choosing.TryLock() {
		return model.BadRequest("That question is already open.")
	}
	defer choosing.Unlock()
	dir, err := s.ChooseFolder(r.Context(), q.Dir)
	if err != nil {
		return err
	}
	return reply(w, map[string]string{"dir": dir})
}
