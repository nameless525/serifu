//go:build inside || windows || ownshell

package anicli

import (
	"context"
	"io"
	"maps"
	"os"
	"slices"
	"sync"

	"serifu/internal/host"
	"serifu/internal/shell"
)

// One lookup of ani-cli starts 200 to 500 small programs: sed, grep, and a copy of the shell for every $(...).
// Elsewhere that takes a fraction of a second, but Windows needs 10 to 40 ms for each, and more with a virus
// scanner. So there the script runs in this process, in the shell written in Go that the phones have, and the
// only other program is curl, if that. Builds for other systems leave the shell out, because it would make them
// larger for little. The tag "ownshell" is for trying it there.

// within says whether to do that. SERIFU_SHELL=own or =system decides it by hand.
func within(script string) bool {
	if inside {
		return true
	}
	ours := host.OS == "windows"
	switch os.Getenv("SERIFU_SHELL") {
	case "own":
		ours = true
	case "system":
		ours = false
	}
	if ours && host.Exe != "" && host.IsProgram(script) { // something that starts ani-cli, and not the script
		ours = false
	}
	return ours && shell.Sound()
}

// extra is what the scripts of our tests call and ani-cli doesn't.
var extra map[string]shell.Program

// here runs the script in this process. good is whether that found nothing wrong.
func (a runArgs) here(ctx context.Context, s start) (good bool, err error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop() // whatever it left running in the background
	programs := maps.Clone(extra)
	if programs == nil {
		programs = map[string]shell.Program{}
	}
	for _, name := range s.names {
		programs[name] = func(ctx context.Context, c shell.Call) int {
			return stand(caller{ctx: ctx, at: c.Dir, within: true}, name, s.dir, c.Args, c.In, c.Out, c.Err)
		}
	}
	code, err := shell.Run(ctx, shell.Script{Path: s.script, Args: s.args, Dir: s.dir, Out: &inTurn{w: s.out}, Err: &inTurn{w: s.errs}, Programs: programs,
		Env: slices.Concat(s.env, []string{"ANI_CLI_MENU=" + bridgeName}, a.env)})
	return code == 0, err
}

// inTurn is for what several write to at once: a script's background jobs, and the ends of its pipes.
type inTurn struct {
	mu sync.Mutex
	w  io.Writer
}

func (t *inTurn) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.w.Write(p)
}
