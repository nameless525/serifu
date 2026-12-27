package serve

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"serifu/internal/downloads"
	"serifu/internal/host"
	"serifu/internal/host/hosttest"
	"serifu/internal/model"
)

type tree map[string]string

func (f tree) put(t *testing.T, dir string) {
	t.Helper()
	for name, text := range f {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func list(dir string) []string {
	out := []string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.Sort(out)
	return out
}

func gone(path string) bool { _, err := os.Lstat(path); return err != nil }

// lived is a library that has been used, and its download folder.
func lived(t *testing.T) (state, films string) {
	t.Helper()
	root := t.TempDir()
	state, films = filepath.Join(root, "state"), filepath.Join(root, "Serifu")
	job := func(ep, state, file, subs string) downloads.Job {
		j := downloads.Job{Dir: films, Download: model.Download{ID: 1, Ep: ep, Mode: model.Sub, State: state}}
		if file != "" {
			j.File = filepath.Join(films, "Show", file)
		}
		if subs != "" {
			j.Subs = filepath.Join(films, "Show", subs)
		}
		return j
	}
	jobs, _ := json.Marshal([]any{job("1", "done", "1.mp4", "1.vtt"), job("2", "done", "2.mp4", ""), job("3", "queued", "", ""), nil, job("4", "done", "moved.mp4", "")})
	settings, _ := json.Marshal(map[string]string{"downloadDir": films})
	tree{"lock": "", "library.json": "{}", "settings.json": string(settings), "saved.json": "[]", "picks.json": "{}", "phones.json": "{}", "library.json.bad": "x", ".tmp-1": "x",
		"downloads.json": string(jobs), "cues/12/1.sub.json": "{}", "cues/12/.tmp-3": "", "meta/home.json": "{}", "meta/cards.txt": "x", "stills/12-1.jpg": "x", "pages/12-1.gz": "x", "pages/plain": "x", "pages/shell": "x",
		"bin/ani-cli": "x", "bin/checked": "", "stand-ins/a-b/curl.exe": "x", "window/EBWebView/Default/Cookies": "x", "window.json": "{}", "serifu.log": "x"}.put(t, state)
	tree{"Show/1.mp4": "x", "Show/1.vtt": "x", "Show/2.mp4": "x"}.put(t, films)
	return state, films
}

func TestForgetEverything(t *testing.T) {
	state, films := lived(t)
	if err := Forget(state, true, true); err != nil {
		t.Error(err)
	}
	if !gone(state) || !gone(films) {
		t.Errorf("left %v and %v", list(state), list(films))
	}
	if err := Forget(state, true, true); err != nil || !gone(state) {
		t.Errorf("a library that isn't there: %v", err)
	}
}

func TestForgetOne(t *testing.T) {
	state, films := lived(t)
	before := list(state)
	if err := Forget(state, false, true); err != nil || !gone(films) || !slices.Equal(list(state), before) {
		t.Errorf("%v, %v", err, list(state))
	}
	state, films = lived(t)
	if err := Forget(state, true, false); err != nil || !gone(state) || len(list(films)) != 3 {
		t.Errorf("%v, %v", err, list(films))
	}
	state, _ = lived(t)
	if err := Forget(state, false, false); err != nil || !slices.Equal(list(state), before) {
		t.Errorf("%v, %v", err, list(state))
	}
}

func TestForgetLeavesWhatIsNotOurs(t *testing.T) {
	state, films := lived(t)
	theirs := tree{"notes.json": "x", "photo.jpg": "x", "library.json/../diary.txt": "x", "cues/12/notes.txt": "x", "bin/mytool": "x", "meta/a/b.json": "x", "meta/notes.txt": "x", "stills/photo.png": "x", "sub/library.json": "x"}
	theirs.put(t, state)
	tree{"Show/holiday.mp4": "x", "Other/3.mp4": "x", "readme.txt": "x"}.put(t, films)
	if err := Forget(state, true, true); err != nil {
		t.Error(err)
	}
	if got, want := list(state), []string{"bin/mytool", "cues/12/notes.txt", "diary.txt", "meta/a/b.json", "meta/notes.txt", "notes.json", "photo.jpg", "stills/photo.png", "sub/library.json"}; !slices.Equal(got, want) {
		t.Errorf("library: %v", got)
	}
	if got, want := list(films), []string{"Other/3.mp4", "Show/holiday.mp4", "readme.txt"}; !slices.Equal(got, want) {
		t.Errorf("downloads: %v", got)
	}

	// A folder that no Serifu has used, and one called window that is no browser's.
	dir := t.TempDir()
	tree{"library.json": "x", "bin/ani-cli": "x"}.put(t, dir)
	if err := Forget(dir, true, true); err != nil || len(list(dir)) != 2 {
		t.Errorf("%v %v", err, list(dir))
	}
	tree{"lock": "", "window/house.txt": "x"}.put(t, dir)
	if err := Forget(dir, true, true); err != nil || !slices.Equal(list(dir), []string{"window/house.txt"}) {
		t.Errorf("%v %v", err, list(dir))
	}
}

func TestForgetNamesAFolderItCantRead(t *testing.T) {
	state, _ := lived(t)
	hosttest.Hide(t, filepath.Join(state, "meta"))
	if err := Forget(state, true, false); err == nil || !strings.Contains(err.Error(), "meta") {
		t.Errorf("it says %v", err)
	}
}

func TestForgetNeedsTheLibrary(t *testing.T) {
	state, films := lived(t)
	f, err := os.OpenFile(filepath.Join(state, lockFile), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if got, err := host.Lock(f); !got {
		t.Fatal(err)
	}
	before := list(state)
	if err := Forget(state, true, true); err == nil || !slices.Equal(list(state), before) || len(list(films)) != 3 {
		t.Errorf("%v: left %v and %v", err, list(state), list(films))
	}
}

func TestForgetWithoutTheList(t *testing.T) {
	state, films := lived(t)
	tree{"downloads.json": "[{"}.put(t, state)
	err := Forget(state, true, true)
	if err == nil || !strings.Contains(err.Error(), "can't be read") || len(list(films)) != 3 || !gone(state) {
		t.Errorf("%v: left %v and %v", err, list(state), list(films))
	}
}

func TestForgetFollowsNoLinks(t *testing.T) {
	state, films := lived(t)
	away := t.TempDir()
	tree{"1.sub.json": "x", "home.json": "x", "EBWebView/x": "x", "Show/5.mp4": "x"}.put(t, away)
	link := func(how func(testing.TB, string, string), to, from string) {
		if err := os.RemoveAll(from); err != nil {
			t.Fatal(err)
		}
		how(t, to, from)
	}
	link(hosttest.Junction, away, filepath.Join(state, "cues", "13"))
	link(hosttest.Junction, away, filepath.Join(state, "meta"))
	link(hosttest.Junction, away, filepath.Join(state, "window"))
	link(hosttest.Junction, away, filepath.Join(state, "stand-ins"))
	link(hosttest.Junction, filepath.Join(away, "Show"), filepath.Join(films, "Show"))
	if t.Run("a file", func(t *testing.T) {
		link(hosttest.Link, filepath.Join(away, "home.json"), filepath.Join(state, "saved.json"))
	}); t.Failed() {
		return
	}
	jobs, _ := json.Marshal([]downloads.Job{{Dir: films, Download: model.Download{ID: 1, Ep: "5", Mode: model.Sub, State: "done", File: filepath.Join(films, "Show", "5.mp4")}},
		{Dir: films, Download: model.Download{ID: 1, Ep: "6", Mode: model.Sub, State: "done", File: filepath.Join(away, "home.json")}}})
	tree{"downloads.json": string(jobs)}.put(t, state)
	err := Forget(state, true, true)
	if err == nil || !strings.Contains(err.Error(), "5.mp4") || !strings.Contains(err.Error(), "home.json") {
		t.Errorf("it says %v", err)
	}
	if got := list(away); len(got) != 4 {
		t.Errorf("only %v is left of a stranger's folder", got)
	}
}

func TestForgetGoesOn(t *testing.T) {
	state, films := lived(t)
	tree{"Locked/9.mp4": "x"}.put(t, films)
	var jobs []downloads.Job
	data, _ := os.ReadFile(filepath.Join(state, "downloads.json"))
	json.Unmarshal(data, &jobs)
	jobs = append([]downloads.Job{{Dir: films, Download: model.Download{ID: 1, Ep: "9", Mode: model.Sub, State: "done", File: filepath.Join(films, "Locked", "9.mp4")}}}, jobs...)
	data, _ = json.Marshal(jobs)
	tree{"downloads.json": string(data)}.put(t, state)
	hosttest.Keep(t, filepath.Join(films, "Locked", "9.mp4"))
	hosttest.Keep(t, filepath.Join(state, "stills", "12-1.jpg"))
	err := Forget(state, true, true)
	if err == nil || !strings.Contains(err.Error(), "9.mp4") || !strings.Contains(err.Error(), "stills/12-1.jpg") {
		t.Errorf("it says %v", err)
	}
	if a, b := list(state), list(films); !slices.Equal(a, []string{"stills/12-1.jpg"}) || !slices.Equal(b, []string{"Locked/9.mp4"}) {
		t.Errorf("left %v and %v", a, b)
	}
}
