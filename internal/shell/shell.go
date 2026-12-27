// Package shell runs a shell script within this process, for systems that let no app start another
// program, and for Windows, where starting the hundreds that ani-cli needs takes many seconds. What a script calls is either one of the caller's programs or one of the small tools here
// (sed, grep and the like), which do as GNU's do. Nothing outside of this process is ever started.
package shell

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/interp"
	"mvdan.cc/sh/v3/syntax"
)

// Call is one call of a program.
type Call struct {
	Args     []string // without its name
	Name     string
	Dir      string
	Env      func(name string) string
	In       io.Reader
	Out, Err io.Writer
}

// Program returns the exit code. It has to return soon after ctx is done.
type Program func(ctx context.Context, c Call) int

// Script is what to run and with what.
type Script struct {
	Path     string
	Args     []string
	Env      []string // all of it. PATH plays no part
	Dir      string
	Out, Err io.Writer
	Programs map[string]Program // come before the tools
}

const (
	notFound = 127
	usage    = 2
)

// Run returns the script's exit code. err is only for a script that can't be run at all, or for ctx.
func Run(ctx context.Context, s Script) (code int, err error) {
	text, err := os.ReadFile(s.Path)
	if err != nil {
		return 0, err
	}
	return s.run(ctx, text)
}

func (s Script) run(ctx context.Context, text []byte) (code int, err error) {
	file, err := parse(s.Path, text)
	if err != nil {
		return 0, err
	}
	r, err := interp.New(
		interp.Env(expand.ListEnviron(s.Env...)),
		interp.Dir(s.Dir),
		interp.Params(append([]string{"--"}, s.Args...)...),
		interp.StdIO(nil, s.Out, s.Err),
		interp.BackgroundContext(ctx),
		interp.CallHandler(s.rewrite),
		interp.ExecHandlers(func(interp.ExecHandlerFunc) interp.ExecHandlerFunc { return s.call }),
	)
	if err != nil {
		return 0, err
	}
	defer func() {
		if p := recover(); p != nil {
			slog.Error("the shell fell over", "script", filepath.Base(s.Path), "why", p, "stack", string(debug.Stack()))
			code, err = 0, fmt.Errorf("the shell fell over: %v", p)
		}
	}()
	err = r.Run(ctx, file)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	var status interp.ExitStatus
	if errors.As(err, &status) {
		return int(status), nil
	}
	return 0, err
}

// Sound says whether the shell library does the three things right that ani-cli needs. Only the copy that
// packaging/phone/shell.go corrects does, and a build without it has to leave scripts to a real shell.
var Sound = sync.OnceValue(func() bool {
	const (
		script = "x='a b\nc d'; printf '%s|' \"${x% *}\" \"${x:-$(echo wrong >&2)}\" ${x:+-H \"O: y\"}"
		right  = "a b\nc|a b\nc d|-H|O: y|"
	)
	var out, errs bytes.Buffer
	code, err := Script{Path: "sound", Dir: os.TempDir(), Out: &out, Err: &errs}.run(context.Background(), []byte(script))
	return err == nil && code == 0 && out.String() == right && errs.Len() == 0
})

// ani-cli is written for any POSIX shell, but uses "local", which POSIX leaves out and every shell has.
func parse(name string, text []byte) (*syntax.File, error) {
	return syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(bytes.NewReader(text), name)
}

func (s Script) find(name string) Program {
	name = filepath.Base(name)
	if p := s.Programs[name]; p != nil {
		return p
	}
	return tools[name]
}

// rewrite answers what the shell itself would look for on the disk, or can't do.
func (s Script) rewrite(ctx context.Context, args []string) ([]string, error) {
	switch {
	case args[0] == "command" && len(args) == 3 && args[1] == "-v" && s.find(args[2]) != nil:
		return []string{"echo", args[2]}, nil
	case args[0] == "trap" && len(args) > 1 && !slices.Contains(args, "EXIT") && !slices.Contains(args, "ERR"):
		return []string{"true"}, nil // a run that is stopped has nothing left to clean: its directory goes as a whole
	case args[0] == "[" || args[0] == "test": // the library's own trips over words like "-d" and "("
		return append([]string{testName}, args...), nil
	}
	return args, nil
}

func (s Script) call(ctx context.Context, args []string) error {
	h := interp.HandlerCtx(ctx)
	c := Call{
		Name: filepath.Base(args[0]), Args: args[1:], Dir: h.Dir, In: h.Stdin, Out: h.Stdout, Err: h.Stderr,
		Env: func(name string) string { return h.Env.Get(name).String() },
	}
	if c.In == nil {
		c.In = strings.NewReader("")
	}
	if code := s.serve(ctx, c); code != 0 {
		return interp.ExitStatus(uint8(code))
	}
	return nil
}

func (s Script) serve(ctx context.Context, c Call) (code int) {
	if c.Name == "nohup" || c.Name == "env" && len(c.Args) > 0 { // these two only pass on what follows
		if len(c.Args) == 0 {
			return notFound
		}
		c.Name, c.Args = filepath.Base(c.Args[0]), c.Args[1:]
	}
	p := s.find(c.Name)
	if p == nil {
		fmt.Fprintln(c.Err, c.Name+": not found")
		return notFound
	}
	defer func() {
		if v := recover(); v != nil {
			slog.Error("a tool fell over", "tool", c.Name, "why", v, "stack", string(debug.Stack()))
			fmt.Fprintf(c.Err, "%s: %v\n", c.Name, v)
			code = usage
		}
	}()
	return p(ctx, c)
}

// path is a file as the script means it.
func (c Call) path(name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(c.Dir, name)
}

func (c Call) fail(code int, format string, a ...any) int {
	fmt.Fprintf(c.Err, c.Name+": "+format+"\n", a...)
	return code
}

// Unknown lists what a script calls that nobody here answers to. Much of that is never reached, such as
// the players, so what counts is whether a new version calls more than the last one.
func Unknown(path string, text []byte, programs []string) (names []string, err error) {
	file, err := parse(path, text)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{"am": true}
	for _, p := range programs {
		known[p] = true
	}
	syntax.Walk(file, func(n syntax.Node) bool {
		if f, ok := n.(*syntax.FuncDecl); ok {
			known[f.Name.Value] = true
		}
		return true
	})
	syntax.Walk(file, func(n syntax.Node) bool {
		if c, ok := n.(*syntax.CallExpr); ok {
			for i := range c.Args {
				name := c.Args[i].Lit()
				if name == "nohup" || name == "command" || name == "env" { // the next word is the one
					continue
				}
				if name != "" && !strings.HasPrefix(name, "-") && !known[name] && tools[name] == nil && !interp.IsBuiltin(name) {
					known[name] = true
					names = append(names, name)
				}
				break
			}
		}
		return true
	})
	slices.Sort(names)
	return names, nil
}
