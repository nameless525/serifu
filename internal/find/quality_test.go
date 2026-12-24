package find

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode"
)

// How good the search is, over mistakes made by a seeded generator in the names of the best known
// shows, and over a list written by hand. SERIFU_MISSES=1 prints every query that fails.

type query struct {
	text string
	want []int // any of them is right
	from string
}

type mistakes struct {
	*rand.Rand
	x     *Index
	shows []Doc
	named map[string][]int // who has a name, by its sound
}

func newMistakes(x *Index) *mistakes {
	m := &mistakes{Rand: rand.New(rand.NewPCG(7, 16)), x: x, named: map[string][]int{}}
	all := x.List(Terms{})
	known := func(id int) float32 { d, _ := x.Doc(id); return d.Weight }
	slices.SortFunc(all, func(a, b int) int { return cmp.Or(cmp.Compare(known(b), known(a)), cmp.Compare(a, b)) })
	for _, id := range all {
		d, _ := x.Doc(id)
		if len(m.shows) < 1500 {
			m.shows = append(m.shows, d)
		}
		for _, n := range d.Names {
			k := Sound(Cut(n))
			if !slices.Contains(m.named[k], id) {
				m.named[k] = append(m.named[k], id)
			}
		}
	}
	return m
}

func isLatin(s string) bool {
	for _, r := range s {
		if r > 0x24f && unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

// main is the English or the romaji name.
func (m *mistakes) main(d Doc) string { return d.Names[m.IntN(2)] }

// want are the shows that are called just that.
func (m *mistakes) want(d Doc, name string) []int {
	w := slices.Clone(m.named[Sound(Cut(name))])
	if !slices.Contains(w, d.ID) {
		w = append(w, d.ID)
	}
	return w
}

// half also takes the first of the series, when what was typed doesn't tell them apart.
func (m *mistakes) half(d Doc, typed string) []int {
	w := m.want(d, typed)
	v := m.x.view.Load()
	if _, s := v.find(int32(d.ID)); s != nil && s.root != s.id {
		if r, ok := m.x.Doc(int(s.root)); ok {
			for _, n := range r.Names {
				if strings.HasPrefix(Sound(Cut(n)), Sound(Cut(typed))) || strings.HasPrefix(Sound(Cut(typed)), Sound(Cut(n))) {
					return append(w, r.ID)
				}
			}
		}
	}
	return w
}

const keys = "qwertyuiopasdfghjklzxcvbnm"

func (m *mistakes) beside(c byte) byte {
	for range 200 {
		if o := keys[m.IntN(len(keys))]; o != c && swapCost[c][o] == .75 {
			return o
		}
	}
	return 'e'
}

// slip makes one mistake in a word of three letters or more.
func (m *mistakes) slip(s string) string {
	b := []byte(strings.ToLower(s))
	var at []int
	for i := 1; i+1 < len(b); i++ {
		letter := func(c byte) bool { return c >= 'a' && c <= 'z' }
		if letter(b[i-1]) && letter(b[i]) && letter(b[i+1]) {
			at = append(at, i)
		}
	}
	if len(at) == 0 {
		return string(b)
	}
	i := at[m.IntN(len(at))]
	switch m.IntN(5) {
	case 0: // missing
		return string(b[:i]) + string(b[i+1:])
	case 1: // doubled
		return string(b[:i]) + string(b[i]) + string(b[i:])
	case 2: // swapped
		b[i], b[i+1] = b[i+1], b[i]
		return string(b)
	case 3: // the key beside
		b[i] = m.beside(b[i])
		return string(b)
	}
	b[i] = "aeioulnrst"[m.IntN(10)] // just wrong
	return string(b)
}

var ears = []string{"ou", "o", "oo", "o", "uu", "u", "shi", "si", "tsu", "tu", "ji", "zi", "chi", "ti", "sho", "syo", "shu", "syu", "sha", "sya", "wo ", "o ", "mb", "nb", "l", "r", "v", "b", "ei", "ee", "fu", "hu", "ju", "jyu", "jo", "jyo", "cho", "tyo", "kk", "k", "tt", "t", "ck", "k", "ph", "f", "c", "k"}

func (m *mistakes) ear(s string) string {
	s = strings.ToLower(s)
	done := 0
	for _, i := range m.Perm(len(ears) / 2) {
		if a, b := ears[2*i], ears[2*i+1]; strings.Contains(s, a) {
			s = strings.Replace(s, a, b, 1+m.IntN(2))
			if done++; done == 2 {
				break
			}
		}
	}
	return s
}

func (m *mistakes) shuffle(s string) (string, string) {
	w := strings.Fields(strings.ToLower(s))
	kind := m.IntN(4)
	if len(w) < 2 && kind != 3 {
		if len(s) < 6 {
			return s, "as it is"
		}
		i := 2 + m.IntN(len(s)-4)
		return s[:i] + " " + s[i:], "split"
	}
	switch kind {
	case 0:
		i := m.IntN(len(w) - 1)
		w[i] += w[i+1]
		return strings.Join(slices.Delete(w, i+1, i+2), " "), "joined"
	case 1:
		i := m.IntN(len(w) - 1)
		w[i], w[i+1] = w[i+1], w[i]
		return strings.Join(w, " "), "order"
	case 2:
		long := 0
		for i := range w {
			if len(w[i]) > len(w[long]) {
				long = i
			}
		}
		if len(w[long]) > 5 {
			w[long] = w[long][:3] + " " + w[long][3:]
			return strings.Join(w, " "), "split"
		}
	}
	return []string{"watch %s", "%s anime", "%s online free", "the anime %s", "%s english dub", "%s eng sub", "watch %s online"}[m.IntN(7)], "added"
}

func (m *mistakes) make(kind string) (out []query) {
	each := func(f func(d Doc) (string, []int, string)) {
		for _, d := range m.shows {
			if q, want, from := f(d); q != "" {
				out = append(out, query{q, want, from})
			}
		}
	}
	latin := func(d Doc, least int) string {
		n := m.main(d)
		if !isLatin(n) || len(n) > 60 || len(Cut(n)) == 0 || len(strings.Join(Cut(n), "")) < least {
			return ""
		}
		return n
	}
	switch kind {
	case "exact":
		each(func(d Doc) (string, []int, string) {
			n := d.Names[m.IntN(len(d.Names))]
			return n, m.want(d, n), n
		})
	case "one", "two":
		each(func(d Doc) (string, []int, string) {
			least := 5
			if kind == "two" {
				least = 9
			}
			n := latin(d, least)
			if n == "" {
				return "", nil, ""
			}
			q := m.slip(n)
			if kind == "two" {
				q = m.slip(q)
			}
			return q, m.want(d, n), n
		})
	case "half":
		each(func(d Doc) (string, []int, string) {
			n := latin(d, 6)
			if n == "" {
				return "", nil, ""
			}
			q := strings.ToLower(strings.TrimSpace(n[:len(n)*2/3]))
			return strings.ToValidUTF8(q, ""), m.half(d, strings.ToValidUTF8(q, "")), n
		})
	case "words":
		each(func(d Doc) (string, []int, string) {
			n := latin(d, 4)
			if n == "" {
				return "", nil, ""
			}
			q, how := m.shuffle(n)
			if how == "added" {
				q = fmt.Sprintf(q, strings.ToLower(n))
			}
			return q, m.want(d, n), how + ": " + n
		})
	case "ear":
		each(func(d Doc) (string, []int, string) {
			n := d.Names[1]
			if !isLatin(n) || len(n) > 60 || len(n) < 5 {
				return "", nil, ""
			}
			return m.ear(n), m.want(d, n), n
		})
	case "seasons":
		v := m.x.view.Load()
		each(func(d Doc) (string, []int, string) {
			_, s := v.find(int32(d.ID))
			if s.season < 2 || s.place != partOf || !isLong(s) || s.format == 4 {
				return "", nil, ""
			}
			root, ok := m.x.Doc(int(s.root))
			if !ok {
				return "", nil, ""
			}
			n := m.main(root)
			if !isLatin(n) || len(n) > 50 {
				return "", nil, ""
			}
			q := fmt.Sprintf([]string{"%s season %d", "%s s%d", "%s %d", "%s season%d"}[m.IntN(4)], strings.ToLower(n), s.season)
			switch {
			case s.season < 6 && m.IntN(4) == 0:
				q = strings.ToLower(n) + " " + []string{"", "", "second", "third", "fourth", "fifth"}[s.season] + " season"
			case s.season < 5 && m.IntN(5) == 0:
				q = strings.ToLower(n) + " " + []string{"", "", "ii", "iii", "iv"}[s.season]
			}
			// A season in two parts is right with either.
			want := []int{d.ID}
			for _, f := range v.family[s.root] {
				if o := &v.segs[f.seg].shows[f.doc]; o.season == s.season && isLong(o) {
					want = append(want, int(o.id))
				}
			}
			return q, append(want, m.named[Sound(Cut(q))]...), d.Names[0]
		})
	}
	return out
}

// every says which share of the made queries is asked.
var every = 1

func measure(x *Index, qs []query) (first, five float64, misses []string) {
	found := make([]Answer, len(qs))
	var wait sync.WaitGroup
	for n := range runtime.GOMAXPROCS(0) {
		wait.Go(func() {
			for i := n; i < len(qs); i += runtime.GOMAXPROCS(0) {
				found[i] = x.Find(Ask{Text: qs[i].text, Limit: 5})
			}
		})
	}
	wait.Wait()
	for i, q := range qs {
		a := found[i]
		at := slices.IndexFunc(a.Hits, func(h Hit) bool { return slices.Contains(q.want, h.ID) })
		if at == 0 {
			first++
		}
		if at >= 0 {
			five++
		}
		if at != 0 {
			s := fmt.Sprintf("%-50q %-50s", q.text, q.from)
			for _, h := range a.Hits[:min(2, len(a.Hits))] {
				s += fmt.Sprintf(" %.2f %s;", h.Score, h.Name)
			}
			misses = append(misses, fmt.Sprintf("%2d %s", at+1, s))
		}
	}
	n := float64(max(1, len(qs)))
	return first / n * 100, five / n * 100, misses
}

func TestQuality(t *testing.T) {
	x := catalogue(t)
	m := newMistakes(x)
	for _, k := range []struct {
		kind, label string
		first, five float64
	}{
		{"exact", "Exact names, any language", 97, 99.5},
		{"one", "One mistake", 92, 98},
		{"two", "Two mistakes, 9 letters or more", 85, 95},
		{"half", "Half typed (two thirds of the name)", 85, 96},
		{"words", "Joined, split, other order, words added", 93, 98},
		{"ear", "By ear (other romanisations)", 85, 95},
		{"seasons", "Seasons and parts", 90, 97},
		{"hand", "Written by hand", 95, 98},
	} {
		var qs []query
		if k.kind == "hand" {
			qs = byHand(t)
		} else {
			n := 0
			qs = slices.DeleteFunc(m.make(k.kind), func(query) bool { n++; return n%every != 0 })
		}
		first, five, misses := measure(x, qs)
		t.Logf("%-42s %5d queries  first %5.1f %% (%g)  first five %5.1f %% (%g)", k.label, len(qs), first, k.first, five, k.five)
		if w := os.Getenv("SERIFU_MISSES"); w == "1" || w == k.kind {
			for _, s := range misses {
				t.Log("   " + s)
			}
		}
		if first < k.first || five < k.five {
			t.Errorf("%s fell below its bar", k.label)
		}
	}
}

func byHand(t *testing.T) (out []query) {
	data, err := os.ReadFile("testdata/queries.txt")
	if err != nil {
		t.Fatal(err)
	}
	for l := range strings.Lines(string(data)) {
		f := strings.Split(strings.TrimSpace(l), " | ")
		if l[0] == '#' || len(f) != 3 {
			continue
		}
		q := query{text: f[0], from: f[2]}
		for _, s := range strings.Fields(f[1]) {
			id, err := strconv.Atoi(s)
			if err != nil {
				t.Fatal(l)
			}
			q.want = append(q.want, id)
		}
		out = append(out, q)
	}
	return out
}
