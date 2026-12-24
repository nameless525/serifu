// Package data is what Serifu brings along besides its program: the page, and the catalogue of titles.
//
// Both are in the program itself, so that it is one file. Only the package for the Mac is built with
// the tag "apart". There the program is two in one, for Apple silicon and for Intel, and both read the
// same two files from Resources.
package data

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"serifu/internal/find"
	"serifu/web"
)

// The files beside the program, as `pack page` and the Makefile put them there.
const (
	PageFile   = "page.zip"
	TitlesFile = "titles.txt"
)

// What Describe says about them, linked in when the package is made. A file that lost a piece, or that
// belongs to another version, is noticed by it.
var page, titles string

// Describe is a file's size and sum.
func Describe(data []byte) string {
	sum := sha256.Sum256(data)
	return strconv.Itoa(len(data)) + "-" + hex.EncodeToString(sum[:])
}

// Page is the built front end. When it can't be read, every Open fails and says why in words for people.
func Page() fs.FS {
	if f := web.Files(); f != nil {
		return f
	}
	return pageIn(resources())
}

func pageIn(dir string) fs.FS {
	b, err := read(dir, PageFile, page)
	if err != nil {
		return broken{err}
	}
	// The catalogue is wanted later. That it is there at all is said now, while someone is looking.
	size, _, _ := strings.Cut(titles, "-")
	if i, err := os.Stat(filepath.Join(dir, TitlesFile)); err != nil || strconv.FormatInt(i.Size(), 10) != size {
		return broken{&Damaged{TitlesFile, err}}
	}
	// Held in memory, so that a page that is open goes on working when the app is replaced by a newer one.
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return broken{&Damaged{PageFile, err}}
	}
	return z
}

// Titles is the catalogue, for find.Open.
func Titles() ([]byte, error) {
	if find.Titles != nil {
		return find.Titles, nil
	}
	return read(resources(), TitlesFile, titles)
}

func read(dir, name, want string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || Describe(b) != want {
		return nil, &Damaged{name, err}
	}
	return b, nil
}

// resources is Serifu.app/Contents/Resources, for the program in Contents/Helpers.
func resources() string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(self); err == nil {
		self = real
	}
	return filepath.Join(filepath.Dir(self), "..", "Resources")
}

// Damaged says that a file which belongs to Serifu isn't there, or isn't the right one.
type Damaged struct {
	Name string
	Err  error // nil when it is there, but another one
}

func (d *Damaged) Error() string {
	what := "is damaged"
	if d.Err != nil {
		what = "is missing or can't be read"
	}
	return "A part of Serifu " + what + " (" + d.Name + "). Get Serifu again and put it in the place of this one. Your library stays as it is."
}

func (d *Damaged) Unwrap() error { return d.Err }

type broken struct{ err error }

func (b broken) Open(string) (fs.File, error) { return nil, b.err }
