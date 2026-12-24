package subs

import (
	"strings"
	"testing"

	"serifu/internal/model"
)

// Whatever is forgiven, no line is found that hasn't been heard, and none that has gives away the next.
func TestNothingAheadIsFound(t *testing.T) {
	l := OpenLibrary(t.TempDir())
	k := Key{1, "1"}
	l.Save(k, model.Sub, track("Good morning, everyone.", "Did you sleep well?", // 0 and 10
		"The harbour master doesn't trust twenty-five lanterns.",                      // 20
		"I always wanted to paint", "the old lighthouse", "before the winter storms.", // 30, 40, 50
		"灯台の鍵をなくしてしまった"), 100) // 60
	upTo := func(pos float64) []Heard { return []Heard{{Key: k, Pos: pos}} }
	done := []Heard{{Key: k, All: true}}
	for way, c := range map[string]struct {
		query string
		line  int
		last  float64 // where the last subtitle that is needed begins
	}{
		"as typed":             {"the harbour master", 2, 20},
		"the whole line":       {"The harbour master doesn't trust twenty-five lanterns", 2, 20},
		"half typed":           {"harbour master doesnt tru", 2, 20},
		"a mistake":            {"the harbuor master doesnt trust", 2, 20},
		"another ending":       {"harbour masters trusted lantern", 2, 20},
		"a short form":         {"master does not trust", 2, 20},
		"digits":               {"trust 25 lanterns", 2, 20},
		"another order":        {"lanterns the harbour master", 2, 20},
		"little words":         {"harbour master and trust the lanterns", 2, 20},
		"a wrong word":         {"the harbour master doesn't trust many blankets", 2, 20},
		"joined":               {"harbourmaster doesnt trust", 2, 20},
		"split":                {"har bour master doesnt trust", 2, 20},
		"over two subtitles":   {"wanted to paint the old lighthouse", 3, 40},
		"over two, a mistake":  {"wanted to piant the old lighthuose", 3, 40},
		"over three subtitles": {"always wanted to paint the old lighthouse before the winter storms", 3, 50},
		"over three, wrong":    {"I always wanted to paint an old lighthouse before the autumn storms", 3, 50},
		"Japanese":             {"灯台の鍵", 6, 60},
		"Japanese, a mistake":  {"灯台の鍵をなくしちゃった", 6, 60},
	} {
		if h := l.Find(c.query, done, 5); len(h) == 0 || h[0].Line != c.line {
			t.Errorf("%s: %q is not found when all was heard: %+v", way, c.query, h)
			continue
		}
		// At the very moment that the last part begins it has been reached.
		if h := l.Find(c.query, upTo(c.last), 5); len(h) == 0 || h[0].Line != c.line {
			t.Errorf("%s: %q is not found at %v: %+v", way, c.query, c.last, h)
		}
		for pos := c.last - .01; pos > 0; pos -= 10 {
			for _, h := range l.Find(c.query, upTo(pos), 5) {
				if h.Cue.S > pos {
					t.Errorf("%s: %q at %v gives away %q", way, c.query, pos, h.Cue.T)
				}
				if h.Line == c.line && c.last == h.Cue.S {
					t.Errorf("%s: %q is found at %v already", way, c.query, pos)
				}
				if strings.Contains(h.After, "lighthouse") && pos < 40 || strings.Contains(h.After, "winter") && pos < 50 {
					t.Errorf("%s: at %v the next line is given away: %q", way, pos, h.After)
				}
			}
		}
	}

	// A sentence whose second half is ahead is as good as its first half, and no better.
	full, part := l.Find("wanted to paint the old lighthouse", done, 1), l.Find("wanted to paint the old lighthouse", upTo(35), 1)
	if len(full) != 1 || len(part) == 1 && part[0].Score >= full[0].Score {
		t.Errorf("the half that wasn't heard counts: %+v, %+v", full, part)
	}

	for pos, want := range map[float64]string{10: "", 19.9: "", 20: "The harbour master doesn't trust twenty-five lanterns."} {
		if h := l.Find("did you sleep well", upTo(pos), 1); len(h) != 1 || h[0].Before != "Good morning, everyone." || h[0].After != want {
			t.Errorf("at %v: %+v", pos, h)
		}
	}
	// Nothing about an episode that was only prefetched or not begun.
	if h := l.Find("the harbour master", nil, 5); len(h) != 0 {
		t.Errorf("%+v", h)
	}
}

func TestMarks(t *testing.T) {
	l := OpenLibrary(t.TempDir())
	k := Key{1, "1"}
	l.Save(k, model.Sub, track("“𝕏” said: Don’t touch\nthe Café, my friend!", "She borrowed 1,000 lanterns", "from the ﾔｶﾝ shop"), 100)
	heard := []Heard{{Key: k, All: true}}
	for q, want := range map[string]string{
		"touch the cafe":             "touch\nthe Café",
		"dont touch":                 "Don’t touch",
		"do not touch":               "Don’t touch",
		"touch the caf":              "touch\nthe Caf",
		"tuoch the cafe friend":      "touch\nthe Café|friend",
		"café":                       "Café",
		"one thousand lanterns":      "1,000 lanterns",
		"borrowed lanterns from the": "borrowed|lanterns",
		"やかん":                        "ﾔｶﾝ",
	} {
		h := l.Find(q, heard, 1)
		if len(h) != 1 {
			t.Errorf("%q: %+v", q, h)
			continue
		}
		units := []rune{}
		for _, r := range h[0].Cue.T { // the page counts in UTF-16 units
			if units = append(units, r); r > 0xffff {
				units = append(units, 0)
			}
		}
		var got []string
		for _, m := range h[0].Marks {
			got = append(got, string(units[m[0]:m[1]]))
		}
		if strings.Join(got, "|") != want {
			t.Errorf("%q marks %q, want %q", q, got, want)
		}
	}
}
