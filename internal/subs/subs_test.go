package subs

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"serifu/internal/model"
)

func texts(c []model.Cue) string {
	var out []string
	for _, x := range c {
		out = append(out, x.T)
	}
	return strings.Join(out, "|")
}

func TestVTT(t *testing.T) {
	tr, err := Parse([]byte("\ufeffWEBVTT - hello\r\nX-TIMESTAMP-MAP=LOCAL:00:00:00.000\r\n\r\nNOTE a comment\r\n\r\nSTYLE\r\n::cue { color: red }\r\n\r\n" +
		"1\r\n00:02.500 --> 00:04.000 align:start line:90%\r\n<v Ana>Is that <b>the</b> boat?</v>\r\n\r\n" +
		"00:00:01.000 --> 00:00:02.000 line:10%\r\nUp here &amp; loud\r\n\r\n" +
		"00:00:05.000 --> 00:00:06.000\r\n<i>I never asked.</i>\r\n<i>Not once.</i>\r\n\r\n" +
		"00:00:06.050 --> 00:00:07.000\r\n<i>I never asked.</i>\r\n<i>Not once.</i>\r\n\r\n" +
		"00:00:08.000 --> 00:00:09.000\r\n♪ la la ♪\r\n\r\n" +
		"00:00:10.000 --> 00:00:09.000\r\nbackwards\r\n\r\n" +
		"00:00:11.000 --> 00:00:12.000 line:0\r\n{\\an2}Low 5 < 6\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if tr.Source != "vtt" || texts(tr.Cues) != "Up here & loud|Is that the boat?|I never asked.\nNot once.|Low 5 < 6" || texts(tr.Signs) != "♪ la la ♪" {
		t.Errorf("%s / %s", texts(tr.Cues), texts(tr.Signs))
	}
	c := tr.Cues
	if !c[0].Top || c[1].Top || c[3].Top {
		t.Errorf("top: %+v", c)
	}
	if !c[2].I || c[0].I || c[2].E != 7 {
		t.Errorf("italic or merge: %+v", c[2])
	}
}

const ass = `[Script Info]
Title: x
[V4+ Styles]
Format: Name, Fontname, Italic, Alignment
Style: Default,Arial,0,2
Style: Default-Top,Arial,0,8
Style: Thoughts,Arial,-1,2
Style: Signs,Arial,0,2
Style: OP_Romaji,Arial,0,8
Style: Subtitle,Arial,0,2
[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Comment: 0,0:00:00.00,0:00:01.00,Default,,0,0,0,,not shown
Dialogue: 0,0:00:03.00,0:00:04.50,Default,,0,0,0,,{\an8\fad(1,2)}Hello, there,\Nfriend
Dialogue: 0,0:00:01.00,0:00:02.00,Thoughts,,0,0,0,,Why now?
Dialogue: 0,0:00:05.00,0:00:06.00,Signs,,0,0,0,,Bakery
Dialogue: 0,0:00:06.00,0:00:07.00,Default,,0,0,0,,{\pos(10,20)}Harbour Rd
Dialogue: 0,0:00:07.00,0:00:08.00,OP_Romaji,,0,0,0,,{\k20}la{\k30}la
Dialogue: 0,0:00:08.00,0:00:09.00,Default,,0,0,0,,{\p1}m 0 0 l 10 10{\p0}
Dialogue: 0,0:00:09.00,0:00:10.00,Default-Top,,0,0,0,,Over here
Dialogue: 0,0:00:10.00,0:00:11.00,Subtitle,,0,0,0,,She said {\i1}no{\i0}, twice
Dialogue: 0,1:00:00.00,1:00:01.00,Default,,0,0,0,,Late
`

func TestASS(t *testing.T) {
	tr, err := Parse([]byte(strings.ReplaceAll(ass, "\n", "\r\n")))
	if err != nil {
		t.Fatal(err)
	}
	if tr.Source != "ass" || texts(tr.Cues) != "Why now?|Hello, there,\nfriend|Over here|She said no, twice|Late" || texts(tr.Signs) != "Bakery|Harbour Rd|lala" {
		t.Errorf("%q / %q", texts(tr.Cues), texts(tr.Signs))
	}
	c := tr.Cues
	if !c[0].I || !c[1].Top || !c[2].Top || c[3].I || c[4].S != 3600 {
		t.Errorf("%+v", c)
	}
}

func TestSRTAndJunk(t *testing.T) {
	tr, err := Parse([]byte("1\n00:00:01,500 --> 00:00:02,750\n{\\an8}Caf\xe9\n\n2\n00:00:03,000 --> 00:00:04,000\nBye\n"))
	if err != nil || tr.Source != "srt" || texts(tr.Cues) != "Café|Bye" || tr.Cues[0].S != 1.5 || !tr.Cues[0].Top {
		t.Errorf("%+v %v", tr, err)
	}
	u16 := []byte{0xff, 0xfe}
	for _, b := range []byte("WEBVTT\n\n00:01.000 --> 00:02.000\nwide\n") {
		u16 = append(u16, b, 0)
	}
	if tr, err := Parse(u16); err != nil || texts(tr.Cues) != "wide" {
		t.Errorf("utf-16: %+v %v", tr, err)
	}
	for _, junk := range []string{"", "<html><body>Not found</body></html>", "\xff\xd8\xff\xe0JFIF"} {
		if _, err := Parse([]byte(junk)); err == nil {
			t.Errorf("%q was accepted", junk)
		}
	}
}

func TestSignStyles(t *testing.T) {
	for name, want := range map[string]bool{"Default": false, "Default-Top": false, "Subtitle": false, "Edward": false, "Opera": false, "Main Italics": false,
		"Signs": true, "sign_top": true, "ED1": true, "OP-Kanji": true, "TitleCard": true, "Song": true, "karaoke": true, "TL Note": true} {
		if got := signStyle(name); got != want {
			t.Errorf("signStyle(%q) = %v", name, got)
		}
	}
}

func TestRibbon(t *testing.T) {
	r := Ribbon([]model.Cue{{S: 0, E: 10, T: strings.Repeat("x", 100)}, {S: 100, E: 110, T: strings.Repeat("x", 300)}}, 480)
	if len(r.Bars) != Buckets || r.Len != 480 {
		t.Fatalf("%d bars, len %v", len(r.Bars), r.Len)
	}
	if r.Bars[5] != '3' || r.Bars[105] != '9' || r.Bars[50] != '0' {
		t.Errorf("bars = %s", r.Bars[:120])
	}
	if e := Ribbon(nil, 0); e.Bars != strings.Repeat("0", Buckets) {
		t.Error("an empty ribbon is flat")
	}
	if late := Ribbon([]model.Cue{{S: 90, E: 100, T: "hi"}}, 50); late.Len != 100 || late.Bars[479] == '0' {
		t.Errorf("a cue past the end stretches it: %v", late.Len)
	}
}

func TestLineAt(t *testing.T) {
	c := []model.Cue{{S: 1, E: 2, T: "a"}, {S: 5, E: 6, T: "b"}}
	for pos, want := range map[float64]string{0: "", 1: "a", 4.9: "a", 5: "b", 99: "b"} {
		if got := LineAt(c, pos); got != want {
			t.Errorf("LineAt(%v) = %q", pos, got)
		}
	}
}

func track(lines ...string) model.CueTrack {
	t := model.CueTrack{Source: "vtt", Signs: []model.Cue{}}
	for i, l := range lines {
		t.Cues = append(t.Cues, model.Cue{S: float64(i * 10), E: float64(i*10 + 2), T: l})
	}
	return t
}

func TestFindRanking(t *testing.T) {
	l := OpenLibrary(t.TempDir())
	a, b, c := Key{1, "1"}, Key{2, "1"}, Key{3, "12.5"}
	l.Save(a, model.Sub, track("Before it.", "We should go home\nbefore dark.", "It's a home.", "Don’t say café!"), 100)
	l.Save(b, model.Sub, track("Home. I should really go.", "Go home!", "nothing"), 100)
	l.Save(c, model.Sub, track("Go home", "The homely ghost goes"), 100)
	all := []Heard{{Key: a, All: true, At: 3}, {Key: b, All: true, At: 2}, {Key: c, All: true, At: 1}}

	var got []string
	for _, h := range l.Find("GO, home", all, 10) {
		got = append(got, fmt.Sprintf("%d:%d", h.ID, h.Line))
	}
	// Whole line first (the more recent of the two), then the phrase inside a line, then the words
	// in order, then the words in any order.
	if want := "2:1 3:0 1:1 2:0"; strings.Join(got, " ") != want {
		t.Errorf("order = %v, want %s", got, want)
	}
	h := l.Find("dont say cafe", all, 10)
	if len(h) != 1 || h[0].Cue.S != 30 || h[0].Before != "It's a home." || h[0].After != "" {
		t.Errorf("%+v", h)
	}
	if h := l.Find("home before", all, 10); len(h) != 1 || h[0].Line != 1 {
		t.Errorf("across a line break: %+v", h)
	}
	if h := l.Find("say caf", all, 10); len(h) != 1 {
		t.Errorf("half a word: %+v", h)
	}
	if h := l.Find("ome", all, 10); len(h) != 0 {
		t.Errorf("the middle of a word: %+v", h)
	}
	if h := l.Find("go home", []Heard{{Key: b, Pos: 5}}, 10); len(h) != 1 || h[0].Line != 0 {
		t.Errorf("lines not reached yet must stay hidden: %+v", h)
	}
	if h := l.Find("  ?! ", all, 10); h != nil {
		t.Errorf("nothing to look for: %+v", h)
	}
}

// An episode read in both languages is searched in the subbed one, and what is shown must be of the
// same track as what was found.
func TestTwoLanguages(t *testing.T) {
	dir := t.TempDir()
	k := Key{7, "2"}
	first := OpenLibrary(dir)
	first.Save(k, model.Sub, track("One.", "The kettle whistles."), 100)
	first.Save(k, model.Dub, track("The kettle sings.", "Two."), 100)
	all := []Heard{{Key: k, All: true}}
	if h := first.Find("kettle", all, 5); len(h) != 1 || h[0].Cue.T != "The kettle sings." {
		t.Errorf("%+v", h)
	}
	l := OpenLibrary(dir)
	l.Load()
	if h := l.Find("kettle", all, 5); len(h) != 1 || h[0].Cue.T != "The kettle whistles." {
		t.Errorf("%+v", h)
	}
}

func TestLibraryReload(t *testing.T) {
	dir := t.TempDir()
	k := Key{7, "2"}
	first := OpenLibrary(dir)
	first.Save(k, model.Dub, track("The kettle whistles."), 100)
	first.Mark(k, []model.Skip{{Kind: "op", S: 1, E: 2}, {Kind: "ed", S: 3, E: 4}})

	l := OpenLibrary(dir)
	if r := l.Ribbon(k); r == nil || r.Op == nil || r.Op[1] != 2 || r.Ed[0] != 3 {
		t.Errorf("ribbon = %+v", r)
	}
	if l.Ribbon(Key{7, "3"}) != nil {
		t.Error("a ribbon from nowhere")
	}
	l.Load()
	if h := l.Find("kettle", []Heard{{Key: k, All: true}}, 5); len(h) != 1 {
		t.Errorf("%+v", h)
	}
	if got := l.LineAt(k, 50); got != "The kettle whistles." {
		t.Errorf("%q", got)
	}
}

// slow is set with -race.
var slow bool

// big is a library of 1,000 episodes with 400 lines each, which is about 60 series. People in it say some
// 25,000 different words.
//
// With -race everything takes ten times as long, so there it is a small one.
func big(b testing.TB) (*Library, []Heard) {
	r := rand.New(rand.NewPCG(1, 2))
	words := strings.Fields("the a you I to we of and it that is not what in this my have be do on me for are your know with go was he she they come here just one let all right there want time see good now how back take did they'll never wait think look people make always something nothing tomorrow morning harbour lantern river kettle umbrella window promise mountain letter forget remember quiet summer winter clock station bridge garden thunder")
	rare := make([]string, 25_000)
	parts := strings.Fields("ka ri to mo na ber sel dor win tal gre fin ho lu mar shi en ost vel ick ram pon thu")
	for i := range rare {
		for n := i + 1; n > 0; n /= len(parts) {
			rare[i] += parts[n%len(parts)]
		}
	}
	l := OpenLibrary(b.TempDir())
	var heard []Heard
	n := 1000
	if slow {
		n = 100
	}
	for e := range n {
		t := model.CueTrack{Signs: []model.Cue{}}
		for i := range 400 {
			var w []string
			for range 4 + r.IntN(8) {
				if r.IntN(10) == 0 {
					w = append(w, rare[int(float64(len(rare))*r.Float64()*r.Float64()*r.Float64())])
				} else {
					w = append(w, words[min(r.IntN(len(words)), r.IntN(len(words)))])
				}
			}
			line := strings.Join(w, " ") + "."
			if i%4 == 0 {
				line = say(r)
			}
			t.Cues = append(t.Cues, model.Cue{S: float64(i * 3), E: float64(i*3 + 2), T: line})
		}
		k := Key{e / 20, fmt.Sprint(e%20 + 1)}
		l.Save(k, model.Sub, t, 1440)
		heard = append(heard, Heard{Key: k, All: true, At: int64(e)})
	}
	return l, heard
}

func BenchmarkFind(b *testing.B) {
	l, heard := big(b)
	for _, q := range []string{"thunder", "the", "you know what", "never forget the river", "zebra", "t", "what are you going to do with the ketle tomorow",
		"i know that you will never forget what we did on the bridge that morning with my old umbrela"} {
		b.Run(strings.ReplaceAll(q, " ", "_"), func(b *testing.B) {
			for b.Loop() {
				l.Find(q, heard, 20)
			}
		})
	}
}

// The budget is 20 ms for 95 of 100 queries, in 20 MB more than the 17 MB that the text alone would take.
// What fails is ten times that, for slow machines; the numbers are printed.
func TestFindIsQuick(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	l, heard := big(t)
	dir := l.dir
	l = nil
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	l = OpenLibrary(dir)
	began := time.Now()
	l.Load()
	loaded := time.Since(began)

	r := rand.New(rand.NewPCG(3, 3))
	var took []time.Duration
	for len(took) < 400 {
		k := kinds[r.IntN(len(kinds))]
		w := wordsOf(say(r))
		if len(w) < k.least {
			continue
		}
		if q := strings.Join(k.make(r, w), " "); q != "" {
			began := time.Now()
			l.Find(q, heard, 20)
			took = append(took, time.Since(began))
		}
	}
	slices.Sort(took)
	runtime.GC()
	runtime.ReadMemStats(&after)
	held := float64(after.HeapAlloc-before.HeapAlloc) / 1e6
	t.Logf("%d episodes read in %v, %.1f MB, %d words. A search takes %v, 95 of 100 less than %v, the longest %v", len(heard), loaded.Round(time.Millisecond), held, len(l.names),
		took[200].Round(10*time.Microsecond), took[380].Round(10*time.Microsecond), took[399].Round(10*time.Microsecond))
	if took[380] > 200*time.Millisecond {
		t.Errorf("95 of 100 searches take up to %v", took[380])
	}
	if held > 37 {
		t.Errorf("the lines take %.1f MB", held)
	}
	runtime.KeepAlive(l)
}
