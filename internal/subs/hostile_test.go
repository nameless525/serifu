package subs

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"serifu/internal/model"
)

// JSON has no NaN or infinity, so one such time would break every answer it is part of.
func TestTimesAreAlwaysNumbers(t *testing.T) {
	for _, in := range []string{
		"WEBVTT\n\nNaN:00 --> NaN:05\nHello.\n",
		"WEBVTT\n\nNaN:00 --> 00:05\nHello.\n\n00:06.000 --> 00:07.000\nAgain.\n",
		"WEBVTT\n\n00:01 --> NaN:05\nHello.\n",
		"WEBVTT\n\n00:01 --> Inf:05\nHello.\n",
		"[Script Info]\n[Events]\nFormat: Start, End, Text\nDialogue: nan:00:01,nan:00:02,Hello.\n",
	} {
		track, err := Parse([]byte(in))
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if _, err := json.Marshal(file{track, Ribbon(track.Cues, 100)}); err != nil {
			t.Errorf("%q: %v", in, err)
		}
	}
}

// Markup that never closes must not make reading slow. This is a hundredth of the largest file.
func TestOpenMarkupIsQuick(t *testing.T) {
	for _, bit := range []string{"{", "<", "<{", "<{}", "{<>", "{\\", "&", "\\N<"} {
		in := "WEBVTT\n\n00:01.000 --> 00:02.000\n" + strings.Repeat(bit, 60_000/len(bit))
		began := time.Now()
		Parse([]byte(in))
		if d := time.Since(began); d > 250*time.Millisecond {
			t.Errorf("60 KB of %q took %v, so 6 MB would take %v", bit, d, d*10_000)
		}
	}
}

func TestDamagedTrackOnDisk(t *testing.T) {
	l := OpenLibrary(t.TempDir())
	k := Key{1, "1"}
	l.Save(k, model.Sub, track("x"), 10)
	write(t, l.path(k, model.Sub), `{"track":null,"ribbon":null}`)
	if got, ok := l.Track(k, model.Sub); ok && (got.Cues == nil || got.Signs == nil) {
		t.Errorf("an empty file became %+v", got)
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte("WEBVTT\n\n00:01.000 --> 00:02.000 line:0\n<i>a</i> {\\an8}b\n"), 100.0)
	f.Add([]byte("1\n00:00:01,000 --> 00:00:02,000\n{\\p1}m 0 0{\\p0}x\n"), 0.0)
	f.Add([]byte("[Script Info]\n[V4+ Styles]\nFormat: Name, Italic, Alignment\nStyle: Default,-1,8\n[Events]\nFormat: Start, End, Style, Text\nDialogue: 0:00:01.00,0:00:02.00,Default,a\\Nb\n"), 24.0)
	f.Fuzz(func(t *testing.T, data []byte, length float64) {
		track, err := Parse(data)
		if err != nil {
			return
		}
		if track.Cues == nil || track.Signs == nil {
			t.Error("a missing list")
		}
		if length >= 0 && length < 1e6 {
			if _, err := json.Marshal(file{track, Ribbon(track.Cues, length)}); err != nil {
				t.Error(err)
			}
		}
		index(track.Cues, model.Sub)
	})
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
