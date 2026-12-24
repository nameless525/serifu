// Package text compares strings the way people do: case, accents and punctuation do not count.
package text

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// fold covers Latin-1 and the parts of Latin Extended that show up in titles and names.
var fold = func() map[rune]string {
	m := map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe", 'ø': "o", 'đ': "d", 'ð': "d", 'þ': "th", 'ł': "l", 'ı': "i", '×': "x"}
	for to, from := range map[string]string{
		"a": "àáâãäåāăą", "c": "çćĉċč", "d": "ď", "e": "èéêëēĕėęě", "g": "ĝğġģ", "h": "ĥħ", "i": "ìíîïĩīĭį",
		"j": "ĵ", "k": "ķ", "l": "ĺļľŀ", "n": "ñńņňŉ", "o": "òóôõöōŏő", "r": "ŕŗř", "s": "śŝşšș", "t": "ţťŧț",
		"u": "ùúûüũūŭůűų", "w": "ŵ", "y": "ýÿŷ", "z": "źżž",
	} {
		for _, r := range from {
			m[r] = to
		}
	}
	return m
}()

// Norm lowercases, strips accents and apostrophes, and turns every other run of punctuation or
// space into one space.
func Norm(s string) string { return string(AppendNorm(make([]byte, 0, len(s)), s)) }

// AppendNorm is Norm into an existing buffer.
func AppendNorm(b []byte, s string) []byte {
	start, gap := len(b), false
	put := func() {
		if gap && len(b) > start {
			b = append(b, ' ')
		}
		gap = false
	}
	for _, r := range s {
		if r < utf8.RuneSelf {
			switch {
			case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
				put()
				b = append(b, byte(r))
			case r >= 'A' && r <= 'Z':
				put()
				b = append(b, byte(r)+32)
			case r == '\'' || r == '`':
			default:
				gap = true
			}
			continue
		}
		r = unicode.ToLower(r)
		switch f, ok := fold[r]; {
		case ok:
			put()
			b = append(b, f...)
		case r == '’' || r == '‘' || r == 'ʼ' || unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			put()
			b = utf8.AppendRune(b, r)
		default:
			gap = true
		}
	}
	return b
}

// Similar scores two normalised strings from 0 to 1 by shared bigrams (Dice), which forgives
// word order and small spelling differences.
func Similar(a, b string) float64 {
	if a == b {
		return 1
	}
	ra, rb := []rune(strings.ReplaceAll(a, " ", "")), []rune(strings.ReplaceAll(b, " ", ""))
	if len(ra) < 2 || len(rb) < 2 {
		return 0
	}
	count := map[[2]rune]int{}
	for i := range len(ra) - 1 {
		count[[2]rune{ra[i], ra[i+1]}]++
	}
	hit := 0
	for i := range len(rb) - 1 {
		k := [2]rune{rb[i], rb[i+1]}
		if count[k] > 0 {
			count[k]--
			hit++
		}
	}
	return 2 * float64(hit) / float64(len(ra)+len(rb)-2)
}
