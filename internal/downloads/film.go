package downloads

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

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
func Look(ctx context.Context, ffmpeg, file string) (f Film, ok bool) {
	if ffmpeg == "" {
		return f, false
	}
	ctx, cancel := context.WithTimeout(ctx, lookLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, reading(file)...)
	host.Quiet(cmd)
	out, _ := cmd.CombinedOutput() // it always fails, for want of an output
	return readLook(string(out))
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
func Fit(ctx context.Context, ffmpeg, file string) *Film {
	f, ok := Look(ctx, ffmpeg, file)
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
		cmd := exec.CommandContext(ctx, ffmpeg, append(args, "-movflags", "+faststart", "-f", "mp4", fitted)...)
		host.Quiet(cmd)
		out, err := cmd.CombinedOutput()
		if err == nil {
			err = host.Replace(fitted, file)
		}
		if err != nil {
			slog.Warn("could not fit a download for Safari", "file", file, "err", err, "ffmpeg", strings.TrimSpace(string(out)))
		}
	}
	return &f
}

// Text reads the subtitles out of a video, as WebVTT.
func Text(ctx context.Context, ffmpeg, file string) ([]byte, error) {
	if ffmpeg == "" {
		return nil, errors.New("no ffmpeg")
	}
	ctx, cancel := context.WithTimeout(ctx, textLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, append(reading(file), "-v", "error", "-map", "0:s:0", "-f", "webvtt", "-")...)
	host.Quiet(cmd)
	var problem bytes.Buffer
	cmd.Stderr = &problem
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(out, maxText+1))
	if len(data) > maxText {
		cancel()
		err = errors.New("the subtitles are too large")
	}
	if werr := cmd.Wait(); werr != nil && err == nil {
		err = errors.New(cmp.Or(strings.TrimSpace(problem.String()), werr.Error()))
	}
	return data, err
}
