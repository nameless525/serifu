package find

import (
	"strings"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

// Everything is compared folded: lower case, no accents, one width, and in Latin letters where a
// script has a simple way into them. So フリーレン, фрирен and frieren are a letter or two apart.
// Chinese characters stay, each as a word of its own.

const (
	gap  = " " // between two words
	none = ""  // nothing at all, as an accent or an apostrophe
)

// Letters that are others with something added.
const latin = `aªàáâãäåāăąǎǟǡǻȁȃȧḁạảấầẩẫậắằẳẵặₐⓐ bḃḅḇℬⓑ cçćĉċčḉℂℭⅽⓒ dďđḋḍḏḑḓⅾⓓð eèéêëēĕėęěȅȇȩḕḗḙḛḝẹẻẽếềểễệₑℯℰⓔəɛ
fḟℱⓕ gĝğġģǧǵḡℊⓖ hĥħȟḣḥḧḩḫẖₕℋℌℍℎⓗ iìíîïĩīĭįıǐȉȋḭḯỉịⁱℐℑⅈⅰⓘ jĵǰⅉⓙ kķǩḱḳḵₖⓚ lĺļľŀłḷḹḻḽₗℒℓⅼⓛ mḿṁṃₘℳⅿⓜ nñńņňŉǹṅṇṉṋⁿₙℕⓝ
oºòóôõöøōŏőơǒǫǭȍȏȫȭȯȱṍṏṑṓọỏốồổỗộớờởỡợₒℴⓞ pṕṗₚℙⓟ qℚⓠ rŕŗřȑȓṙṛṝṟℛℜℝⓡ sśŝşšſșṡṣṥṧṩẛₛⓢ tţťŧțṫṭṯṱẗₜⓣ
uùúûüũūŭůűųưǔǖǘǚǜȕȗṳṵṷṹṻụủứừửữựⓤ vṽṿⅴⓥ wŵẁẃẅẇẉẘⓦ xẋẍₓⅹⓧ yýÿŷȳẏẙỳỵỷỹⓨ zźżžẑẓẕℤℨⓩ 0⁰₀⓪〇 1¹₁① 2²₂② 3³₃③ 4⁴₄④ 5⁵₅⑤ 6⁶₆⑥ 7⁷₇⑦ 8⁸₈⑧ 9⁹₉⑨`

// Letters that become several, or none.
const others = `ß ss æ ae œ oe þ th ĳ ij ǆ dz ǳ dz ǉ lj ǌ nj ⅱ ii ⅲ iii ⅳ iv ⅵ vi ⅶ vii ⅷ viii ⅸ ix ⅺ xi ⅻ xii ﬀ ff ﬁ fi ﬂ fl ⑩ 10 ⑪ 11 ⑫ 12
а a б b в v г g д d е e ё e ж zh з z и i й i к k л l м m н n о o п p р r с s т t у u ф f х h ц ts ч ch ш sh щ sh ъ - ы y ь - э e ю yu я ya
і i ї i є e ґ g ў u ђ dj ј j љ lj њ nj ћ c џ dz ѓ g ќ k ѝ i
α a ά a β v γ g δ d ε e έ e ζ z η i ή i θ th ι i ί i ϊ i ΐ i κ k λ l μ m ν n ξ x ο o ό o π p ρ r σ s ς s τ t υ y ύ y ϋ y ΰ y φ f χ ch ψ ps ω o ώ o
א a ב b ג g ד d ה h ו v ז z ח ch ט t י i כ k ך k ל l מ m ם m נ n ן n ס s ע a פ p ף p צ ts ץ ts ק k ר r ש sh ת t
ا a أ a إ i آ a ء - ؤ u ئ i ب b ت t ث th ج j ح h خ kh د d ذ d ر r ز z س s ش sh ص s ض d ط t ظ z ع a غ gh ف f ق q ك k ک k گ g ل l م m ن n ه h ة a و u ي i ی i ى a پ p چ ch ژ j ڤ v ـ -
٠ 0 ١ 1 ٢ 2 ٣ 3 ٤ 4 ٥ 5 ٦ 6 ٧ 7 ٨ 8 ٩ 9
ก k ข kh ค kh ฆ kh ง ng จ ch ฉ ch ช ch ซ s ฌ ch ญ y ฎ d ฏ t ฐ th ฑ th ฒ th ณ n ด d ต t ถ th ท th ธ th น n บ b ป p ผ ph ฝ f พ ph ฟ f ภ ph ม m ย y ร r ล l ว w ศ s ษ s ส s ห h ฬ l อ o ฮ h ฤ rue
ะ a ั a า a ำ am ิ i ี i ึ ue ื ue ุ u ู u เ e แ ae โ o ใ ai ไ ai ๅ a ็ - ่ - ้ - ๊ - ๋ - ์ - ๆ - ฯ -`

const kana = `アa イi ウu エe オo カka ガga キki ギgi クku グgu ケke ゲge コko ゴgo サsa ザza シshi ジji スsu ズzu セse ゼze ソso ゾzo タta ダda チchi ヂji ツtsu ヅzu テte デde トto ドdo
ナna ニni ヌnu ネne ノno ハha バba パpa ヒhi ビbi ピpi フfu ブbu プpu ヘhe ベbe ペpe ホho ボbo ポpo マma ミmi ムmu メme モmo ヤya ユyu ヨyo ラra リri ルru レre ロro ワwa ヰi ヱe ヲwo ンn ヴvu ヵka ヶga ヮwa`

const halfKana = "ヲァィゥェォャュョッーアイウエオカキクケコサシスセソタチツテトナニヌネノハヒフヘホマミムメモヤユヨラリルレロワン"

var letters = func() map[rune]string {
	m := map[rune]string{}
	for _, w := range strings.Fields(latin) {
		for _, r := range w[1:] {
			m[r] = w[:1]
		}
	}
	f := strings.Fields(others)
	for i := 0; i+1 < len(f); i += 2 {
		r, _ := utf8.DecodeRuneInString(f[i])
		m[r] = strings.Trim(f[i+1], "-")
	}
	for _, w := range strings.Fields(kana) {
		r, n := utf8.DecodeRuneInString(w)
		m[r] = w[n:]
	}
	return m
}()

var (
	hangulFirst = strings.Split("g kk n d tt r m b pp s ss - j jj ch k t p h", " ")
	hangulThen  = strings.Split("a ae ya yae eo e yeo ye o wa wae oe yo u wo we wi yu eu ui i", " ")
	hangulLast  = strings.Split("- k k k n n n t l k m l l l p l m p p t t ng t t k t p t", " ")
)

// folded is a text cut into words. It is used again and again, to save garbage.
type folded struct {
	buf  []byte  // the words, one after the other
	ends []int32 // where each one ends in buf
	at   []int32 // for each byte of buf, where its letter is in the source. Only when asked for
	far  []int32 // and where that letter ends
	mark bool
}

func (f *folded) len() int { return len(f.ends) }
func (f *folded) from(i int) int32 {
	if i == 0 {
		return 0
	}
	return f.ends[i-1]
}

// word is only good until the next fold.
func (f *folded) word(i int) []byte { return f.buf[f.from(i):f.ends[i]] }

func (f *folded) end() {
	if n := int32(len(f.buf)); n > f.from(len(f.ends)) {
		f.ends = append(f.ends, n)
	}
}

func isHan(r rune) bool {
	return r >= 0x4e00 && r <= 0x9fff || r >= 0x3400 && r <= 0x4dbf || r == '々' || r >= 0xf900 && r <= 0xfaff || r >= 0x20000 && r <= 0x3ffff
}

const (
	cOther = iota // a gap, or the start
	cLetter
	cDigit
	cHira
	cKata
)

func (f *folded) fold(s string) {
	f.buf, f.ends, f.at, f.far = f.buf[:0], f.ends[:0], f.at[:0], f.far[:0]
	last := cOther // what the word so far ends in
	double := false
	put := func(t string, i, n int) {
		f.buf = append(f.buf, t...)
		if f.mark {
			for range len(t) {
				f.at, f.far = append(f.at, int32(i)), append(f.far, int32(i+n))
			}
		}
	}
	turn := func(to int) {
		if last != to && last != cOther {
			f.end()
			double = false
		}
		last = to
	}
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch {
			case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
				if last == cDigit && ordinal(s[i:]) && !zeroFirst(f) {
					last = cLetter // 2nd is one word
				}
				turn(cLetter)
				b := [1]byte{c | 32}
				put(unsafe.String(&b[0], 1), i, 1)
			case c >= '0' && c <= '9':
				turn(cDigit)
				put(s[i:i+1], i, 1)
			case c == '\'' || c == '`':
			case c == '&':
				turn(cOther)
				f.end()
				put("and", i, 1)
				f.end()
			case c == '@' && last == cLetter && i+1 < len(s) && (s[i+1]|32 >= 'a' && s[i+1]|32 <= 'z'):
				put("a", i, 1)
			default:
				turn(cOther)
			}
			i++
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		at := i
		i += n
		if r == utf8.RuneError && n == 1 {
			turn(cOther)
			continue
		}
		switch { // one width
		case r >= 0xff01 && r <= 0xff5e:
			r -= 0xfee0
			if r >= '0' && r <= '9' {
				turn(cDigit)
				put(string(r), at, n)
				continue
			}
			if r|32 >= 'a' && r|32 <= 'z' {
				turn(cLetter)
				put(string(r|32), at, n)
				continue
			}
			if r == '&' {
				turn(cOther)
				f.end()
				put("and", at, n)
				f.end()
				continue
			}
			turn(cOther)
			continue
		case r >= 0xff66 && r <= 0xff9d:
			r = []rune(halfKana)[r-0xff66]
			if next, m := utf8.DecodeRuneInString(s[i:]); next == 'ﾞ' || next == 'ﾟ' {
				i += m
				n += m
				if next == 'ﾞ' && r == 'ウ' {
					r = 'ヴ'
				} else {
					r += next - 'ﾞ' + 1
				}
			}
		}
		hira := r >= 'ぁ' && r <= 'ゖ'
		if hira {
			r += 'ァ' - 'ぁ'
		}
		switch {
		case r >= 'ァ' && r <= 'ヶ' || r == 'ー':
			k := cKata
			if hira || r == 'ー' && last == cHira {
				k = cHira
			}
			if r == 'ー' && last != cHira && last != cKata {
				turn(cOther)
				continue
			}
			turn(k)
			word := f.buf[f.from(len(f.ends)):]
			vowel := len(word) > 0 && isVowel(word[len(word)-1])
			small := -1
			if j := strings.IndexRune("ァィゥェォャュョ", r); j >= 0 {
				small = j / 3
			}
			switch {
			case r == 'ー': // a long sound is written in too many ways to count
			case r == 'ッ':
				double = true
			case small >= 0 && vowel:
				v := []string{"a", "i", "u", "e", "o", "ya", "yu", "yo"}[small]
				cut := word[:len(word)-1]
				if small < 5 && len(cut) == 0 { // ウィ
					if word[0] == 'u' {
						v = "w" + v
					}
				} else if small >= 5 && (strings.HasSuffix(string(cut), "sh") || strings.HasSuffix(string(cut), "ch") || strings.HasSuffix(string(cut), "j")) {
					v = v[1:]
				}
				f.buf = f.buf[:len(f.buf)-1]
				if f.mark {
					f.at, f.far = f.at[:len(f.buf)], f.far[:len(f.buf)]
				}
				put(v, at, n)
			default:
				t := letters[r]
				if small >= 0 {
					t = []string{"a", "i", "u", "e", "o", "ya", "yu", "yo"}[small]
				}
				if double && len(t) > 1 && !isVowel(t[0]) {
					put(t[:1], at, n)
				}
				double = false
				put(t, at, n)
			}
			continue
		case r >= 0xac00 && r <= 0xd7a3:
			turn(cLetter)
			k := int(r - 0xac00)
			for _, t := range [...]string{hangulFirst[k/588], hangulThen[k%588/28], hangulLast[k%28]} {
				if t != "-" {
					put(t, at, n)
				}
			}
			continue
		case isHan(r):
			turn(cOther)
			f.end()
			put(s[at:i], at, n)
			f.end()
			continue
		case r == '×':
			turn(cOther)
			f.end()
			put("x", at, n)
			f.end()
			continue
		case r == '½':
			turn(cOther)
			f.end()
			put("1", at, n)
			f.end()
			put("2", at, n)
			f.end()
			continue
		}
		r = unicode.ToLower(r)
		if t, ok := letters[r]; ok {
			if t == "" {
				continue
			}
			k := cLetter
			if t[0] <= '9' {
				k = cDigit
			}
			turn(k)
			put(t, at, n)
			continue
		}
		switch {
		case r == '’' || r == '‘' || r == 'ʼ' || r == '´' || r == 0xfe0e || r == 0xfe0f || r >= 0x300 && r < 0x370 || r == 0x3099 || r == 0x309a:
		case r >= 0x591 && r <= 0x5c7 || r >= 0x64b && r <= 0x65f: // points of Hebrew and Arabic
		case unicode.IsLetter(r) || unicode.IsMark(r) && last == cLetter:
			turn(cLetter)
			put(string(r), at, n)
		default:
			turn(cOther)
		}
	}
	f.end()
}

func isVowel(c byte) bool { return c == 'a' || c == 'e' || c == 'i' || c == 'o' || c == 'u' }

// ordinal says whether a number goes on as 1st, 2nd, 3rd, 4th.
func ordinal(s string) bool {
	if len(s) < 2 || len(s) > 2 && (s[2]|32 >= 'a' && s[2]|32 <= 'z') {
		return false
	}
	switch strings.ToLower(s[:2]) {
	case "st", "nd", "rd", "th":
		return true
	}
	return false
}

func zeroFirst(f *folded) bool { return f.buf[f.from(len(f.ends))] == '0' }

// narrow gives every letter one byte, for the measuring of distances. What is not ASCII gets one of
// 128 others, which is only good for a guess that is checked later.
func narrow(dst, w []byte) []byte {
	for i := 0; i < len(w); {
		if w[i] < utf8.RuneSelf {
			dst = append(dst, w[i])
			i++
			continue
		}
		r, n := utf8.DecodeRune(w[i:])
		i += n
		dst = append(dst, 0x80|byte(r^r>>7)&0x7f)
	}
	return dst
}

// sound writes narrow letters the way they sound to someone who knows them from hearing: Hepburn,
// Kunrei and wrong guesses come out the same.
func sound(dst, w []byte) []byte {
	start := len(dst)
	at := func(i int) byte {
		if i < len(w) {
			return w[i]
		}
		return 0
	}
	put := func(c byte) {
		if len(dst) > start && dst[len(dst)-1] == c && c > '9' {
			return
		}
		dst = append(dst, c)
	}
	for i := 0; i < len(w); i++ {
		c, n := w[i], at(i+1)
		switch c {
		case 'o':
			put('o')
			if n == 'u' || n == 'h' && !isVowel(at(i+2)) {
				i++
			}
		case 'e':
			put('e')
			if n == 'i' {
				i++
			}
		case 's':
			put('s')
			if n == 'h' || n == 'y' && isVowel(at(i+2)) {
				i++
			}
		case 'c':
			switch {
			case n == 'h':
				put('t')
				i++
			case n == 'c' && at(i+2) == 'h':
				put('t')
				i += 2
			case n == 'e' || n == 'i' || n == 'y':
				put('s')
			default:
				put('k')
			}
		case 't':
			put('t')
			switch {
			case n == 'c' && at(i+2) == 'h', n == 't' && at(i+2) == 's':
				i += 2
			case n == 's' || n == 'h' || n == 'y' && isVowel(at(i+2)):
				i++
			}
		case 'd':
			if n == 'z' || n == 'j' {
				put('z')
				i++
			} else {
				put('d')
			}
		case 'j':
			put('z')
			if n == 'y' {
				i++
			}
		case 'z':
			put('z')
			if (n == 'y' || n == 'h') && isVowel(at(i+2)) {
				i++
			}
		case 'p':
			if n == 'h' {
				put('f')
				i++
			} else {
				put('p')
			}
		case 'h':
			if n == 'u' {
				put('f')
			} else {
				put('h')
			}
		case 'w':
			if n != 'o' {
				put('w')
			}
		case 'm':
			if n == 'b' || n == 'p' {
				put('n')
			} else {
				put('m')
			}
		case 'l':
			put('r')
		case 'v':
			put('b')
		case 'q':
			put('k')
			if n == 'u' {
				i++
			}
		default:
			put(c)
		}
	}
	return dst
}
