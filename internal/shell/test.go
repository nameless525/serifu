package shell

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// testName is how "[" and "test" are called here.
const testName = "serifu-test"

// test goes by the number of words first, as POSIX has it, so that any of them may look like an operator.
func (c Call) test() int {
	c.Name = c.Args[0]
	args := c.Args[1:]
	if c.Name == "[" {
		if len(args) == 0 || args[len(args)-1] != "]" {
			return c.fail(usage, "the ] is missing")
		}
		args = args[:len(args)-1]
	}
	yes, err := c.holds(args)
	switch {
	case err != nil:
		return c.fail(usage, "%v", err)
	case yes:
		return 0
	}
	return 1
}

func (c Call) holds(a []string) (bool, error) {
	switch len(a) {
	case 0:
		return false, nil
	case 1:
		return a[0] != "", nil
	case 2:
		if a[0] == "!" {
			return a[1] == "", nil
		}
		if is := unary[a[0]]; is != nil {
			return is(c, a[1]), nil
		}
		return false, fmt.Errorf("%s: an operator is missing", a[0])
	case 3:
		if is := binary[a[1]]; is != nil {
			return is(c, a[0], a[2])
		}
		switch {
		case a[1] == "-a":
			return a[0] != "" && a[2] != "", nil
		case a[1] == "-o":
			return a[0] != "" || a[2] != "", nil
		case a[0] == "(" && a[2] == ")":
			return a[1] != "", nil
		}
	case 4:
		if a[0] == "(" && a[3] == ")" {
			return c.holds(a[1:3])
		}
	}
	if a[0] == "!" && len(a) <= 4 {
		yes, err := c.holds(a[1:])
		return !yes, err
	}
	p := &testParser{c: c, a: a}
	yes, err := p.or()
	if err == nil && len(p.a) > 0 {
		err = fmt.Errorf("%s: this is too much", p.a[0])
	}
	return yes, err
}

func (c Call) file(name string) os.FileInfo {
	i, err := os.Stat(c.path(name))
	if err != nil || name == "" {
		return nil
	}
	return i
}

func (c Call) may(name string, bit os.FileMode) bool {
	i := c.file(name)
	return i != nil && i.Mode().Perm()&(bit|bit<<3|bit<<6) != 0
}

func (c Call) link(name string) bool {
	i, err := os.Lstat(c.path(name))
	return err == nil && i.Mode()&os.ModeSymlink != 0
}

var unary = map[string]func(c Call, s string) bool{
	"-n": func(_ Call, s string) bool { return s != "" },
	"-z": func(_ Call, s string) bool { return s == "" },
	"-e": func(c Call, s string) bool { return c.file(s) != nil },
	"-f": func(c Call, s string) bool { i := c.file(s); return i != nil && i.Mode().IsRegular() },
	"-d": func(c Call, s string) bool { i := c.file(s); return i != nil && i.IsDir() },
	"-s": func(c Call, s string) bool { i := c.file(s); return i != nil && i.Size() > 0 },
	"-r": func(c Call, s string) bool { return c.may(s, 4) },
	"-w": func(c Call, s string) bool { return c.may(s, 2) },
	"-x": func(c Call, s string) bool { return c.may(s, 1) },
	"-L": Call.link, "-h": Call.link,
	"-t": func(Call, string) bool { return false },
}

func numbers(is func(a, b int64) bool) func(Call, string, string) (bool, error) {
	return func(_ Call, x, y string) (bool, error) {
		a, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		if err != nil {
			return false, fmt.Errorf("%s: this is no whole number", x)
		}
		b, err := strconv.ParseInt(strings.TrimSpace(y), 10, 64)
		if err != nil {
			return false, fmt.Errorf("%s: this is no whole number", y)
		}
		return is(a, b), nil
	}
}

func equal(_ Call, a, b string) (bool, error) { return a == b, nil }

func newer(c Call, a, b string) (bool, error) {
	x, y := c.file(a), c.file(b)
	return x != nil && (y == nil || x.ModTime().After(y.ModTime())), nil
}

var binary = map[string]func(c Call, a, b string) (bool, error){
	"=": equal, "==": equal,
	"!=":  func(_ Call, a, b string) (bool, error) { return a != b, nil },
	"<":   func(_ Call, a, b string) (bool, error) { return a < b, nil },
	">":   func(_ Call, a, b string) (bool, error) { return a > b, nil },
	"-eq": numbers(func(a, b int64) bool { return a == b }), "-ne": numbers(func(a, b int64) bool { return a != b }),
	"-lt": numbers(func(a, b int64) bool { return a < b }), "-le": numbers(func(a, b int64) bool { return a <= b }),
	"-gt": numbers(func(a, b int64) bool { return a > b }), "-ge": numbers(func(a, b int64) bool { return a >= b }),
	"-nt": newer, "-ot": func(c Call, a, b string) (bool, error) { return newer(c, b, a) },
}

// testParser is for more than four words, with -a, -o and brackets.
type testParser struct {
	c Call
	a []string
}

var errShort = errors.New("something is missing at the end")

func (p *testParser) or() (bool, error) {
	yes, err := p.and()
	for err == nil && len(p.a) > 0 && p.a[0] == "-o" {
		var more bool
		p.a = p.a[1:]
		more, err = p.and()
		yes = yes || more
	}
	return yes, err
}

func (p *testParser) and() (bool, error) {
	yes, err := p.one()
	for err == nil && len(p.a) > 0 && p.a[0] == "-a" {
		var more bool
		p.a = p.a[1:]
		more, err = p.one()
		yes = yes && more
	}
	return yes, err
}

func (p *testParser) one() (bool, error) {
	if len(p.a) == 0 {
		return false, errShort
	}
	take := func(n int) (out []string) { out, p.a = p.a[:n], p.a[n:]; return }
	switch {
	case len(p.a) >= 3 && binary[p.a[1]] != nil:
		return p.c.holds(take(3))
	case p.a[0] == "!":
		take(1)
		yes, err := p.one()
		return !yes, err
	case p.a[0] == "(":
		take(1)
		yes, err := p.or()
		if err == nil && (len(p.a) == 0 || p.a[0] != ")") {
			err = errors.New("a ) is missing")
		}
		if err == nil {
			take(1)
		}
		return yes, err
	case len(p.a) >= 2 && unary[p.a[0]] != nil:
		return p.c.holds(take(2))
	}
	return p.c.holds(take(1))
}
