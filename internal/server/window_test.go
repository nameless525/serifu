package server

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const png = "\x89PNG\r\n\x1a\nrest"

// inWindow starts the server again, for a window of ours.
func (w *world) inWindow(t *testing.T) {
	t.Helper()
	o := w.Options
	o.Window = true
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	w.Server = s
}

func TestPictures(t *testing.T) {
	w := newWorld(t)
	dir := filepath.Join(t.TempDir(), "Serifu")
	t.Setenv("SERIFU_PICTURES", dir)
	if r := w.do("POST", "/api/pictures?name=a.png", png); r.Code/100 == 2 {
		t.Error("it saves pictures for a browser")
	}
	w.inWindow(t)
	for _, name := range []string{"Boat%205.png", "Boat%205.png", "..%2F..%2Fup.png", ""} {
		got := get[map[string]string](t, w.do("POST", "/api/pictures?name="+name, png))
		if data, err := os.ReadFile(got["file"]); string(data) != png || filepath.Dir(got["file"]) != dir {
			t.Errorf("%q: %q %v", name, got["file"], err)
		}
	}
	var names []string
	left, _ := os.ReadDir(dir)
	for _, e := range left {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	if want := []string{"Boat 5 2.png", "Boat 5.png", "untitled.png", "up.png"}; !slices.Equal(names, want) {
		t.Errorf("%q", names)
	}
	if r := w.do("POST", "/api/pictures?name=a.png", "<html>"); r.Code != 400 {
		t.Errorf("%d for something else", r.Code)
	}
	if r := w.do("POST", "/api/pictures?name=a.png", png, "Origin", "https://evil.example"); r.Code/100 == 2 {
		t.Error("another site can save pictures")
	}
}

func TestChoosingAFolder(t *testing.T) {
	w := newWorld(t)
	w.inWindow(t)
	if b := w.boot(httptest.NewRequest("GET", "/", nil)); b.Window == nil || b.Window.Folder {
		t.Errorf("%+v", b.Window)
	}
	if r := w.do("POST", "/api/folder", `{"dir":"/a"}`); r.Code != 404 {
		t.Errorf("%d with nothing to ask with", r.Code)
	}
	w.ChooseFolder = func(_ context.Context, dir string) (string, error) {
		if !strings.HasPrefix(dir, "/") {
			return "", nil
		}
		return dir + "/b", nil
	}
	if b := w.boot(httptest.NewRequest("GET", "/", nil)); !b.Window.Folder {
		t.Error("the page is not told")
	}
	for in, want := range map[string]string{"/a": "/a/b", "": ""} {
		if got := get[map[string]string](t, w.do("POST", "/api/folder", `{"dir":"`+in+`"}`)); got["dir"] != want {
			t.Errorf("%q", got)
		}
	}
}
