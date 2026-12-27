package downloads

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"serifu/internal/ffmpeg"
	"serifu/internal/host"
)

// Film is what ffmpeg says about a video file.
type Film struct {
	Seconds float64 `json:"seconds,omitempty"`
	Height  int     `json:"height,omitempty"`
	Text    bool    `json:"text,omitempty"` // it has a subtitle track
	hevc    bool
	odd     bool // Safari would not play it as it is
}

// HEVC says how the picture is packed. Look finds out, and it is not kept.
func (f Film) HEVC() bool { return f.hevc }

const (
	lookLimit = 10 * time.Second
	textLimit = 30 * time.Second
	maxText   = 6 << 20
)

var (
	inputRe  = regexp.MustCompile(`(?m)^Input #0, (\S+), from`)
	lengthRe = regexp.MustCompile(`(?m)^  Duration: (\d+):(\d+):(\d+(?:\.\d+)?)`)
	videoRe  = regexp.MustCompile(`(?m)^  Stream #0:\d+\S*: Video: (\w+).*?, \d{2,5}x(\d{2,5})`)
	textRe   = regexp.MustCompile(`(?m)^  Stream #0:\d+\S*: Subtitle: `)
)

// reading is how every ffmpeg here starts: no questions, and nothing but this file is opened,
// whatever the file says about other addresses.
func reading(file string) []string {
	return []string{"-nostdin", "-hide_banner", "-protocol_whitelist", "file,pipe", "-i", file}
}

// Look asks ffmpeg what is in a file. ok is false when there is no ffmpeg or no video.
func Look(ctx context.Context, path, file string) (f Film, ok bool) {
	if path == "" {
		return f, false
	}
	ctx, cancel := context.WithTimeout(ctx, lookLimit)
	defer cancel()
	text, _ := said(ctx, path, reading(file)) // it always fails, for want of an output
	return readLook(text)
}

func readLook(s string) (f Film, ok bool) {
	in, v := inputRe.FindStringSubmatch(s), videoRe.FindStringSubmatch(s)
	if in == nil || v == nil {
		return f, false
	}
	f.Height, _ = strconv.Atoi(v[2])
	if m := lengthRe.FindStringSubmatch(s); m != nil {
		for _, x := range m[1:] {
			n, _ := strconv.ParseFloat(x, 64)
			f.Seconds = f.Seconds*60 + n
		}
	}
	f.Text = textRe.MatchString(s)
	f.hevc = v[1] == "hevc"
	f.odd = !strings.Contains(in[1], "mp4") || f.hevc && !strings.Contains(v[0], "(hvc1 /")
	return f, true
}

// Fit looks at a finished file, and wraps it again when Safari could not open it: HEVC has to be
// marked hvc1 there, and ffmpeg marks it hev1. The picture and sound themselves are not touched. It
// returns nil when nothing could be found out.
func Fit(ctx context.Context, path, file string) *Film {
	f, ok := Look(ctx, path, file)
	if !ok {
		return nil
	}
	if f.odd {
		fitted := file + ".fit"
		defer os.Remove(fitted)
		args := append(reading(file), "-v", "error", "-y", "-map", "0:v:0", "-map", "0:a?", "-map", "0:s?", "-c", "copy")
		if f.Text {
			args = append(args, "-c:s", "mov_text")
		}
		if f.hevc {
			args = append(args, "-tag:v", "hvc1")
		}
		text, err := said(ctx, path, append(args, "-movflags", "+faststart", "-f", "mp4", fitted))
		if err == nil {
			err = host.Replace(fitted, file)
		}
		if err != nil {
			slog.Warn("could not fit a download for Safari", "file", file, "err", err, "ffmpeg", strings.TrimSpace(text))
		}
	}
	return &f
}

// Text reads the subtitles out of a video, as WebVTT.
func Text(ctx context.Context, path, file string) ([]byte, error) {
	if path == "" {
		return nil, errors.New("no ffmpeg")
	}
	ctx, cancel := context.WithTimeout(ctx, textLimit)
	defer cancel()
	var problem bytes.Buffer
	text := atMost{left: maxText, full: cancel}
	code, err := ffmpeg.Run(ctx, path, append(reading(file), "-v", "error", "-map", "0:s:0", "-f", "webvtt", "-"), nil, &text, &problem)
	switch {
	case text.left < 0:
		err = errors.New("the subtitles are too large")
	case code != 0 || err != nil:
		err = errors.New(cmp.Or(strings.TrimSpace(problem.String()), ended(code, err).Error()))
	}
	return text.Bytes(), err
}

// atMost keeps so many bytes, and calls full when there are more.
type atMost struct {
	bytes.Buffer
	left int
	full func()
}

func (a *atMost) Write(p []byte) (int, error) {
	if a.left -= len(p); a.left < 0 {
		a.full()
		return 0, io.ErrShortWrite
	}
	return a.Buffer.Write(p)
}

// ReadFrom hides bytes.Buffer's, which would bypass Write.
func (a *atMost) ReadFrom(r io.Reader) (int64, error) { return io.Copy(struct{ io.Writer }{a}, r) }

// said returns all that ffmpeg said. The error is nil when it was content.
func said(ctx context.Context, path string, args []string) (text string, err error) {
	var out bytes.Buffer
	code, err := ffmpeg.Run(ctx, path, args, nil, &out, &out)
	return out.String(), ended(code, err)
}

func ended(code int, err error) error {
	if err == nil && code != 0 {
		return fmt.Errorf("ffmpeg ended with %d", code)
	}
	return err
}
