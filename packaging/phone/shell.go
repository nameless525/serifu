//go:build ignore

// Makes the copy of the shell library that the phone apps are built with, and the go.mod that names it:
//
//	go run packaging/phone/shell.go <folder>
//	go build -modfile=<folder>/go.mod -tags inside ...
//
// mvdan.cc/sh 3.15.0 does three things differently from what POSIX says, and ani-cli needs all of them. Once a version
// without these mistakes is out, this can go; the tests of internal/shell tell.
package main

import (
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const library = "mvdan.cc/sh/v3"

// fixes are for the folder expand. Each has to fit in exactly one place.
var fixes = []struct{ file, wrong, right string }{
	// ${text% *} has to cut off the last word of the whole text. "." stops at the end of a line, so in a
	// text of several lines it cuts in the wrong place. ani-cli does that to every page.
	{"param.go", `expr = ".*(" + expr + ")$"`, `expr = "(?s:.*)(" + expr + ")$"`},
	// The word in ${x:-word} is only for when x is missing. Here $(...) in it always ran, and its failure
	// became that of ${x:-word}. ani-cli looks for a player that way.
	{"param.go", `	case pe.Exp != nil:
		arg, err := e.expArg(pe.Exp, quoted)
`, `	case pe.Exp != nil:
		switch op, null := pe.Exp.Op, e.joinsNull(elems, star); op {
		case syntax.AlternateUnset, syntax.AlternateUnsetOrNull,
			syntax.DefaultUnset, syntax.DefaultUnsetOrNull,
			syntax.ErrorUnset, syntax.ErrorUnsetOrNull:
			if testParamOp(op, set, null) == testKeep {
				if isList {
					return join(elems)
				}
				return str, nil
			}
		case syntax.AssignUnset, syntax.AssignUnsetOrNull:
			if set && (op == syntax.AssignUnset || !null) {
				if isList {
					return join(elems)
				}
				return str, nil
			}
		}
		arg, err := e.expArg(pe.Exp, quoted)
`},
	// Quotes in that word count, also when there are none around it: ${x:+-H "Origin: $x"} is two words.
	// Here it was three, and ani-cli names every header that way. So the parts of the word go through the
	// same steps as those around it, except that its literal spaces split.
	{"expand.go", `	for i, wp := range wps {
		switch wp := wp.(type) {
		case *syntax.Lit:
			s := wp.Value
			if i == 0 {
				prefix, rest := e.expandUser(s, len(wps) > 1, false)
				curField`, `	var add func(wps []syntax.WordPart, operand bool) ([][]fieldPart, error)
	add = func(wps []syntax.WordPart, operand bool) ([][]fieldPart, error) {
	for i, wp := range wps {
		switch wp := wp.(type) {
		case *syntax.Lit:
			s := wp.Value
			if operand {
				if i == 0 {
					prefix, rest := e.expandUser(s, len(wps) > 1, false)
					if s = rest; prefix != "" {
						curField = append(curField, fieldPart{quote: quoteSingle, val: prefix})
					}
				}
				for {
					before, escaped, after, ok := internal.CutEscape(s)
					if !ok {
						break
					}
					if !splitAdd(before) {
						return nil, errTooManyFields
					}
					curField = append(curField, fieldPart{quote: quoteSingle, val: escaped})
					s = after
				}
				if !splitAdd(s) {
					return nil, errTooManyFields
				}
				continue
			}
			if i == 0 {
				prefix, rest := e.expandUser(s, len(wps) > 1, false)
				curField`},
	{"expand.go", `				curField = curField[:start] // the empty parts produce no field
			} else {
				allowEmpty = true
`, `				curField = curField[:start] // the empty parts produce no field
			} else {
				allowEmpty = true
				if operand && len(curField) == start {
					curField = append(curField, fieldPart{quote: quoteDouble})
				}
`},
	{"expand.go", `			if elems, ok := e.unquotedElemFields(wp, p); ok {
`, `			if word, ok, err := e.operandWord(wp, &p); err != nil {
				return nil, err
			} else if ok {
				if word != nil {
					e.depth++
					_, err := add(word.Parts, true)
					e.depth--
					if err != nil {
						return nil, err
					}
				}
				continue
			}
			if elems, ok := e.unquotedElemFields(wp, p); ok {
`},
	{"expand.go", `			panic(fmt.Sprintf("unhandled word part: %T", wp))
		}
	}
	if allowEmpty && len(fields) == 0 {
`, `			panic(fmt.Sprintf("unhandled word part: %T", wp))
		}
	}
	return nil, nil
	}
	if _, err := add(wps, false); err != nil {
		return nil, err
	}
	if allowEmpty && len(fields) == 0 {
`},
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("shell.go: ")
	if len(os.Args) != 2 {
		log.Fatal("say in which folder")
	}
	out, err := filepath.Abs(os.Args[1])
	check(err)
	// "go list" would not fetch it where it isn't yet.
	answer, err := exec.Command("go", "mod", "download", "-json", library).Output()
	var got struct{ Dir, Error string }
	if e := json.Unmarshal(answer, &got); got.Dir == "" {
		log.Fatalf("no %s: %v %v %s", library, err, e, got.Error)
	}
	from, to := got.Dir, filepath.Join(out, "sh")
	check(os.RemoveAll(to))
	for _, p := range []string{"expand", "fileutil", "internal", "interp", "pattern", "syntax"} {
		check(filepath.WalkDir(filepath.Join(from, p), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			rel, _ := filepath.Rel(from, path)
			return copied(path, filepath.Join(to, rel))
		}))
	}
	check(copied(filepath.Join(from, "go.mod"), filepath.Join(to, "go.mod")))
	check(copied(filepath.Join(from, "LICENSE"), filepath.Join(to, "LICENSE")))
	for _, f := range fixes {
		file := filepath.Join(to, "expand", f.file)
		text, err := os.ReadFile(file)
		check(err)
		if strings.Count(string(text), f.wrong) != 1 {
			log.Fatal("the library has changed. See whether it still needs this: " + f.wrong)
		}
		check(os.WriteFile(file, []byte(strings.Replace(string(text), f.wrong, f.right, 1)), 0o644))
	}

	mod, err := os.ReadFile("go.mod")
	check(err)
	// Go writes this path into every program, so it must not say whose computer it was made on.
	here, err := os.Getwd()
	check(err)
	short, err := filepath.Rel(here, to)
	check(err)
	if !strings.HasPrefix(short, "..") {
		short = "./" + short
	}
	check(os.WriteFile(filepath.Join(out, "go.mod"), append(mod, "\nreplace "+library+" => "+filepath.ToSlash(short)+"\n"...), 0o644))
	check(copied("go.sum", filepath.Join(out, "go.sum")))
}

func copied(from, to string) error {
	data, err := os.ReadFile(from)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(to), 0o755)
	}
	if err == nil {
		err = os.WriteFile(to, data, 0o644)
	}
	return err
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
