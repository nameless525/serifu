//go:build inside

package anicli

import (
	"context"
	"os"
	"slices"

	"serifu/internal/shell"
)

// On a phone no app may start another program. There the script runs in this process, in a shell written in
// Go, and what it calls is either ours anyway or one of that shell's own tools.
const inside = true

// start runs the script. good is whether that found nothing wrong.
func (a runArgs) start(ctx context.Context, s start) (good bool, err error) { return a.here(ctx, s) }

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
