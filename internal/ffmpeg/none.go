//go:build !inside

package ffmpeg

import (
	"context"
	"errors"
	"io"
)

const linked = false

func inside(context.Context, []string, io.Reader, io.Writer, io.Writer) (int, error) {
	return unstarted, errors.New("there is no ffmpeg in this build")
}
