package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"serifu/internal/host"
	"serifu/internal/model"
)

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Flush() }) // or it writes while the folder is being deleted
	return s
}

func show(id, episodes, aired int, status string) model.Show {
	return model.Show{Card: model.Card{ID: id, Title: model.Title{Main: "Show " + status}, Episodes: episodes, Aired: aired, Status: status}}
}

func report(id int, ep string, pos, dur float64) model.ProgressReport {
	return model.ProgressReport{ID: id, Ep: ep, Pos: pos, Dur: dur, Mode: model.Sub}
}

func TestFinished(t *testing.T) {
	ed := []model.Skip{{Kind: "op", S: 60, E: 150}, {Kind: "ed", S: 1200, E: 1290}}
	for _, c := range []struct {
		pos, dur float64
		skips    []model.Skip
		want     bool
	}{
		{1260, 1400, nil, true}, {1259, 1400, nil, false}, {1200, 1400, ed, true}, {1199, 1400, ed, false},
		{1200, 1500, ed, false}, // too much left after the ending
		{100, 0, ed, false}, {0, 0, nil, false},
	} {
		if got := Finished(c.pos, c.dur, c.skips); got != c.want {
			t.Errorf("Finished(%v, %v) = %v", c.pos, c.dur, got)
		}
	}
}

func TestProgressMovesTheList(t *testing.T) {
	s := open(t, t.TempDir())
	x := show(1, 2, 2, "FINISHED")
	s.Set(x, ptr(model.Planned), nil)
	if s.Report(x, report(1, "1", 30, 1400), nil) {
		t.Error("not finished yet")
	}
	e := s.Decorate(x.Card).Entry
	if e.Status != model.Watching || e.Ep != "" || e.NextEp != "1" {
		t.Errorf("after starting: %+v", e)
	}
	if !s.Report(x, report(1, "1", 1390, 1400), nil) || s.Report(x, report(1, "1", 1400, 1400), nil) {
		t.Error("finishing should be news once")
	}
	if e = s.Decorate(x.Card).Entry; e.Ep != "1" || e.NextEp != "2" || e.Status != model.Watching {
		t.Errorf("after one: %+v", e)
	}
	s.Report(x, report(1, "2", 1390, 1400), nil)
	if e = s.Decorate(x.Card).Entry; e.Status != model.Completed || e.NextEp != "" {
		t.Errorf("after the last: %+v", e)
	}
	s.Report(x, report(1, "1", 60, 1400), nil)
	if e = s.Decorate(x.Card).Entry; e.Status != model.Watching {
		t.Errorf("watching it again: %+v", e)
	}
}

func ptr[T any](v T) *T { return &v }

func TestNextEpisode(t *testing.T) {
	airing := show(1, 12, 3, "RELEASING").Card
	airing.Next = &model.NextAiring{Ep: 4, At: time.Now().Unix() - 5}
	for _, c := range []struct {
		card   model.Card
		listed []string
		ep     string
		want   string
	}{
		{show(1, 12, 3, "RELEASING").Card, nil, "2", "3"}, {show(1, 12, 3, "RELEASING").Card, nil, "3", ""},
		{airing, nil, "3", "4"}, // aired since the metadata was fetched
		{show(1, 13, 13, "FINISHED").Card, []string{"12", "12.5", "13"}, "12", "12.5"},
		{show(1, 13, 13, "FINISHED").Card, []string{"12", "12.5", "13"}, "12.5", "13"},
		{show(1, 13, 13, "FINISHED").Card, nil, "12.5", "13"}, {show(1, 13, 13, "FINISHED").Card, nil, "", "1"},
	} {
		if got := NextEp(c.card, c.listed, c.ep); got != c.want {
			t.Errorf("after %q of %d aired: %q, want %q", c.ep, c.card.Aired, got, c.want)
		}
	}
}

func TestMark(t *testing.T) {
	s := open(t, t.TempDir())
	x := show(1, 3, 3, "FINISHED")
	s.Mark(x, []string{"1", "2", "3"}, true, "")
	if e := s.Decorate(x.Card).Entry; e.Status != model.Completed || e.Ep != "3" {
		t.Errorf("%+v", e)
	}
	s.Mark(x, []string{"3"}, false, "")
	if e := s.Decorate(x.Card).Entry; e.Status != model.Watching || e.Ep != "2" || e.NextEp != "3" {
		t.Errorf("%+v", e)
	}
	s.Mark(x, []string{"1"}, true, "") // an earlier one must not move the place back
	if e := s.Decorate(x.Card).Entry; e.Ep != "2" {
		t.Errorf("%+v", e)
	}
}

// Entries are handed out without a copy, so no change may reach one that is already out.
func TestEntriesDoNotChangeInTheHand(t *testing.T) {
	s := open(t, t.TempDir())
	x := show(5, 12, 12, "FINISHED")
	s.Report(x, model.ProgressReport{ID: 5, Ep: "1", Pos: 100, Dur: 1400, Mode: model.Sub}, nil)
	for i, change := range []func(){
		func() { s.Report(x, model.ProgressReport{ID: 5, Ep: "1", Pos: 200, Dur: 1400, Mode: model.Sub}, nil) },
		func() { s.Mark(x, []string{"1", "2"}, true, "") },
		func() { s.Set(x, ptr(model.Completed), ptr(50)) },
		func() { s.Import(x, model.Watching, 6, 90, 1) },
		func() { y := x; y.Title.Main = "Another"; s.SetShow(y) },
		func() { s.Adopt([]Hist{{ID: 5, Ep: "9"}}, map[int]model.Show{5: x}, 1<<40) },
	} {
		held, _ := s.Title(5)
		before, _ := json.Marshal(held)
		change()
		if after, _ := json.Marshal(held); string(after) != string(before) {
			t.Errorf("change %d made of %s\n%s", i, before, after)
		}
		if now, _ := s.Title(5); now == held {
			t.Errorf("change %d did nothing", i)
		}
	}
}

// A position is written at once, unless the library is so large that writing it all the time costs.
// Then it goes along with the next other change.
func TestWhenItIsWritten(t *testing.T) {
	for _, many := range []bool{false, true} {
		dir := t.TempDir()
		s := open(t, dir)
		for id := range large + 1 {
			if many {
				s.Set(show(100+id, 12, 12, "FINISHED"), nil, nil)
			}
		}
		if err := s.Flush(); err != nil {
			t.Fatal(err)
		}
		kept := func() bool { y, ok := open(t, dir).Title(5); return ok && y.Eps["1"].Pos == 100 }
		s.Report(show(5, 12, 12, "FINISHED"), model.ProgressReport{ID: 5, Ep: "1", Pos: 100, Dur: 1400, Mode: model.Sub}, nil)
		time.Sleep(writeSoon + 300*time.Millisecond)
		for end := time.Now().Add(5 * time.Second); !many && !kept() && time.Now().Before(end); { // for slow machines
			time.Sleep(20 * time.Millisecond)
		}
		if written := kept(); written == many {
			t.Errorf("large %v: written %v", many, written)
		}
		s.Save(model.Quote{Key: "5/1/2"})
		for end := time.Now().Add(3 * time.Second); !kept() && time.Now().Before(end); {
			time.Sleep(20 * time.Millisecond)
		}
		if !kept() {
			t.Error("the position never arrived")
		}
		if err := s.Flush(); err != nil { // the folder goes when we end
			t.Error(err)
		}
	}
}

func TestSurvivesRestartAndCorruption(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	s.Set(show(5, 12, 12, "FINISHED"), nil, ptr(80))
	s.LearnPick(5, Pick{Query: "q", Title: "T", Nth: 1})
	s.LearnEps(5, model.Dub, []string{"1", "2"})
	if _, err := s.Patch([]byte(`{"subs":{"size":9,"color":"white"},"speed":1.5}`)); err != nil {
		t.Fatal(err)
	}
	s.Save(model.Quote{Key: "5/1/2"})
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	s = open(t, dir)
	if x, ok := s.Title(5); !ok || x.Score != 80 {
		t.Errorf("title = %+v", x)
	}
	if p, _ := s.Pick(5); p.Title != "T" || p.Nth != 1 || len(s.Has(5).Dub) != 2 {
		t.Errorf("pick = %+v", p)
	}
	set := s.Settings()
	if set.Subs.Size != 1.6 || set.Subs.Color != "white" || set.Speed != 1.5 || !set.Subs.Shown || !set.AutoNext {
		t.Errorf("settings = %+v", set)
	}
	if i, _ := os.Stat(filepath.Join(dir, "library.json")); host.OS != "windows" && i.Mode().Perm() != 0o600 { // where files have none, the folder of the person protects them
		t.Errorf("mode = %v", i.Mode())
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".tmp-*")); len(left) > 0 {
		t.Errorf("left behind %v", left)
	}

	os.WriteFile(filepath.Join(dir, "library.json"), []byte(`{"titles":{"5":{"sho`), 0o600)
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`[]`), 0o600)
	s = open(t, dir)
	if len(s.Titles()) != 0 || s.Settings() != Clean(Defaults()) || len(s.Saved()) != 1 {
		t.Error("a corrupt file should be empty, and the others untouched")
	}
	for _, n := range []string{"library.json.bad", "settings.json.bad"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Error(err)
		}
	}
	s.Set(show(6, 1, 1, ""), nil, nil)
	if err := s.Flush(); err != nil {
		t.Error(err)
	}
}

func TestBadSettings(t *testing.T) {
	s := open(t, t.TempDir())
	before := s.Settings()
	if _, err := s.Patch([]byte(`{"speed":"fast"}`)); err == nil || s.Settings() != before {
		t.Error("a bad value must change nothing")
	}
	got, _ := s.Patch([]byte(`{"theme":"pink","quality":"9000","mode":"raw","downloadDir":"relative/dir","aniCliPath":"../x"}`))
	if got.Theme != "system" || got.Quality != "auto" || got.Mode != model.Sub || !filepath.IsAbs(got.DownloadDir) || got.AniCliPath != "" {
		t.Errorf("%+v", got)
	}
}

func TestImportOnlyMovesForward(t *testing.T) {
	s := open(t, t.TempDir())
	x := show(1, 12, 12, "FINISHED")
	if a, u := s.Import(x, model.Watching, 4, 70, 100); !a || u {
		t.Error("should be added")
	}
	if a, u := s.Import(x, model.Watching, 3, 70, 200); a || u {
		t.Error("nothing new")
	}
	if a, u := s.Import(x, model.Completed, 12, 70, 200); a || !u {
		t.Error("should be updated")
	}
	if e := s.Decorate(x.Card).Entry; e.Ep != "12" || e.Status != model.Completed || e.Score != 70 {
		t.Errorf("%+v", e)
	}
}

const hist = "3\tal:10\tOne Show\nodd line nobody understands\n12.5\tal:20:abc:9\tTwo\tShow\n7\tsomeOldId\tThree Show\n1\tal:30\tFour Show"

func TestHistoryRead(t *testing.T) {
	h := ParseHistory([]byte(hist))
	if len(h) != 3 || h[0] != (Hist{10, "3", "One Show", 2}) || h[1].ID != 20 || h[1].Ep != "12.5" || h[2].Age != 0 {
		t.Errorf("%+v", h)
	}
}

func TestHistoryAdopt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ani-hsts")
	os.WriteFile(path, []byte(hist), 0o644)
	s := open(t, t.TempDir())
	ahead := show(30, 12, 12, "FINISHED")
	s.Mark(ahead, []string{"1", "2", "3", "4", "5"}, true, "")
	shows := map[int]model.Show{10: show(10, 3, 3, "FINISHED"), 30: ahead}

	news, err := s.HistoryNews(path)
	if err != nil || len(news) != 3 {
		t.Fatalf("%+v %v", news, err)
	}
	if n := s.Adopt(news, shows, time.Now().Unix()); n != 1 {
		t.Errorf("adopted %d", n)
	}
	x, _ := s.Title(10)
	if x.Last != "3" || x.Status != model.Completed || !x.Eps["1"].Done {
		t.Errorf("%+v", x)
	}
	if y, _ := s.Title(30); y.Last != "5" {
		t.Errorf("went backwards: %+v", y)
	}
	if news, _ = s.HistoryNews(path); len(news) != 1 || news[0].ID != 20 {
		t.Errorf("only the unnamed title should still be news: %+v", news)
	}

	// Someone starts show 30 again in the terminal: older episode, but newer than what we knew.
	os.WriteFile(path, []byte("2\tal:30\tFour Show\n"), 0o644)
	news, _ = s.HistoryNews(path)
	s.Adopt(news, shows, time.Now().Unix()+60)
	if y, _ := s.Title(30); y.Last != "2" {
		t.Errorf("a change in the file should win: %+v", y)
	}
}

func TestHistoryWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ani-hsts")
	os.WriteFile(path, []byte(hist), 0o640)
	s := open(t, t.TempDir())
	if err := s.WriteHistory(path, 10, "4", "Our Name"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	want := "odd line nobody understands\n12.5\tal:20:abc:9\tTwo\tShow\n7\tsomeOldId\tThree Show\n1\tal:30\tFour Show\n4\tal:10\tOne Show\n"
	if string(got) != want {
		t.Errorf("got:\n%s", got)
	}
	if i, _ := os.Stat(path); host.OS != "windows" && i.Mode().Perm() != 0o640 {
		t.Errorf("mode changed to %v", i.Mode())
	}
	s.WriteHistory(path, 99, "1", "New\tand\nodd")
	got, _ = os.ReadFile(path)
	if !strings.HasSuffix(string(got), "\n1\tal:99\tNew and odd\n") {
		t.Errorf("got:\n%s", got)
	}
	if news, _ := s.HistoryNews(path); len(news) != 2 {
		t.Errorf("what we wrote is not news: %+v", news)
	}

	missing := filepath.Join(dir, "never", "ani-hsts")
	if err := s.WriteHistory(missing, 1, "1", "x"); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Dir(missing)); err == nil {
		t.Error("created ani-cli's directory for someone who does not use it")
	}
	os.Mkdir(filepath.Dir(missing), 0o755)
	s.WriteHistory(missing, 1, "1", "x")
	if got, _ := os.ReadFile(missing); string(got) != "1\tal:1\tx\n" {
		t.Errorf("first line: %q", got)
	}
}

func TestHistoryPath(t *testing.T) {
	home, state, own := t.TempDir(), t.TempDir(), t.TempDir()
	look := func(what string, want ...string) {
		t.Helper()
		if got := HistoryPath(); got != filepath.Join(want...) {
			t.Errorf("%s: %s", what, got)
		}
	}
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("ANI_CLI_HIST_DIR", "")
	if got := HistoryPath(); !strings.HasPrefix(got, os.TempDir()) {
		t.Errorf("a test was given the person's own: %s", got)
	}
	if host.OS == "windows" { // which knows nothing of HOME, but Git Bash does
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", home)
		look("by itself", home, ".local", "state", "ani-cli", "ani-hsts")
		home = t.TempDir()
	}
	t.Setenv("HOME", home)
	look("HOME", home, ".local", "state", "ani-cli", "ani-hsts")
	t.Setenv("XDG_STATE_HOME", state)
	look("XDG_STATE_HOME", state, "ani-cli", "ani-hsts")
	t.Setenv("ANI_CLI_HIST_DIR", own)
	look("ANI_CLI_HIST_DIR", own, "ani-hsts")
}

// Episodes that don't exist can't grow the library for ever.
func TestNoEndOfEpisodes(t *testing.T) {
	s := open(t, t.TempDir())
	show := model.Show{Card: model.Card{ID: 1}}
	for n := 1; n <= maxEps+5; n++ {
		s.Report(show, model.ProgressReport{ID: 1, Ep: strconv.Itoa(n), Pos: 10, Dur: 100}, nil)
	}
	s.Mark(show, []string{"9001"}, true, "")
	s.Report(show, model.ProgressReport{ID: 1, Ep: "7", Pos: 50, Dur: 100}, nil)
	if x, _ := s.Title(1); len(x.Eps) != maxEps || x.Eps["7"].Pos != 50 {
		t.Errorf("%d episodes, %+v", len(x.Eps), x.Eps["7"])
	}
}
