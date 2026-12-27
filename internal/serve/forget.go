package serve

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"serifu/internal/anicli"
	"serifu/internal/door"
	"serifu/internal/downloads"
	"serifu/internal/host"
	"serifu/internal/meta"
	"serifu/internal/store"
)

// written is everything that Serifu puts into the library folder, as patterns. A folder comes after what is
// in it, and only goes when that was all.
var written = []string{
	"library.json", "settings.json", "saved.json", "picks.json", downloads.List, door.File, "*.json.bad", "window.json", "serifu.log",
	"cues/*/*.json", "cues/*", "cues",
	"meta/*.json", "meta/" + meta.CardsFile, "meta",
	"stills/*-*.jpg", "stills",
	anicli.Pages + "/*.gz", anicli.Pages + "/plain", anicli.Pages + "/shell", anicli.Pages,
	"bin/ani-cli", "bin/checked", "bin",
}

// parts are what a crash in the middle of writing leaves behind.
const parts = ".tmp-*"

// whole are folders that go with all that is in them: the browser's, and copies of our own program. The
// first is only taken for the browser's when it looks like one.
var (
	whole       = []string{"window", anicli.StandIns}
	browserMark = []string{"EBWebView", "Default", "Local State", "First Run"}
)

// Forget deletes the downloads, the library or both, for good: only what Serifu has written, and folders
// only when nothing else is in them. "" is the usual library. The error says what is left.
func Forget(state string, everything, downloaded bool) error {
	dir := state
	if dir == "" {
		var err error
		if dir, err = host.LibraryDir(); err != nil {
			return err
		}
	}
	// Every copy of Serifu makes this file first, so without it this is not a library.
	lock, err := os.OpenFile(filepath.Join(dir, lockFile), os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	l := &library{lock}
	defer l.release()
	got, err := host.Lock(lock)
	if err != nil { // nobody can say whether another copy has it, and this can't be undone
		return fmt.Errorf("nothing was deleted, because the library can't be locked: %w", err)
	}
	if !got {
		return errBusy
	}

	var left []error
	if downloaded { // first, because the list of them is in the library
		left = append(left, downloads.Erase(filepath.Join(dir, downloads.List), store.ReadSettings(dir).DownloadDir))
	}
	if everything {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return errors.Join(append(left, err)...)
		}
		defer root.Close()
		for _, p := range written {
			left = append(left, sweep(root, p))
		}
		for _, name := range whole {
			left = append(left, wipe(root, name))
		}
		// While we still have it, so that nobody loses theirs. Windows only lets it go afterwards.
		err = sweep(root, lockFile)
		l.release()
		if err != nil {
			err = sweep(root, lockFile)
		}
		left = append(left, err)
		root.Close()
		if i, err := os.Lstat(dir); err == nil && i.IsDir() {
			_ = os.Remove(dir) // refused by the system while anything is in it
		}
	}
	return errors.Join(left...)
}

// sweep deletes what matches the pattern, without going through a link anywhere.
func sweep(root *os.Root, pattern string) error {
	var left []error
	dirs := []string{"."}
	names := strings.Split(pattern, "/")
	for n, name := range names {
		var next []string
		for _, d := range dirs {
			list, err := entries(root, d)
			if err != nil {
				left = append(left, fmt.Errorf("%s is left: %w", d, err))
			}
			for _, e := range list {
				at := path.Join(d, e.Name())
				ok, _ := path.Match(name, e.Name())
				last := n == len(names)-1
				switch {
				case last && ok && e.Type().IsRegular() && !isFolder(pattern), last && e.Type().IsRegular() && isPart(e.Name()):
					if err := root.Remove(at); err != nil {
						left = append(left, fmt.Errorf("%s is left: %w", at, err))
					}
				case last && ok && e.IsDir() && isFolder(pattern):
					_ = root.Remove(at) // refused while anything is in it
				case !last && ok && e.IsDir():
					next = append(next, at)
				}
			}
		}
		dirs = next
	}
	return errors.Join(left...)
}

func isPart(name string) bool { ok, _ := path.Match(parts, name); return ok }

// isFolder says whether a pattern stands for folders: others go on from it.
func isFolder(pattern string) bool {
	for _, p := range written {
		if strings.HasPrefix(p, pattern+"/") {
			return true
		}
	}
	return false
}

func entries(root *os.Root, dir string) ([]fs.DirEntry, error) {
	f, err := root.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
}

// wipe deletes a folder of ours with everything in it.
func wipe(root *os.Root, name string) error {
	i, err := root.Lstat(name)
	if err != nil || !i.IsDir() {
		return nil
	}
	if name == whole[0] {
		known := false
		for _, m := range browserMark {
			_, err := root.Lstat(path.Join(name, m))
			known = known || err == nil
		}
		if !known {
			_ = root.Remove(name)
			return nil
		}
	}
	if err := root.RemoveAll(name); err != nil {
		return fmt.Errorf("%s is left: %w", name, err)
	}
	return nil
}
