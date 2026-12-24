package data

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBesideTheProgram(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, n := range []string{"index.html", "assets/a.js"} {
		w, _ := z.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Store})
		w.Write([]byte("this is " + n))
	}
	z.Close()
	names := []byte("1\tA show\n")
	defer func(p, t string) { page, titles = p, t }(page, titles)
	page, titles = Describe(b.Bytes()), Describe(names)

	for what, c := range map[string]struct {
		page, titles []byte
		says         string
	}{
		"all is there":                {b.Bytes(), names, ""},
		"no page":                     {nil, names, "missing or can't be read (page.zip)"},
		"no catalogue":                {b.Bytes(), nil, "missing or can't be read (titles.txt)"},
		"half a page":                 {b.Bytes()[:b.Len()/2], names, "damaged (page.zip)"},
		"half a catalogue":            {b.Bytes(), names[:4], "damaged (titles.txt)"},
		"the page of another version": {append([]byte{0}, b.Bytes()...), names, "damaged (page.zip)"},
	} {
		dir := t.TempDir()
		for n, d := range map[string][]byte{PageFile: c.page, TitlesFile: c.titles} {
			if d != nil {
				if err := os.WriteFile(filepath.Join(dir, n), d, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
		got, err := fs.ReadFile(pageIn(dir), "assets/a.js")
		switch {
		case c.says == "" && (err != nil || string(got) != "this is assets/a.js"):
			t.Errorf("%s: %q, %v", what, got, err)
		case c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)):
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, err := read(t.TempDir(), TitlesFile, titles); err == nil {
		t.Error("a catalogue from nowhere")
	}
	// The same size, but one letter is wrong. This shows when it is read.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, TitlesFile), []byte("1\tA shoe\n"), 0o600)
	if _, err := read(dir, TitlesFile, titles); err == nil {
		t.Error("a damaged catalogue was taken")
	}
}
