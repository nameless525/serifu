//go:build inside

package ffmpeg

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"serifu/internal/fetch/fetchtest"
)

// real is the small ffmpeg of Serifu's packages, which this one has to equal.
func real(t testing.TB) string {
	path := os.Getenv("SERIFU_FFMPEG")
	if path == "" {
		t.Skip("SERIFU_FFMPEG has to say where the ffmpeg from packaging/ffmpeg is")
	}
	return path
}

// big is a whole ffmpeg, for making films that the small one can't.
func big(t testing.TB, args ...string) {
	t.Helper()
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip("no " + name + " here to make and look at films")
		}
	}
	if out, err := exec.Command("ffmpeg", append([]string{"-nostdin", "-v", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
		t.Skipf("the ffmpeg here can't make this film: %v: %s", err, out)
	}
}

func run(t testing.TB, path string, args ...string) (code int, out, errs string) {
	t.Helper()
	var o, e bytes.Buffer
	code, err := Run(t.Context(), path, args, nil, &o, &e)
	if err != nil {
		t.Fatal(err)
	}
	return code, o.String(), e.String()
}

func write(t testing.TB, file string, b []byte) string {
	t.Helper()
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func load(t testing.TB, file string) []byte {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// probe is all that ffprobe knows about a file: streams, tags, lengths, and each packet with its times
// and what is in it.
func probe(t testing.TB, file string) string {
	t.Helper()
	b, err := exec.Command("ffprobe", "-v", "error", "-show_streams", "-show_format", "-show_chapters", "-show_packets", "-show_data_hash", "md5", "-of", "json", file).Output()
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	var all map[string]any
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	delete(all["format"].(map[string]any), "filename")
	streams := map[string][]any{}
	packets, _ := all["packets"].([]any)
	for _, p := range packets {
		p := p.(map[string]any)
		delete(p, "pos")
		n := fmt.Sprint(p["stream_index"])
		streams[n] = append(streams[n], p)
	}
	all["packets"] = streams
	b, _ = json.MarshalIndent(all, "", " ")
	return string(b)
}

// films makes one of each kind.
type films struct{ dir, h264, hevc, late, fmp4, picture, sound, long, longSound, vtt, srt, ass string }

var makeFilms = sync.OnceValue(func() *films {
	dir, err := os.MkdirTemp("", "serifu-inside-")
	if err != nil {
		panic(err)
	}
	return &films{dir: dir}
})

func TestMain(m *testing.M) {
	code := m.Run()
	os.RemoveAll(makeFilms().dir)
	os.Exit(code)
}

var filming sync.Mutex

func film(t testing.TB) *films {
	t.Helper()
	filming.Lock()
	defer filming.Unlock()
	f := makeFilms()
	if f.ass != "" {
		return f
	}
	in := func(name string) string { return filepath.Join(f.dir, name) }
	const picture, sound = "testsrc2=size=320x180:rate=24000/1001:duration=6", "sine=frequency=440:sample_rate=44100:duration=6"
	both := []string{"-f", "lavfi", "-i", picture, "-f", "lavfi", "-i", sound}
	h264 := []string{"-c:v", "libx264", "-pix_fmt", "yuv420p", "-g", "24", "-bf", "2", "-c:a", "aac"}
	hevc := []string{"-c:v", "libx265", "-x265-params", "log-level=none:keyint=24", "-pix_fmt", "yuv420p", "-c:a", "aac"}
	big(t, append(append(both, h264...), "-f", "mpegts", in("h264.ts"))...)
	big(t, append(append(both, hevc...), "-f", "mpegts", in("hevc.ts"))...)
	big(t, append(append(both, h264...), "-output_ts_offset", "500", "-f", "mpegts", in("late.ts"))...)
	big(t, append(append(both, hevc...), "-tag:v", "hvc1", "-movflags", "frag_keyframe+empty_moov+default_base_moof", in("pieces.mp4"))...)
	big(t, append(append(both[:4:4], h264[:8]...), "-f", "mpegts", in("picture.ts"))...)
	big(t, append(both[4:8:8], "-c:a", "aac", "-output_ts_offset", "0.5", "-f", "mpegts", in("sound.ts"))...)
	// Longer than what ffmpeg keeps in memory while it waits for the other stream.
	big(t, "-f", "lavfi", "-i", "testsrc2=size=64x36:rate=24:duration=90", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-f", "mpegts", in("long.ts"))
	big(t, "-f", "lavfi", "-i", "sine=duration=90", "-c:a", "aac", "-f", "mpegts", in("longsound.ts"))
	f.long, f.longSound = in("long.ts"), in("longsound.ts")
	f.h264, f.hevc, f.late, f.fmp4, f.picture, f.sound = in("h264.ts"), in("hevc.ts"), in("late.ts"), in("pieces.mp4"), in("picture.ts"), in("sound.ts")
	f.vtt = write(t, in("a.vtt"), []byte("WEBVTT\n\nSTYLE\n::cue { color: red }\n\n1\n00:00.500 --> 00:01.500 align:start\nOne <i>and</i> &amp; two\nsecond line\n\n00:02.000 --> 00:04.000\n<v Rin>Où ça ?</v>\n\n00:03.000 --> 00:05.500\nおはよう\n"))
	f.srt = write(t, in("b.vtt"), []byte("1\r\n00:00:00,500 --> 00:00:01,500\r\n<b>Bold</b> and {\\an8}above\r\n\r\n2\r\n00:00:02,000 --> 00:00:04,000\r\nTwo\r\nlines\r\n"))
	f.ass = write(t, in("c.vtt"), []byte("[Script Info]\nScriptType: v4.00+\nPlayResX: 640\nPlayResY: 360\n\n[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\nStyle: Default,Arial,20,&H00FFFFFF,&H000000FF,&H00000000,&H00000000,-1,0,0,0,100,100,0,0,1,2,2,2,10,10,10,1\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:00.50,0:00:01.50,Default,,0,0,0,,{\\i1}Hello{\\i0}\\Nthere, you\nDialogue: 1,0:00:01.00,0:00:03.00,Default,,0,0,0,,At the same time\n"))
	return f
}

// same runs a command line through both, and compares what comes out. Its last argument is only the name
// of a file.
func same(t *testing.T, args ...string) (file, said string) {
	t.Helper()
	dir := t.TempDir()
	last := len(args) - 1
	theirs, ours := filepath.Join(dir, "theirs-"+args[last]), filepath.Join(dir, "ours-"+args[last])
	code, _, errs := run(t, real(t), append(args[:last:last], theirs)...)
	if code != 0 {
		t.Fatalf("the real one: %d %s", code, errs)
	}
	code, _, said = run(t, Inside, append(args[:last:last], ours)...)
	if code != 0 {
		t.Fatalf("ours: %d %s", code, said)
	}
	if want, got := probe(t, theirs), probe(t, ours); got != want {
		w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
		for i := range w {
			if i >= len(g) || g[i] != w[i] {
				t.Errorf("line %d of %d and %d:\nreal %s\nours %s", i, len(w), len(g), strings.Join(w[max(0, i-6):i+1], "\n"), strings.Join(g[max(0, i-6):min(i+1, len(g))], "\n"))
				break
			}
		}
	} else if !bytes.Equal(load(t, theirs), load(t, ours)) {
		t.Error("the same packets lie in another order")
	}
	return ours, said
}

// join is how internal/fetch calls.
func join(more ...string) []string {
	return append([]string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y"}, more...)
}

var whole = []string{"-map", "0:v:0?", "-map", "0:a?", "-c", "copy"}

func with(parts ...[]string) (out []string) {
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

var only = []string{"-protocol_whitelist", "file,pipe"}

func TestJoin(t *testing.T) {
	real(t)
	f := film(t)
	mp4 := []string{"-movflags", "+faststart", "-f", "mp4", "out.mp4"}
	hvc1 := []string{"-tag:v", "hvc1"}
	list := func(name, text string) string {
		return write(t, filepath.Join(f.dir, name), []byte("ffconcat version 1.0\n"+text))
	}
	three := list("three.ffconcat", "file h264.ts\nduration 6.000000\nfile late.ts\nduration 6.000000\nfile h264.ts\nduration 6.000000\n")
	short := list("short.ffconcat", "file h264.ts\nduration 4.000000\nfile late.ts\nduration 7.500000\nfile h264.ts\nduration 6.000000\n")
	unsaid := list("unsaid.ffconcat", "file h264.ts\nfile late.ts\n")
	glued := write(t, filepath.Join(f.dir, "glued.ts"), append(load(t, f.h264), load(t, f.late)...))
	cut := write(t, filepath.Join(f.dir, "cut.ts"), load(t, f.h264)[:100_003])
	cutMP4 := write(t, filepath.Join(f.dir, "cut.mp4"), load(t, f.fmp4)[:90_001])
	middle := write(t, filepath.Join(f.dir, "middle.ts"), load(t, f.h264)[188*200:]) // it begins between two whole pictures
	tiny := write(t, filepath.Join(f.dir, "tiny.ts"), fetchtest.TS(0, 40, fetchtest.Early, true, true))
	wraps := write(t, filepath.Join(f.dir, "wraps.ts"), fetchtest.TS(0, 40, float64(1<<33)/90000-2, true, true))
	separate := []string{"-map", "0:v:0", "-map", "1:a:0", "-c", "copy"}
	for name, args := range map[string][]string{
		"h264":            with(only, []string{"-i", f.h264}, whole, mp4),
		"hevc":            with(only, []string{"-i", f.hevc}, whole, hvc1, mp4),
		"hevc as it is":   with(only, []string{"-i", f.hevc}, whole, mp4),
		"pieces of mp4":   with(only, []string{"-i", f.fmp4}, whole, hvc1, mp4),
		"three parts":     with(only, []string{"-f", "concat", "-i", three}, whole, mp4),
		"wrong lengths":   with(only, []string{"-f", "concat", "-i", short}, whole, mp4),
		"no lengths":      with(only, []string{"-f", "concat", "-i", unsaid}, whole, mp4),
		"glued":           with(only, []string{"-i", glued}, whole, mp4),
		"cut off":         with(only, []string{"-i", cut}, whole, mp4),
		"cut off mp4":     with(only, []string{"-i", cutMP4}, whole, mp4),
		"from the middle": with(only, []string{"-i", middle}, whole, mp4),
		"tiny":            with(only, []string{"-i", tiny}, whole, mp4),
		"clock wraps":     with(only, []string{"-i", wraps}, whole, mp4),
		"only sound":      with(only, []string{"-i", f.sound}, whole, mp4),
		"two files":       with(only, []string{"-i", f.picture}, only, []string{"-i", f.sound}, separate, mp4),
		"two long files":  with(only, []string{"-i", f.long}, only, []string{"-i", f.longSound}, separate, mp4),
		"sound later":     with(only, []string{"-i", f.picture, "-itsoffset", "0.500"}, only, []string{"-i", f.sound}, separate, mp4),
		"sound earlier":   with(only, []string{"-i", f.picture, "-itsoffset", "-0.750"}, only, []string{"-i", f.sound}, separate, mp4),
		"sound in parts":  with(only, []string{"-i", f.picture}, only, []string{"-f", "concat", "-i", three}, separate, mp4),
		"nothing chosen":  {"-i", f.picture, "-i", f.h264, "-i", f.vtt, "-c", "copy", "-c:s", "mov_text", "out.mp4"},
		"no sound":        {"-i", f.h264, "-c", "copy", "-an", "out.mp4"},
	} {
		t.Run(name, func(t *testing.T) { same(t, join(args...)...) })
	}
	t.Run("fetched pieces", func(t *testing.T) { // the pictures themselves
		in := write(t, filepath.Join(f.dir, "fetched.ts"), bytes.Join(fetchtest.Pieces(6), nil))
		file, _ := same(t, join(with([]string{"-i", in}, whole, mp4)...)...)
		b := load(t, file)
		for i := range 6 * fetchtest.PerSecond {
			at := bytes.Index(b, bytes.Repeat(fetchtest.Mark(i), 96))
			if at < 0 {
				t.Fatalf("picture %d is missing or out of order", i)
			}
			b = b[at+4*96:]
		}
	})
}

func TestSubtitles(t *testing.T) {
	real(t)
	f := film(t)
	in, _ := same(t, join(with([]string{"-i", f.h264}, whole, []string{"out.mp4"})...)...)
	empty := write(t, filepath.Join(f.dir, "empty.vtt"), []byte("WEBVTT\n\n"))
	for name, subs := range map[string]string{"vtt": f.vtt, "srt": f.srt, "ass": f.ass, "none": empty} {
		t.Run(name, func(t *testing.T) {
			// This is ani-cli's own call.
			film, _ := same(t, "-y", "-loglevel", "error", "-i", in, "-i", subs, "-map", "0", "-map", "-0:s", "-map", "1", "-c", "copy", "-c:s", "mov_text", "out.mp4")
			text := func(path string) string {
				code, out, errs := run(t, path, "-nostdin", "-hide_banner", "-protocol_whitelist", "file,pipe", "-i", film, "-v", "error", "-map", "0:s:0", "-f", "webvtt", "-")
				if code != 0 || errs != "" {
					t.Errorf("%d %s", code, errs)
				}
				return out
			}
			if want, got := text(real(t)), text(Inside); got != want || !strings.HasPrefix(got, "WEBVTT") {
				t.Errorf("%q, not %q", got, want)
			}
			// And as Fit does with a film that has them, and once more over ani-cli's.
			same(t, "-nostdin", "-hide_banner", "-protocol_whitelist", "file,pipe", "-i", film, "-v", "error", "-y", "-map", "0:v:0", "-map", "0:a?", "-map", "0:s?",
				"-c", "copy", "-c:s", "mov_text", "-movflags", "+faststart", "-f", "mp4", "out.fit")
			same(t, "-y", "-loglevel", "error", "-i", film, "-i", f.srt, "-map", "0", "-map", "-0:s", "-map", "1", "-c", "copy", "-c:s", "mov_text", "out.mp4")
			same(t, join("-i", film, "-map", "0", "-c", "copy", "out.mp4")...)
			for _, kind := range []string{"vtt", "srt", "ass"} {
				if name == "none" && kind != "vtt" {
					continue // ffprobe has nothing to say about those
				}
				for _, from := range []string{subs, film} {
					file, _ := same(t, "-v", "error", "-i", from, "-map", "0:s:0", "out."+kind)
					theirs := strings.Replace(file, "ours-", "theirs-", 1)
					if !bytes.Equal(load(t, file), load(t, theirs)) {
						t.Errorf("%s from %s: %s\nnot %s", kind, from, load(t, file), load(t, theirs))
					}
				}
			}
		})
	}
}

// at is where a thing is in memory, which is another place each time.
var at = regexp.MustCompile(`@ 0x[0-9a-f]+`)

func TestLook(t *testing.T) {
	real(t)
	f := film(t)
	look := func(path, file string) (int, string) {
		code, out, errs := run(t, path, "-nostdin", "-hide_banner", "-protocol_whitelist", "file,pipe", "-i", file)
		return code, out + at.ReplaceAllString(errs, "@")
	}
	for _, file := range []string{f.h264, f.hevc, f.fmp4, f.late, f.sound, f.vtt, f.srt, f.ass} {
		_, want := look(real(t), file)
		if code, got := look(Inside, file); got != want || code != 1 {
			t.Errorf("%s: %d %s\nnot %s", file, code, got, want)
		}
	}
	mp4, _ := same(t, "-v", "error", "-i", f.hevc, "-i", f.vtt, "-c", "copy", "-c:s", "mov_text", "out.mp4")
	if _, got := look(Inside, mp4); !regexp.MustCompile(`(?m)^Input #0, mov,mp4\S+, from '`).MatchString(got) ||
		!regexp.MustCompile(`(?m)^  Duration: 00:00:0\d\.\d\d,`).MatchString(got) ||
		!regexp.MustCompile(`(?m)^  Stream #0:0\S*: Video: hevc .*\(hev1 /.*, 320x180`).MatchString(got) ||
		!regexp.MustCompile(`(?m)^  Stream #0:2\S*: Subtitle: mov_text`).MatchString(got) {
		t.Error(got)
	}
	for name, b := range map[string][]byte{
		"empty": nil, "words": []byte("<html>this is not a film</html>"), "zeros": make([]byte, 5000),
		"noise": noise(1, 100_000), "head": load(t, mp4)[:700],
	} {
		file := write(t, filepath.Join(f.dir, name), b)
		_, want := look(real(t), file)
		code, got := look(Inside, file)
		if code == 0 || got == "" || strings.Contains(want, "Input #0") != strings.Contains(got, "Input #0") {
			t.Errorf("%s: %d %s\nnot %s", name, code, got, want)
		}
	}
	if code, got := look(Inside, filepath.Join(f.dir, "not there")); code != 1 || !strings.Contains(got, "No such file") {
		t.Error(code, got)
	}
}

func noise(seed uint64, n int) []byte {
	b := make([]byte, n)
	r := rand.NewChaCha8([32]byte{byte(seed), byte(seed >> 8)})
	r.Read(b)
	return b
}

func TestAnswers(t *testing.T) {
	for _, c := range []struct {
		args      string
		code      int
		out, errs string
	}{
		{"-hide_banner -h demuxer=hls", 0, "", "Unknown format 'hls'."},
		{"-hide_banner -h demuxer=mpegts", 0, "", "Demuxer mpegts"},
		{"-version", 0, "ffmpeg version 9", ""},
		{"-hide_banner -i x -colour red y.mp4", 1, "", "Unrecognized option 'colour'."},
		{"-hide_banner -i x -map:v 0 y.mp4", 1, "", "Unrecognized option 'map:v'."},
		{"-hide_banner -c copy -i x y.mp4", 1, "", "Option -c is for an output"},
		{"-hide_banner -i x -itsoffset 1 y.mp4", 1, "", "Option -itsoffset is for an input"},
		{"-hide_banner -i x y.mp4 -c copy", 1, "", "options after the last file"},
		{"-hide_banner -i x y.mp4 z.mp4", 1, "", "Only one output"},
		{"-hide_banner -i x -map", 1, "", "Missing argument for option 'map'."},
		{"-hide_banner -protocol_whitelist http,tcp -i x y.mp4", 1, "", "Protocol 'file' not on whitelist 'http,tcp'!"},
		{"-hide_banner -protocol_whitelist file -i pipe:0 y.mp4", 1, "", "Protocol 'pipe' not on whitelist"},
		{"-hide_banner -i pipe:7 y.mp4", 1, "", "Only pipe:0"},
		{"-hide_banner -i http://127.0.0.1:1/x.mp4 y.mp4", 1, "", "Error opening input"},
		{"-hide_banner -i nothing y.mp4", 1, "", "No such file"},
		{"-hide_banner", 1, "", "At least one output file"},
	} {
		code, out, errs := run(t, Inside, strings.Fields(c.args)...)
		if code != c.code || !strings.Contains(out, c.out) || !strings.Contains(errs, c.errs) || (c.out == "") != (out == "") || (c.errs == "") != (errs == "") {
			t.Errorf("%s: %d %q %q", c.args, code, out, errs)
		}
	}
	if _, err := os.Stat("y.mp4"); err == nil {
		os.Remove("y.mp4")
		t.Error("there is an output")
	}
}

func TestOutputs(t *testing.T) {
	dir := t.TempDir()
	in := write(t, filepath.Join(dir, "in.ts"), fetchtest.TS(0, 40, 1.4, true, true))
	out := write(t, filepath.Join(dir, "out.mp4"), []byte("mine"))
	for _, c := range []struct{ args, errs string }{
		{"-i " + in + " -c copy " + out, "already exists"},
		{"-y -i " + in + " -c copy -f mp4 " + in, "same as Input #0"},
		{"-y -i " + in + " -c copy http://127.0.0.1:1/x.mp4", "Protocol not found"},
		{"-y -i " + in + " -c copy pipe:2", "Only pipe:1"},
		{"-y -i " + in + " -c copy " + dir + "/no/x.mp4", "No such file"},
		{"-y -i " + in + " -c copy " + dir + "/x.nothing", "Error initializing the muxer"},
		{"-y -i " + in + " -c copy -movflags +nonsense " + dir + "/x.mp4", "nonsense"},
		{"-y -i " + in + " -c:v libx264 " + dir + "/x.mp4", "Unknown encoder 'libx264'"},
		{"-y -i " + in + " " + dir + "/x.mp4", "Automatic encoder selection failed"},
		{"-y -i " + in + " -map 0:s -c copy " + dir + "/x.mp4", "matches no streams"},
		{"-y -i " + in + " -map 0:s? -c copy " + dir + "/x.mp4", "does not contain any stream"},
		{"-y -i " + in + " -map 3 -c copy " + dir + "/x.mp4", "Invalid input file index"},
		{"-y -i " + in + " -map 0:v:0:x -c copy " + dir + "/x.mp4", "nvalid"},
	} {
		if code, _, errs := run(t, Inside, append([]string{"-hide_banner"}, strings.Fields(c.args)...)...); code != 1 || !strings.Contains(errs, c.errs) {
			t.Errorf("%s: %d %s", c.args, code, errs)
		}
	}
	if string(load(t, out)) != "mine" {
		t.Error("a file was replaced without being asked to")
	}
	if code, _, errs := run(t, Inside, "-stats", "-v", "error", "-i", in, "-c", "copy", "-f", "null", "-"); code != 0 || !regexp.MustCompile(`time=00:00:0[34]\.\d\d `).MatchString(errs) {
		t.Errorf("%d %q", code, errs)
	}
	if code, _, errs := run(t, Inside, "-v", "error", "-i", in, "-c", "copy", "-f", "null", "-"); code != 0 || errs != "" {
		t.Errorf("%d %q", code, errs)
	}
	// Its own input and output.
	var got, errs bytes.Buffer
	code, err := Run(t.Context(), Inside, []string{"-v", "error", "-i", "-", "-f", "webvtt", "pipe:1"}, strings.NewReader("1\n00:00:01,000 --> 00:00:02,000\nHi\n"), &got, &errs)
	if code != 0 || err != nil || got.String() != "WEBVTT\n\n00:01.000 --> 00:02.000\nHi\n" {
		t.Errorf("%d %v %q %q", code, err, got.String(), errs.String())
	}
	if code, err := Run(t.Context(), Inside, []string{"-v", "error", "-i", "-", "-f", "webvtt", "-"}, strings.NewReader("1\n00:00:01,000 --> 00:00:02,000\nHi\n"), full{}, io.Discard); code != 1 || err != nil {
		t.Errorf("nobody took the output, and it ended with %d, %v", code, err)
	}
}

type full struct{}

func (full) Write([]byte) (int, error) { return 0, io.ErrShortWrite }

// A list may only name files that lie beside it, and no other address.
func TestListsOpenNothingElse(t *testing.T) {
	dir := t.TempDir()
	in := write(t, filepath.Join(dir, "in.ts"), fetchtest.TS(0, 40, 1.4, true, true))
	for _, name := range []string{in, "pipe:0", "http://127.0.0.1:1/in.ts", "file:in.ts", "../x"} {
		list := write(t, filepath.Join(dir, "list"), []byte("ffconcat version 1.0\nfile "+name+"\n"))
		if code, _, errs := run(t, Inside, "-v", "error", "-f", "concat", "-i", list, "-c", "copy", "-f", "null", "-"); code != 1 || errs == "" {
			t.Errorf("%s was opened: %s", name, errs)
		}
	}
	list := write(t, filepath.Join(dir, "list"), []byte("ffconcat version 1.0\nfile pipe:0\n"))
	if code, _, errs := run(t, Inside, "-v", "error", "-safe", "0", "-protocol_whitelist", "file,pipe", "-f", "concat", "-i", list, "-c", "copy", "-f", "null", "-"); code != 1 || !strings.Contains(errs, "whitelist") {
		t.Errorf("%d %s", code, errs)
	}
}

// slow is a film that arrives bit by bit, and never ends.
type slow struct {
	b  []byte
	at int
}

func (s *slow) Read(b []byte) (int, error) {
	time.Sleep(time.Millisecond)
	n := copy(b, s.b[s.at%len(s.b):])
	s.at += n
	return n, nil
}

func TestCancel(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(300*time.Millisecond, cancel)
	begun := time.Now()
	code, err := Run(ctx, Inside, []string{"-v", "quiet", "-i", "-", "-c", "copy", "-y", filepath.Join(dir, "out.mp4")}, &slow{b: fetchtest.TS(0, 40, 1.4, true, true)}, nil, nil)
	if took := time.Since(begun); code != stopped || !errors.Is(err, context.Canceled) || took < 300*time.Millisecond || took > time.Second {
		t.Errorf("%d, %v after %v", code, err, took)
	}
	if code, err := Run(ctx, Inside, []string{"-version"}, nil, nil, nil); code != unstarted || !errors.Is(err, context.Canceled) {
		t.Errorf("%d %v", code, err)
	}
	// Midway through a large file, reading, writing or moving it all for +faststart.
	in := filepath.Join(dir, "large.ts")
	w, err := os.Create(in)
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 40*200; n += 200 {
		w.Write(fetchtest.TS(n, n+200, 1.4+float64(n)/fetchtest.PerSecond, true, true))
	}
	w.Close()
	args := []string{"-v", "error", "-i", in, "-c", "copy", "-movflags", "+faststart", "-y", filepath.Join(dir, "large.mp4")}
	begun = time.Now()
	if code, _, errs := run(t, Inside, args...); code != 0 {
		t.Fatal(errs)
	}
	whole := time.Since(begun)
	for i := range 10 {
		wait := whole * time.Duration(i) / 10
		ctx, cancel := context.WithTimeout(t.Context(), wait)
		code, err := Run(ctx, Inside, args, nil, nil, nil)
		if late := time.Since(begun); err != nil && !errors.Is(err, context.DeadlineExceeded) || err != nil && code == 0 || late > time.Minute {
			t.Errorf("%d %v", code, err)
		}
		cancel()
	}
}

// Eight at once, each with its own film, its own messages and its own end.
func TestAtOnce(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			in := write(t, filepath.Join(dir, fmt.Sprintf("in%d.ts", i)), fetchtest.TS(i*20, i*20+100, 1.4, true, true))
			for range 20 {
				var errs bytes.Buffer
				out := filepath.Join(dir, fmt.Sprintf("out%d.mp4", i))
				if code, err := Run(t.Context(), Inside, join("-i", in, "-c", "copy", "-movflags", "+faststart", out), nil, nil, &errs); code != 0 || err != nil || errs.Len() > 0 {
					t.Errorf("%d %v %s", code, err, &errs)
				}
				if b := load(t, out); !bytes.Contains(b, fetchtest.Mark(i*20)) || !bytes.Contains(b, bytes.Repeat(fetchtest.Mark(i*20+99), 96)) {
					t.Errorf("film %d has other pictures", i)
				}
				errs.Reset()
				if code, _ := Run(t.Context(), Inside, []string{"-hide_banner", "-i", out}, nil, nil, &errs); code != 1 || strings.Count(errs.String(), "Input #0") != 1 || !strings.Contains(errs.String(), "from '"+out+"'") {
					t.Errorf("run %d was told %s", i, &errs)
				}
			}
		})
	}
	wg.Wait()
}

// Damaged films end in an error or in what is left of them, never in a crash.
func TestDamage(t *testing.T) {
	dir := t.TempDir()
	ts := write(t, filepath.Join(dir, "in.ts"), fetchtest.TS(0, 40, 1.4, true, true))
	vtt := write(t, filepath.Join(dir, "in.vtt"), []byte("WEBVTT\n\n00:01.000 --> 00:02.000\nHi <i>there</i>\n\n00:02.000 --> 00:03.000\nyou\n"))
	mp4 := filepath.Join(dir, "in.mp4")
	if code, _, errs := run(t, Inside, "-v", "error", "-i", ts, "-i", vtt, "-c", "copy", "-c:s", "mov_text", mp4); code != 0 {
		t.Fatal(errs)
	}
	good := [][]byte{load(t, ts), load(t, mp4), load(t, vtt)}
	if os.Getenv("SERIFU_FFMPEG") != "" { // with more in them, where they can be made
		f := film(t)
		good = append(good, load(t, f.hevc), load(t, f.fmp4), load(t, f.srt), load(t, f.ass))
	}
	r := rand.New(rand.NewPCG(1, 2))
	fine := 0
	for i := range 700 {
		b := bytes.Clone(good[i%len(good)])
		b = b[:min(len(b), 200_000)]
		for range 1 + r.IntN(20) {
			at := r.IntN(len(b))
			if r.IntN(3) == 0 { // where the tables are
				at = r.IntN(min(len(b), 2000))
			}
			switch r.IntN(4) {
			case 0:
				b[at] ^= 1 << r.IntN(8)
			case 1:
				b[at] = []byte{0, 1, 0x7f, 0x80, 0xff}[r.IntN(5)]
			case 2:
				if at+4 <= len(b) {
					binary.BigEndian.PutUint32(b[at:], []uint32{0, 1, 0x7fffffff, 0x80000000, 0xffffffff, r.Uint32()}[r.IntN(6)])
				}
			case 3:
				b = append(b[:at:at], b[min(len(b), at+r.IntN(300)):]...)
			}
			if len(b) == 0 {
				b = []byte{0}
			}
		}
		file := write(t, filepath.Join(dir, "damaged"), b)
		run(t, Inside, "-hide_banner", "-i", file)
		code, _, _ := run(t, Inside, join("-i", file, "-map", "0:v:0?", "-map", "0:a?", "-map", "0:s?", "-c", "copy", "-c:s", "mov_text", "-movflags", "+faststart", "-f", "mp4", filepath.Join(dir, "out"))...)
		if code == 0 {
			fine++
		}
		if path := os.Getenv("SERIFU_FFMPEG"); path != "" && i%10 == 0 { // the real one makes the same of it
			theirs := filepath.Join(dir, "theirs")
			os.Remove(theirs)
			want, _, errs := run(t, path, join("-i", file, "-map", "0:v:0?", "-map", "0:a?", "-map", "0:s?", "-c", "copy", "-c:s", "mov_text", "-movflags", "+faststart", "-f", "mp4", theirs)...)
			if (want == 0) != (code == 0) || code == 0 && !bytes.Equal(load(t, theirs), load(t, filepath.Join(dir, "out"))) {
				t.Errorf("film %d: %d here and %d from the real one: %s", i, code, want, errs)
			}
		}
		run(t, Inside, join("-i", mp4, "-i", file, "-map", "0", "-map", "-0:s", "-map", "1", "-c", "copy", "-c:s", "mov_text", filepath.Join(dir, "out.mp4"))...)
		run(t, Inside, "-v", "error", "-i", file, "-map", "0:s:0", "-f", "webvtt", "-")
	}
	t.Logf("%d of 700 were still good enough", fine)
}
