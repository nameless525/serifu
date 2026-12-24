package subs

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"serifu/internal/model"
)

// The lines here are made up by this file, from words and patterns written for it. None is from a show.

var vocabulary = func() map[string][]string {
	m := map[string][]string{}
	for line := range strings.Lines(`
thing: kettle lantern umbrella letter map key ladder blanket compass bucket candle drawer notebook violin helmet basket mirror ticket bicycle wallet coat hammer teapot photograph suitcase radio engine anchor sail rope necklace scarf sandwich pumpkin turnip dumpling noodle melon biscuit medicine bandage sword shield arrow crown feather whistle drum piano painting statue clock telescope magnet battery shovel broom saddle wagon raft kite puzzle diary envelope parcel stamp button needle thread glove boot apron spoon saucer jar pickle onion carrot
place: harbour station bridge garden lighthouse market library school roof cellar kitchen attic forest river mountain valley island village castle temple bakery hospital museum theatre factory tunnel desert swamp meadow orchard rooftop courtyard corridor laboratory greenhouse workshop stable ferry crossroads well tower gate shore cave cliff pond barn inn embassy arena academy observatory
who: captain teacher doctor sister brother grandmother uncle neighbour baker princess knight pirate guard stranger student witch merchant fisherman detective pilot gardener mayor thief sailor nurse cook librarian painter soldier general apprentice carpenter farmer blacksmith innkeeper messenger champion rival cousin
name: Tomoka Haruki Elsbet Rovan Mirelle Kaito Suzuha Oskar Lindiwe Bertram Yunari Fennick Aldous Chiharu Marisol Tevin
do: carry open close find follow remember forget steal repair paint borrow return bury climb clean guard sell hide watch mention answer describe borrow touch throw catch save count weigh wrap cook burn wash study trade lift push pull drag chase protect trust warn betray promise explain finish polish deliver measure sharpen examine
did: carried opened closed found followed remembered forgot stole repaired painted borrowed returned buried climbed cleaned guarded sold hid watched mentioned answered described touched threw caught saved counted weighed wrapped cooked burned washed studied traded lifted pushed pulled dragged chased protected warned promised explained finished polished delivered measured sharpened examined
doing: carrying opening closing finding following remembering forgetting stealing repairing painting borrowing returning burying climbing cleaning guarding selling hiding watching mentioning answering touching throwing catching saving counting weighing wrapping cooking burning washing studying trading lifting pushing pulling dragging chasing protecting warning explaining finishing polishing delivering measuring examining
how: quiet heavy strange broken golden ancient tiny enormous wooden frozen hungry careless brave stubborn gentle lonely dangerous useless precious ordinary crooked dusty silver bitter sweet rotten slippery invisible hollow cheerful clumsy honest jealous nervous patient selfish sleepy
number: two three four five six seven eight nine ten eleven twelve fifteen twenty thirty forty fifty twenty-five sixty-four ninety-nine
unit: days hours coins miles steps apples soldiers letters winters minutes pages boats
feeling: tired afraid proud ashamed sorry certain curious relieved furious grateful worried ready lucky lost ill bored
`) {
		kind, words, ok := strings.Cut(strings.TrimSpace(line), ": ")
		if ok {
			m[kind] = strings.Fields(words)
		}
	}
	m["when"] = strings.Split("tomorrow,yesterday,tonight,before sunrise,after the storm,in the morning,at midnight,last winter,next summer,before breakfast,every evening,on Thursday,since the festival,until spring,after school,this afternoon", ",")
	return m
}()

var patterns = strings.Split(strings.TrimSpace(`
I left the {how} {thing} at the {place} {when}.
Don't {do} the {thing}, {name}. It belongs to the {who}.
You're the only {who} who can {do} a {how} {thing}.
Why were you {doing} my {thing} in the {place}?
We'll need {number} {unit} to reach the {place}.
She {did} the {thing} and never told the {who}.
I can't {do} anything while the {who} is {doing}.
If the {who} comes back, {do} the {thing} and run.
Nobody {did} the {thing} because it was too {how}.
There's a {how} {thing} under the {place}, I'm {feeling}.
I'm not {feeling}. I'm just {doing} the {how} {thing}.
He's been {doing} that {thing} for {number} {unit}!
Do you still {do} the {thing} your {who} gave you?
{name} said the {place} would be {how} {when}.
What if the {who} isn't {how} at all?
Let's {do} the {thing} together {when}, okay?
It took {number} {unit}, but we {did} the {place}.
The {who} at the {place} is {feeling} and very {how}.
I've never {did} a {thing} as {how} as yours.
Please {do} the {who} before the {place} closes.
My {who} always {did} a {thing} {when}.
You didn't {do} the {thing}? Then who did?
They're {doing} the {place} {when}, and I'm {feeling}.
Give me {number} {unit} and a {how} {thing}.
A {how} {who} doesn't {do} the {thing} of a friend.
So this is the {place} where {name} {did} the {thing}...
Hey, {name}! Your {who} is {doing} my {thing} again!
I would {do} the whole {place} for one {how} {thing}.
We are going to {do} the {who} {when}.
Isn't that the {thing} we {did} near the {place}?
I thought the {how} {who} had {did} it {when}.
That's not a {thing}. That's my {who}!
No {who} may enter the {place} without a {thing}.
It is {how} here. Is everyone {feeling}?
Someone {did} {number} {unit} of my {thing} money.
Yes.
Wait!
What is it?
I don't know.
Are you okay?
Thank you, {name}.
The {place}?
`), "\n")

func say(r *rand.Rand) string {
	line := patterns[r.IntN(len(patterns))]
	for {
		a, b := strings.Index(line, "{"), strings.Index(line, "}")
		if a < 0 {
			break
		}
		words := vocabulary[line[a+1:b]]
		line = line[:a] + words[r.IntN(len(words))] + line[b+1:]
	}
	return strings.ToUpper(line[:1]) + line[1:]
}

// two halves of a sentence that goes over several subtitles
func apiece(line string, n int) []string {
	w := strings.Fields(line)
	var out []string
	for i := range n {
		out = append(out, strings.Join(w[len(w)*i/n:len(w)*(i+1)/n], " "))
	}
	return out
}

var japanese = strings.Split("約束の時間は明日の朝です,灯台の鍵をなくしてしまった,お祖母さんの傘はどこにある,この橋を渡ると村に着く,パン屋の主人は嘘をついている,私のヤカンを返してください,船長は嵐の中で笑っていた,庭のカボチャが光っている", ",")

type target struct {
	line string // as it was split over subtitles, "/" in between
	at   map[string]bool
}

type corpus struct {
	*Library
	heard []Heard
	lines []target
	alone map[string]map[string]bool // where a line with these words is
}

func spot(k Key, line int) string { return fmt.Sprint(k.ID, "/", k.Ep, "/", line) }

func made(t testing.TB) *corpus {
	r := rand.New(rand.NewPCG(16, 4))
	c := &corpus{Library: OpenLibrary(t.TempDir()), alone: map[string]map[string]bool{}}
	for e := range 80 {
		k := Key{100 + e/12, fmt.Sprint(e%12 + 1)}
		tr := model.CueTrack{Source: "vtt", Signs: []model.Cue{}}
		put := func(l string) int {
			n := len(tr.Cues)
			tr.Cues = append(tr.Cues, model.Cue{S: float64(n * 3), E: float64(n*3 + 2), T: l})
			return n
		}
		for len(tr.Cues) < 350 {
			line := say(r)
			parts := []string{line}
			if n := len(strings.Fields(line)); n >= 8 && r.IntN(12) == 0 {
				parts = apiece(line, 2+r.IntN(2))
			}
			first := put(parts[0])
			for _, p := range parts[1:] {
				put(p)
			}
			if c.alone[line] == nil {
				c.alone[line] = map[string]bool{}
				c.lines = append(c.lines, target{strings.Join(parts, "/"), c.alone[line]})
			}
			c.alone[line][spot(k, first)] = true
		}
		if e%10 == 3 {
			line := japanese[e/10]
			at := map[string]bool{spot(k, put(line)): true}
			c.lines = append(c.lines, target{line, at})
		}
		c.Save(k, model.Sub, tr, 1200)
		c.heard = append(c.heard, Heard{Key: k, All: true, At: int64(e)})
	}
	return c
}

// ---- mistakes

var beside = map[byte]string{'a': "sqz", 'b': "vgn", 'c': "xdv", 'd': "sfe", 'e': "wrd", 'f': "dgr", 'g': "fht", 'h': "gjy", 'i': "uok", 'j': "hku", 'k': "jli", 'l': "kop", 'm': "nj",
	'n': "bmh", 'o': "ipl", 'p': "ol", 'q': "wa", 'r': "etf", 's': "adw", 't': "ryg", 'u': "yij", 'v': "cbf", 'w': "qes", 'x': "zcs", 'y': "tuh", 'z': "xas"}

// slip makes one mistake in a word.
func slip(r *rand.Rand, w string) string {
	i := 1 + r.IntN(len(w)-1)
	switch r.IntN(5) {
	case 0: // left out
		return w[:i] + w[i+1:]
	case 1: // doubled
		return w[:i] + w[i:i+1] + w[i:]
	case 2: // swapped
		if i == len(w)-1 || w[i] == w[i+1] {
			i = 1
		}
		return w[:i] + w[i+1:i+2] + w[i:i+1] + w[i+2:]
	case 3: // the key beside it
		b := beside[w[i]]
		return w[:i] + b[r.IntN(len(b)):][:1] + w[i+1:]
	}
	return w[:i] + string(rune('a'+r.IntN(26))) + w[i+1:]
}

var little = strings.Fields("the a an to of and is was it in at that so just my your then")

func isSmall(w string) bool { return slices.Contains(little, w) }

// longWord picks a word of at least n letters, or -1.
func longWord(r *rand.Rand, w []string, n int) int {
	for range 20 {
		if i := r.IntN(len(w)); len(w[i]) >= n && isLatin(w[i]) {
			return i
		}
	}
	return -1
}

func change(r *rand.Rand, w []string, n int, f func(string) string) bool {
	i := longWord(r, w, n)
	if i < 0 {
		return false
	}
	was := w[i]
	w[i] = f(was)
	return w[i] != was
}

// kinds of queries. Each gets the plain words of a line, and gives what is typed for it, or nil when it can't
// use the line. meant is the part of the line that was meant, when that isn't all of it: every line with these
// words in it is right.
var kinds = []struct {
	name        string
	least       int // words in the line
	part        int // how many of them are used, or one more. 0 is all
	first, five float64
	make        func(r *rand.Rand, w []string) []string
}{
	{"whole line", 2, 0, 99, 100, func(r *rand.Rand, w []string) []string { return w }},
	{"part of it", 6, 4, 99, 100, func(r *rand.Rand, w []string) []string { return w }},
	{"one mistake", 4, 0, 98, 99.5, func(r *rand.Rand, w []string) []string {
		return ok(w, change(r, w, 4, func(s string) string { return slip(r, s) }))
	}},
	{"one mistake in four words", 6, 4, 95, 98, func(r *rand.Rand, w []string) []string {
		return ok(w, change(r, w, 4, func(s string) string { return slip(r, s) }))
	}},
	{"two mistakes", 6, 0, 96, 99, func(r *rand.Rand, w []string) []string {
		f := func(s string) string { return slip(r, s) }
		return ok(w, change(r, w, 4, f) && change(r, w, 4, f))
	}},
	{"another ending", 4, 0, 96, 99, func(r *rand.Rand, w []string) []string {
		for i, x := range w {
			for _, e := range []string{"ing", "ed"} {
				if s, is := strings.CutSuffix(x, e); is && len(s) > 3 {
					w[i] = s + "s"
					return w
				}
			}
		}
		return nil
	}},
	{"short forms", 4, 0, 98, 99.5, func(r *rand.Rand, w []string) []string {
		for i, x := range w {
			if p := short[x]; p != nil {
				p = slices.Clone(p)
				for i := range p {
					p[i], _, _ = strings.Cut(p[i], "|")
				}
				return slices.Concat(w[:i], p, w[i+1:])
			}
			if i+1 < len(w) && len(long[x+" "+w[i+1]]) > 0 {
				return slices.Concat(w[:i], long[x+" "+w[i+1]][:1], w[i+2:])
			}
		}
		return nil
	}},
	{"numbers in digits", 4, 0, 98, 99.5, func(r *rand.Rand, w []string) []string {
		for i := range w {
			for n := 2; n > 0; n-- {
				if i+n <= len(w) && value[w[i]] > 1 {
					if d, is := written(w[i : i+n]); is {
						return slices.Concat(w[:i], []string{d}, w[i+n:])
					}
				}
			}
		}
		return nil
	}},
	{"little words left out", 6, 0, 98, 99, func(r *rand.Rand, w []string) []string {
		out := slices.DeleteFunc(slices.Clone(w), isSmall)
		return ok(out, len(out) < len(w) && len(out) > 2)
	}},
	{"little words added", 4, 0, 96, 99, func(r *rand.Rand, w []string) []string {
		return slices.Insert(w, 1+r.IntN(len(w)-1), little[r.IntN(len(little))])
	}},
	{"one wrong word", 6, 0, 88, 95, func(r *rand.Rand, w []string) []string {
		return ok(w, change(r, w, 3, func(string) string { return another(r) }))
	}},
	{"two wrong words", 9, 0, 78, 90, func(r *rand.Rand, w []string) []string {
		f := func(string) string { return another(r) }
		return ok(w, change(r, w, 3, f) && change(r, w, 3, f))
	}},
	{"another order", 5, 0, 97, 99, func(r *rand.Rand, w []string) []string { i := 2 + r.IntN(len(w)-3); return slices.Concat(w[i:], w[:i]) }},
	{"half typed", 6, 3, 98, 99.5, func(r *rand.Rand, w []string) []string {
		last := w[len(w)-1]
		w[len(w)-1] = last[:len(last)*2/3]
		return ok(w, len(last) > 4)
	}},
	{"words joined", 4, 0, 97, 99, func(r *rand.Rand, w []string) []string {
		i := r.IntN(len(w) - 1)
		return slices.Concat(w[:i], []string{w[i] + w[i+1]}, w[i+2:])
	}},
	{"a word split", 4, 0, 98, 99.5, func(r *rand.Rand, w []string) []string {
		i := longWord(r, w, 6)
		if i < 0 {
			return nil
		}
		return slices.Concat(w[:i], []string{w[i][:3], w[i][3:]}, w[i+1:])
	}},
}

func ok(w []string, is bool) []string {
	if is {
		return w
	}
	return nil
}

func another(r *rand.Rand) string {
	k := []string{"thing", "place", "who", "do", "how", "feeling"}[r.IntN(6)]
	return vocabulary[k][r.IntN(len(vocabulary[k]))]
}

func wordsOf(line string) []string {
	buf, toks := split(line, nil, nil)
	var out []string
	for _, t := range toks {
		out = append(out, string(buf[t.a:t.b]))
	}
	return out
}

func (c *corpus) rank(q, meant string, at map[string]bool) int {
	for i, h := range c.Find(q, c.heard, 5) {
		if at[spot(h.Key, h.Line)] || strings.Contains(" "+strings.Join(wordsOf(h.Cue.T), " ")+" ", " "+meant+" ") {
			return i
		}
	}
	return -1
}

func TestQuality(t *testing.T) {
	c, most := made(t), 300
	if slow { // too few to say how good it is, but enough to run through it all
		most = 10
	}
	for _, spread := range []bool{false, true} {
		for _, k := range kinds {
			r := rand.New(rand.NewPCG(7, uint64(len(k.name))))
			var n, first, five int
			var missed []string
			for tries := 0; n < most && tries < 60000; tries++ {
				x := c.lines[r.IntN(len(c.lines))]
				if strings.Contains(x.line, "/") != spread {
					continue
				}
				w := wordsOf(strings.ReplaceAll(x.line, "/", " "))
				if len(w) < k.least || !isLatin(strings.ReplaceAll(w[0], "0", "")) || spread && k.part > 0 {
					continue
				}
				if k.part > 0 {
					n := k.part + r.IntN(2)
					i := r.IntN(len(w) - n + 1)
					w = slices.Clone(w[i : i+n])
				}
				was := strings.Join(w, " ")
				q := strings.Join(k.make(r, w), " ")
				if q == "" {
					continue
				}
				n++
				switch at := c.rank(q, was, x.at); {
				case at == 0:
					first++
					five++
				case at > 0:
					five++
				default:
					missed = append(missed, q+"  <-  "+was)
				}
			}
			if n == 0 {
				continue
			}
			a, b := 100*float64(first)/float64(n), 100*float64(five)/float64(n)
			name := k.name
			least1, least5 := k.first, k.five
			if spread {
				name, least1, least5 = name+", over subtitles", k.first-10, k.five-5
			}
			t.Logf("%-42s %4d  first %5.1f  first five %5.1f", name, n, a, b)
			if !slow && (a < least1 || b < least5) {
				t.Errorf("%s: %.1f and %.1f, and it should be %.1f and %.1f", name, a, b, least1, least5)
			}
			if testing.Verbose() && len(missed) > 0 {
				t.Logf("    missed: %s", strings.Join(missed[:min(3, len(missed))], "\n            "))
			}
		}
	}
}

// What nobody said gives nothing, whatever words it shares with what was said.
func TestNothingSilly(t *testing.T) {
	c := made(t)
	r := rand.New(rand.NewPCG(5, 5))
	var asked, silly int
	try := func(q string) {
		asked++
		h := c.Find(q, c.heard, 5)
		h = slices.DeleteFunc(h, func(h Hit) bool { // a line that has every word is no silly answer
			line := wordsOf(h.Cue.T)
			return !slices.ContainsFunc(strings.Fields(q), func(w string) bool {
				return !slices.ContainsFunc(line, func(x string) bool { return x == w || slices.Contains(endings(w), x) || slices.Contains(kin[w], x) })
			})
		})
		if len(h) > 0 {
			silly++
			if testing.Verbose() && silly%10 == 1 {
				t.Logf("%q gave %q, score %.2f", q, h[0].Cue.T, h[0].Score)
			}
		}
	}
	for _, q := range strings.Split(`the moon will not wait for you,crystal empire,attack of the paper dragons,seven ghosts,my hero school,one more duel,
blue sky academy zero,when the cicadas sing,space pirates,romance 2016,a silent song for the king,the promised kingdom,sword music online,
dragon,tokyo nights,demon hunter academy,love is a battlefield,i was reborn as a lighthouse keeper,the quintessential brides,full metal garden party`, ",") {
		try(strings.TrimSpace(q))
	}
	// Words that are all there, but were never said together.
	for range 400 {
		var w []string
		for range 2 + r.IntN(4) {
			w = append(w, another(r))
		}
		try(strings.Join(w, " "))
	}
	share := 100 * float64(silly) / float64(asked)
	t.Logf("%d queries that nobody said, %.1f percent gave a line", asked, share)
	if share > 10 {
		t.Errorf("%.1f percent gave a line", share)
	}
}

func TestJapanese(t *testing.T) {
	c := made(t)
	for q, want := range map[string]string{
		"約束":         japanese[0],
		"灯台の鍵":       japanese[1],
		"鍵をなくした":     japanese[1],
		"傘はどこ":       japanese[2],
		"ぱん屋の主人":     japanese[4],
		"ヤカンを返して":    japanese[5],
		"やかんを返してくれ":  japanese[5],
		"ﾔｶﾝを返して":    japanese[5],
		"嵐の中 船長":     japanese[6],
		"庭のカボチャが光った": japanese[7],
		"猫の手も借りたい":   "",
		"です":         japanese[0],
	} {
		h := c.Find(q, c.heard, 5)
		got := ""
		if len(h) > 0 {
			got = h[0].Cue.T
		}
		if got != want {
			t.Errorf("%s: %q, want %q", q, got, want)
		}
	}
	if h := c.Find("灯台の鍵", c.heard, 1); len(h) != 1 || fmt.Sprint(h[0].Marks) != "[[0 4]]" {
		t.Errorf("%+v", h)
	}
}

func TestNumbers(t *testing.T) {
	for in, want := range map[string]string{"2": "two", "25": "twenty five", "300": "three hundred", "1999": "nineteen ninety nine", "2nd": "second", "21st": "twenty first",
		"20th": "twentieth", "1000": "one thousand", "12500": "twelve thousand five hundred", "2nds": "", "5pm": "", "007": "", "11st": "", "0": "zero", "100th": "one hundredth"} {
		if got := strings.Join(spoken(in), " "); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
	for n := range 3000 {
		if s, ok := written(spoken(strconv.Itoa(n))); !ok || s != strconv.Itoa(n) {
			t.Errorf("%d became %q by way of %q", n, s, spoken(strconv.Itoa(n)))
		}
		if s, ok := written(spoken(strconv.Itoa(n) + nth(n))); n > 0 && n%100 != 0 && (!ok || s != strconv.Itoa(n)+nth(n)) {
			t.Errorf("%d%s became %q", n, nth(n), s)
		}
	}
	for _, in := range []string{"two three", "five hundred hundred", "the", "ten five", "second two"} {
		if s, ok := written(strings.Fields(in)); ok {
			t.Errorf("%q became %q", in, s)
		}
	}
}
