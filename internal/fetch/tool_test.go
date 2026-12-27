package fetch

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"serifu/internal/downloads"
)

func TestReadingACallOfYtDlp(t *testing.T) {
	// What ani-cli 5.2.4 says.
	f, ok := readYtDlp([]string{"--ffmpeg-location", "/x/ffmpeg", "--referer", "https://r.example/", "--add-header", "Origin: https://o.example", "https://v.example/a.m3u8?x=1",
		"--no-skip-unavailable-fragments", "--fragment-retries", "infinite", "-N", "16", "-P", "/films", "-P", "temp:/films/tmp", "-o", "A: 100% & more.mp4"})
	want := Film{URL: "https://v.example/a.m3u8?x=1", Referer: "https://r.example/", Origin: "https://o.example", AtOnce: 16,
		Out: filepath.Join("/films", "A: 100% & more.mp4"), Temp: "/films/tmp", FFmpeg: "/x/ffmpeg"}
	if !ok || !reflect.DeepEqual(f, want) {
		t.Errorf("%+v", f)
	}
	// And what a later one might.
	f, ok = readYtDlp([]string{"--some-switch", "https://v.example/b", "--new-option", "3", "--concurrent-fragments=4", "--user-agent=me", "-o", "b.mp4", "--last"})
	if !ok || f.URL != "https://v.example/b" || f.AtOnce != 4 || f.Agent != "me" || f.Out != "b.mp4" {
		t.Errorf("%+v", f)
	}
	for _, bad := range [][]string{nil, {"-o"}, {"-o", "a.mp4"}, {"https://v.example/"}, {"--referer", "https://r.example/", "-o", "a.mp4"}} {
		if f, ok := readYtDlp(bad); ok {
			t.Errorf("%q: %+v", bad, f)
		}
	}
}

func TestReadingACallOfFFmpeg(t *testing.T) {
	in, plain := readFFmpeg([]string{"-extension_picky", "0", "-referer", "https://r.example/", "-headers", "Origin: https://o.example", "-loglevel", "error", "-stats", "-i", "https://v.example/v",
		"-extension_picky", "0", "-referer", "https://r.example/", "-headers", "", "-i", "https://v.example/a", "-c", "copy", "/films/a.mp4"})
	if !plain || len(in) != 2 || in[0].URL != "https://v.example/v" || in[0].Referer != "https://r.example/" || in[0].Origin != "https://o.example" || in[1].URL != "https://v.example/a" {
		t.Errorf("%v %+v", plain, in)
	}
	for _, other := range []string{"-i https://v.example/v -c copy a.mkv", "-i https://v.example/v -t 5 -c copy a.mp4", "-i https://v.example/v -i a.vtt -c copy a.mp4", "-i https://v.example/v"} {
		if in, plain := readFFmpeg(strings.Fields(other)); plain || len(in) != 1 {
			t.Errorf("%s: %v %+v", other, plain, in)
		}
	}
	if in, _ := readFFmpeg([]string{"-y", "-i", "a.mp4", "-i", "a.vtt", "b.mp4"}); len(in) != 0 {
		t.Errorf("%+v", in)
	}
}

func TestLines(t *testing.T) {
	for want, p := range map[string]Progress{
		"[download]   8.8% of ~ 240.00MiB at 20.00MiB/s ETA 00:12 (frag 28/313)":      {Pct: 8.8, Total: 240 << 20, Guess: true, Rate: 20 << 20, Left: 12 * time.Second, Piece: 28, Pieces: 313},
		"[download] 100.0% of 1.50GiB":                                                {Pct: 100, Total: 3 << 29, Left: -1},
		"[download]   0.0% (frag 0/313)":                                              {Left: -1, Pieces: 313},
		"[download]   1.0% of 512.00B at 1.00B/s ETA 01:01:01":                        {Pct: 1, Total: 512, Rate: 1, Left: 3661 * time.Second},
		"[download] Got error: HTTP Error 429: Too Many Requests. Retrying in 4 s...": {Trouble: &status{code: 429}, Wait: 3100 * time.Millisecond},
	} {
		if p.String() != want {
			t.Errorf("%q, not %q", p, want)
		}
	}
	var out, errs bytes.Buffer
	if code := (Tool{}).YtDlp(t.Context(), []string{"-o", filepath.Join(t.TempDir(), "a.mp4"), "http://127.0.0.1:1/a"}, &out, &errs); code != failed || !strings.HasPrefix(errs.String(), "ERROR: [serifu] ") {
		t.Errorf("%d, %q", code, &errs)
	}
}

// Whatever else ani-cli asks of ffmpeg. With a name, a language and signs a console could trip over.
func TestOtherCallsOfFFmpeg(t *testing.T) {
	s := serve(t)
	s.hls(pieces(4))
	dir := filepath.Join(t.TempDir(), "Café “本” & 100%")
	must(t, os.MkdirAll(dir, 0o755))
	tool := Tool{FFmpeg: realFFmpeg(t), Client: local}
	call := func(args ...string) string {
		t.Helper()
		var out, errs bytes.Buffer
		if code := tool.Run(t.Context(), args, &out, &errs); code != fine {
			t.Fatalf("%q ends with %d: %s", args, code, &errs)
		}
		return out.String() + errs.String()
	}
	film, subbed := filepath.Join(dir, "a.mp4"), filepath.Join(dir, "b.mp4")
	call("-referer", "", "-headers", "", "-loglevel", "error", "-stats", "-i", s.URL+"/v.m3u8", "-c", "copy", film)
	has(t, film, 40)

	call("-hide_banner", "-version")
	for name, text := range map[string]string{
		"vtt": "WEBVTT\n\n00:01.000 --> 00:02.500\nThe <i>kettle</i> sings.\n\n00:03.000 --> 00:03.900\nTwice.\n",
		"srt": "1\n00:00:01,000 --> 00:00:02,500\nThe <i>kettle</i> sings.\n\n2\n00:00:03,000 --> 00:00:03,900\nTwice.\n",
		"ass": "[Script Info]\nScriptType: v4.00+\n\n[V4+ Styles]\nFormat: Name, Fontname, Fontsize\nStyle: Default,Arial,20\n\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:01.00,0:00:02.50,Default,,0,0,0,,The {\\i1}kettle{\\i0} sings.\nDialogue: 0,0:00:03.00,0:00:03.90,Default,,0,0,0,,Twice.\n",
	} {
		file := filepath.Join(dir, name+".vtt") // which is what ani-cli calls it, whatever it is
		must(t, os.WriteFile(file, []byte(text), 0o600))
		call("-y", "-loglevel", "error", "-i", film, "-i", file, "-map", "0", "-map", "-0:s", "-map", "1", "-c", "copy", "-c:s", "mov_text", subbed)
		f, ok := downloads.Look(t.Context(), tool.FFmpeg, subbed)
		if !ok || !f.Text || f.Height != 16 || f.Seconds < 3.8 {
			t.Errorf("%s: %+v", name, f)
		}
		got, err := downloads.Text(t.Context(), tool.FFmpeg, subbed)
		if err != nil || !strings.Contains(string(got), "00:01.000 --> 00:02.500") || !strings.Contains(string(got), "kettle") || !strings.Contains(string(got), "Twice.") {
			t.Errorf("%s: %v %s", name, err, got)
		}
	}

	// An address among other things is fetched first.
	call("-y", "-loglevel", "error", "-i", s.URL+"/v.m3u8", "-i", filepath.Join(dir, "srt.vtt"), "-map", "0", "-map", "1", "-c", "copy", "-c:s", "mov_text", subbed)
	if f, ok := downloads.Look(t.Context(), tool.FFmpeg, subbed); !ok || !f.Text {
		t.Errorf("%+v", f)
	}
	var out, errs bytes.Buffer
	if code := tool.Run(t.Context(), []string{"-loglevel", "error", "-i", film + "x", subbed}, &out, &errs); code == fine || errs.Len() == 0 {
		t.Errorf("%d, %q", code, &errs)
	}
	if err := exec.Command(tool.FFmpeg, "-hide_banner", "-h", "demuxer=hls").Run(); errors.Is(err, exec.ErrNotFound) {
		t.Error(err)
	}
}
