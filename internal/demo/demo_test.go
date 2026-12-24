package demo

import (
	"strings"
	"testing"

	"serifu/internal/model"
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
