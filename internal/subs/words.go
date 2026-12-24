package subs

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"serifu/internal/text"
)

// tok is one word of a text. Japanese and Chinese have no spaces, so there every character is one.
type tok struct {
	from, to int // in the text, in UTF-16 units, as the page counts
	a, b     int // in the folded letters
	apos     bool
	cjk      bool
}

// split takes a text apart. The letters of each word are folded as text.Norm does, and besides: wide
// letters become narrow, narrow kana wide, katakana hiragana, and 1,000 is one number.
func split(s string, buf []byte, out []tok) ([]byte, []tok) {
	at, open := 0, false // at is in UTF-16 units. open: the last word may go on
	begin := func() {
		if !open {
			out = append(out, tok{from: at, a: len(buf)})
			open = true
		}
	}
	for i := 0; i < len(s); {
		r, n := rune(s[i]), 1
		if r >= utf8.RuneSelf {
			r, n = utf8.DecodeRuneInString(s[i:])
		}
		i += n
		wide := 1
		if r > 0xffff {
			wide = 2
		}
		if r >= 0xff01 && r <= 0xff5e {
			r -= 0xfee0
		}
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			begin()
			buf = append(buf, byte(r))
		case r >= 'A' && r <= 'Z':
			begin()
			buf = append(buf, byte(r)+32)
		case r == '\'' || r == '`' || r == '’' || r == '‘' || r == 'ʼ':
			if open {
				out[len(out)-1].apos = true
			}
			at += wide
			continue // not part of the word yet: it may be a quote mark after it
		case r == ',' && open && thousands(buf[out[len(out)-1].a:], s[i:]), unicode.Is(unicode.Mn, r):
			at += wide
			continue
		case r < utf8.RuneSelf:
			open = false
		case kana(r) || unicode.Is(unicode.Han, r):
			open = false
			begin()
			plain, more := plainKana(r, s[i:])
			i += more * len("ﾞ")
			at += wide + more
			buf = utf8.AppendRune(buf, plain)
			t := &out[len(out)-1]
			t.to, t.b, t.cjk, open = at, len(buf), true, false
			continue
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			begin()
			buf = text.AppendNorm(buf, string(r))
		default:
			open = false
		}
		at += wide
		if open {
			t := &out[len(out)-1]
			t.to, t.b = at, len(buf)
		}
	}
	return buf, out
}

// thousands says whether a comma stands inside a number.
func thousands(before []byte, after string) bool {
	digits := 0
	for digits < len(after) && after[digits] >= '0' && after[digits] <= '9' {
		digits++
	}
	return digits == 3 && isDigits(before)
}

func isDigits[T string | []byte](s T) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

func kana(r rune) bool {
	return r >= 'ぁ' && r <= 'ヿ' && r != '・' && r != '゠' || r >= 'ｦ' && r <= 'ﾝ' || r == '々'
}

// The narrow kana from ｦ to ﾝ, as the usual ones.
var wideKana = []rune("をぁぃぅぇぉゃゅょっーあいうえおかきくけこさしすせそたちつてとなにぬねのはひふへほまみむめもやゆよらりるれろわん")

// plainKana makes one kana of all the ways to write it. more is how many marks after it belong to it.
func plainKana(r rune, rest string) (_ rune, more int) {
	switch {
	case r >= 'ァ' && r <= 'ヶ':
		return r - ('ァ' - 'ぁ'), 0
	case r >= 'ｦ' && r <= 'ﾝ':
		r = wideKana[r-'ｦ']
		switch {
		case strings.HasPrefix(rest, "ﾞ") && r == 'う':
			return 'ゔ', 1
		case strings.HasPrefix(rest, "ﾞ"):
			return r + 1, 1
		case strings.HasPrefix(rest, "ﾟ"):
			return r + 2, 1
		}
	}
	return r, 0
}

// ---- what is the same in other words

// short is what short forms stand for. "|" stands between words that are both possible there.
var short = pairs(`dont do not,doesnt does not,didnt did not,isnt is not,arent are not,wasnt was not,werent were not,havent have not,
hasnt has not,hadnt had not,wouldnt would not,couldnt could not,shouldnt should not,mustnt must not,neednt need not,cannot can not,
cant can not,wont will not,aint is|am|are not,im i am,ive i have,youre you are,youve you have,youll you will,youd you would|had,
hes he is|has,hed he would|had,shes she is|has,itll it will,itd it would|had,weve we have,theyre they are,theyve they have,theyll they will,
theyd they would|had,thats that is,thatll that will,thatd that would,whats what is|has,whatll what will,whatre what are,wheres where is,
whos who is|has,wholl who will,hows how is,whens when is,whys why is,theres there is,therell there will,heres here is,lets let us,
wouldve would have,couldve could have,shouldve should have,mightve might have,mustve must have,yall you all,cmon come on,
gonna going to,wanna want to,gotta got|have to,gimme give me,lemme let me,kinda kind of,sorta sort of,outta out of,dunno do not know,
alright all right`)

// shortWithMark are words of their own without the apostrophe, so they only stand for two when it was typed.
var shortWithMark = pairs(`id i would|had,ill i will,hell he will,shell she will,shed she would|had,its it is|has,were we are,well we will,wed we would|had`)

func pairs(list string) map[string][]string {
	m := map[string][]string{}
	for e := range strings.SplitSeq(list, ",") {
		f := strings.Fields(e)
		m[f[0]] = f[1:]
	}
	return m
}

// long finds the short forms of words in a row: "do not" has "dont".
var long = func() map[string][]string {
	m := map[string][]string{}
	for _, table := range []map[string][]string{short, shortWithMark} {
		for s, parts := range table {
			all := []string{""}
			for _, p := range parts {
				var next []string
				for _, head := range all {
					for w := range strings.SplitSeq(p, "|") {
						next = append(next, strings.TrimSpace(head+" "+w))
					}
				}
				all = next
			}
			for _, a := range all {
				m[a] = append(m[a], s)
			}
		}
	}
	return m
}()

// alike are words that people mix up when they remember a line, or that are spelled in several ways.
var alike = groups(`because cause cuz coz,them em,until till til,okay ok,yes yeah yep yup,no nope nah,you ya u,mister mr,doctor dr,missus mrs,
mom mum mama,mommy mummy,dad papa,through thru,though tho,and n,bye goodbye,maybe perhaps,want wish,just only,everybody everyone,
somebody someone,anybody anyone,nobody none,these those,this that,large big,little small,shall will should,may might can could,
toward towards,around round,a an the,is was,are were,has had`)

// kin are words whose other forms follow no rule.
var kin = groups(`be am is are was were been being,do does did done doing,go goes went gone going goin,have has had having,say says said saying,
get gets got gotten getting,make makes made making,know knows knew known knowing,think thinks thought thinking,take takes took taken taking,
see sees saw seen seeing,come comes came coming,give gives gave given giving,find finds found finding,tell tells told telling,
feel feels felt feeling,leave leaves left leaving,keep keeps kept keeping,begin begins began begun beginning,run runs ran running,
bring brings brought bringing,write writes wrote written writing,sit sits sat sitting,stand stands stood standing,lose loses lost losing,
pay pays paid paying,meet meets met meeting,speak speaks spoke spoken speaking,hear hears heard hearing,hold holds held holding,
fall falls fell fallen falling,send sends sent sending,build builds built building,understand understands understood understanding,
break breaks broke broken breaking,spend spends spent spending,grow grows grew grown growing,win wins won winning,buy buys bought buying,
die dies died dying dead,lie lies lied lying,fight fights fought fighting,catch catches caught catching,eat eats ate eaten eating,
drink drinks drank drunk drinking,draw draws drew drawn drawing,forget forgets forgot forgotten forgetting,forgive forgives forgave forgiven,
steal steals stole stolen stealing,wear wears wore worn wearing,teach teaches taught teaching,sleep sleeps slept sleeping,
sell sells sold selling,choose chooses chose chosen choosing,fly flies flew flown flying,throw throws threw thrown throwing,
wake wakes woke woken waking,ride rides rode ridden riding,rise rises rose risen rising,swim swims swam swum swimming,
sing sings sang sung singing,shoot shoots shot shooting,swear swears swore sworn swearing,hide hides hid hidden hiding,
bite bites bit bitten biting,drive drives drove driven driving,tie ties tied tying,seek seeks sought seeking,blow blows blew blown blowing,
man men,woman women,child children,foot feet,tooth teeth,person people,mouse mice,life lives,wife wives,knife knives,wolf wolves,half halves,
good better best,bad worse worst,i me my mine,he him his,she her hers,we us our ours,they them their theirs,you your yours`)

func groups(list string) map[string][]string {
	m := map[string][]string{}
	for e := range strings.SplitSeq(list, ",") {
		f := strings.Fields(e)
		for _, w := range f {
			for _, x := range f {
				if x != w {
					m[w] = append(m[w], x)
				}
			}
		}
	}
	return m
}

// endings makes the words that differ from w only in how they end. Most of what it makes is no word at
// all, and the caller takes only those that somebody has said.
func endings(w string) []string {
	if len(w) < 3 || !isLatin(w) {
		return nil
	}
	stems := []string{w}
	stem := func(end, more string) {
		s, ok := strings.CutSuffix(w, end)
		if !ok || len(s) < 3 || !strings.ContainsAny(s, "aeiouy") {
			return
		}
		stems = append(stems, s+more)
		if n := len(s); more == "" && n > 3 && s[n-1] == s[n-2] {
			stems = append(stems, s[:n-1])
		}
	}
	for _, e := range []string{"ing", "ed"} {
		stem(e, "")
		stem(e, "e")
	}
	stem("ies", "y")
	stem("ied", "y")
	if !strings.HasSuffix(w, "ss") {
		stem("s", "")
	}
	for _, e := range []string{"ses", "xes", "hes", "oes", "zes"} {
		if strings.HasSuffix(w, e) {
			stem("es", "")
		}
	}
	if len(w) > 5 {
		stem("ly", "")
	}
	var out []string
	if strings.HasSuffix(w, "in") {
		out = append(out, w+"g")
	}
	for _, s := range stems {
		out = append(out, s, s+"s", s+"ing", s+"in", s+"ed", s+"ly")
		last, less := s[len(s)-1], s[:len(s)-1]
		switch last {
		case 'e':
			out = append(out, s+"d", less+"ing", less+"in")
		case 'y':
			out = append(out, less+"ies", less+"ied")
		case 's', 'x', 'h', 'o', 'z':
			out = append(out, s+"es")
		}
		if strings.IndexByte("aeiouywx", last) < 0 && strings.IndexByte("aeiou", s[len(s)-2]) >= 0 {
			d := s + string(last)
			out = append(out, d+"ing", d+"in", d+"ed")
		}
	}
	return out
}

func isLatin(w string) bool {
	for i := range len(w) {
		if w[i] < 'a' || w[i] > 'z' {
			return false
		}
	}
	return true
}

// ---- numbers

var (
	units  = strings.Fields("zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen")
	tens   = strings.Fields("- - twenty thirty forty fifty sixty seventy eighty ninety")
	places = strings.Fields("zeroth first second third fourth fifth sixth seventh eighth ninth tenth eleventh twelfth thirteenth fourteenth fifteenth sixteenth seventeenth eighteenth nineteenth")

	value, place = func() (v, p map[string]int) {
		v, p = map[string]int{}, map[string]int{}
		for n, w := range units {
			v[w], p[places[n]] = n, n
		}
		for n, w := range tens[2:] {
			v[w], p[ieth(w)] = 20+10*n, 20+10*n
		}
		return
	}()
)

func ieth(w string) string { return strings.TrimSuffix(w, "y") + "ieth" }

// spoken says a number as people do: 25, 300, 1999, 2nd, 21st. nil when it isn't one, or too large.
func spoken(s string) []string {
	n, end := s, ""
	if len(s) > 2 && !isDigits(s) {
		n, end = s[:len(s)-2], s[len(s)-2:]
	}
	if !isDigits(n) || len(n) > 6 || len(n) > 1 && n[0] == '0' {
		return nil
	}
	v, _ := strconv.Atoi(n)
	if end != "" && end != nth(v) {
		return nil
	}
	var out []string
	if end == "" && v%100 > 9 && (v > 1100 && v < 2000 || v > 2009 && v < 2100) {
		return append(small(v/100), small(v%100)...) // most likely a year
	}
	if v >= 1000 {
		out = append(small(v/1000), "thousand")
	}
	if v%1000 > 0 || v == 0 {
		out = append(out, small(v%1000)...)
	}
	if end != "" {
		last := &out[len(out)-1]
		switch x, ok := value[*last]; {
		case ok && x < 20:
			*last = places[x]
		case ok:
			*last = ieth(*last)
		default:
			*last += "th"
		}
	}
	return out
}

func small(v int) (out []string) {
	if v >= 100 {
		out = append(out, units[v/100], "hundred")
		if v %= 100; v == 0 {
			return out
		}
	}
	if v < 20 {
		return append(out, units[v])
	}
	if out = append(out, tens[v/10]); v%10 > 0 {
		out = append(out, units[v%10])
	}
	return out
}

func nth(v int) string {
	if v/10%10 != 1 && v%10 > 0 && v%10 < 4 {
		return []string{"st", "nd", "rd"}[v%10-1]
	}
	return "th"
}

// written makes digits of words like "twenty five", "nineteen ninety nine" or "second".
func written(ws []string) (string, bool) {
	total, cur, end := 0, 0, false
	for i, w := range ws {
		v, ok := value[w]
		if p, is := place[w]; is && i == len(ws)-1 {
			v, ok, end = p, true, true
		}
		switch {
		case w == "hundred" && cur < 100 && (cur > 0 || i == 0):
			cur = max(cur, 1) * 100
		case w == "thousand" && total == 0 && cur < 1000 && (cur > 0 || i == 0):
			total, cur = max(cur, 1)*1000, 0
		case ok && (i == 0 || cur%100 == 0 && (cur > 0 || total > 0) || v > 0 && v < 10 && cur%10 == 0 && cur%100 >= 20):
			cur += v
		case ok && !end && total == 0 && cur > 10 && cur < 21 && v > 9:
			cur = cur*100 + v
		default:
			return "", false
		}
	}
	s := strconv.Itoa(total + cur)
	if end {
		s += nth(total + cur)
	}
	return s, len(ws) > 0
}

// ---- how much a word tells

// often is how often people say the most common words, in ten thousand. It speaks for a library that is
// still too small to count them itself.
var often = func() map[string]float64 {
	m := map[string]float64{}
	for e := range strings.SplitSeq(`you 420,i 400,the 330,to 260,a 230,it 180,and 160,that 150,of 130,is 130,in 110,what 100,we 100,me 100,this 95,he 85,
my 85,for 85,your 75,on 75,im 75,have 75,do 70,was 70,no 70,be 70,not 65,are 65,dont 60,know 55,its 55,with 55,so 55,but 55,all 50,just 48,there 48,
here 46,they 46,like 45,get 44,can 42,if 42,right 40,go 40,out 38,up 38,about 37,at 37,him 36,oh 36,she 36,now 36,one 35,come 32,her 32,well 32,
yeah 32,how 30,will 30,want 30,got 29,think 27,good 27,see 26,did 26,who 25,let 24,youre 24,his 24,yes 23,from 23,going 22,time 21,then 20,why 20,
been 20,back 20,where 20,as 20,okay 19,us 19,them 19,thats 30,would 18,take 18,when 18,look 17,say 17,had 17,hey 16,ill 16,cant 16,or 16,some 16,
were 16,could 15,too 15,tell 14,something 14,man 14,has 14,really 14,little 13,down 13,am 12,an 12,our 12,by 12,need 12,make 11,way 11,please 10,
off 10,over 10,more 10,never 10,sorry 9,only 9,very 9,should 9,any 8,again 8,much 8,even 8,thing 8,because 8,people 8`, ",") {
		f := strings.Fields(e)
		n, _ := strconv.Atoi(f[1])
		m[f[0]] = float64(n) / 1e4
	}
	return m
}()
