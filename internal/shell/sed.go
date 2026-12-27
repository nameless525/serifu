package shell

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// address says for which lines a command is.
type address struct {
	line       int // with step, the first
	step       int
	last       bool
	re         *pattern
	more, till int // the ",+3" and ",~4" of a second one
	zero       bool
}

// pattern is a regular expression, or nil within for the one that was used last.
type pattern struct{ re *regexp.Regexp }

type command struct {
	from, to *address
	not      bool
	name     byte
	text     string // of a, i and c, the label, or a file's name
	end      int    // for {, where its } is. For b and t, where to go
	re       *pattern
	put      []piece
	nth      int
	all      bool
	print    bool
	write    string
	swap     map[rune]rune
	code     int

	within bool // a range that has begun
	until  int
}

// piece is a part of what s puts in: a text, a group or a change of case.
type piece struct {
	text  string
	group int // -1 for a text
	shift byte
}

type sedParser struct {
	s        string
	i        int
	extended bool
	cmds     []*command
	open     []int
	labels   map[string]int
}

func sed(ctx context.Context, c Call) int {
	o, files, err := options(c.Args, "nEre:f:szui", map[string]string{"quiet": "n", "silent": "n", "regexp-extended": "E", "expression": "e", "file": "f", "separate": "s", "null-data": "z", "unbuffered": "u", "in-place": "i"})
	if err != nil {
		return c.fail(usage, "%v", err)
	}
	var script []string
	quiet, extended, own, delim, given := false, false, false, byte('\n'), false
	for _, x := range o {
		switch x.name {
		case "n":
			quiet = true
		case "E", "r":
			extended = true
		case "e":
			script, given = append(script, x.value), true
		case "f":
			data, err := os.ReadFile(c.path(x.value))
			if err != nil {
				return c.fail(usage, "%v", err)
			}
			script, given = append(script, strings.TrimSuffix(string(data), "\n")), true
		case "s":
			own = true
		case "i":
			own = true
		case "z":
			delim = 0
		}
	}
	inPlace := hasOption(o, "i")
	if !given {
		if len(files) == 0 {
			return c.fail(usage, "there is no script")
		}
		script, files = files[:1], files[1:]
	}
	cmds, err := parseSed(strings.Join(script, "\n"), extended)
	if err != nil {
		return c.fail(1, "%v", err)
	}
	e := &editor{ctx: ctx, call: c, cmds: cmds, quiet: quiet, delim: delim, files: map[string]*bufio.Writer{}, out: bufio.NewWriter(c.Out)}
	defer func() {
		for name, w := range e.files {
			w.Flush()
			if f := e.handles[name]; f != nil {
				f.Close()
			}
		}
	}()
	if !own {
		in, closeAll, code := c.inputs(files)
		defer closeAll()
		if err := e.edit(io.MultiReader(in...)); err != nil {
			return c.fail(1, "%v", err)
		}
		return max(e.code, code)
	}
	code := 0
	for _, name := range files {
		in, closeAll, bad := c.inputs([]string{name})
		code = max(code, bad)
		var made bytes.Buffer
		if inPlace {
			e.out = bufio.NewWriter(&made)
		}
		err := e.edit(io.MultiReader(in...))
		closeAll()
		if err == nil && inPlace && bad == 0 {
			err = os.WriteFile(c.path(name), made.Bytes(), 0o600)
		}
		if err != nil {
			return c.fail(1, "%v", err)
		}
		if e.quit {
			break
		}
	}
	return max(e.code, code)
}

// ---- reading a script

func parseSed(s string, extended bool) ([]*command, error) {
	p := &sedParser{s: s, extended: extended, labels: map[string]int{}}
	for {
		p.skip(" \t\n;")
		if p.i >= len(p.s) {
			break
		}
		if err := p.command(); err != nil {
			return nil, err
		}
	}
	if len(p.open) > 0 {
		return nil, errors.New("a { is never closed")
	}
	for _, c := range p.cmds {
		if c.name == 'b' || c.name == 't' || c.name == 'T' {
			at, ok := p.labels[c.text]
			if c.text == "" {
				at, ok = len(p.cmds), true
			}
			if !ok {
				return nil, errors.New("there is no label " + c.text)
			}
			c.end = at
		}
	}
	return p.cmds, nil
}

func (p *sedParser) skip(set string) {
	for p.i < len(p.s) && strings.IndexByte(set, p.s[p.i]) >= 0 {
		p.i++
	}
}

func (p *sedParser) next() byte {
	if p.i >= len(p.s) {
		return 0
	}
	p.i++
	return p.s[p.i-1]
}

func (p *sedParser) peek() byte {
	if p.i >= len(p.s) {
		return 0
	}
	return p.s[p.i]
}

func (p *sedParser) number() (n int, ok bool) {
	at := p.i
	for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
		p.i++
	}
	n, err := strconv.Atoi(p.s[at:p.i])
	return n, err == nil
}

// until reads up to the delimiter. With a backslash before it the delimiter is only itself, and so it is
// inside of a pattern's brackets.
func (p *sedParser) until(delim byte, re bool) (string, error) {
	var out strings.Builder
	for p.i < len(p.s) {
		c := p.next()
		switch {
		case c == '\\' && p.i < len(p.s):
			d := p.next()
			if d != delim || re && strings.IndexByte(`.*[]^$`, d) >= 0 {
				out.WriteByte('\\')
			}
			out.WriteByte(d)
		case c == delim:
			return out.String(), nil
		case c == '[' && re:
			_, n, err := bracket(p.s[p.i-1:], true)
			if err != nil {
				n = 1
			}
			out.WriteString(p.s[p.i-1 : p.i-1+n])
			p.i += n - 1
		default:
			out.WriteByte(c)
		}
	}
	return "", errors.New("something is never closed with " + string(delim))
}

func (p *sedParser) regexp(delim byte) (string, error) { return p.until(delim, true) }

func (p *sedParser) compile(src string, f flavour) (*pattern, error) {
	if src == "" {
		return &pattern{}, nil
	}
	f.extended, f.escapes = p.extended, true
	re, err := compile(src, f)
	return &pattern{re}, err
}

func (p *sedParser) address(second bool) (*address, error) {
	c := p.peek()
	switch {
	case c >= '0' && c <= '9':
		n, ok := p.number()
		if !ok {
			return nil, errors.New("this number is too large")
		}
		a := &address{line: n, zero: n == 0}
		if p.peek() == '~' && !second {
			p.i++
			a.step, _ = p.number()
			a.zero = false
		}
		return a, nil
	case c == '$':
		p.i++
		return &address{last: true}, nil
	case second && (c == '+' || c == '~'):
		p.i++
		n, ok := p.number()
		if !ok {
			return nil, errors.New("a number is missing")
		}
		if c == '+' {
			return &address{more: n, till: -1}, nil
		}
		return &address{till: max(n, 1)}, nil
	case c == '/' || c == '\\':
		p.i++
		if c == '\\' {
			c = p.next()
		}
		src, err := p.regexp(c)
		if err != nil {
			return nil, err
		}
		var f flavour
		for {
			switch p.peek() {
			case 'I':
				f.fold = true
			case 'M':
				f.multi = true
			default:
				re, err := p.compile(src, f)
				return &address{re: re}, err
			}
			p.i++
		}
	}
	return nil, nil
}

// word is a label or a file's name.
func (p *sedParser) word(ends string) string {
	p.skip(" \t")
	at := p.i
	for p.i < len(p.s) && strings.IndexByte(ends, p.s[p.i]) < 0 {
		p.i++
	}
	return strings.TrimRight(p.s[at:p.i], " \t")
}

func (p *sedParser) command() (err error) {
	c := &command{}
	if c.from, err = p.address(false); err != nil {
		return err
	}
	p.skip(" \t")
	if c.from != nil && p.peek() == ',' {
		p.i++
		p.skip(" \t")
		if c.to, err = p.address(true); err != nil {
			return err
		}
		if c.to == nil {
			return errors.New("the second address is missing")
		}
		p.skip(" \t")
	}
	if c.from != nil && c.from.zero && (c.to == nil || c.to.re == nil) {
		return errors.New("there is no line 0")
	}
	for p.peek() == '!' {
		c.not = true
		p.i++
		p.skip(" \t")
	}
	at := len(p.cmds)
	switch c.name = p.next(); c.name {
	case 0:
		return errors.New("a command is missing")
	case '#':
		p.word("\n")
		return nil
	case '{':
		p.open = append(p.open, at)
		p.cmds = append(p.cmds, c)
		return nil
	case '}':
		if len(p.open) == 0 {
			return errors.New("there is a } without {")
		}
		p.cmds[p.open[len(p.open)-1]].end = at
		p.open = p.open[:len(p.open)-1]
		return p.end()
	case ':':
		p.labels[p.word("\n;")] = at
		return nil
	case 'b', 't', 'T':
		c.text = p.word("\n;}")
	case 'r', 'w':
		c.text = p.word("\n")
	case 'a', 'i', 'c':
		p.skip(" \t")
		if p.peek() == '\\' {
			p.i++
			p.skip(" \t")
			if p.peek() == '\n' {
				p.i++
			}
		}
		var text strings.Builder
		for p.i < len(p.s) && p.peek() != '\n' {
			b := p.next()
			if b == '\\' && p.i < len(p.s) {
				b = p.next()
			}
			text.WriteByte(b)
		}
		c.text = text.String()
	case 's':
		if err := p.substitute(c); err != nil {
			return err
		}
	case 'y':
		d := p.next()
		from, err := p.until(d, false)
		if err != nil {
			return err
		}
		to, err := p.until(d, false)
		if err != nil {
			return err
		}
		a, b := []rune(unescape(from)), []rune(unescape(to))
		if len(a) != len(b) {
			return errors.New("the two sides of y are not of the same length")
		}
		c.swap = map[rune]rune{}
		for i := range a {
			if _, ok := c.swap[a[i]]; !ok {
				c.swap[a[i]] = b[i]
			}
		}
	case 'q', 'Q':
		p.skip(" \t")
		c.code, _ = p.number()
	case '=', 'd', 'D', 'g', 'G', 'h', 'H', 'l', 'n', 'N', 'p', 'P', 'x':
	default:
		return fmt.Errorf("there is no command %q", c.name)
	}
	p.cmds = append(p.cmds, c)
	return p.end()
}

// end makes sure that nothing follows a command but the next one.
func (p *sedParser) end() error {
	p.skip(" \t")
	if c := p.peek(); c != 0 && c != ';' && c != '\n' && c != '}' && c != '#' {
		return fmt.Errorf("%q is too much here", p.s[p.i:])
	}
	return nil
}

func (p *sedParser) substitute(c *command) error {
	d := p.next()
	if d == 0 || d == '\n' || d == '\\' {
		return errors.New("s needs something between its parts")
	}
	src, err := p.regexp(d)
	if err != nil {
		return err
	}
	put, err := p.until(d, false)
	if err != nil {
		return err
	}
	if c.put, err = pieces(put, d); err != nil {
		return err
	}
	var f flavour
	for {
		switch b := p.peek(); {
		case b == 'g':
			c.all = true
		case b == 'p':
			c.print = true
		case b == 'i' || b == 'I':
			f.fold = true
		case b == 'm' || b == 'M':
			f.multi = true
		case b >= '1' && b <= '9':
			c.nth, _ = p.number()
			continue
		case b == 'w':
			p.i++
			c.write = p.word("\n")
			c.re, err = p.compile(src, f)
			return err
		default:
			if c.re, err = p.compile(src, f); err != nil {
				return err
			}
			if c.re.re != nil {
				for _, x := range c.put {
					if x.group > c.re.re.NumSubexp() {
						return fmt.Errorf("there is no group %d", x.group)
					}
				}
			}
			return nil
		}
		p.i++
	}
}

// pieces reads what s puts in.
func pieces(s string, delim byte) (out []piece, err error) {
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			out = append(out, piece{text: text.String(), group: -1})
			text.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '&' && delim != '&':
			flush()
			out = append(out, piece{group: 0})
		case s[i] == '\\' && i+1 < len(s):
			i++
			switch b := s[i]; {
			case b >= '0' && b <= '9':
				flush()
				out = append(out, piece{group: int(b - '0')})
			case strings.IndexByte("LUluE", b) >= 0:
				flush()
				out = append(out, piece{group: -1, shift: b})
			case strings.IndexByte("ntrfv", b) >= 0:
				text.WriteString(unescape(`\` + string(b)))
			default:
				text.WriteByte(b)
			}
		default:
			text.WriteByte(s[i])
		}
	}
	flush()
	return out, nil
}

var escapes = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\t`, "\t", `\r`, "\r", `\f`, "\f", `\v`, "\v")

func unescape(s string) string { return escapes.Replace(s) }

// ---- running it

type editor struct {
	ctx   context.Context
	call  Call
	cmds  []*command
	quiet bool
	delim byte
	out   *bufio.Writer

	files   map[string]*bufio.Writer
	handles map[string]*os.File

	in    *lines
	line  int
	space []byte // the pattern space
	hold  []byte
	bare  bool // the line had no end, so it gets none
	after []string
	used  *regexp.Regexp
	did   bool // an s has worked since the last t
	quit  bool
	code  int
}

const maxSpace = 64 << 20

func (e *editor) edit(r io.Reader) error {
	e.in = newLines(r, e.delim)
	for !e.quit && e.read() {
		if err := e.ctx.Err(); err != nil {
			return err
		}
		if err := e.cycle(); err != nil {
			return err
		}
	}
	return errors.Join(e.in.err, e.out.Flush())
}

func (e *editor) read() bool {
	l, ended, ok := e.in.next()
	if ok {
		e.line++
		e.space, e.bare = append(e.space[:0], l...), !ended
	}
	return ok
}

func (e *editor) print(b []byte) {
	e.out.Write(b)
	if !e.bare {
		e.out.WriteByte(e.delim)
	}
}

func (e *editor) finish() {
	if !e.quiet {
		e.print(e.space)
	}
	e.append()
}

func (e *editor) append() {
	for _, a := range e.after {
		e.out.WriteString(a)
	}
	e.after = e.after[:0]
}

func (e *editor) matches(p *pattern) (bool, error) {
	re, err := e.regexp(p)
	return err == nil && re.Match(e.space), err
}

func (e *editor) regexp(p *pattern) (*regexp.Regexp, error) {
	if p.re != nil {
		e.used = p.re
	}
	if e.used == nil {
		return nil, errors.New("there is no earlier pattern")
	}
	return e.used, nil
}

func (e *editor) is(a *address) (bool, error) {
	switch {
	case a.re != nil:
		return e.matches(a.re)
	case a.last:
		return e.in.last(), nil
	case a.step > 0:
		return e.line >= a.line && (e.line-a.line)%a.step == 0, nil
	}
	return e.line == a.line, nil
}

func (e *editor) chosen(c *command) (bool, error) {
	ok, err := e.inRange(c)
	return ok != c.not, err
}

func (e *editor) inRange(c *command) (bool, error) {
	if c.from == nil {
		return true, nil
	}
	if c.to == nil {
		return e.is(c.from)
	}
	if !c.within {
		if c.from.zero {
			if e.line != 1 {
				return false, nil
			}
			c.within = true // and the end may be on this very line
		} else {
			ok, err := e.is(c.from)
			if !ok || err != nil {
				return false, err
			}
			switch t := c.to; {
			case t.till == -1:
				c.until = e.line + t.more
			case t.till > 0:
				c.until = (e.line + t.till - 1) / t.till * t.till
			case t.re == nil && !t.last:
				c.until = t.line
			default:
				c.within = !t.last || !e.in.last()
				return true, nil
			}
			c.within = c.until > e.line
			return true, nil
		}
	}
	if c.to.re != nil || c.to.last {
		ended, err := e.is(c.to)
		c.within = !ended
		return true, err
	}
	c.within = e.line < c.until
	return e.line <= c.until, nil
}

func (e *editor) cycle() error {
	e.did = false
	for i, steps := 0, 0; i < len(e.cmds); i++ {
		if steps++; steps&1023 == 0 && e.ctx.Err() != nil {
			return e.ctx.Err()
		}
		c := e.cmds[i]
		ok, err := e.chosen(c)
		if err != nil {
			return err
		}
		if !ok {
			if c.name == '{' {
				i = c.end - 1
			}
			continue
		}
		if len(e.space) > maxSpace || len(e.hold) > maxSpace {
			return errors.New("this grows too large")
		}
		switch c.name {
		case 's':
			if err := e.substitute(c); err != nil {
				return err
			}
		case 'y':
			e.space = []byte(strings.Map(func(r rune) rune {
				if to, ok := c.swap[r]; ok {
					return to
				}
				return r
			}, string(e.space)))
		case 'p':
			e.print(e.space)
		case 'P':
			first, _, _ := bytes.Cut(e.space, []byte("\n"))
			e.print(first)
		case 'd':
			e.append()
			return nil
		case 'D':
			_, rest, more := bytes.Cut(e.space, []byte("\n"))
			e.append()
			if !more {
				return nil
			}
			e.space = append([]byte(nil), rest...)
			i = -1
		case 'g':
			e.space = append(e.space[:0], e.hold...)
		case 'G':
			e.space = append(append(e.space, '\n'), e.hold...)
		case 'h':
			e.hold = append(e.hold[:0], e.space...)
		case 'H':
			e.hold = append(append(e.hold, '\n'), e.space...)
		case 'x':
			e.space, e.hold = e.hold, e.space
		case 'n':
			if e.in.last() {
				if !e.quiet {
					e.print(e.space)
				}
				e.append()
				e.quit = true
				return nil
			}
			e.finish()
			e.read()
		case 'N':
			if e.in.last() { // GNU prints what there is
				e.finish()
				e.quit = true
				return nil
			}
			e.append()
			had := append(append([]byte(nil), e.space...), '\n')
			e.read()
			e.space = append(had, e.space...)
		case '=':
			fmt.Fprintf(e.out, "%d\n", e.line)
		case 'l':
			fmt.Fprintf(e.out, "%s$\n", strings.Trim(strconv.QuoteToASCII(string(e.space)), `"`))
		case 'a':
			e.after = append(e.after, c.text+"\n")
		case 'i':
			e.out.WriteString(c.text + "\n")
		case 'c':
			if c.to == nil || c.not || !c.within {
				e.out.WriteString(c.text + "\n")
			}
			e.append()
			return nil
		case 'r':
			if data, err := os.ReadFile(e.call.path(c.text)); err == nil {
				e.after = append(e.after, string(data))
			}
		case 'w':
			if err := e.write(c.text); err != nil {
				return err
			}
		case 'b':
			i = c.end - 1
		case 't', 'T':
			if e.did == (c.name == 't') {
				i = c.end - 1
			}
			e.did = false
		case 'q':
			e.finish()
			e.quit, e.code = true, c.code
			return nil
		case 'Q':
			e.quit, e.code = true, c.code
			return nil
		}
	}
	e.finish()
	return nil
}

func (e *editor) write(name string) error {
	switch name {
	case "/dev/stdout":
		e.print(e.space)
		return nil
	case "/dev/stderr":
		fmt.Fprintf(e.call.Err, "%s\n", e.space)
		return nil
	}
	w := e.files[name]
	if w == nil {
		f, err := os.Create(e.call.path(name))
		if err != nil {
			return err
		}
		if e.handles == nil {
			e.handles = map[string]*os.File{}
		}
		w = bufio.NewWriter(f)
		e.files[name], e.handles[name] = w, f
	}
	fmt.Fprintf(w, "%s\n", e.space)
	return nil
}

func (e *editor) substitute(c *command) error {
	re, err := e.regexp(c.re)
	if err != nil {
		return err
	}
	var out []byte
	at, n, did := 0, 0, false
	space := e.space
	for _, m := range e.find(re, space, c) {
		n++
		if n < c.nth {
			continue
		}
		out = put(append(out, space[at:m[0]]...), c.put, space, m)
		at, did = m[1], true
		if !c.all {
			break
		}
	}
	if !did {
		return nil
	}
	e.space = append(out, space[at:]...)
	e.did = true
	if c.print {
		e.print(e.space)
	}
	if c.write != "" {
		return e.write(c.write)
	}
	return nil
}

func (e *editor) find(re *regexp.Regexp, b []byte, c *command) [][]int {
	if !c.all && c.nth < 2 {
		if m := re.FindSubmatchIndex(b); m != nil {
			return [][]int{m}
		}
		return nil
	}
	return re.FindAllSubmatchIndex(b, -1)
}

// put appends what replaces one match.
func put(out []byte, with []piece, b []byte, m []int) []byte {
	var all, one byte
	for _, p := range with {
		text := p.text
		switch {
		case p.shift == 'L' || p.shift == 'U':
			all, one = p.shift, 0
			continue
		case p.shift == 'E':
			all = 0
			continue
		case p.shift != 0:
			one = p.shift
			continue
		case p.group >= 0:
			text = ""
			if 2*p.group+1 < len(m) && m[2*p.group] >= 0 {
				text = string(b[m[2*p.group]:m[2*p.group+1]])
			}
		}
		switch all {
		case 'L':
			text = strings.ToLower(text)
		case 'U':
			text = strings.ToUpper(text)
		}
		if r, w := utf8.DecodeRuneInString(text); one != 0 && w > 0 {
			if one == 'u' {
				r = unicode.ToUpper(r)
			} else {
				r = unicode.ToLower(r)
			}
			text, one = string(r)+text[w:], 0
		}
		out = append(out, text...)
	}
	return out
}
