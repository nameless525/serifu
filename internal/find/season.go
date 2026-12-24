package find

import "strings"

// How a word is a number.
const (
	noNum   = iota
	digits  // 2
	nth     // 2nd, second
	spelled // two
	roman   // ii
)

var numWords = func() map[string]number {
	m := map[string]number{}
	for i, w := range strings.Fields("one two three four five six seven eight nine ten eleven twelve") {
		m[w] = number{i + 1, spelled}
	}
	for i, w := range strings.Fields("first second third fourth fifth sixth seventh eighth ninth tenth") {
		m[w] = number{i + 1, nth}
	}
	for i, w := range strings.Fields("i ii iii iv v vi vii viii ix x xi xii xiii") {
		m[w] = number{i + 1, roman}
	}
	for i, w := range strings.Fields("一 二 三 四 五 六 七 八 九 十") {
		m[w] = number{i + 1, spelled}
	}
	return m
}()

type number struct{ n, how int }

func numOf(w string) number {
	if w == "" || len(w) > 8 {
		return number{}
	}
	if w[0] < '0' || w[0] > '9' {
		return numWords[w]
	}
	n, i := 0, 0
	for ; i < len(w) && w[i] >= '0' && w[i] <= '9'; i++ {
		n = n*10 + int(w[i]-'0')
	}
	if i == len(w) {
		return number{n, digits}
	}
	if t := w[i:]; t != "st" && t != "nd" && t != "rd" && t != "th" {
		return number{} // "2movie", when two words are tried as one
	}
	return number{n, nth}
}

// parts is what the words of a name or a query say about its place in a series.
type parts struct {
	season, part, ep int
	final            bool
	mask             uint64 // the words that say it
	cut              int    // the first of them
	open             int    // the last word, when it is a bare number that may say it: its place, or -1
}

// "s" and "e" only count straight before a number, where the fold has cut "s2" in two.
var (
	seasonWords = words("season seasons s staffel saison temporada stagione sezon sezona sezonul mua series сезон ki gi 期 季")
	partWords   = words("part pt cour cours partie parte teil buchast chast bu 部")
	epWords     = words("episode episodes ep eps e epi epsiode folge episodio hua 話 话 集 hwa")
)

func words(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// split reads "season 3 part 2", "2nd season", "s3 e5", "final season", "第3期" out of words.
func split(w []string) parts {
	p := parts{cut: len(w), open: -1}
	take := func(from, to int) {
		for i := from; i <= to && i < 64; i++ {
			p.mask |= 1 << i
		}
		p.cut = min(p.cut, from)
	}
	num := func(i int) number {
		if i < 0 || i >= len(w) || i < 64 && p.mask>>i&1 != 0 {
			return number{}
		}
		return numOf(w[i])
	}
	set := func(word string, n int) bool {
		switch {
		case n < 1:
		case seasonWords[word] && p.season == 0 && n < 40:
			p.season = n
			return true
		case partWords[word] && p.part == 0 && n < 20:
			p.part = n
			return true
		case epWords[word] && p.ep == 0 && n < 5000:
			p.ep = n
			return true
		}
		return false
	}
	for i := 0; i < len(w); i++ {
		if i < 64 && p.mask>>i&1 != 0 {
			continue
		}
		s, pt, e := seasonWords[w[i]], partWords[w[i]], epWords[w[i]]
		if !s && !pt && !e {
			continue
		}
		short := len(w[i]) == 1
		if n := num(i + 1); (n.how == digits || !short && n.how != noNum && n.how != nth) && !isHanWord(w[i]) && set(w[i], n.n) {
			take(i, i+1)
			i++
			continue
		}
		if n := num(i - 1); !short && (n.how == nth || (n.how == digits || n.how == spelled) && w[i] != "series" && w[i] != "ep" && w[i] != "part" && w[i] != "mua" && w[i] != "bu") && set(w[i], n.n) {
			from := i - 1
			if from > 0 && w[from-1] == "第" {
				from--
			}
			take(from, i)
			continue
		}
		if s && i > 0 && w[i] == "season" && w[i-1] == "final" {
			p.final = true
			from := i - 1
			if from > 0 && w[from-1] == "the" {
				from--
			}
			take(from, i)
		}
	}
	if n := len(w) - 1; n > 0 && n < 64 && p.mask>>n&1 == 0 {
		if v := numOf(w[n]); v.how == digits || v.how == roman && v.n > 1 && v.n != 5 && v.n != 10 {
			p.open = n
		}
	}
	return p
}

func isHanWord(w string) bool { return len(w) >= 3 && w[0] >= 0xe3 && w[0] <= 0xf0 }
