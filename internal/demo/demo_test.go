package demo

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"strings"
	"testing"
	"time"

	"serifu/internal/downloads"
	"serifu/internal/fetch/fetchtest"
	"serifu/internal/model"
	"serifu/internal/relay"
	"serifu/internal/store"
	"serifu/internal/subs"
)

func TestEpisodesAreDenseAndDifferent(t *testing.T) {
	seen := map[string]bool{}
	for _, id := range []int{1, 2, 154587} {
		for _, ep := range []string{"1", "2", "12.5"} {
			length := filmFor(id, ep).length
			track, skips := episode(id, ep, length)
			if n := len(track.Cues); n < 100 {
				t.Errorf("%d/%s has only %d lines", id, ep, n)
			}
			prev, italics := 0.0, 0
			for _, c := range track.Cues {
				if c.S < prev || c.E <= c.S || c.E > length || c.T == "" || strings.ContainsAny(c.T, "~[") {
					t.Fatalf("%d/%s: odd cue %+v after %v", id, ep, c, prev)
				}
				prev = c.E
				if c.I {
					italics++
				}
			}
			if italics == 0 || len(track.Signs) < 3 || len(skips) != 2 || skips[0].E > skips[1].S || skips[1].E > length {
				t.Errorf("%d/%s: %d italic, %d signs, skips %v", id, ep, italics, len(track.Signs), skips)
			}
			bars := subs.Ribbon(track.Cues, length).Bars
			if seen[bars] {
				t.Errorf("%d/%s has the same ribbon as another", id, ep)
			}
			seen[bars] = true
		}
	}
}

func TestSeed(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Flush() }) // or it writes while the folder is being deleted
	lib := subs.OpenLibrary(dir + "/cues")
	for range 2 { // the second must change nothing
		if err := Seed(st, lib); err != nil {
			t.Fatal(err)
		}
	}
	count := map[string]int{}
	for _, x := range st.Titles() {
		count[x.Status]++
		if x.Show.Title.Main == "" || !strings.HasPrefix(x.Show.Cover, "https://") {
			t.Errorf("%+v", x.Show)
		}
	}
	if count[model.Watching] != 6 || count[model.Planned] != 3 || len(st.Saved()) != 3 {
		t.Errorf("%v, %d saved", count, len(st.Saved()))
	}
	if lib.Ribbon(subs.Key{ID: 154587, Ep: "14"}) == nil {
		t.Error("the paused episode has no ribbon")
	}
}

func TestDownloadingAFilm(t *testing.T) {
	pieces := fetchtest.Pieces(20)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var n int
		if _, err := fmt.Sscanf(path.Base(r.URL.Path), "%d.ts", &n); err == nil {
			w.Write(pieces[n])
			return
		}
		list := "#EXTM3U\n"
		for i := range pieces {
			list += fmt.Sprintf("#EXTINF:2,\n%d.ts\n", i)
		}
		io.WriteString(w, list+"#EXT-X-ENDLIST\n")
	}))
	defer s.Close()
	was := films
	defer func() { films = was }()
	films = []film{{s.URL + "/a/master.m3u8", "small/list.m3u8", 20}}

	ffmpeg, dir, pct := fetchtest.FFmpeg(t), t.TempDir(), 0.0
	r := Runner{FFmpeg: func() string { return ffmpeg }, client: relay.Client(relay.Transport(true)), pace: time.Millisecond}
	got, err := r.Run(t.Context(), downloads.Job{Dir: dir, Download: model.Download{ID: 1, Ep: "2", Mode: model.Sub, Key: "k", Title: model.Title{Main: "A show"}}}, func(u downloads.Update) {
		if u.Pct != nil {
			pct = *u.Pct
		}
	})
	if err != nil || got.Film == nil || got.Film.Seconds < 19.5 || pct != 99 {
		t.Fatalf("%+v, %v, %v%%", got, err, pct)
	}
	if text, err := os.ReadFile(got.Subs); err != nil || !strings.HasPrefix(string(text), "WEBVTT") {
		t.Error(err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Error("left behind", left)
	}
}
