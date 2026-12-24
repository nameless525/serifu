package store

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"serifu/internal/host"
	"serifu/internal/model"
)

// Hist is one line of ani-cli's history: the last episode played of a title.
type Hist struct {
	ID    int
	Ep    string
	Title string
	Age   int // lines after it, so 0 is the most recent
}

// HistoryPath is where ani-cli keeps its history, by its own rules.
func HistoryPath() string {
	dir := os.Getenv("ANI_CLI_HIST_DIR")
	if dir == "" {
		state := os.Getenv("XDG_STATE_HOME")
		if state == "" {
			home, err := host.ShellHome()
			if err != nil {
				return ""
			}
			state = filepath.Join(home, ".local", "state")
		}
		dir = filepath.Join(state, "ani-cli")
	}
	return filepath.Join(dir, "ani-hsts")
}

// parseHist reads one line: "ep⇥al:<AniList id>⇥title". Older versions put more after the id.
func parseHist(line string) (Hist, bool) {
	f := strings.SplitN(strings.TrimRight(line, "\r\n"), "\t", 4)
	if len(f) < 3 || !model.ValidEp(f[0]) {
		return Hist{}, false
	}
	rest, ok := strings.CutPrefix(f[1], "al:")
	id, _, _ := strings.Cut(rest, ":")
	n, err := strconv.Atoi(id)
	if !ok || err != nil || n <= 0 {
		return Hist{}, false
	}
	return Hist{ID: n, Ep: f[0], Title: f[2]}, true
}

func ParseHistory(data []byte) []Hist {
	var out []Hist
	for line := range strings.Lines(string(data)) {
		if h, ok := parseHist(line); ok {
			out = append(out, h)
		}
	}
	for i := range out {
		out[i].Age = len(out) - 1 - i
	}
	return out
}

// HistoryNews returns the lines that have changed since they were last adopted.
func (s *Store) HistoryNews(path string) ([]Hist, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Hist
	for _, h := range ParseHistory(data) {
		if s.lib.HistSeen[strconv.Itoa(h.ID)] != h.Ep {
			out = append(out, h)
		}
	}
	return out, nil
}

// Adopt takes over history lines newer than what we know. The file has no times, so its own
// modification time stands for the last line, and a line seen for the first time only counts when
// it is further along than we are.
func (s *Store) Adopt(news []Hist, shows map[int]model.Show, at int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, h := range news {
		show, ok := shows[h.ID]
		if !ok {
			continue
		}
		key := strconv.Itoa(h.ID)
		_, seen := s.lib.HistSeen[key]
		s.lib.HistSeen[key] = h.Ep
		when := at - int64(h.Age)
		if t := s.lib.Titles[h.ID]; t != nil {
			ahead := model.EpNum(h.Ep) > model.EpNum(t.Last)
			if h.Ep == t.Last || !ahead && (!seen || when <= t.UpdatedAt) {
				continue
			}
		}
		t := s.edit(show)
		t.Last, t.Status, t.UpdatedAt = h.Ep, model.Watching, max(t.UpdatedAt, when)
		if t.allDone() {
			t.Status = model.Completed
		}
		for i := 1; i <= int(model.EpNum(h.Ep)) && i <= 5000; i++ {
			s.see(t, strconv.Itoa(i), when)
		}
		s.see(t, h.Ep, when)
		n++
	}
	if len(news) > 0 {
		s.touch("library.json")
	}
	return n
}

func (s *Store) see(t *Title, ep string, at int64) {
	if e := t.Eps[ep]; e == nil {
		t.Eps[ep] = &Ep{Done: true, At: at, Mode: s.settings.Mode}
	} else if !e.Done {
		e.Done, e.Pos, e.Line = true, 0, ""
	}
}

// WriteHistory records a finished episode the way ani-cli does: drop the old line for the title,
// append the new one, replace the file. Lines we do not understand are kept as they are. Nothing
// is created for someone who has never run ani-cli.
func (s *Store) WriteHistory(path string, id int, ep, title string) error {
	if i, err := os.Stat(filepath.Dir(path)); err != nil || !i.IsDir() {
		return nil
	}
	s.history.Lock()
	defer s.history.Unlock()
	mode := fs.FileMode(0o644)
	if i, err := os.Stat(path); err == nil {
		mode = i.Mode().Perm()
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var out bytes.Buffer
	for line := range strings.Lines(string(data)) {
		if h, ok := parseHist(line); ok && h.ID == id {
			title = h.Title // ani-cli finds the show again by its own name for it
			continue
		}
		out.WriteString(strings.TrimRight(line, "\n") + "\n")
	}
	title = strings.Join(strings.Fields(title), " ")
	out.WriteString(ep + "\tal:" + strconv.Itoa(id) + "\t" + title + "\n")

	tmp, err := os.CreateTemp(filepath.Dir(path), ".ani-hsts-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(out.Bytes())
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if err == nil {
		err = tmp.Sync() // it is the person's own file, and a power cut must not empty it
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := host.Replace(tmp.Name(), path); err != nil {
		return err
	}
	s.mu.Lock()
	s.lib.HistSeen[strconv.Itoa(id)] = ep
	s.touch("library.json")
	s.mu.Unlock()
	return nil
}
