package find

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"
)

func few(t testing.TB) *Index {
	x, err := Open(nil)
	if err != nil {
		t.Fatal(err)
	}
	x.Put(
		Doc{ID: 1, Names: []string{"Wall Town", "Kabe no Machi", "壁の町"}, Format: "TV", Year: 2010, Season: "SPRING", Eps: 12, Weight: .9, Kinds: []string{"drama", "studio:Lamp Works"}},
		Doc{ID: 2, Names: []string{"Wall Town Season 2", "Kabe no Machi 2nd Season"}, Format: "TV", Year: 2012, Season: "FALL", Eps: 24, Weight: .8, Kinds: []string{"drama"}},
		Doc{ID: 3, Names: []string{"Seven Lanterns"}, Format: "MOVIE", Year: 2012, Eps: 1, Weight: .5, Kinds: []string{"drama", "romance"}},
		Doc{ID: 4, Names: []string{"Harbor Lights"}, Format: "TV", Year: 2014, Eps: 24, Weight: .7, Kinds: []string{"romance"}})
	return x
}

func ids(a Answer) (out []int) {
	for _, h := range a.Hits {
		out = append(out, h.ID)
	}
	return
}

func first(t *testing.T, x *Index, q string, want int) Hit {
	t.Helper()
	a := x.Find(Ask{Text: q, Limit: 10})
	if len(a.Hits) == 0 || a.Hits[0].ID != want {
		t.Fatalf("%q found %v, want %d first", q, ids(a), want)
	}
	return a.Hits[0]
}

func TestSmall(t *testing.T) {
	empty, err := Open(nil)
	if err != nil {
		t.Fatal(err)
	}
	if a := empty.Find(Ask{Text: "wall", Limit: 5}); len(a.Hits)+len(a.Kinds) > 0 {
		t.Error("something in an empty index")
	}
	x := few(t)
	if h := first(t, x, "Wall Town", 1); !h.Exact || h.Score < .9 || !slices.Equal(h.Marks, [][2]int{{0, 4}, {5, 9}}) {
		t.Errorf("exact: %+v", h)
	}
	if h := first(t, x, "wal twon", 1); h.Exact || h.Score < Fits {
		t.Errorf("mistakes: %+v", h)
	}
	first(t, x, "kabenomachi", 1)
	first(t, x, "かべのまち", 1)
	first(t, x, "wall town 2", 2)
	first(t, x, "wall town second season", 2)
	if h := first(t, x, "wall town 7", 1); h.Ep != "7" {
		t.Errorf("episode: %+v", h)
	}
	if h := first(t, x, "wall town s2 e5", 2); h.Ep != "5" {
		t.Errorf("season and episode: %+v", h)
	}
	if a := x.Find(Ask{Text: "zzzzqqqq", Limit: 5}); len(a.Hits) > 0 {
		t.Errorf("rubbish found %v", ids(a))
	}
	// Who watches a show means it sooner.
	x.Put(Doc{ID: 5, Names: []string{"Harbor Nights"}, Format: "TV", Year: 2015, Weight: .7})
	for _, id := range []int{4, 5} {
		a := x.Find(Ask{Text: "harbor", Limit: 5, Mine: func(i int) float32 {
			if i == id {
				return 1
			}
			return 0
		}})
		if len(a.Hits) == 0 || a.Hits[0].ID != id {
			t.Errorf("%d is theirs, but %v", id, ids(a))
		}
	}
}

func TestPutDrop(t *testing.T) {
	x := few(t)
	x.Put(Doc{ID: 1, Names: []string{"Walled Town"}, Format: "TV", Year: 2010, Eps: 13})
	d, ok := x.Doc(1)
	if !ok || d.Names[0] != "Walled Town" || !slices.Contains(d.Names, "壁の町") || d.Eps != 13 {
		t.Fatalf("Put lost something: %+v", d)
	}
	if d.Weight != .9 || !slices.Contains(d.Kinds, "drama") {
		t.Errorf("weight and kinds should stay when nothing new is known: %+v", d)
	}
	first(t, x, "wall town", 1)
	n := 0
	for _, i := range ids(x.Find(Ask{Text: "wall town", Limit: 20})) {
		if i == 1 {
			n++
		}
	}
	if n != 1 {
		t.Errorf("there %d times", n)
	}
	x.Drop(1)
	x.Put(Doc{ID: 1, Names: []string{"Wall Town"}})
	if _, ok := x.Doc(1); ok || slices.Contains(ids(x.Find(Ask{Text: "wall town", Limit: 20})), 1) {
		t.Error("a dropped show came back")
	}
	x.Put(Doc{}, Doc{ID: -4, Names: []string{"No"}}, Doc{ID: 9}, Doc{ID: 10, Names: []string{" "}}, Doc{ID: 11, Names: []string{"\xff\xfe"}}, Doc{ID: 12, Names: []string{"!!!"}})
	first(t, x, "seven lanterns", 3)
	// Many small ones end in few segs.
	for i := range 700 {
		x.Put(Doc{ID: 1000 + i, Names: []string{fmt.Sprintf("Show %c%c%c", 'a'+i%26, 'a'+i/26, 'q')}, Weight: .1})
	}
	if n := len(x.view.Load().segs); n > 12 {
		t.Errorf("%d segs", n)
	}
	first(t, x, "harbor lights", 4)
}

func TestList(t *testing.T) {
	x := few(t)
	for _, c := range []struct {
		t    Terms
		want []int
	}{
		{Terms{Kinds: []string{"drama"}}, []int{1, 3, 2}},
		{Terms{Kinds: []string{"drama", "romance"}}, []int{3}},
		{Terms{Kinds: []string{"drama"}, YearFrom: 2012, YearTo: 2012}, []int{2, 3}},
		{Terms{Kinds: []string{"studio:lamp works"}}, []int{1}},
		{Terms{Format: "MOVIE"}, []int{3}},
		{Terms{YearFrom: 2010, YearTo: 2010, Season: "SPRING"}, []int{1}},
		{Terms{Kinds: []string{"nothing"}}, nil},
	} {
		if got := x.List(c.t); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.t, got, c.want)
		}
	}
	a := x.Find(Ask{Text: "romance 2014", Limit: 5})
	if len(a.Kinds) == 0 || a.Kinds[0].Label != "Romance, 2014" || a.Kinds[0].Count != 1 {
		t.Errorf("%+v", a.Kinds)
	}
}

func TestKinds(t *testing.T) {
	x := catalogue(t)
	for q, want := range map[string]string{
		"mappa": "By MAPPA", "ghibli": "By Studio Ghibli", "films by ghibli": "Films by Studio Ghibli", "romance 2016": "Romance, 2016", "cooking": "Cooking",
		"spring 2024": "Spring 2024", "cookng": "Cooking", "horror": "Horror",
	} {
		a := x.Find(Ask{Text: q, Limit: 5})
		if len(a.Kinds) == 0 || !strings.Contains(a.Kinds[0].Label, want) && !strings.Contains(want, a.Kinds[0].Label) {
			t.Errorf("%q: %+v, want %s", q, a.Kinds, want)
			continue
		}
		k := a.Kinds[0]
		if n := len(x.List(k.Terms)); n != k.Count || n == 0 {
			t.Errorf("%q: %d in the list, %d promised", q, n, k.Count)
		}
	}
	for _, q := range []string{"mappa", "ghibli", "cooking"} {
		if a := x.Find(Ask{Text: q, Limit: 5}); len(a.Hits) > 0 && a.Hits[0].Score >= a.Kinds[0].Score {
			t.Errorf("%q: %s (%.2f) is ahead of the kind", q, a.Hits[0].Name, a.Hits[0].Score)
		}
	}
	for _, q := range []string{"dragon bal z", "death note", "monster", "attack on titan"} {
		if a := x.Find(Ask{Text: q, Limit: 5}); len(a.Kinds) > 0 && a.Kinds[0].Score >= a.Hits[0].Score {
			t.Errorf("%q: the kind %s is ahead of the show", q, a.Kinds[0].Label)
		}
	}
}

// What must give no show, or no kind.
func TestNothing(t *testing.T) {
	x := catalogue(t)
	for _, q := range strings.Split("zzzzqqqq|qwrtpsdfg|asdf|asdfgh|hjkl|xkcdqz|best anime|new anime|sad anime|top anime|popular shows|good anime|recommended|watch anime online|best new anime|classic anime|xqzt anime|qqqq wwww|gdfkjgh dfkgjh|!!!|12345678", "|") {
		if a := x.Find(Ask{Text: q, Limit: 5}); len(a.Hits) > 0 {
			t.Errorf("%q found %s (%.2f)", q, a.Hits[0].Name, a.Hits[0].Score)
		}
	}
	for _, q := range strings.Split("best anime|new anime|sad anime|popular shows|na|with|about|dragon ball|dragon bal z|attack on titan|frieren|levi|gojo|kira|nana|naruto|asdf|anime like naruto|death note|one piece|your name|with cats and naruto|bleach|hiaku|blaech|natuto|mob psycho|wit h|by|from the|the|an|like cats naruto|steins gate|toradora|vinland|spy x family|noragami|sword art online|fairy tail", "|") {
		for _, k := range x.Find(Ask{Text: q, Limit: 5}).Kinds {
			t.Errorf("%q gave the kind %s (%.2f)", q, k.Label, k.Score)
		}
	}
	// Exactly these, and surely.
	for q, want := range map[string]string{
		"anime with cats": "Cats", "sports anime": "Sports", "isekai": "Isekai", "cooking": "Cooking", "romance": "Romance", "mappa": "By MAPPA", "good romance anime": "Romance",
		"romance anime 2016": "Romance, 2016", "best isekai": "Isekai", "anime about music": "Music", "slice of life": "Slice of life", "horror movies": "Horror, Films", "shonen": "Shounen",
	} {
		if a := x.Find(Ask{Text: q, Limit: 5}); len(a.Kinds) == 0 || a.Kinds[0].Label != want || a.Kinds[0].Score != 1 {
			t.Errorf("%q: %+v, want %s and 1", q, a.Kinds, want)
		}
	}
	// A guess, or as likely a show.
	for q, want := range map[string]string{"cookng": "Cooking", "mapa": "By MAPPA", "monster": "Monsters", "new game": "Video games", "dragon": "Dragons", "isekia": "Isekai"} {
		if a := x.Find(Ask{Text: q, Limit: 5}); len(a.Kinds) == 0 || a.Kinds[0].Label != want || a.Kinds[0].Score >= .95 {
			t.Errorf("%q: %+v, want %s below 1", q, a.Kinds, want)
		}
	}
}

func TestParts(t *testing.T) {
	x := catalogue(t)
	for q, want := range map[string]int{
		"tensura season 2": 108511, "tensura season 2 part 2": 116742, "finalseason attack on titan": 110277, "attack on titan finalseason": 110277, "attack on titan final season part 3": 146984, "attack on titan season 3 part 2": 104578, "attack on titan season 3": 99147, "attack on titan final season part 2": 131681,
		"where to watch monster": 19, "finalseason": 110277, "the m": 849, "monster where to watch": 19, "where can i watch one piece online": 21, "the anime called one punch man": 21087, "watch monster": 19, "anime like naruto": 20, "jujutsu kaisen secondseason": 145064,
		"shingeki no kyojin season 2 movie": 100465, "mushoku tensei 2": 146065, "new game": 21455, "best student council": 456,
	} {
		first(t, x, q, want)
	}
}

// While a name is being typed.
func TestBeginnings(t *testing.T) {
	x := catalogue(t)
	for q, want := range map[string][]int{
		"na": {20}, "mo": {19, 21507}, "in": {249}, "boc": {130003}, "fu": {5114}, "full": {5114, 121}, "full m": {121, 71}, "the a": {161645, 98436}, "new": {21455}, "my h": {21459}, "fr": {154587}, "at": {16498},
		"de": {1535, 101922}, "ch": {127230}, "sp": {140960}, "co": {1}, "vi": {21827, 101348}, "k": {14467}, "x": {156}, "dbz": {813}, "aot": {16498}, "sao": {11757},
	} {
		a := x.Find(Ask{Text: q, Limit: 5})
		for _, id := range want {
			if at := slices.Index(ids(a), id); at < 0 || len(want) == 1 && len(q) < 2 && at > 0 {
				d, _ := x.Doc(id)
				var got []string
				for _, h := range a.Hits {
					d, _ := x.Doc(h.ID)
					got = append(got, d.Names[0]+" by "+h.Name)
				}
				t.Errorf("%q: %s isn't there: %q", q, d.Names[0], got)
			}
		}
	}
	// A word is left over, so no kind is meant surely.
	for _, q := range []string{"a silent v", "princess mo", "dragon b", "where to watch monster", "watch monster", "spy", "demon", "cooking pa", "sword art"} {
		for _, k := range x.Find(Ask{Text: q, Limit: 5}).Kinds {
			if k.Score > .95 {
				t.Errorf("%q: %s has %.2f", q, k.Label, k.Score)
			}
		}
	}
	for _, q := range []string{"a silent", "a silent v", "princess mo", "dragon b", "romance a", "romance ani"} {
		if a := x.Find(Ask{Text: q, Limit: 5}); len(a.Kinds) > 0 && a.Kinds[0].Score > .6 {
			t.Errorf("%q: %+v", q, a.Kinds)
		}
	}
	if a := x.Find(Ask{Text: "kyoani", Limit: 5}); len(a.Kinds) == 0 || a.Kinds[0].Label != "By Kyoto Animation" {
		t.Errorf("kyoani: %+v", a.Kinds)
	}
}

// Of a series one part comes before the rest, and what is about a kind before what only has it.
func TestListOrder(t *testing.T) {
	x := catalogue(t)
	at := func(kind string, id int) int { return slices.Index(x.List(Terms{Kinds: []string{kind}}), id) }
	if a, b := at("cooking", 20923), at("cooking", 21); a < 0 || a > 5 || b < a {
		t.Errorf("cooking: Food Wars at %d, One Piece at %d", a, b)
	}
	if a, b := at("studio:mappa", 113415), at("studio:mappa", 145064); a > 3 || b < 12 {
		t.Errorf("mappa: Jujutsu Kaisen at %d, its second season at %d", a, b)
	}
}

// No kind may tell how a story turns or ends.
func TestKindsSpoilNothing(t *testing.T) {
	never := strings.Fields("death die dying dead kill murder tragedy tragic sad loop loops timeloop betrayal betray memory memories amnesia reincarnation reincarnated " +
		"identity yandere suicide sacrifice ending twist apocalypse revenge traitor incest pregnancy filler rape cheating ntr")
	seen := map[string]bool{}
	for _, k := range Sorts {
		if seen[k.Key] {
			t.Errorf("%s is there twice", k.Key)
		}
		seen[k.Key] = true
		for _, s := range append(append([]string{k.Key, k.Label}, k.Tags...), k.Words...) {
			for _, w := range Cut(s) {
				if slices.Contains(never, w) {
					t.Errorf("%s: %q tells too much", k.Key, s)
				}
			}
		}
	}
}

func TestShort(t *testing.T) {
	x := catalogue(t)
	for q, want := range map[string]int{"k": 14467, "x": 156, "ef": 2924, "nana": 877, "akira": 47, "86": 116589, "air": 101} {
		if h := first(t, x, q, want); !h.Exact {
			t.Errorf("%q isn't exact", q)
		}
	}
	// One or two letters are never corrected.
	for _, q := range []string{"q", "zq", "xj"} {
		for _, h := range x.Find(Ask{Text: q, Limit: 20}).Hits {
			if len(h.Marks) == 0 {
				continue
			}
			u := utf16.Encode([]rune(h.Name))
			if got := string(utf16.Decode(u[h.Marks[0][0]:h.Marks[0][1]])); len(got) < 3 && !strings.EqualFold(got[:1], q[:1]) {
				t.Errorf("%q was corrected to %q in %q", q, got, h.Name)
			}
		}
	}
}

func TestSure(t *testing.T) {
	x := catalogue(t)
	for _, q := range []string{"frieren", "attack on titan", "cowboy bebop", "steins gate", "fullmetal alchemst brotherhod"} {
		if a := x.Find(Ask{Text: q, Limit: 5}); a.Sure < .7 {
			t.Errorf("%q: sure %.2f", q, a.Sure)
		}
	}
	for _, q := range []string{"the", "girl", "a", "love", "qwrtpsdfg", "romance 2016", ""} {
		if a := x.Find(Ask{Text: q, Limit: 5}); a.Sure > .5 {
			t.Errorf("%q: sure %.2f", q, a.Sure)
		}
	}
	a := x.Find(Ask{Text: "watch frierne online", Limit: 5})
	if len(a.Loose) == 0 || a.Loose[0] != "Frieren" {
		t.Errorf("loose %q", a.Loose)
	}
}

func TestRate(t *testing.T) {
	for _, c := range []struct {
		q, name   string
		low, high float32
	}{
		{"levi", "Levi", .9, 1}, {"levi", "Levi Ackerman", .7, 1}, {"lvei", "Levi Ackerman", Fits, .9}, {"ackermann", "Levi Ackerman", .6, 1},
		{"hayao miyazki", "Hayao Miyazaki", .6, 1}, {"zzzzqqqq", "Levi", 0, Fits}, {"mikasa", "Levi", 0, Fits}, {"", "Levi", 0, 0},
	} {
		if got, _, _ := Rate(c.q, c.name); got < c.low || got > c.high {
			t.Errorf("%q for %q: %.2f, not %.2f to %.2f", c.q, c.name, got, c.low, c.high)
		}
	}
	_, name, marks := Rate("ribai", "Levi", "リヴァイ")
	if name != "リヴァイ" || len(marks) != 1 || marks[0] != [2]int{0, 4} {
		t.Errorf("%q %v", name, marks)
	}
	// The page counts in UTF-16.
	if _, _, m := Rate("dandy", "😀 Dandy"); len(m) != 1 || m[0] != [2]int{3, 8} {
		t.Errorf("%v", m)
	}
}

func TestWords(t *testing.T) {
	var w Words
	said := strings.Fields("thief would fifty titan titans remember remembered breakfast night knight i you the don't")
	for _, s := range said {
		w.Add([]byte(s))
	}
	near := func(q string, last bool) (out []string) {
		had := float32(0)
		for _, n := range w.Near(q, last) {
			if n.Cost < had || n.Cost > .5 {
				t.Errorf("%q: %v", q, w.Near(q, last))
			}
			had = n.Cost
			out = append(out, said[n.Word])
		}
		return
	}
	for _, c := range []struct {
		q, want string
		last    bool
	}{
		{"titan", "titan", false}, {"tiatn", "titan", false}, {"brekfast", "breakfast", false}, {"thi", "thief", true}, {"wou", "would", true},
		{"fif", "fifty", true}, {"remembr", "remember", true}, {"titna", "titan", false},
	} {
		if got := near(c.q, c.last); len(got) == 0 || got[0] != c.want {
			t.Errorf("%q: %q, want %s first", c.q, got, c.want)
		}
	}
	if got := near("remem", true); !slices.Contains(got, "remember") || !slices.Contains(got, "remembered") {
		t.Errorf("not all that go on from it: %q", got)
	}
	if got := near("remem", false); len(got) > 0 {
		t.Errorf("half a word where a whole one was typed: %q", got)
	}
	if n := w.Near("titan", false); n[0].Cost != 0 {
		t.Errorf("the same costs %v", n[0].Cost)
	}
}

func TestWeight(t *testing.T) {
	last := float32(0)
	for _, p := range []int{1, 100, 2000, 20000, 200000, 900000, math.MaxInt32} {
		w := Weight(p)
		if w < last || w > 1 {
			t.Errorf("%d: %v", p, w)
		}
		last = w
	}
	if Weight(0) != 0 || Weight(-3) != 0 {
		t.Error("unknown isn't 0")
	}
}

var hostile = []string{
	"", " ", "\x00", "\xff\xfe\xfd", "a\xffb", strings.Repeat("a", 200), strings.Repeat("ab ", 400), strings.Repeat(" ", 1000), "!?.,;:'\"()[]{}", "😀😀😀", "👨‍👩‍👧‍👦",
	strings.Repeat("進撃", 300), "\u202e\u200b\u200d", strings.Repeat("\u0301", 200), "1 2 3 4 5 6 7 8 9 10 11 12", "99999999999999999999999999", "s0e0", "season 0", "season",
	"part", "2", "s2", "-1", "% _ * \\ ' OR 1=1", "<script>", "a\tb\nc", "ⅠⅡⅢ", "½", "ﷺ", "İıſß", "ーーーー", "っっっ", "&&&&", "abcdefghij", "asdfghjklq", "final", "movie", "the the the the", "2016 2017", "season 2 season 3 part 2 part 3 ep 1 ep 2",
}

func check(t *testing.T, x *Index, q string) {
	a := x.Find(Ask{Text: q, Limit: 20})
	if len(a.Hits) > 20 || a.Sure < 0 || a.Sure > 1 || a.Sure != a.Sure {
		t.Fatalf("%q: %d hits, sure %v", q, len(a.Hits), a.Sure)
	}
	had := float32(1)
	for _, h := range a.Hits {
		if !(h.Score >= Fits && h.Score <= had) {
			t.Errorf("%q: scores aren't in order", q)
		}
		had = h.Score
		marksFit(t, q, h.Name, h.Marks)
	}
	for _, k := range a.Kinds {
		if !(k.Score >= 0 && k.Score <= 1) || k.Label == "" || k.Count < 1 {
			t.Errorf("%q: %+v", q, k)
		}
	}
	s, n, m := Rate(q, "Frieren", "葬送のフリーレン", "😀 x", q)
	if !(s >= 0 && s <= 1) {
		t.Errorf("%q: rated %v", q, s)
	}
	marksFit(t, q, n, m)
}

func marksFit(t *testing.T, q, name string, marks [][2]int) {
	n, end := len(utf16.Encode([]rune(name))), 0
	for _, m := range marks {
		if m[0] < end || m[1] <= m[0] || m[1] > n {
			t.Fatalf("%q: marks %v in %q, which is %d long", q, marks, name, n)
		}
		end = m[1]
	}
}

func TestHostile(t *testing.T) {
	x := catalogue(t)
	for _, q := range hostile {
		at := time.Now()
		check(t, x, q)
		if took := time.Since(at); took > 2*time.Second {
			t.Errorf("%.20q took %v", q, took)
		}
	}
	if a := x.Find(Ask{Text: "naruto", Limit: 0}); len(a.Hits) != 0 && len(a.Hits) > 100 {
		t.Errorf("no limit gave %d", len(a.Hits))
	}
	x.Find(Ask{Text: "naruto", Limit: -1})
	var w Words
	for _, q := range hostile {
		w.Add([]byte(q))
	}
	for _, q := range hostile {
		w.Near(q, true)
		w.Near(q, false)
	}
}

func FuzzFind(f *testing.F) {
	x := few(f)
	for _, q := range hostile {
		f.Add(q)
	}
	f.Fuzz(func(t *testing.T, q string) {
		if len(q) > 2000 {
			return
		}
		check(t, x, q)
		y, _ := Open(nil)
		y.Put(Doc{ID: 7, Names: []string{q, "Harbor"}, Weight: .5})
		check(t, y, q)
		check(t, y, "harbor")
	})
}

// FuzzOpen reads a catalogue that somebody broke.
func FuzzOpen(f *testing.F) {
	f.Add([]byte("=aa cooking\n1\tT2010W\t12\t50\t\taa\tOne\t\n+3\tM\t\t\t>1.2\tzz\tTwo\tDeux\n"))
	f.Add([]byte("x\t\t\t\t\t\t\t\n+\t\t\t\t~\ta\t\t"))
	f.Add([]byte("\t\t\t\t\t\t\t"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if x, err := Open(slices.Clone(data)); err == nil {
			check(t, x, "one 2")
		}
	})
}

func TestBrokenCatalogue(t *testing.T) {
	if len(Titles) == 0 {
		t.Skip("built apart from the catalogue")
	}
	x, err := Open(Titles[:len(Titles)/2])
	if err == nil {
		first(t, x, "naruto", 20)
	}
	Open(bytes.Repeat([]byte{0xff, '\t'}, 1000))
}

// Finds go on while shows are put in and dropped.
func TestAtOnce(t *testing.T) {
	x, err := Open(nil)
	if err != nil {
		t.Fatal(err)
	}
	x.Put(Doc{ID: 1, Names: []string{"Wall Town"}, Weight: .9})
	var wait sync.WaitGroup
	var stop atomic.Bool
	for range 4 {
		wait.Go(func() {
			for !stop.Load() {
				if a := x.Find(Ask{Text: "wall twon", Limit: 5}); len(a.Hits) == 0 || a.Hits[0].ID != 1 {
					t.Error("lost it")
					return
				}
				x.List(Terms{Kinds: []string{"drama"}})
				x.Doc(1)
			}
		})
	}
	for i := range 300 {
		x.Put(Doc{ID: 100 + i, Names: []string{fmt.Sprintf("Harbor %d", i)}, Kinds: []string{"drama", fmt.Sprint("studio:", i)}, Weight: .3})
		if i%10 == 0 {
			x.Drop(100 + i/2)
		}
	}
	stop.Store(true)
	wait.Wait()
}

func TestCatalogue(t *testing.T) {
	x := catalogue(t)
	if len(Titles) > 6<<20 {
		t.Errorf("%d bytes", len(Titles))
	}
	v := x.view.Load()
	n, famous := 0, 0
	for _, w := range v.segs[0].shows {
		n++
		if w.weight > .85 {
			famous++
		}
		if w.place == partOf && w.root == w.id {
			t.Errorf("%d is a part of itself", w.id)
		}
	}
	if n < 20000 || famous < 50 || famous > 500 {
		t.Errorf("%d shows, %d famous", n, famous)
	}
	if !bytes.Contains(Titles[:2000], []byte("Open Database License")) || !bytes.Contains(Titles[:2000], []byte("manami-project")) {
		t.Error("the licence isn't in the first lines")
	}
}

// What somebody watches comes first among equals, but never in the place of what was asked for.
func TestMineDoesNotPushIn(t *testing.T) {
	x, err := Open(Titles)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		q          string
		mine, want int
	}{{"vinland saga 2", 101348, 136430}, {"ぼっち", 161645, 130003}, {"attack on titan", 20958, 16498}, {"fate", 10087, 10087}} {
		a := x.Find(Ask{Text: c.q, Limit: 5, Mine: func(id int) float32 {
			if id == c.mine {
				return 1
			}
			return 0
		}})
		if len(a.Hits) == 0 || a.Hits[0].ID != c.want {
			t.Errorf("%q: %+v", c.q, a.Hits)
		}
	}
}
