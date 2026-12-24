package downloads

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"serifu/internal/fsx"
	"serifu/internal/host"
	"serifu/internal/model"
)

var (
	errGone  = model.Err("not_found", "That download is already gone.", "")
	errMoved = model.Err("not_found", "The file has been moved or deleted.", "Download it again to get it back.")
	errAlien = model.Err("bad_request", "Serifu didn't put that file there, so it was left alone.", "Show it in its folder and delete it there.")
)

// inside opens dir and returns the way from there to file. Nothing reached through the root can leave
// the folder, by dots or by links, and no folder on the way is a link.
func inside(dir, file string) (root *os.Root, rel string, err error) {
	rel, err = filepath.Rel(dir, file)
	if err != nil || dir == "" || !filepath.IsAbs(dir) || !filepath.IsLocal(rel) || rel == "." {
		return nil, "", errAlien
	}
	if root, err = os.OpenRoot(dir); err != nil {
		return nil, "", err
	}
	for d := filepath.Dir(rel); d != "."; d = filepath.Dir(d) {
		i, err := root.Lstat(d)
		if err == nil && !i.IsDir() {
			err = errAlien
		}
		if err != nil {
			root.Close()
			return nil, "", err
		}
	}
	return root, rel, nil
}

// folder is where the download was put. Older ones don't say, but it was always two levels up.
func (j *Job) folder() string {
	if j.Dir == "" && j.File != "" {
		return filepath.Dir(filepath.Dir(j.File))
	}
	return j.Dir
}

// here says whether the finished file is still where it was put.
func (j *Job) here() bool {
	i, err := j.stat()
	return err == nil && i.Mode().IsRegular()
}

func (j *Job) stat() (fs.FileInfo, error) {
	if j.File == "" {
		return nil, fs.ErrNotExist
	}
	root, rel, err := inside(j.folder(), j.File)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Lstat(rel)
}

// open opens one of the download's own files for reading, and only a regular one.
func (j *Job) open(file string) (*os.File, fs.FileInfo, error) {
	if file == "" {
		return nil, nil, fs.ErrNotExist
	}
	root, rel, err := inside(j.folder(), file)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	if i, err := root.Lstat(rel); err != nil {
		return nil, nil, err
	} else if !i.Mode().IsRegular() {
		return nil, nil, errAlien
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, nil, err
	}
	i, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, i, nil
}

// OpenSubs opens the subtitle file that came with the download, if there is one.
func (j *Job) OpenSubs() (*os.File, error) {
	f, _, err := j.open(j.Subs)
	return f, err
}

// erase deletes the file for good, and the show's folder if nothing else is in it. fallback is the
// folder of a download that does not remember its own. A file that is already gone is no error.
func (j *Job) erase(fallback string) error {
	dir := j.Dir
	if dir == "" {
		dir = fallback
	}
	root, rel, err := inside(dir, j.File)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return refused(err)
	}
	defer root.Close()
	i, err := root.Lstat(rel)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return refused(err)
	case !i.Mode().IsRegular():
		return errAlien
	default:
		if err := root.Remove(rel); err != nil {
			return refused(err)
		}
	}
	if j.Subs != "" && filepath.Dir(j.Subs) == filepath.Dir(j.File) {
		beside := filepath.Join(filepath.Dir(rel), filepath.Base(j.Subs))
		if i, err := root.Lstat(beside); err == nil && i.Mode().IsRegular() {
			_ = root.Remove(beside)
		}
	}
	if show := filepath.Dir(rel); show != "." {
		_ = root.Remove(show) // refused by the system while anything is in it
	}
	return nil
}

// Erase deletes the files of every download in a list, by the rules of Remove, and the folders they were in
// when nothing else is there. today is the download folder of the settings. It goes on after a file that
// can't be deleted, and the error names what is left.
func Erase(list, today string) error {
	var jobs []*Job
	if err := fsx.ReadJSON(list, &jobs); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("no download was deleted, because the list of them can't be read: %w", err)
	}
	var left []error
	dirs := map[string]bool{today: true}
	for _, j := range jobs {
		if j == nil {
			continue
		}
		if j.Dir != "" {
			dirs[j.Dir] = true
		}
		if j.File == "" {
			continue
		}
		if err := j.erase(today); err != nil {
			left = append(left, fmt.Errorf("%s is left: %w", j.File, err))
		}
	}
	for d := range dirs {
		// One that was chosen, like the desktop, was there before us and stays.
		if i, err := os.Lstat(d); err == nil && i.IsDir() && filepath.IsAbs(d) && strings.EqualFold(filepath.Base(d), "Serifu") {
			_ = os.Remove(d) // refused by the system while anything is in it
		}
	}
	return errors.Join(left...)
}

func refused(err error) error {
	var e *model.Error
	if errors.As(err, &e) {
		return e
	}
	return model.Err("unknown", "The file can't be deleted.", err.Error())
}

// forget drops what is known about a file that is not there any more.
func (j *Job) forget() {
	j.File, j.Subs, j.Bytes, j.Dir, j.Film = "", "", 0, "", nil
}

// Finished returns a download that is done and whose file is there.
func (q *Queue) Finished(key string) (Job, bool) {
	q.mu.Lock()
	j := q.find(key)
	if j == nil || j.State != "done" {
		q.mu.Unlock()
		return Job{}, false
	}
	out := *j
	q.mu.Unlock()
	return out, out.here()
}

// OpenFile opens a finished video by its key.
func (q *Queue) OpenFile(key string) (*os.File, fs.FileInfo, error) {
	j, ok := q.Finished(key)
	if !ok {
		return nil, nil, errMoved
	}
	return j.open(j.File)
}

// Learn keeps what was found out about a file that nobody had looked at.
func (q *Queue) Learn(key, file string, f Film) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if j := q.find(key); j != nil && j.File == file {
		j.Film = &f
		q.save()
	}
}

// Eps lists the episodes of a title that are here in one language.
func (q *Queue) Eps(id int, mode model.Mode) []string {
	var out []string
	for _, j := range q.all() {
		if j.ID == id && j.Mode == mode && j.State == "done" && j.here() {
			out = append(out, j.Ep)
		}
	}
	return out
}

// Show is what a download remembers about its title. full is false for older ones, which only know
// its names and cover.
func (q *Queue) Show(id int) (show model.Show, full, ok bool) {
	jobs := q.all()
	slices.Reverse(jobs) // the latest knows best
	for _, j := range jobs {
		if j.ID != id {
			continue
		}
		if j.Show != nil {
			show = *j.Show
			show.Names = j.Names
			return show, true, true
		}
		if !ok {
			show = model.Show{Card: model.Card{ID: id, Title: j.Title, Cover: j.Cover, CoverSmall: j.Cover, Genres: []string{}}, Names: j.Names}
			ok = true
		}
	}
	return show, false, ok
}

// Space says how much room is left where downloads go, and how much the ones in the list take.
func (q *Queue) Space() (model.Space, error) {
	s := model.Space{Dir: q.dir()}
	for _, j := range q.all() {
		if i, err := j.stat(); err == nil && i.Mode().IsRegular() && j.State == "done" {
			s.Used += i.Size()
		}
	}
	// The folder is made by the first download, so before that the nearest one above it answers.
	for d := s.Dir; ; d = filepath.Dir(d) {
		free, err := host.Free(d)
		if err == nil {
			s.Free = free
			return s, nil
		}
		if d == filepath.Dir(d) {
			return s, err
		}
	}
}
