package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"serifu/internal/model"
)

// Two shows finished at the same moment must both reach ani-cli's history.
func TestHistoryWritesDoNotOverwriteEachOther(t *testing.T) {
	s := open(t, t.TempDir())
	path := filepath.Join(t.TempDir(), "ani-hsts")
	os.WriteFile(path, []byte("7\tsomething else\tKept\n"), 0o644)
	var wg sync.WaitGroup
	for id := 1; id <= 40; id++ {
		wg.Go(func() {
			if err := s.WriteHistory(path, id, "12.5", "Show "+strconv.Itoa(id)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	data, _ := os.ReadFile(path)
	if n := strings.Count(string(data), "\n"); n != 41 || !strings.HasPrefix(string(data), "7\tsomething else\tKept\n") {
		t.Errorf("%d of 41 lines are left", n)
	}
}

func bigLibrary(s *Store) {
	for id := 1; id <= 1500; id++ {
		x := &Title{Show: show(id, 60, 60, "FINISHED"), Status: model.Watching, Eps: map[string]*Ep{}}
		for n := range 60 {
			x.Eps[strconv.Itoa(n+1)] = &Ep{Pos: 1, Dur: 1400, At: 1, Mode: model.Sub, Line: "A line of ordinary length."}
		}
		s.Seed(x)
	}
}

// Closing flushes. If the timer's own flush is still writing, closing has to wait for it.
func TestFlushWaitsForTheOneBefore(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	bigLibrary(s)
	first := make(chan error, 1)
	go func() { first <- s.Flush() }()
	for { // until the first has taken its copy
		s.mu.RLock()
		taken := len(s.dirty) == 0
		s.mu.RUnlock()
		if taken {
			break
		}
	}
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(dir, "library.json"))
	<-first
	if err != nil {
		t.Error("the last flush returned before the library was on disk:", err)
	}
}

// What could not be saved is tried again, not forgotten.
func TestFailedSaveIsNotForgotten(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	s := open(t, dir)
	s.Set(show(5, 12, 12, "FINISHED"), nil, ptr(80))
	os.RemoveAll(dir)
	os.WriteFile(dir, nil, 0o600) // a file where the directory was, like a disk that went away
	if s.Flush() == nil {
		t.Fatal("that cannot have worked")
	}
	os.Remove(dir)
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, ok := open(t, dir).Title(5); !ok {
		t.Error("the change is lost")
	}
}

func TestDamagedButReadableState(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "picks.json"), []byte(`{"5":null,"6":{"eps":{"sub":["1","../../x"]}}}`), 0o600)
	os.WriteFile(filepath.Join(dir, "library.json"), []byte(`{"titles":{"5":{"show":{"id":5,"title":{"main":"X"}},"status":"watching","eps":{"../../x":{"pos":1},"1":null,"2":{"pos":20,"dur":100}}}}}`), 0o600)
	s := open(t, dir)
	if _, ok := s.Pick(5); ok {
		t.Error("nothing was learned about 5")
	}
	if got, _ := s.Title(5); len(got.Eps) != 1 || got.Eps["2"] == nil {
		t.Errorf("%v", got.Eps)
	}
	if h := s.Has(6); h == nil || fmt.Sprint(h.Sub) != "[1]" {
		t.Errorf("%+v", h)
	}
}

func FuzzParseHistory(f *testing.F) {
	f.Add([]byte("12.5\tal:1\tX\n7\tsomething else\tKept\n\t\t\n3 al:2"))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, h := range ParseHistory(data) {
			if h.ID <= 0 || !model.ValidEp(h.Ep) {
				t.Errorf("%q gave %+v", data, h)
			}
		}
	})
}
