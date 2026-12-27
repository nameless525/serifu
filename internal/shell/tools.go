package shell

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"serifu/internal/host"
)

// tools are what the script finds without anyone's help.
var tools map[string]Program

func init() {
	tools = map[string]Program{
		"sed": sed, "grep": grep, "egrep": grep, "fgrep": grep,
		"cat": cat, "cut": cut, "tr": tr, "head": head, "tail": tail, "sort": sorted, "uniq": uniq, "nl": nl, "wc": wc, "tee": tee,
		"rm": rm, "mv": mv, "mkdir": mkdir, "touch": touch, "mktemp": mktemp, "basename": base, "dirname": dir,
		"date": date, "sleep": sleep, "uname": uname, "base64": base64Tool, "seq": seq,
		"tput":   func(context.Context, Call) int { return 1 }, // there is no terminal
		testName: func(_ context.Context, c Call) int { return c.test() },
	}
}

// ---- reading options and files

type option struct{ name, value string }

func hasOption(o []option, name string) bool {
	return slices.ContainsFunc(o, func(x option) bool { return x.name == name })
}

// options reads a command line as getopt does: "nEe:" has one with a value. Options may come after names.
func options(args []string, short string, long map[string]string) (out []option, rest []string, err error) {
	takes := func(name string) bool {
		i := strings.Index(short, name)
		return i >= 0 && i+1 < len(short) && short[i+1] == ':'
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return out, append(rest, args[i+1:]...), nil
		}
		if len(a) < 2 || a[0] != '-' {
			rest = append(rest, a)
			continue
		}
		if name, ok := strings.CutPrefix(a, "--"); ok {
			name, value, given := strings.Cut(name, "=")
			s, known := long[name]
			if !known {
				return nil, nil, fmt.Errorf("there is no option --%s", name)
			}
			if takes(s) && !given {
				if i++; i == len(args) {
					return nil, nil, fmt.Errorf("--%s needs a value", name)
				}
				value = args[i]
			}
			out = append(out, option{s, value})
			continue
		}
		for j := 1; j < len(a); j++ {
			name := a[j : j+1]
			if name == ":" || !strings.Contains(short, name) {
				return nil, nil, fmt.Errorf("there is no option -%s", name)
			}
			if !takes(name) {
				out = append(out, option{name: name})
				continue
			}
			value := a[j+1:]
			if value == "" {
				if i++; i == len(args) {
					return nil, nil, fmt.Errorf("-%s needs a value", name)
				}
				value = args[i]
			}
			out = append(out, option{name, value})
			break
		}
	}
	return out, rest, nil
}

// inputs opens the files, or what is piped in when there are none. code is not 0 when one can't be read.
func (c Call) inputs(files []string) (in []io.Reader, closeAll func(), code int) {
	var open []*os.File
	closeAll = func() {
		for _, f := range open {
			f.Close()
		}
	}
	if len(files) == 0 {
		return []io.Reader{c.In}, closeAll, 0
	}
	for _, name := range files {
		if name == "-" {
			in = append(in, c.In)
			continue
		}
		f, err := os.Open(c.path(name))
		if err != nil {
			code = c.fail(1, "%s: %v", name, errors.Unwrap(err))
			continue
		}
		open, in = append(open, f), append(in, f)
	}
	return in, closeAll, code
}

// lines reads line by line, and knows whether there is another one.
type lines struct {
	r     *bufio.Reader
	delim byte
	err   error
	ahead []byte
	ended bool // whether the one ahead has its end
	ok    bool
	begun bool
}

func newLines(r io.Reader, delim byte) *lines {
	return &lines{r: bufio.NewReaderSize(r, 64<<10), delim: delim}
}

func (l *lines) look() {
	b, err := l.r.ReadBytes(l.delim)
	if err != nil && err != io.EOF {
		l.err = err
	}
	l.ended = err == nil
	if l.ended {
		b = b[:len(b)-1]
	}
	l.ahead, l.ok, l.begun = b, l.ended || len(b) > 0, true
}

func (l *lines) next() (line []byte, ended, ok bool) {
	if !l.begun {
		l.look()
	}
	line, ended, ok = l.ahead, l.ended, l.ok
	if ok {
		if ended {
			l.look()
		} else {
			l.ahead, l.ok = nil, false
		}
	}
	return line, ended, ok
}

func (l *lines) last() bool { return !l.ok }

// each goes through all lines of all files until do says stop.
func (c Call) each(ctx context.Context, files []string, do func(line []byte, ended bool) bool) (code int) {
	in, closeAll, code := c.inputs(files)
	defer closeAll()
	l := newLines(io.MultiReader(in...), '\n')
	for ctx.Err() == nil {
		line, ended, ok := l.next()
		if !ok || !do(line, ended) {
			break
		}
	}
	return code
}

// ---- grep

func grep(ctx context.Context, c Call) int {
	o, rest, err := options(c.Args, "EFGPivxwcoqsnhHlLm:e:f:A:B:C:arz", map[string]string{"extended-regexp": "E", "fixed-strings": "F", "ignore-case": "i",
		"invert-match": "v", "only-matching": "o", "quiet": "q", "silent": "q", "count": "c", "max-count": "m", "regexp": "e", "line-number": "n", "text": "a", "word-regexp": "w", "line-regexp": "x", "no-filename": "h"})
	if err != nil {
		return c.fail(usage, "%v", err)
	}
	f := flavour{extended: c.Name == "egrep"}
	fixed, perl := c.Name == "fgrep", false
	var patterns []string
	given := false
	most, before, after := math.MaxInt, 0, 0
	is := map[string]bool{}
	for _, x := range o {
		is[x.name] = true
		n, _ := strconv.Atoi(x.value)
		switch x.name {
		case "E":
			f.extended = true
		case "F":
			fixed = true
		case "P":
			perl = true
		case "i":
			f.fold = true
		case "m":
			most = n
		case "e":
			patterns, given = append(patterns, strings.Split(x.value, "\n")...), true
		case "f":
			data, err := os.ReadFile(c.path(x.value))
			if err != nil {
				return c.fail(usage, "%v", err)
			}
			given = true
			if text := strings.TrimSuffix(string(data), "\n"); len(data) > 0 {
				patterns = append(patterns, strings.Split(text, "\n")...)
			}
		case "A":
			after = n
		case "B":
			before = n
		case "C":
			before, after = n, n
		case "r", "z":
			return c.fail(usage, "-%s is not possible here", x.name)
		}
	}
	if !given {
		if len(rest) == 0 {
			return c.fail(usage, "there is no pattern")
		}
		patterns, rest = strings.Split(rest[0], "\n"), rest[1:]
	}
	match, err := matcher(patterns, f, fixed, perl, is["w"], is["x"])
	if err != nil {
		return c.fail(usage, "%v", err)
	}
	if most == 0 {
		return 1
	}
	out := bufio.NewWriter(c.Out)
	defer out.Flush()
	named := is["H"] || len(rest) > 1 && !is["h"]
	found, code := false, 0
	files := rest
	if len(files) == 0 {
		files = []string{"-"}
	}
	for _, file := range files {
		count, line, wait, shown := 0, 0, 0, 0
		var earlier [][]byte
		show := func(n int, mark string, b []byte) {
			if named {
				out.WriteString(file + mark)
			}
			if is["n"] {
				out.WriteString(strconv.Itoa(n) + mark)
			}
			out.Write(b)
			out.WriteByte('\n')
		}
		bad := c.each(ctx, []string{file}, func(b []byte, _ bool) bool {
			line++
			spans := match(b, is["o"])
			if (spans != nil) == is["v"] {
				if wait > 0 && !is["c"] && !is["q"] && !is["l"] {
					show(line, "-", b)
					shown, wait = line, wait-1
				} else if before > 0 {
					earlier = append(earlier, b)
					earlier = earlier[max(len(earlier)-before, 0):]
				}
				return count < most || wait > 0
			}
			if count == most {
				return wait > 0
			}
			found = true
			count++
			if is["q"] || is["l"] {
				return false
			}
			switch {
			case is["c"]:
			case is["o"]:
				for _, s := range spans {
					if s[1] > s[0] && !is["v"] {
						show(line, ":", b[s[0]:s[1]])
					}
				}
			default:
				if (before > 0 || after > 0) && shown > 0 && line-len(earlier) > shown+1 {
					out.WriteString("--\n")
				}
				for i, e := range earlier {
					show(line-len(earlier)+i, "-", e)
				}
				earlier = nil
				show(line, ":", b)
				shown, wait = line, after
			}
			return count < most || wait > 0
		})
		if bad != 0 {
			code = usage
		}
		if is["q"] && found {
			return 0
		}
		if is["l"] && count > 0 || is["L"] && count == 0 {
			out.WriteString(file + "\n")
		}
		if is["c"] {
			if named {
				out.WriteString(file + ":")
			}
			fmt.Fprintln(out, count)
		}
	}
	if code == 0 && !found {
		return 1
	}
	return code
}

// matcher returns where the patterns are in a line: nil for nowhere, and with all every place.
func matcher(patterns []string, f flavour, fixed, perl, word, line bool) (func(b []byte, all bool) [][]int, error) {
	if fixed && !f.fold && !word && !line {
		return func(b []byte, all bool) (out [][]int) {
			for i := 0; i <= len(b); {
				at, long := -1, 0
				for _, p := range patterns {
					if n := bytes.Index(b[i:], []byte(p)); n >= 0 && (at < 0 || n < at || n == at && len(p) > long) {
						at, long = n, len(p)
					}
				}
				if at < 0 {
					break
				}
				out = append(out, []int{i + at, i + at + long})
				if !all || long == 0 {
					break
				}
				i += at + long
			}
			return out
		}, nil
	}
	var parts []string
	for _, p := range patterns {
		switch {
		case fixed:
			p = quoteAll(p)
		case perl:
		default:
			var err error
			if p, err = translate(p, f); err != nil {
				return nil, err
			}
		}
		if word {
			p = `\b(?:` + p + `)\b`
		}
		if line {
			p = `^(?:` + p + `)$`
		}
		parts = append(parts, "(?:"+p+")")
	}
	if len(parts) == 0 {
		return func([]byte, bool) [][]int { return nil }, nil
	}
	re, err := goRegexp(strings.Join(parts, "|"), f.fold)
	if err != nil {
		return nil, err
	}
	if !perl {
		re.Longest()
	}
	return func(b []byte, all bool) [][]int {
		if all {
			return re.FindAllIndex(b, -1)
		}
		if m := re.FindIndex(b); m != nil {
			return [][]int{m}
		}
		return nil
	}, nil
}

// ---- cutting and changing lines

func cat(ctx context.Context, c Call) int {
	_, files, err := options(c.Args, "u", nil)
	if err != nil {
		return c.fail(1, "%v", err)
	}
	in, closeAll, code := c.inputs(files)
	defer closeAll()
	for _, r := range in {
		if _, err := io.Copy(c.Out, r); err != nil {
			return 1
		}
	}
	return code
}

func tee(ctx context.Context, c Call) int {
	o, files, err := options(c.Args, "ai", map[string]string{"append": "a"})
	if err != nil {
		return c.fail(1, "%v", err)
	}
	to, code := []io.Writer{c.Out}, 0
	for _, name := range files {
		how := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		if hasOption(o, "a") {
			how = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		}
		f, err := os.OpenFile(c.path(name), how, 0o600)
		if err != nil {
			code = c.fail(1, "%v", err)
			continue
		}
		defer f.Close()
		to = append(to, f)
	}
	if _, err := io.Copy(io.MultiWriter(to...), c.In); err != nil {
		return 1
	}
	return code
}

// spans reads "1,3-5,7-".
type spans [][2]int

func readSpans(s string) (out spans, err error) {
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		low, high, two := strings.Cut(p, "-")
		one := [2]int{1, math.MaxInt}
		if low != "" {
			one[0], err = strconv.Atoi(low)
		}
		if !two {
			one[1] = one[0]
		} else if high != "" && err == nil {
			one[1], err = strconv.Atoi(high)
		}
		if err != nil || one[0] < 1 || one[1] < one[0] || p == "-" {
			return nil, fmt.Errorf("%q is no list of fields", s)
		}
		out = append(out, one)
	}
	if len(out) == 0 {
		return nil, errors.New("the list of fields is empty")
	}
	return out, nil
}

func (s spans) has(n int) bool {
	return slices.ContainsFunc(s, func(x [2]int) bool { return n >= x[0] && n <= x[1] })
}

func cut(ctx context.Context, c Call) int {
	o, files, err := options(c.Args, "d:f:c:b:ns", map[string]string{"delimiter": "d", "fields": "f", "characters": "c", "bytes": "b", "only-delimited": "s"})
	if err != nil {
		return c.fail(1, "%v", err)
	}
	delim, how := []byte("\t"), ""
	var want spans
	for _, x := range o {
		switch x.name {
		case "d":
			delim = []byte(x.value)
		case "f", "c", "b":
			if want, err = readSpans(x.value); err != nil {
				return c.fail(1, "%v", err)
			}
			how = x.name
		}
	}
	if want == nil {
		return c.fail(1, "say which fields or characters")
	}
	out := bufio.NewWriter(c.Out)
	defer out.Flush()
	return c.each(ctx, files, func(b []byte, _ bool) bool {
		switch how {
		case "f":
			if len(delim) == 0 || !bytes.Contains(b, delim) {
				if hasOption(o, "s") {
					return true
				}
				out.Write(b)
				break
			}
			some := false
			for i, f := range bytes.Split(b, delim) {
				if want.has(i + 1) {
					if some {
						out.Write(delim)
					}
					out.Write(f)
					some = true
				}
			}
		case "b":
			for i := range b {
				if want.has(i + 1) {
					out.WriteByte(b[i])
				}
			}
		default:
			for n := 1; len(b) > 0; n++ {
				_, w := utf8.DecodeRune(b)
				if want.has(n) {
					out.Write(b[:w])
				}
				b = b[w:]
			}
		}
		return out.WriteByte('\n') == nil
	})
}

// set is one side of tr.
type set struct {
	list []rune
	is   []func(rune) bool
	kind []string // of classes, for upper to lower
}

func (s set) has(r rune) bool {
	return slices.Contains(s.list, r) || slices.ContainsFunc(s.is, func(f func(rune) bool) bool { return f(r) })
}

var kinds = map[string]func(rune) bool{
	"upper": unicode.IsUpper, "lower": unicode.IsLower, "alpha": unicode.IsLetter, "digit": func(r rune) bool { return r >= '0' && r <= '9' },
	"alnum": func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }, "space": func(r rune) bool { return strings.ContainsRune(" \t\n\v\f\r", r) },
	"blank": func(r rune) bool { return r == ' ' || r == '\t' }, "cntrl": unicode.IsControl, "print": unicode.IsPrint, "graph": unicode.IsGraphic,
	"punct":  func(r rune) bool { return r < 128 && (unicode.IsPunct(r) || unicode.IsSymbol(r)) },
	"xdigit": func(r rune) bool { return strings.ContainsRune("0123456789abcdefABCDEF", r) },
}

func readSet(s string) (out set, err error) {
	one := func() (r rune) {
		r, w := utf8.DecodeRuneInString(s)
		s = s[w:]
		if r != '\\' || s == "" {
			return r
		}
		if n := 0; s[0] >= '0' && s[0] <= '7' {
			for n < 3 && n < len(s) && s[n] >= '0' && s[n] <= '7' {
				n++
			}
			v, _ := strconv.ParseUint(s[:n], 8, 16)
			s = s[n:]
			return rune(v)
		}
		r, w = utf8.DecodeRuneInString(s)
		s = s[w:]
		if i := strings.IndexRune("abfnrtv", r); i >= 0 {
			return []rune("\a\b\f\n\r\t\v")[i]
		}
		return r
	}
	for s != "" {
		if name, rest, ok := strings.Cut(strings.TrimPrefix(s, "[:"), ":]"); ok && strings.HasPrefix(s, "[:") {
			f := kinds[name]
			if f == nil {
				return out, fmt.Errorf("there is no class %s", name)
			}
			out.is, out.kind, s = append(out.is, f), append(out.kind, name), rest
			continue
		}
		from := one()
		if len(s) > 1 && s[0] == '-' {
			s = s[1:]
			to := one()
			if to < from || to-from > 1<<16 {
				return out, errors.New("this range goes the wrong way")
			}
			for r := from; r <= to; r++ {
				out.list = append(out.list, r)
			}
			continue
		}
		out.list = append(out.list, from)
	}
	return out, nil
}

func tr(ctx context.Context, c Call) int {
	var o []option
	args := c.Args
	for len(args) > 0 && len(args[0]) > 1 && args[0][0] == '-' && strings.Trim(args[0], "-dscCt") == "" { // what follows may begin with a dash
		for _, x := range strings.ReplaceAll(args[0][1:], "C", "c") {
			o = append(o, option{name: string(x)})
		}
		args = args[1:]
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	drop, squeeze := hasOption(o, "d"), hasOption(o, "s")
	if len(args) == 0 || len(args) > 2 || len(args) == 1 && !drop && !squeeze || len(args) == 2 && drop && !squeeze {
		return c.fail(1, "this needs other sets of characters")
	}
	var sets [2]set
	for i, a := range args {
		var err error
		if sets[i], err = readSet(a); err != nil {
			return c.fail(1, "%v", err)
		}
	}
	from, to := sets[0], sets[1]
	in := from.has
	if hasOption(o, "c") {
		in = func(r rune) bool { return !from.has(r) }
	}
	change := func(r rune) rune { return r }
	switch {
	case len(args) == 1 || drop:
	case len(from.kind) == 1 && len(to.kind) == 1 && to.kind[0] == "lower":
		change = unicode.ToLower
	case len(from.kind) == 1 && len(to.kind) == 1 && to.kind[0] == "upper":
		change = unicode.ToUpper
	case len(to.list) == 0:
		return c.fail(1, "the second set is empty")
	case len(from.is) > 0 || hasOption(o, "c"):
		change = func(rune) rune { return to.list[len(to.list)-1] }
	default:
		with := map[rune]rune{}
		for i, r := range from.list {
			with[r] = to.list[min(i, len(to.list)-1)] // the last one goes on, as in GNU's
		}
		change = func(r rune) rune { return with[r] }
	}
	last := set{}
	switch {
	case squeeze && len(args) == 2:
		last = to
	case squeeze:
		last = from
	}
	r, w := bufio.NewReaderSize(c.In, 64<<10), bufio.NewWriter(c.Out)
	defer w.Flush()
	before := rune(-1)
	for n := 0; ; n++ {
		if n&0xffff == 0xffff && ctx.Err() != nil {
			return 1
		}
		x, size, err := r.ReadRune()
		if err != nil {
			return 0
		}
		if x == utf8.RuneError && size == 1 { // a byte that is no character passes as it is
			_ = r.UnreadRune()
			b, _ := r.ReadByte()
			w.WriteByte(b)
			before = -1
			continue
		}
		if in(x) {
			if drop {
				continue
			}
			x = change(x)
		}
		squeezed := last.has(x)
		if hasOption(o, "c") && len(args) == 1 {
			squeezed = in(x)
		}
		if squeeze && x == before && squeezed {
			continue
		}
		before = x
		if _, err := w.WriteRune(x); err != nil {
			return 1
		}
	}
}

// ends is what head and tail have in common: a number of lines or bytes.
func (c Call) ends() (n string, count int, byBytes bool, files []string, err error) {
	args := slices.Clone(c.Args)
	for i, a := range args { // "-5"
		if len(a) > 1 && a[0] == '-' && strings.Trim(a[1:], "0123456789") == "" {
			args[i] = "-n" + a[1:]
		}
	}
	o, files, err := options(args, "n:c:q", map[string]string{"lines": "n", "bytes": "c", "quiet": "q"})
	n = "10"
	for _, x := range o {
		if x.name != "q" {
			n, byBytes = x.value, x.name == "c"
		}
	}
	if err == nil {
		if count, err = strconv.Atoi(strings.TrimLeft(n, "+-")); err != nil {
			err = fmt.Errorf("%q is no number", n)
		}
	}
	return n, count, byBytes, files, err
}

func head(ctx context.Context, c Call) int {
	n, count, byBytes, files, err := c.ends()
	if err != nil {
		return c.fail(1, "%v", err)
	}
	if byBytes || n[0] == '-' {
		in, closeAll, code := c.inputs(files)
		defer closeAll()
		all := io.MultiReader(in...)
		if n[0] != '-' {
			io.CopyN(c.Out, all, int64(count))
			return code
		}
		data, _ := io.ReadAll(all)
		if byBytes {
			c.Out.Write(data[:max(len(data)-count, 0)])
			return code
		}
		l := bytes.SplitAfter(data, []byte("\n"))
		if len(l[len(l)-1]) == 0 {
			l = l[:len(l)-1]
		}
		c.Out.Write(bytes.Join(l[:max(len(l)-count, 0)], nil))
		return code
	}
	if count == 0 {
		return 0
	}
	out := bufio.NewWriter(c.Out)
	defer out.Flush()
	return c.each(ctx, files, func(b []byte, ended bool) bool {
		out.Write(b)
		if ended {
			out.WriteByte('\n')
		}
		count--
		return count > 0
	})
}

func tail(ctx context.Context, c Call) int {
	n, count, byBytes, files, err := c.ends()
	if err != nil {
		return c.fail(1, "%v", err)
	}
	in, closeAll, code := c.inputs(files)
	defer closeAll()
	data, _ := io.ReadAll(io.MultiReader(in...))
	from := n[0] == '+'
	if byBytes {
		at := max(len(data)-count, 0)
		if from {
			at = min(max(count-1, 0), len(data))
		}
		c.Out.Write(data[at:])
		return code
	}
	l := bytes.SplitAfter(data, []byte("\n"))
	if len(l[len(l)-1]) == 0 {
		l = l[:len(l)-1]
	}
	at := max(len(l)-count, 0)
	if from {
		at = min(max(count-1, 0), len(l))
	}
	c.Out.Write(bytes.Join(l[at:], nil))
	return code
}

func uniq(ctx context.Context, c Call) int {
	o, files, err := options(c.Args, "cdui", map[string]string{"count": "c", "repeated": "d", "unique": "u"})
	if err != nil {
		return c.fail(1, "%v", err)
	}
	out := bufio.NewWriter(c.Out)
	defer out.Flush()
	var before []byte
	n := 0
	flush := func() {
		if n == 0 || hasOption(o, "d") && n < 2 || hasOption(o, "u") && n > 1 {
			return
		}
		if hasOption(o, "c") {
			fmt.Fprintf(out, "%7d ", n)
		}
		out.Write(before)
		out.WriteByte('\n')
	}
	code := c.each(ctx, files, func(b []byte, _ bool) bool {
		if n > 0 && (bytes.Equal(b, before) || hasOption(o, "i") && bytes.EqualFold(b, before)) {
			n++
			return true
		}
		flush()
		before, n = b, 1
		return true
	})
	flush()
	return code
}

func nl(ctx context.Context, c Call) int {
	o, files, err := options(c.Args, "w:s:b:v:i:n:", nil)
	if err != nil {
		return c.fail(1, "%v", err)
	}
	width, sep, body, n, step, form := 6, "\t", "t", 1, 1, "rn"
	for _, x := range o {
		v, _ := strconv.Atoi(x.value)
		switch x.name {
		case "w":
			width = min(max(v, 1), 100)
		case "s":
			sep = x.value
		case "b":
			body = x.value
		case "v":
			n = v
		case "i":
			step = v
		case "n":
			form = x.value
		}
	}
	out := bufio.NewWriter(c.Out)
	defer out.Flush()
	return c.each(ctx, files, func(b []byte, _ bool) bool {
		if body == "a" || body == "t" && len(b) > 0 {
			switch form {
			case "ln":
				fmt.Fprintf(out, "%-*d%s", width, n, sep)
			case "rz":
				fmt.Fprintf(out, "%0*d%s", width, n, sep)
			default:
				fmt.Fprintf(out, "%*d%s", width, n, sep)
			}
			n += step
		} else {
			out.WriteString(strings.Repeat(" ", width+len(sep)))
		}
		out.Write(b)
		return out.WriteByte('\n') == nil
	})
}

func wc(ctx context.Context, c Call) int {
	o, files, err := options(c.Args, "lwcm", map[string]string{"lines": "l", "words": "w", "bytes": "c", "chars": "m"})
	if err != nil {
		return c.fail(1, "%v", err)
	}
	if len(o) == 0 {
		o = []option{{name: "l"}, {name: "w"}, {name: "c"}}
	}
	var total [4]int
	print := func(n [4]int, name string) {
		var out []string
		for i, k := range []string{"l", "w", "m", "c"} {
			if hasOption(o, k) {
				out = append(out, strconv.Itoa(n[i]))
			}
		}
		if name != "" {
			out = append(out, name)
		}
		fmt.Fprintln(c.Out, strings.Join(out, " "))
	}
	count := func(name string) int {
		in, closeAll, code := c.inputs(files[:0])
		if name != "" {
			in, closeAll, code = c.inputs([]string{name})
		}
		defer closeAll()
		if code != 0 {
			return code
		}
		data, _ := io.ReadAll(in[0])
		n := [4]int{bytes.Count(data, []byte("\n")), len(bytes.Fields(data)), utf8.RuneCount(data), len(data)}
		for i := range n {
			total[i] += n[i]
		}
		print(n, name)
		return 0
	}
	if len(files) == 0 {
		return count("")
	}
	code := 0
	for _, f := range files {
		code = max(code, count(f))
	}
	if len(files) > 1 {
		print(total, "total")
	}
	return code
}

// ---- sort

type sortKey struct {
	from, fromAt, to, toAt int
	how                    string // n, r, f, b, d and so on. "" takes the ones of the whole
}

func readKey(s string) (k sortKey, err error) {
	bad := fmt.Errorf("%q is no key", s)
	place := func(s string) (field, at int, how string, err error) {
		i := strings.IndexFunc(s, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
		if i >= 0 {
			s, how = s[:i], s[i:]
		}
		f, a, two := strings.Cut(s, ".")
		if field, err = strconv.Atoi(f); err == nil && two {
			at, err = strconv.Atoi(a)
		}
		return
	}
	from, to, two := strings.Cut(s, ",")
	if k.from, k.fromAt, k.how, err = place(from); err != nil || k.from < 1 {
		return k, bad
	}
	if two {
		how := ""
		if k.to, k.toAt, how, err = place(to); err != nil {
			return k, bad
		}
		k.how += how
	}
	return k, nil
}

func sorted(ctx context.Context, c Call) int {
	o, files, err := options(c.Args, "nrusfbdghVk:t:o:S:T:", map[string]string{"numeric-sort": "n", "reverse": "r", "unique": "u", "stable": "s", "ignore-case": "f", "key": "k", "field-separator": "t", "output": "o"})
	if err != nil {
		return c.fail(usage, "%v", err)
	}
	var keys []sortKey
	whole, sep, to := "", "", ""
	for _, x := range o {
		switch x.name {
		case "k":
			k, err := readKey(x.value)
			if err != nil {
				return c.fail(usage, "%v", err)
			}
			keys = append(keys, k)
		case "t":
			sep = x.value
		case "o":
			to = x.value
		case "n", "r", "f", "b", "d", "g", "h", "V":
			whole += x.name
		}
	}
	if len(keys) == 0 {
		keys = []sortKey{{from: 1}}
	}
	for i := range keys {
		if keys[i].how == "" {
			keys[i].how = whole
		}
	}
	type row struct {
		line []byte
		text [][]byte
		num  []float64
	}
	var rows []row
	code := c.each(ctx, files, func(b []byte, _ bool) bool {
		r := row{line: b, text: make([][]byte, len(keys)), num: make([]float64, len(keys))}
		for i, k := range keys {
			t := k.of(b, sep)
			if strings.Contains(k.how, "f") {
				t = bytes.ToUpper(t)
			}
			r.text[i] = t
			if strings.ContainsAny(k.how, "ngh") {
				r.num[i] = leading(t)
			}
		}
		rows = append(rows, r)
		return true
	})
	byKeys := func(a, b row) int {
		for i, k := range keys {
			n := 0
			switch {
			case strings.ContainsAny(k.how, "ngh"):
				n = cmp.Compare(a.num[i], b.num[i])
			case strings.Contains(k.how, "V"):
				n = versions(string(a.text[i]), string(b.text[i]))
			default:
				n = bytes.Compare(a.text[i], b.text[i])
			}
			if n != 0 {
				if strings.Contains(k.how, "r") {
					n = -n
				}
				return n
			}
		}
		return 0
	}
	unique := hasOption(o, "u")
	slices.SortStableFunc(rows, func(a, b row) int {
		n := byKeys(a, b)
		if n == 0 && !unique && !hasOption(o, "s") {
			if n = bytes.Compare(a.line, b.line); strings.Contains(whole, "r") {
				n = -n
			}
		}
		return n
	})
	if unique {
		rows = slices.CompactFunc(rows, func(a, b row) bool { return byKeys(a, b) == 0 })
	}
	var out bytes.Buffer
	for _, r := range rows {
		out.Write(r.line)
		out.WriteByte('\n')
	}
	if to != "" {
		if err := os.WriteFile(c.path(to), out.Bytes(), 0o600); err != nil {
			return c.fail(usage, "%v", err)
		}
		return code
	}
	if _, err := c.Out.Write(out.Bytes()); err != nil {
		return usage
	}
	return code
}

// of finds a key in a line. Without a separator a field begins with the blanks before it.
func (k sortKey) of(b []byte, sep string) []byte {
	var starts, ends []int
	if sep != "" {
		at := 0
		for _, f := range bytes.Split(b, []byte(sep)) {
			starts, ends = append(starts, at), append(ends, at+len(f))
			at += len(f) + len(sep)
		}
	} else {
		blank := func(c byte) bool { return c == ' ' || c == '\t' }
		for i := 0; i < len(b); {
			starts = append(starts, i)
			for i < len(b) && blank(b[i]) {
				i++
			}
			for i < len(b) && !blank(b[i]) {
				i++
			}
			ends = append(ends, i)
		}
	}
	if k.from > len(starts) {
		return nil
	}
	from, to := starts[k.from-1], len(b)
	if strings.Contains(k.how, "b") {
		from += len(b[from:]) - len(bytes.TrimLeft(b[from:], " \t"))
	}
	if k.fromAt > 1 {
		from = min(from+k.fromAt-1, len(b))
	}
	if k.to > 0 && k.to <= len(ends) {
		to = ends[k.to-1]
		if k.toAt > 0 {
			to = min(starts[k.to-1]+k.toAt, to)
		}
	}
	return b[from:max(to, from)]
}

// leading is the number a text begins with, or 0.
func leading(b []byte) float64 {
	b = bytes.TrimLeft(b, " \t")
	n := 0
	if n < len(b) && (b[n] == '-' || b[n] == '+') {
		n++
	}
	dot := false
	for ; n < len(b) && (b[n] >= '0' && b[n] <= '9' || b[n] == '.' && !dot); n++ {
		dot = dot || b[n] == '.'
	}
	f, _ := strconv.ParseFloat(strings.TrimSuffix(string(b[:n]), "."), 64)
	return f
}

// versions compares runs of digits as numbers.
func versions(a, b string) int {
	digits := func(s string) int {
		n := 0
		for n < len(s) && s[n] >= '0' && s[n] <= '9' {
			n++
		}
		return n
	}
	for a != "" && b != "" {
		if x, y := digits(a), digits(b); x > 0 && y > 0 {
			p, q := strings.TrimLeft(a[:x], "0"), strings.TrimLeft(b[:y], "0")
			if n := cmp.Or(cmp.Compare(len(p), len(q)), cmp.Compare(p, q)); n != 0 {
				return n
			}
			a, b = a[x:], b[y:]
			continue
		}
		if a[0] != b[0] {
			return cmp.Compare(a[0], b[0])
		}
		a, b = a[1:], b[1:]
	}
	return cmp.Compare(len(a), len(b))
}

// ---- files

func rm(ctx context.Context, c Call) int {
	o, files, err := options(c.Args, "frRid", map[string]string{"force": "f", "recursive": "r"})
	if err != nil {
		return c.fail(1, "%v", err)
	}
	code := 0
	for _, f := range files {
		p := c.path(f)
		i, err := os.Lstat(p)
		switch {
		case err != nil && hasOption(o, "f"):
			continue
		case err == nil && i.IsDir() && !hasOption(o, "r") && !hasOption(o, "R"):
			err = errors.New("this is a directory")
		case err == nil && i.IsDir():
			err = os.RemoveAll(p)
		case err == nil:
			err = os.Remove(p)
		}
		if err != nil {
			code = c.fail(1, "%s: %v", f, err)
		}
	}
	return code
}

func mv(ctx context.Context, c Call) int {
	_, files, err := options(c.Args, "fin", map[string]string{"force": "f"})
	if err != nil || len(files) < 2 {
		return c.fail(1, "from where to where? %v", err)
	}
	to, code := c.path(files[len(files)-1]), 0
	i, err := os.Stat(to)
	into := err == nil && i.IsDir()
	if !into && len(files) > 2 {
		return c.fail(1, "%s is not a directory", to)
	}
	for _, f := range files[:len(files)-1] {
		at := to
		if into {
			at = filepath.Join(to, filepath.Base(f))
		}
		if err := host.Replace(c.path(f), at); err != nil {
			code = c.fail(1, "%v", err)
		}
	}
	return code
}

func mkdir(ctx context.Context, c Call) int {
	o, files, err := options(c.Args, "pm:", map[string]string{"parents": "p"})
	if err != nil {
		return c.fail(1, "%v", err)
	}
	code := 0
	for _, f := range files {
		make := os.Mkdir
		if hasOption(o, "p") {
			make = os.MkdirAll
		}
		if err := make(c.path(f), 0o755); err != nil {
			code = c.fail(1, "%v", err)
		}
	}
	return code
}

func touch(ctx context.Context, c Call) int {
	code := 0
	for _, f := range c.Args {
		h, err := os.OpenFile(c.path(f), os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			h.Close()
			now := time.Now()
			err = os.Chtimes(c.path(f), now, now)
		}
		if err != nil {
			code = c.fail(1, "%v", err)
		}
	}
	return code
}

func mktemp(ctx context.Context, c Call) int {
	o, names, err := options(c.Args, "dut:p:q", map[string]string{"directory": "d"})
	if err != nil {
		return c.fail(1, "%v", err)
	}
	in, name := cmp.Or(c.Env("TMPDIR"), os.TempDir()), "tmp.*"
	for _, x := range o {
		if x.name == "p" {
			in = c.path(x.value)
		} else if x.name == "t" {
			name = strings.TrimRight(x.value, "X") + "*"
		}
	}
	if len(names) == 1 {
		p := c.path(names[0])
		in, name = filepath.Dir(p), strings.TrimRight(filepath.Base(p), "X")+"*"
	}
	made := ""
	if hasOption(o, "d") {
		made, err = os.MkdirTemp(in, name)
	} else {
		var f *os.File
		if f, err = os.CreateTemp(in, name); err == nil {
			made = f.Name()
			f.Close()
		}
	}
	if err != nil {
		return c.fail(1, "%v", err)
	}
	fmt.Fprintln(c.Out, made)
	return 0
}

func base(ctx context.Context, c Call) int {
	if len(c.Args) == 0 {
		return c.fail(1, "a name is missing")
	}
	n := filepath.Base(c.Args[0])
	if len(c.Args) > 1 && n != c.Args[1] {
		n = strings.TrimSuffix(n, c.Args[1])
	}
	fmt.Fprintln(c.Out, n)
	return 0
}

func dir(ctx context.Context, c Call) int {
	if len(c.Args) == 0 {
		return c.fail(1, "a name is missing")
	}
	fmt.Fprintln(c.Out, filepath.Dir(c.Args[0]))
	return 0
}

// ---- the rest

func sleep(ctx context.Context, c Call) int {
	total := time.Duration(0)
	for _, a := range c.Args {
		if strings.Trim(a, "0123456789.") == "" {
			a += "s"
		}
		d, err := time.ParseDuration(strings.Replace(a, "d", "h", 1))
		if err != nil {
			return c.fail(1, "%q is no time", a)
		}
		if strings.HasSuffix(a, "d") {
			d *= 24
		}
		total += d
	}
	select {
	case <-time.After(total):
		return 0
	case <-ctx.Done():
		return 1
	}
}

func uname(ctx context.Context, c Call) int {
	o, _, err := options(c.Args, "asnrvmpio", nil)
	if err != nil {
		return c.fail(1, "%v", err)
	}
	out := "Serifu"
	if hasOption(o, "a") {
		out = "Serifu localhost 1 1 inside"
	}
	fmt.Fprintln(c.Out, out)
	return 0
}

// now is replaced by tests.
var now = time.Now

func date(ctx context.Context, c Call) int {
	t := now()
	format := "%a %b %e %H:%M:%S %Z %Y"
	for _, a := range c.Args {
		switch {
		case a == "-u":
			t = t.UTC()
		case strings.HasPrefix(a, "+"):
			format = a[1:]
		default:
			return c.fail(1, "%s is not possible here", a)
		}
	}
	forms := map[byte]string{'Y': "2006", 'y': "06", 'm': "01", 'd': "02", 'H': "15", 'I': "03", 'M': "04", 'S': "05", 'Z': "MST", 'z': "-0700",
		'a': "Mon", 'A': "Monday", 'b': "Jan", 'h': "Jan", 'B': "January", 'e': "_2", 'p': "PM", 'j': "002",
		'F': "2006-01-02", 'T': "15:04:05", 'D': "01/02/06", 'R': "15:04", 'N': "000000000"}
	var out strings.Builder
	for i := 0; i < len(format); i++ {
		if format[i] != '%' || i+1 == len(format) {
			out.WriteByte(format[i])
			continue
		}
		i++
		switch f := format[i]; {
		case f == 's':
			fmt.Fprint(&out, t.Unix())
		case f == 'u':
			fmt.Fprint(&out, (int(t.Weekday())+6)%7+1)
		case f == 'w':
			fmt.Fprint(&out, int(t.Weekday()))
		case f == 'n':
			out.WriteByte('\n')
		case f == 't':
			out.WriteByte('\t')
		case f == 'N':
			fmt.Fprintf(&out, "%09d", t.Nanosecond())
		case f == '%':
			out.WriteByte('%')
		case forms[f] != "":
			out.WriteString(t.Format(forms[f]))
		default:
			out.WriteString(`%` + string(f))
		}
	}
	fmt.Fprintln(c.Out, out.String())
	return 0
}

func base64Tool(ctx context.Context, c Call) int {
	o, files, err := options(c.Args, "dDiw:", map[string]string{"decode": "d", "wrap": "w", "ignore-garbage": "i"})
	if err != nil {
		return c.fail(1, "%v", err)
	}
	in, closeAll, code := c.inputs(files)
	defer closeAll()
	data, err := io.ReadAll(io.MultiReader(in...))
	if err != nil || code != 0 {
		return 1
	}
	if hasOption(o, "d") || hasOption(o, "D") {
		text := strings.TrimRight(strings.Join(strings.Fields(string(data)), ""), "=")
		made, err := base64.RawStdEncoding.DecodeString(text)
		c.Out.Write(made)
		if err != nil {
			return c.fail(1, "this is not base64")
		}
		return 0
	}
	wrap := 76
	for _, x := range o {
		if x.name == "w" {
			wrap, _ = strconv.Atoi(x.value)
		}
	}
	text := base64.StdEncoding.EncodeToString(data)
	if wrap <= 0 {
		io.WriteString(c.Out, text)
		return 0
	}
	for len(text) > 0 {
		n := min(wrap, len(text))
		fmt.Fprintln(c.Out, text[:n])
		text = text[n:]
	}
	return 0
}

func seq(ctx context.Context, c Call) int {
	n := [3]int{1, 1, 0}
	var v []int
	for _, a := range c.Args {
		x, err := strconv.Atoi(a)
		if err != nil {
			return c.fail(1, "%q is no whole number", a)
		}
		v = append(v, x)
	}
	switch len(v) {
	case 1:
		n[2] = v[0]
	case 2:
		n[0], n[2] = v[0], v[1]
	case 3:
		n = [3]int(v)
	default:
		return c.fail(1, "from where to where?")
	}
	if n[1] == 0 {
		return c.fail(1, "steps of 0 lead nowhere")
	}
	out := bufio.NewWriter(c.Out)
	defer out.Flush()
	for i := n[0]; (n[1] > 0 && i <= n[2] || n[1] < 0 && i >= n[2]) && ctx.Err() == nil; i += n[1] {
		if _, err := fmt.Fprintln(out, i); err != nil {
			return 1
		}
	}
	return 0
}
