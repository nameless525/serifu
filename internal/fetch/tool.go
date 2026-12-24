package fetch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"serifu/internal/host"
)

// Tool answers in the place of the programs that ani-cli downloads with.
type Tool struct {
	FFmpeg string // the real one
	AtOnce int    // how many pieces, whatever the command line says. 0 goes by that
	Agent  string // when the command line doesn't name one
	Client *http.Client
}

// Exit codes, as the programs have them.
const (
	fine    = 0
	failed  = 1
	misused = 2
	stopped = 130
)

// valued are the options of yt-dlp that take a value and may come with a web address in it.
var valued = map[string]string{
	"--referer": "referer", "--add-header": "header", "--add-headers": "header", "--user-agent": "agent",
	"-N": "many", "--concurrent-fragments": "many", "-P": "path", "--paths": "path", "-o": "out", "--output": "out",
	"--ffmpeg-location": "ffmpeg", "--fragment-retries": "", "--retries": "", "-R": "", "--retry-sleep": "", "-f": "", "--format": "", "--proxy": "",
}

// readYtDlp reads what ani-cli asks of yt-dlp. The last word on anything counts.
func readYtDlp(args []string) (f Film, ok bool) {
	home, name := ".", ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		long, value, joined := strings.Cut(a, "=")
		joined = joined && strings.HasPrefix(a, "--")
		if !joined {
			long = a
		}
		what, known := valued[long]
		switch {
		case !strings.HasPrefix(a, "-"):
			if isWeb(a) {
				f.URL = a
			}
			continue
		case !known:
			// Something new. What comes after it is its value, unless it is plainly not.
			if !joined && i+2 < len(args) && !strings.HasPrefix(args[i+1], "-") && !isWeb(args[i+1]) {
				i++
			}
			continue
		case !joined:
			if i++; i == len(args) {
				return f, false
			}
			value = args[i]
		}
		switch what {
		case "referer":
			f.Referer = value
		case "agent":
			f.Agent = value
		case "header":
			f.header(value)
		case "many":
			f.AtOnce, _ = strconv.Atoi(value)
		case "ffmpeg":
			f.FFmpeg = value
		case "out":
			name = value
		case "path":
			if temp, ok := strings.CutPrefix(value, "temp:"); ok {
				f.Temp = temp
			} else {
				home = strings.TrimPrefix(value, "home:")
			}
		}
	}
	f.Out = name
	if !filepath.IsAbs(name) {
		f.Out = filepath.Join(home, name)
	}
	return f, f.URL != "" && name != ""
}

func (f *Film) header(line string) {
	name, value, _ := strings.Cut(line, ":")
	value = strings.TrimSpace(value)
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "referer":
		f.Referer = value
	case "origin":
		f.Origin = value
	case "user-agent":
		f.Agent = value
	}
}

func isWeb(s string) bool {
	s = strings.ToLower(s)
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

// YtDlp does what ani-cli asks of yt-dlp, and says what yt-dlp would.
func (t Tool) YtDlp(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	f, ok := readYtDlp(args)
	if !ok {
		fmt.Fprintln(stderr, "ERROR: [serifu] There is nothing to fetch.")
		return misused
	}
	f.FFmpeg = cmp.Or(t.FFmpeg, f.FFmpeg)
	return t.get(ctx, f, stdout, stderr)
}

// get fetches a film and tells of it, in lines that end up in internal/anicli.
func (t Tool) get(ctx context.Context, f Film, stdout, stderr io.Writer) int {
	f.AtOnce, f.Agent, f.Client = cmp.Or(t.AtOnce, f.AtOnce), cmp.Or(f.Agent, t.Agent), t.Client
	f.Tell = func(p Progress) { fmt.Fprintln(stdout, p) }
	err := Get(ctx, f)
	var g *GaveUp
	var ours disk
	switch {
	case err == nil:
		return fine
	case ctx.Err() != nil:
		return stopped
	case errors.As(err, &g):
		fmt.Fprintf(stderr, "ERROR: [download] %v\n", err)
	case errors.As(err, &ours):
		fmt.Fprintf(stderr, "ERROR: [disk] %v\n", err)
	default:
		fmt.Fprintf(stderr, "ERROR: [serifu] %v\n", err)
	}
	return failed
}

// String is the line that yt-dlp prints.
func (p Progress) String() string {
	if p.Trouble != nil {
		return fmt.Sprintf("[download] Got error: %v. Retrying in %d s...", p.Trouble, int((p.Wait+time.Second-1)/time.Second))
	}
	s := fmt.Sprintf("[download] %5.1f%%", p.Pct)
	if p.Total > 0 {
		s += " of "
		if p.Guess {
			s += "~ "
		}
		s += size(float64(p.Total))
	}
	if p.Rate > 0 {
		s += " at " + size(p.Rate) + "/s"
	}
	if p.Left >= 0 {
		s += " ETA " + clockFace(p.Left)
	}
	if p.Pieces > 0 {
		s += fmt.Sprintf(" (frag %d/%d)", p.Piece, p.Pieces)
	}
	return s
}

func size(n float64) string {
	for _, u := range []string{"B", "KiB", "MiB"} {
		if n < 1024 {
			return fmt.Sprintf("%.2f%s", n, u)
		}
		n /= 1024
	}
	return fmt.Sprintf("%.2fGiB", n)
}

func clockFace(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%02d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

// ---- ffmpeg

// webOnly are options of ffmpeg for an address on the web. They mean nothing for a file.
var webOnly = []string{"-referer", "-headers", "-user_agent", "-extension_picky", "-allowed_extensions", "-allowed_segment_extensions",
	"-reconnect", "-reconnect_streamed", "-reconnect_delay_max", "-reconnect_on_network_error", "-reconnect_on_http_error", "-rw_timeout", "-timeout", "-http_persistent", "-tls_verify", "-protocol_whitelist"}

// input is an address in a call of ffmpeg.
type input struct {
	Film
	from, to int // its arguments, with the options before it
	rest     []string
}

// readFFmpeg finds the addresses. plain is a call that only copies them into one mp4, as ani-cli's does.
func readFFmpeg(args []string) (in []input, plain bool) {
	plain = true
	var now input
	for i := 0; i < len(args); i++ {
		a, value := args[i], ""
		if i+1 < len(args) {
			value = args[i+1]
		}
		switch {
		case a == "-i" && isWeb(value):
			i++
			now.URL, now.to = value, i+1
			in = append(in, now)
			now = input{from: i + 1}
			continue
		case a == "-i":
			i++
			now = input{from: i + 1}
			plain = false
			continue
		case slices.Contains(webOnly, a):
			i++
			switch a {
			case "-referer":
				now.Referer = value
			case "-user_agent":
				now.Agent = value
			case "-headers":
				for _, l := range strings.FieldsFunc(value, func(r rune) bool { return r == '\r' || r == '\n' }) {
					now.header(l)
				}
			}
			continue
		case a == "-loglevel", a == "-v", a == "-c" && value == "copy":
			now.rest = append(now.rest, a, value)
			i++
			continue
		case a == "-stats", a == "-y", a == "-hide_banner", a == "-nostdin":
		case i == len(args)-1 && strings.HasSuffix(a, ".mp4") && !strings.HasPrefix(a, "-"):
		default:
			plain = false
		}
		now.rest = append(now.rest, a)
	}
	last := args[max(len(args)-1, 0):]
	return in, plain && len(in) > 0 && len(in) <= 2 && in[len(in)-1].to < len(args) && len(last) == 1 && strings.HasSuffix(last[0], ".mp4")
}

// Run answers as ffmpeg: what is on the web is fetched first, and the rest is the real one's.
func (t Tool) Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	in, plain := readFFmpeg(args)
	if len(in) == 0 {
		return t.pass(ctx, args, stdout, stderr)
	}
	if plain {
		f := in[0].Film
		f.Out, f.FFmpeg = args[len(args)-1], t.FFmpeg
		if len(in) == 2 {
			f.Audio = in[1].URL
		}
		return t.get(ctx, f, stdout, stderr)
	}
	dir, err := os.MkdirTemp("", "serifu-film-")
	if err != nil {
		fmt.Fprintf(stderr, "ERROR: [serifu] %v\n", err)
		return failed
	}
	defer clean(dir)
	var local []string
	at := 0
	for n, x := range in {
		f := x.Film
		f.Out, f.FFmpeg = filepath.Join(dir, strconv.Itoa(n)+".mp4"), t.FFmpeg
		if code := t.get(ctx, f, stdout, stderr); code != fine {
			return code
		}
		local = append(append(append(local, args[at:x.from]...), x.rest...), "-i", f.Out)
		at = x.to
	}
	return t.pass(ctx, append(local, args[at:]...), stdout, stderr)
}

func (t Tool) pass(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cmd := exec.CommandContext(ctx, t.FFmpeg, args...)
	host.Quiet(cmd)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return host.Exit(exit)
	case err != nil:
		fmt.Fprintf(stderr, "ERROR: [serifu] %v\n", err)
		return 126
	}
	return fine
}
