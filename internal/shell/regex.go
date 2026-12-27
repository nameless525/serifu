package shell

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// flavour is how a pattern is written and what it is for.
type flavour struct {
	extended bool // ERE, or else BRE with GNU's \+ \? \|
	fold     bool // letters of either case
	multi    bool // ^ and $ at every line
	escapes  bool // \n and \t mean something inside brackets, as in sed
}

var errBack = errors.New("a pattern can't refer back to itself here")

// compile turns a POSIX pattern into one of Go's. Those match in time that grows with the text and no
// faster, whatever the pattern, and with Longest they choose as POSIX says.
func compile(pattern string, f flavour) (*regexp.Regexp, error) {
	src, err := translate(pattern, f)
	if err != nil {
		return nil, err
	}
	if f.multi {
		src = "(?m)" + src
	}
	re, err := goRegexp(src, f.fold)
	if err == nil {
		re.Longest()
	}
	return re, err
}

func goRegexp(src string, fold bool) (*regexp.Regexp, error) {
	mode := "(?s)"
	if fold {
		mode = "(?si)"
	}
	re, err := regexp.Compile(mode + src)
	if err != nil {
		return nil, errors.New("this pattern can't be read: " + src)
	}
	return re, nil
}

func quoteAll(s string) string { return regexp.QuoteMeta(s) }

// translate goes through a pattern piece by piece. atom is where the last thing that can be repeated
// begins in out, or -1.
func translate(p string, f flavour) (string, error) {
	var out []byte
	atom := -1
	var open []int // where each group began
	add := func(s string) { atom = len(out); out = append(out, s...) }
	repeat := func(s string) { // a** is fine for POSIX, but not for Go
		one := append([]byte("(?:"), out[atom:]...)
		out = append(append(append(out[:atom:atom], one...), ')'), s...)
	}
	for i := 0; i < len(p); {
		c := p[i]
		op := "" // what this is, once \( and ( are the same
		n := 1
		switch {
		case c == '\\' && i+1 == len(p):
			return "", errors.New("a pattern can't end in \\")
		case c == '\\':
			e := p[i+1]
			n = 2
			switch {
			case strings.IndexByte("(){}|+?", e) >= 0:
				if f.extended {
					add(regexp.QuoteMeta(p[i+1 : i+2]))
				} else {
					op = string(e)
				}
			case e >= '1' && e <= '9':
				return "", errBack
			case e == 'n':
				add(`\n`)
			case e == 't':
				add(`\t`)
			case e == 'r':
				add(`\r`)
			case e == 'f':
				add(`\f`)
			case e == 'v':
				add(`\v`)
			case e == 'w' || e == 'W' || e == 's' || e == 'S':
				add(`\` + string(e))
			case e == 'b' || e == 'B':
				out, atom = append(out, '\\', e), -1
			case e == '<':
				out, atom = append(out, `\b`...), -1
			case e == '>':
				out, atom = append(out, `\b`...), -1
			case e == '`':
				out, atom = append(out, `\A`...), -1
			case e == '\'':
				out, atom = append(out, `\z`...), -1
			default:
				_, w := utf8.DecodeRuneInString(p[i+1:])
				n = 1 + w
				add(literal(p[i+1 : i+1+w]))
			}
		case c == '[':
			class, w, err := bracket(p[i:], f.escapes)
			if err != nil {
				return "", err
			}
			add(class)
			n = w
		case c == '.':
			add(".")
		case c == '*':
			op = "*"
		case c == '^':
			if f.extended || len(out) == 0 || endsGroup(p[:i]) {
				out, atom = append(out, '^'), -1
			} else {
				add(`\^`)
			}
		case c == '$':
			if f.extended || i+1 == len(p) || strings.HasPrefix(p[i+1:], `\)`) || strings.HasPrefix(p[i+1:], `\|`) {
				out, atom = append(out, '$'), -1
			} else {
				add(`\$`)
			}
		case f.extended && strings.IndexByte("(){}|+?", c) >= 0:
			op = string(c)
		default:
			_, w := utf8.DecodeRuneInString(p[i:])
			n = w
			add(literal(p[i : i+w]))
		}
		i += n
		switch op {
		case "":
		case "(":
			open = append(open, len(out))
			out, atom = append(out, '('), -1
		case ")":
			if len(open) == 0 {
				if !f.extended {
					return "", errors.New("there is a \\) without \\(")
				}
				add(`\)`)
				break
			}
			atom, open = open[len(open)-1], open[:len(open)-1]
			out = append(out, ')')
		case "|":
			out, atom = append(out, '|'), -1
		case "*", "+", "?":
			switch {
			case atom >= 0:
				repeat(op)
			case op == "*" || !f.extended: // with nothing before it, it stands for itself
				add(regexp.QuoteMeta(op))
			}
		case "{":
			many, w := interval(p[i:], f.extended)
			switch {
			case w > 0 && atom >= 0:
				repeat(many)
				i += w
			case f.extended:
				add(`\{`)
			default:
				return "", errors.New("there is something wrong with \\{")
			}
		case "}":
			add(`\}`)
		}
	}
	if len(open) > 0 {
		return "", errors.New("a ( is never closed")
	}
	return string(out), nil
}

// literal is a character for itself, and a byte that is no character too.
func literal(s string) string {
	if r, w := utf8.DecodeRuneInString(s); r == utf8.RuneError && w == 1 {
		return `\x{FFFD}` // what Go takes it for in the text as well
	}
	return regexp.QuoteMeta(s)
}

func endsGroup(before string) bool {
	return strings.HasSuffix(before, `\(`) || strings.HasSuffix(before, `\|`) || strings.HasSuffix(before, "\n")
}

// interval reads "2,5}" or `2,5\}`.
func interval(s string, extended bool) (many string, n int) {
	end := `\}`
	if extended {
		end = "}"
	}
	in, _, ok := strings.Cut(s, end)
	low, high, two := strings.Cut(in, ",")
	number := func(s string) bool { _, err := strconv.ParseUint(s, 10, 10); return err == nil }
	if !ok || low != "" && !number(low) || high != "" && !number(high) || low == "" && !two {
		return "", 0
	}
	if low == "" {
		low = "0"
	}
	if two {
		low += "," + high
	}
	return "{" + low + "}", len(in) + len(end)
}

var classes = map[string]string{"alpha": `\p{L}`, "upper": `\p{Lu}`, "lower": `\p{Ll}`, "alnum": `\p{L}\p{Nd}`, "space": `\s\v`,
	"blank": ` \t`, "digit": `0-9`, "xdigit": `0-9A-Fa-f`, "punct": `[:punct:]`, "cntrl": `[:cntrl:]`, "print": `\P{C}`, "graph": `[:graph:]`}

// bracket reads "[^]a-z[:space:]]" and returns how long it was.
func bracket(s string, escapes bool) (class string, n int, err error) {
	bad := errors.New("a [ is never closed")
	i := 1
	out := "["
	if i < len(s) && s[i] == '^' {
		out += "^"
		i++
	}
	one := func(s string) string {
		switch s {
		case "\n":
			return `\n`
		case `\`, "]", "[", "^", "-", "&", "~":
			return `\` + s
		}
		return literal(s)
	}
	for first := true; ; first = false {
		if i >= len(s) {
			return "", 0, bad
		}
		if s[i] == ']' && !first {
			return out + "]", i + 1, nil
		}
		if s[i] == '[' && i+1 < len(s) && strings.IndexByte(":.=", s[i+1]) >= 0 {
			name, _, ok := strings.Cut(s[i+2:], s[i+1:i+2]+"]")
			if !ok {
				return "", 0, bad
			}
			if s[i+1] != ':' {
				out += one(name)
			} else if c := classes[name]; c != "" {
				out += c
			} else {
				return "", 0, errors.New("there is no class " + name)
			}
			i += len(name) + 4
			continue
		}
		if escapes && s[i] == '\\' && i+1 < len(s) {
			if e := strings.IndexByte("ntrfv", s[i+1]); e >= 0 {
				out += `\` + s[i+1:i+2]
				i += 2
				continue
			}
		}
		_, w := utf8.DecodeRuneInString(s[i:])
		from := one(s[i : i+w])
		i += w
		if i+1 < len(s) && s[i] == '-' && s[i+1] != ']' {
			_, w := utf8.DecodeRuneInString(s[i+1:])
			out += from + "-" + one(s[i+1:i+1+w])
			i += 1 + w
			continue
		}
		out += from
	}
}
