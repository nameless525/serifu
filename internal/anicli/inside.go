//go:build inside

package anicli

import (
	"context"
	"io"
	"maps"
	"os"
	"slices"
	"sync"

	"serifu/internal/shell"
)

// On a phone no app may start another program. There the script runs in this process, in a shell written in
// Go, and what it calls is either ours anyway or one of that shell's own tools.
const inside = true

// extra is what the scripts of our tests call and ani-cli doesn't.
var extra map[string]shell.Program

// start runs the script. good is whether that found nothing wrong.
func (a runArgs) start(ctx context.Context, s start) (good bool, err error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop() // whatever it left running in the background
	programs := maps.Clone(extra)
	if programs == nil {
		programs = map[string]shell.Program{}
	}
	for _, name := range s.names {
		programs[name] = func(ctx context.Context, c shell.Call) int {
			return stand(ctx, name, s.dir, c.Dir, c.Args, c.In, c.Out, c.Err)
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

// Fits says whether a newer script can take the place of the one that came along: it may not call for any
// program that the old one could do without.
func Fits(old string, new []byte) bool {
	names := slices.Concat(bridgeNames, filmNames, []string{"curl", fetchName})
	text, err := os.ReadFile(old)
	if err != nil {
		return false
	}
	before, err := shell.Unknown(old, text, names)
	now, nerr := shell.Unknown("ani-cli", new, names)
	return err == nil && nerr == nil && !slices.ContainsFunc(now, func(n string) bool { return !slices.Contains(before, n) })
}
