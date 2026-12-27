// Package ffmpeg runs ffmpeg: the program at a path, or the one that is part of this program. A phone
// doesn't let an app start other programs, so there the same work is done in the process itself, with
// ffmpeg's own libraries. That needs the build tag "inside". See packaging/ffmpeg for the libraries.
package ffmpeg

import (
	"context"
	"errors"
	"io"
	"os/exec"

	"serifu/internal/host"
)

// Inside is the path of the ffmpeg that is part of this program, where there is one.
const Inside = "(inside)"

// Exit codes, as ffmpeg and a shell have them.
const (
	fine      = 0
	failed    = 1
	unstarted = 126
	stopped   = 255 // what ffmpeg says after a signal
)

// Linked says whether this build has it.
func Linked() bool { return linked }

// Run runs the ffmpeg at path, or the one in this program when path is Inside. code is how it ended; err
// is only for one that could not be started or was stopped by ctx. Without in it has no input of its own.
func Run(ctx context.Context, path string, args []string, in io.Reader, out, errs io.Writer) (code int, err error) {
	if err := ctx.Err(); err != nil {
		return unstarted, err
	}
	if path == Inside {
		if out == nil {
			out = io.Discard
		}
		if errs == nil {
			errs = io.Discard
		}
		return inside(ctx, args, in, out, errs)
	}
	cmd := exec.CommandContext(ctx, path, args...)
	host.Quiet(cmd)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, errs
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return host.Exit(exit), ctx.Err()
	case err != nil:
		return unstarted, err
	}
	return fine, nil
}
