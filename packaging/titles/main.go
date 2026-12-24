// Titles makes internal/find/titles.txt, the catalogue of the search, from anime-offline-database:
//
//	go run ./packaging/titles anime-offline-database.jsonl internal/find/titles.txt
//
// The format is explained in the first lines of what it writes. With -look it prints the best known
// shows instead, to see whether the weights make sense.
package main

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"serifu/internal/find"
)

type entry struct {
	Sources     []string
	Title       string
	Type        string
	Episodes    int
	Status      string
	AnimeSeason struct {
		Season string
		Year   int
	}
	Score    struct{ Median float64 }
	Synonyms []string
	Studios  []string
	Related  []string `json:"relatedAnime"`
	Tags     []string
}

type show struct {
	entry
	id     int
	names  []name
	weight float64
	root   *show
	twin   bool // the same name as the root and not a part of it: made again
	season int
	part   int
	both   bool // the names call it part n and season n
	kinds  []string
	near   []*show
}

type name struct {
	text   string
	words  []string
	key    string // all words, by sound
	base   string // those before "season 2"
	place  find.Place
	script string
}

const head = `# Titles of anime, for the search of Serifu.
#
# Made from anime-offline-database, %s, by manami-project and those who help it:
# https://github.com/manami-project/anime-offline-database
# This file is a database derived from it, under the same licence, the Open Database License 1.0
# (https://opendatacommons.org/licenses/odbl/1-0/), its contents under the Database Contents
# License 1.0. You may copy, change and use it, if you name the source and keep the licence.
# packaging/titles in Serifu's source makes it: shows with an id at anilist.co, without those for
# adults only, and without names that add nothing to a search.
#
# A line that starts with = gives a kind its two letters. All others are shows, with tabs between:
#   1  the id at anilist.co. After a +, how much it is more than that of the last such line
#   2  T TV, M film, O OVA, N ONA, S special or music, ? unknown; the year; W P S F for winter,
#      spring, summer, fall
#   3  the number of episodes, empty when unknown
#   4  how well known it is, 0 to 99. A guess: the list doesn't say
#   5  empty for a show of its own. > for a part of the last show above that has nothing here, with
#      its season and part when they are known: >3.2. ~ for one of the same name, made again
#   6  its kinds, two letters each
#   7  the name to show, the romaji title (empty when it is the same), then other names
`

func main() {
	log.SetFlags(0)
	look := len(os.Args) == 3 && os.Args[1] == "-look"
	if len(os.Args) != 3 {
		log.Fatal("usage: titles list.jsonl titles.txt, or titles -look list.jsonl")
	}
	from := os.Args[1]
	if look {
		from = os.Args[2]
	}
	shows, about, err := read(from)
	if err != nil {
		log.Fatal(err)
	}
	for _, s := range shows {
		s.gather()
	}
	link(shows)
	for _, s := range shows {
		s.trim()
	}
	if look {
		slices.SortStableFunc(shows, func(a, b *show) int { return cmp.Compare(b.weight, a.weight) })
		for i, s := range shows {
			if i < 250 || i%500 == 0 {
				fmt.Printf("%d\t%.2f\t%d\t%s\t%s\n", i, s.weight, s.id, s.names[0].text, s.Title)
			}
		}
		return
	}
	out := write(shows, about)
	if err := os.WriteFile(os.Args[2], out, 0o644); err != nil {
		log.Fatal(err)
	}
	n := 0
	for _, s := range shows {
		n += len(s.names)
	}
	fmt.Printf("%d shows, %d names, %d bytes\n", len(shows), n, len(out))
}

func read(path string) ([]*show, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	in := bufio.NewScanner(f)
	in.Buffer(nil, 1<<24)
	about := "of an unknown day"
	var out []*show
	for in.Scan() {
		var first struct{ LastUpdate, Repository string }
		if len(out) == 0 && json.Unmarshal(in.Bytes(), &first) == nil && first.LastUpdate != "" {
			about = "week 27 of 2026 (" + first.LastUpdate + ")"
			if first.LastUpdate != "2026-07-04" {
				about = first.LastUpdate
			}
			continue
		}
		var e entry
		if err := json.Unmarshal(in.Bytes(), &e); err != nil {
			return nil, "", err
		}
		if e.adult() {
			continue
		}
		for _, u := range e.Sources {
			if id, ok := anilist(u); ok {
				out = append(out, &show{entry: e, id: id})
			}
		}
	}
	return out, about, in.Err()
}

func anilist(u string) (int, bool) {
	s, ok := strings.CutPrefix(u, "https://anilist.co/anime/")
	id, err := strconv.Atoi(s)
	return id, ok && err == nil
}

// adult is careful in both directions: these tags also sit on well known films and series that are
// merely harsh. AniList has the last word later, when it is asked for the show.
func (e *entry) adult() bool {
	has := func(t string) bool { return slices.Contains(e.Tags, t) }
	return has("hentai") || has("erotica") && (has("adult audience only") || has("pornography") || has("borderline porn")) &&
		e.Type != "TV" && len(e.Sources) < 9
}

func scriptOf(s string) string {
	for _, r := range s {
		switch {
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana):
			return "cjk"
		case r < 0x250:
		case unicode.IsLetter(r):
			for _, t := range []string{"Cyrillic", "Greek", "Hangul", "Arabic", "Hebrew", "Thai"} {
				if unicode.Is(unicode.Scripts[t], r) {
					return t
				}
			}
			return "other"
		}
	}
	return "latin"
}

func make1(s string) name {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError || r == 0xfe0e || r == 0xfe0f {
			return -1
		}
		return r
	}, strings.ReplaceAll(s, "\t", " "))), " ")
	n := name{text: s, words: find.Cut(s), script: scriptOf(s)}
	n.key = find.Sound(n.words)
	n.place = find.PlaceOf(n.words)
	n.base = find.Sound(n.words[:n.place.Base])
	return n
}

// gather puts the names in order and guesses which is English: the one anime-planet has in its
// address, since that site goes by the names of the English releases.
func (s *show) gather() {
	romaji := make1(s.Title)
	all := []name{romaji}
	slug := ""
	for _, u := range s.Sources {
		if t, ok := strings.CutPrefix(u, "https://anime-planet.com/anime/"); ok {
			slug = strings.Join(find.Cut(strings.ReplaceAll(t, "-", " ")), "")
		}
	}
	var english *name
	for _, t := range s.Synonyms {
		n := make1(t)
		if n.key == "" || utf8.RuneCountInString(n.text) > 140 {
			continue
		}
		all = append(all, n)
		if n.script == "latin" && strings.Join(n.words, "") == slug && (english == nil || neat(n.text) > neat(english.text)) {
			english = &n
		}
	}
	if english != nil && strings.Join(romaji.words, "") != slug {
		if p := english.place; p.Season > 1 && p.Base > 0 { // "Season 2" reads better than "2nd Season"
			for i, n := range all {
				if n.base == english.base && n.place.Season == p.Season && n.place.Part == p.Part && n.place.Base < len(n.words) && n.words[n.place.Base] == "season" && n.script == "latin" && neat(n.text) >= neat(english.text) {
					english = &all[i]
				}
			}
		}
		all = append([]name{*english}, all...)
	} else {
		all = append([]name{romaji}, all...)
	}
	s.names = all
	s.weight = s.known()
	s.sorts()
}

// neat prefers "Attack on Titan" to "ATTACK ON TITAN" and "attack on titan".
func neat(s string) int {
	up, low, start := 0, 0, 0
	for i, r := range s {
		if unicode.IsUpper(r) {
			up++
			if i == 0 {
				start = 1
			}
		} else if unicode.IsLower(r) {
			low++
		}
	}
	switch {
	case low == 0:
		return 0
	case up == 0:
		return 1
	}
	n := 4 + 4*start
	if strings.Contains(s, " : ") || strings.ContainsAny(s, "–|[]") {
		n -= 3
	}
	if strings.Contains(s, " - ") {
		n--
	}
	if strings.Contains(s, ": Season") {
		n -= 2
	}
	return n
}

// known stands in for popularity, which the list lacks. A show many know has been given names in
// many languages, many tags, a page on every site, and a good score.
func (s *show) known() float64 {
	scripts := map[string]bool{}
	for _, n := range s.names {
		scripts[n.script] = true
	}
	up := func(x, full float64) float64 { return math.Min(1, x/full) }
	w := .30*up(math.Log1p(float64(len(s.Synonyms))), math.Log1p(45)) +
		.27*up(float64(len(s.Tags)), 110) +
		.13*up(float64(len(scripts)-1), 7) +
		.10*up(float64(len(s.Sources)), 10) +
		.17*up(math.Max(0, s.Score.Median-5), 3.6) +
		.03*up(float64(len(s.Related)), 40)
	if s.Type == "SPECIAL" || s.Type == "UNKNOWN" {
		w *= .85
	}
	if s.Status == "UPCOMING" {
		w *= .75 // much is written about it, but nobody has seen it
	}
	return w
}

func (s *show) sorts() {
	have := map[string]bool{}
	for _, t := range s.Tags {
		have[t] = true
	}
	for _, k := range find.Sorts {
		if slices.ContainsFunc(k.Tags, func(t string) bool { return have[t] }) {
			s.kinds = append(s.kinds, k.Key)
		}
	}
	for _, t := range s.Studios {
		if k := find.StudioKind(t); k != "studio:" && k != "studio:n a" && !slices.Contains(s.kinds, k) {
			s.kinds = append(s.kinds, k)
		}
	}
}

func (s *show) when() int {
	if s.AnimeSeason.Year == 0 {
		return 1 << 20
	}
	return s.AnimeSeason.Year*4 + max(0, slices.Index([]string{"WINTER", "SPRING", "SUMMER", "FALL"}, s.AnimeSeason.Season))
}

func (s *show) long() bool { return s.Type == "TV" || s.Type == "ONA" && s.Episodes > 5 }

// starts says whether the names of b go on from a name of a: "Attack on Titan" and "Attack on Titan
// Season 2". They have to be whole words. same is for a name that is equal but for its season.
func starts(a, b *show) (ok, same bool) {
	for i, n := range a.names {
		if len(n.key) < 3 || i > 1 && n.script == "latin" && len(n.words) == 1 && len(n.key) < 5 {
			continue
		}
		for _, m := range b.names {
			if m.script != n.script {
				continue
			}
			if m.base == n.key || m.key == n.key {
				return true, true
			}
			if len(m.words) > len(n.words) && slices.Equal(m.words[:len(n.words)], n.words) {
				ok = true
			}
		}
	}
	return
}

// link finds what belongs together: shows that the list calls related and that share a name.
func link(shows []*show) {
	byID := map[int]*show{}
	for _, s := range shows {
		byID[s.id] = s
	}
	for _, s := range shows {
		for _, u := range s.Related {
			if id, ok := anilist(u); ok && byID[id] != nil && byID[id] != s {
				s.near = append(s.near, byID[id])
				byID[id].near = append(byID[id].near, s)
			}
		}
	}
	seen := map[*show]bool{}
	for _, s := range shows {
		if seen[s] {
			continue
		}
		seen[s] = true
		all := []*show{s}
		for i := 0; i < len(all); i++ {
			for _, t := range all[i].near {
				if !seen[t] {
					seen[t] = true
					all = append(all, t)
				}
			}
		}
		for len(all) > 1 && len(all) < 1500 {
			all = part(all)
		}
	}
}

// part takes the best root with all that goes on from it out of a group, and gives back the rest.
func part(all []*show) (rest []*show) {
	var root *show
	best := 0.
	var mine []*show
	for _, a := range all {
		var of []*show
		reach := 0.
		for _, b := range all {
			if ok, _ := starts(a, b); ok && b != a {
				of = append(of, b)
				reach += .5 + b.weight
			}
		}
		v := reach*2 + a.weight*3
		if !a.long() {
			v *= .6
		}
		if part, season := a.numbered(); part > 1 || season > 1 {
			v *= .3
		}
		if a.Status == "UPCOMING" {
			v *= .1
		}
		if root == nil || v > best {
			root, best, mine = a, v, of
		}
	}
	for _, m := range mine {
		m.root = root
	}
	order(root, mine)
	for _, a := range all {
		if a != root && a.root != root {
			rest = append(rest, a)
		}
	}
	return rest
}

// numbered is what the names themselves say: part, season.
func (s *show) numbered() (part, season int) {
	seasons, parts := map[int]int{}, map[int]int{}
	said, told := 0, 0 // names that say season and no part, and those that say both
	for i, n := range s.names {
		if i == 1 && n.text == s.names[0].text {
			continue
		}
		if p := n.place; p.Season > 0 {
			seasons[p.Season] += 3
			if p.Season > 1 && p.Part == 0 {
				said++
			} else if p.Season > 1 && p.Part == p.Season {
				told++
			}
		} else if p.Bare > 1 && p.Bare < 30 && s.long() {
			seasons[p.Bare]++
		}
		if p := n.place.Part; p > 0 {
			parts[p]++
		}
	}
	most := func(m map[int]int, least int) (k int) {
		for n, v := range m {
			if v >= least && (v > m[k] || v == m[k] && n < k) {
				k = n
			}
		}
		return
	}
	part, season = most(parts, 2), most(seasons, 2)
	if part == season && told < 2 { // JoJo's fifth part is its fifth season
		part, s.both = 0, part > 1 && said < 2
	}
	return
}

func order(root *show, mine []*show) {
	slices.SortStableFunc(mine, func(a, b *show) int { return cmp.Or(cmp.Compare(a.when(), b.when()), cmp.Compare(a.id, b.id)) })
	root.part, root.season = root.numbered()
	last := max(1, root.season)
	taken := map[int]bool{last: true}
	for _, m := range mine {
		m.part, m.season = m.numbered()
		if slices.Contains(root.names[0].words, strconv.Itoa(m.season)) { // Golgo 13
			m.season = 0
		}
		if !m.long() {
			if m.Type == "MOVIE" || m.Type == "SPECIAL" {
				m.part = 0
				m.season = 0
			}
			continue
		}
		_, same := starts(root, m)
		if same && m.season < 2 && m.part < 2 && m.when() != root.when() && (m.when() < root.when() || m.when() > root.when()+24) {
			m.twin = true
			m.season, m.part = 0, 0
			continue
		}
		taken[m.season] = true
	}
	// When the second season came after it, that second part was one of the first season.
	for _, m := range mine {
		if m.both && slices.ContainsFunc(mine, func(o *show) bool { return o.long() && !o.both && o.season == m.season && o.when() > m.when() }) {
			m.part, m.season = m.season, m.season-1
		}
	}
	// A season that says only the name of its story takes the number that is missing there.
	for _, m := range mine {
		if !m.long() || m.twin || m.when() <= root.when() {
			continue
		}
		if m.season > 0 {
			last = max(last, m.season)
		} else if !taken[last+1] && (taken[last+2] || m.weight > .75*root.weight && m.when() < root.when()+20) {
			last++
			taken[last] = true
			m.season = last
		}
	}
}

// plain words say what a show is, not which.
var plain = map[string]bool{"tv": true, "ova": true, "ovas": true, "ona": true, "oav": true, "oavs": true, "special": true, "specials": true,
	"movie": true, "movies": true, "film": true, "the": true, "animation": true, "anime": true, "series": true, "bonus": true, "extra": true, "extras": true}

// trim drops names that find nothing the others don't.
func (s *show) trim() {
	keep := s.names[:2:2]
	seen := map[string]bool{}
	bases := map[string]bool{}
	for _, n := range keep {
		seen[n.script+n.key], bases[n.key], bases[n.base] = true, true, true
	}
	if s.root != nil {
		for _, n := range s.root.names {
			bases[n.key], bases[n.base] = true, true
		}
	}
	for _, n := range s.names {
		if n.place.Base == len(n.words) {
			bases[n.key] = true
		}
	}
	famous := s.weight > .6
	native := false
	var sets []map[string]bool // the words of the names that stay, and of the series
	set := func(n name) {
		m := map[string]bool{}
		for _, w := range n.words {
			m[w] = true
		}
		sets = append(sets, m)
	}
	for _, n := range keep {
		set(n)
	}
	if s.root != nil {
		for _, n := range s.root.names[:min(len(s.root.names), 40)] {
			set(n)
		}
	}
	// made says that a name is only two others put together, or one of them and a word like OVA.
	made := func(n name) bool {
		if len(n.words) < 3 {
			return false
		}
		most := 0
		var one map[string]bool
		in := func(m map[string]bool) (c int) {
			for _, w := range n.words {
				if m[w] || plain[w] {
					c++
				}
			}
			return
		}
		for _, m := range sets {
			if c := in(m); c > most {
				most, one = c, m
			}
		}
		if most == len(n.words) {
			return true
		}
		return most > 0 && slices.ContainsFunc(sets, func(m map[string]bool) bool {
			for _, w := range n.words {
				if !m[w] && !one[w] && !plain[w] {
					return false
				}
			}
			return true
		})
	}
	rest := slices.Clone(s.names[2:])
	// The plainest first, so that of two that are nearly the same the plain one stays.
	rank := func(n name) int {
		r := len(n.text) / 40
		if n.script != "cjk" {
			r += 2
		}
		if n.place.Base < len(n.words) {
			r++
		}
		return r
	}
	slices.SortStableFunc(rest, func(a, b name) int { return cmp.Compare(rank(a), rank(b)) })
	first, best := -1, 0
	for i, n := range rest {
		if n.script == "cjk" {
			if j := japanese(n.text); first < 0 || j > best {
				first, best = i, j
			}
		}
	}
	if first > 0 {
		n := rest[first]
		rest = slices.Insert(slices.Delete(rest, first, first+1), 0, n)
	}
	// Of the same letters, those that are cut into the most words: Hunter x Hunter, not HUNTERxHUNTER.
	cuts := map[string]int{}
	for _, n := range rest {
		cuts[n.key] = max(cuts[n.key], len(n.words))
	}
	rest = slices.DeleteFunc(rest, func(n name) bool { return len(n.words) < cuts[n.key] && n.script == "latin" })
	// A part called only "Steins" is a piece of some longer name. It would hide the show itself.
	rest = slices.DeleteFunc(rest, func(n name) bool {
		return s.root != nil && slices.ContainsFunc(s.root.names[:2], func(r name) bool {
			return len(n.words) < len(r.words) && slices.Equal(n.words, r.words[:len(n.words)])
		})
	})
	for _, n := range rest {
		if n.script == "cjk" && !native { // the page wants one to show
			native = true
			if !seen[n.script+n.key] {
				seen[n.script+n.key], bases[n.key], bases[n.base] = true, true, true
				keep = append(keep, n)
				set(n)
			}
			continue
		}
		p := n.place
		var year int
		w := n.words
		if len(w) > 1 {
			year, _ = strconv.Atoi(w[len(w)-1])
		}
		tail := ""
		if len(w) > 1 {
			tail = w[len(w)-1]
		}
		switch {
		case seen[n.script+n.key], !famous && seen[n.key]:
			continue
		case (p.Season > 0 && (p.Season == s.season || p.Season == 1 && s.root == nil) || p.Season == 0 && p.Part > 0 && p.Part == s.part || p.Bare > 0 && p.Bare == s.season) &&
			bases[n.base] && len(w)-p.Base <= 5:
			continue
		case (year > 1950 && year < 2040 || plain[tail]) && bases[find.Sound(w[:len(w)-1])], made(n):
			continue
		}
		if s.weight < .7 && len(n.key) > 9 && slices.ContainsFunc(keep, func(k name) bool {
			return k.script == n.script && k.place.Season == p.Season && close(k.key, n.key)
		}) {
			continue
		}
		seen[n.script+n.key], seen[n.key], bases[n.base] = true, true, true
		keep = append(keep, n)
		set(n)
	}
	most := 60
	if s.weight < .6 {
		most = 4 + int(s.weight*s.weight*36)
	}
	s.names = keep[:min(len(keep), most)]
}

// japanese guesses whether a title is in Japanese and not in Chinese.
func japanese(s string) (n int) {
	for _, r := range s {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana) {
			return 2
		}
		if strings.ContainsRune(chinese, r) {
			return 0
		}
	}
	return 1
}

// Characters as only Chinese writes them, simplified or not, of those that are common in titles.
const chinese = "们这为时发对说过还没见无东乐书买云战术剑门间关兽圣块坏处备复头夺奋妈娱孙宁实宠审宪宽宾导尔尘层岁峡币师带帮庆应库废张弹强归录彻忆忧怀态总恶悬惊惧惩愿戏户执扩扫扬护报拟拥择挚挡损换掷摄摇撑敌斗显晓暂权极构枪树样桥梦检楼欢毁毕汉汤沟泪泽洁测浊济浓涛润涨渊渔满滨灭灵灾炉炼烁烂热爱爷牵狱猎玛环现电疗疯盖盗监矫码础确离种积称稳穷窃竞笔筑签简粮紧红纪级纯纳线练组细终绍经结给绝统继绩续绮维绿编缘缩网罗罚职联聪胜脑脸节苏苹莱获萝蓝虽蚀蛮蜡袭观规视觉计认讨让训议记讲许论设访诀证识诈诉词译试诗诚话诞询该详语误诱请诸课谁调谈谋谍谎谜谢谣谦谭贝贞负财责贤败货质贩贪贫购贯贵费贺贼资赌赎赏赐赖赛赢赵赶趋跃践踪车转轮软轰轻载较辅辉输辑边辽达迁迈运进远违连迟适选递逻遗邓邮郑酱释钓钟钢钥钱铁铃银锁锅错键镇镜长闪闭问闯闲闻阁阅队阳阴阵阶际陆陈险隐难雏雾韩页顶项顺须顾顿预领颖频题颜额风飞饭饮饰馆马驯驱驾骑骗鱼鲁鲜鸟鸡鸣鸭鹅鹰齐龄龙龟的你妳他她它吗呢吧啊們這個與說沒還嗎裡岛属猫个么气"

// close is for names that differ by a letter or two and in no number.
func close(a, b string) bool {
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(a)-len(b) > 2 || strings.IndexFunc(a+b, unicode.IsDigit) >= 0 {
		return false
	}
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		was := row[0]
		row[0] = i + 1
		for j := range len(b) {
			d := was
			if a[i] != b[j] {
				d = 1 + min(was, row[j], row[j+1])
			}
			was, row[j+1] = row[j+1], d
		}
	}
	return row[len(b)] <= 1+len(a)/20
}

func write(shows []*show, about string) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, head, about)
	count := map[string]int{}
	for _, s := range shows {
		for _, k := range s.kinds {
			count[k]++
		}
	}
	var kinds []string
	for k, n := range count {
		if n > 2 || !strings.HasPrefix(k, "studio:") {
			kinds = append(kinds, k)
		}
	}
	slices.SortFunc(kinds, func(a, b string) int { return cmp.Or(cmp.Compare(count[b], count[a]), strings.Compare(a, b)) })
	const abc = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	code := map[string]string{}
	for i, k := range kinds {
		code[k] = string([]byte{abc[i/52], abc[i%52]})
		fmt.Fprintf(&b, "=%s %s\n", code[k], k)
	}
	groups := map[*show][]*show{}
	var roots []*show
	for _, s := range shows {
		if s.root == nil {
			roots = append(roots, s)
		} else {
			groups[s.root] = append(groups[s.root], s)
		}
	}
	slices.SortFunc(roots, func(a, b *show) int { return cmp.Compare(a.id, b.id) })
	last := 0
	line := func(s *show, place string) {
		id := strconv.Itoa(s.id)
		if place == "" {
			id = "+" + strconv.Itoa(s.id-last)
			last = s.id
		}
		t := map[string]string{"TV": "T", "MOVIE": "M", "OVA": "O", "ONA": "N", "SPECIAL": "S"}[s.Type]
		t = cmp.Or(t, "?")
		if y := s.AnimeSeason; y.Year > 0 {
			t += strconv.Itoa(y.Year) + map[string]string{"WINTER": "W", "SPRING": "P", "SUMMER": "S", "FALL": "F"}[y.Season]
		}
		eps := ""
		if s.Episodes > 0 && !(s.Status == "ONGOING" || s.Status == "UPCOMING") {
			eps = strconv.Itoa(s.Episodes)
		}
		ks := ""
		for _, k := range s.kinds {
			ks += code[k]
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%d\t%s\t%s", id, t, eps, int(s.weight*99), place, ks)
		for i, n := range s.names {
			if i == 1 && n.text == s.names[0].text {
				n.text = ""
			}
			b.WriteString("\t" + n.text)
		}
		b.WriteByte('\n')
	}
	for _, r := range roots {
		line(r, "")
		g := groups[r]
		slices.SortStableFunc(g, func(a, b *show) int { return cmp.Or(cmp.Compare(a.when(), b.when()), cmp.Compare(a.id, b.id)) })
		for _, m := range g {
			p := ">"
			if m.twin {
				p = "~"
			} else if m.season > 0 || m.part > 0 {
				p += strconv.Itoa(m.season)
				if m.part > 0 {
					p += "." + strconv.Itoa(m.part)
				}
			}
			line(m, p)
		}
	}
	return b.Bytes()
}
