package anicli

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"serifu/internal/downloads"
	"serifu/internal/model"
	"serifu/internal/store"
)

func TestAPauseIsTold(t *testing.T) {
	now, quits := time.Unix(1000, 0), 0
	var got []downloads.Update
	f := &follower{calm: true, progress: func(u downloads.Update) { got = append(got, u) }, quit: func() { quits++ }, now: func() time.Time { return now }}
	last := func() downloads.Update { return got[len(got)-1] }
	refused := "[download] Got error: HTTP Error 429: Too Many Requests. Retrying fragment 33 (4/12)..."

	f.line("[download]   8.8% of ~ 240.00MiB at   20.00MiB/s ETA 00:12 (frag 28/313)")
	f.line(refused)
	if last().Held {
		t.Error("one refusal among pieces that arrive is no pause")
	}
	now = now.Add(patience + time.Second)
	f.line(refused)
	if u := last(); !u.Held || *u.Pct != 8.8 || u.Speed != "" {
		t.Errorf("held: %+v", u)
	}
	f.line("[download]   8.9% of ~ 240.00MiB at   20.00MiB/s ETA 00:12 (frag 28/313)")
	if !last().Held {
		t.Error("the same piece again is not progress")
	}
	f.line("[download]   9.1% of ~ 240.00MiB at   20.00MiB/s ETA 00:12 (frag 29/313)")
	if u := last(); u.Held || *u.Pct != 9.1 || u.Speed == "" {
		t.Errorf("going on: %+v", u)
	}
	f.line("ERROR: [download] Got error: HTTP Error 429: Too Many Requests. Giving up after 12 retries")
	if _, err := f.end(); err != errRefused || quits != 1 {
		t.Errorf("%v, quit %d times", err, quits)
	}
	n := len(got)
	if f.line("[download]  50.0% of 1.00MiB at 1.00MiB/s ETA 00:01 (frag 99/313)"); len(got) != n {
		t.Error("it was over")
	}
}

func TestLeavingAServer(t *testing.T) {
	now, quits := time.Unix(1000, 0), 0
	var last downloads.Update
	f := &follower{progress: func(u downloads.Update) { last = u }, quit: func() { quits++ }, now: func() time.Time { return now }}
	f.line("[download]   8.8% of ~ 240.00MiB at   20.00MiB/s ETA 00:12 (frag 28/313)")
	now = now.Add(patience + time.Second)
	f.line("[download] Got error: The read operation timed out. Retrying fragment 30 (1/12)...")
	if _, err := f.end(); err != nil || !last.Held {
		t.Errorf("%v, %+v: that may be our own connection, and no other server would help", err, last)
	}
	f.line("[download] Got error: HTTP Error 403: Forbidden. Retrying fragment 32 (2/12)...")
	if _, err := f.end(); err != errLeave || quits != 1 {
		t.Errorf("%v, quit %d times", err, quits)
	}
}

// Two servers and a source. ani-cli takes the first server that answers it, as 5.2.4 does.
func servers(t *testing.T) (script string, asked func() string) {
	page := func(body string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, body) }))
		t.Cleanup(s.Close)
		return s
	}
	site, a, b := page("the page"), page("#EXTM3U\nv.m3u8\n"), page("#EXTM3U\nv.m3u8\n")
	log := filepath.Join(t.TempDir(), "asked")
	t.Setenv("ASKED", log)
	return "agent=x\ncurl -s " + site.URL + "/watch >/dev/null || exit 1\n" +
			"for s in " + a.URL + " " + b.URL + "; do curl -s $s/i.m3u8 >/dev/null && link=$s/i.m3u8 && break; done\n" +
			"[ -n \"$link\" ] || { echo 'No sources found for sub!' >&2; exit 1; }\n" +
			"[ \"$link\" = " + a.URL + "/i.m3u8 ] && n=first || n=second\nexport n\n" +
			"yt-dlp --referer http://r.example/ $link --fragment-retries infinite -N 16 && printf $n >\"$ANI_CLI_DOWNLOAD_DIR/X Episode 1.mp4\"\n" + answer,
		func() string { data, _ := os.ReadFile(log); return strings.TrimSpace(string(data)) }
}

const refusing = `printf '[download] 9.0%% of 1MiB at 1MiB/s ETA 00:10 (frag 31/313)\n'
	for i in 1 2 3 4; do sleep .1; echo '[download] Got error: HTTP Error 403: Forbidden. Retrying fragment 32 (1/12)...'; done; `

func impatient(t *testing.T) {
	was := patience
	patience = 150 * time.Millisecond
	t.Cleanup(func() { patience = was })
}

func TestAnotherServerTakesOver(t *testing.T) {
	impatient(t)
	withFetcher(t, `echo "$n $*" | sed 's/http[^ ]*//g; s/--.*-N/-N/' >>"$ASKED"; [ $n = second ] && exit 0; `+refusing+`sleep 20; exit 1`)
	script, asked := servers(t)
	d, _ := another(t, script)
	d.Store.LearnPick(1, store.Pick{Query: "X", Title: "X"})
	began := time.Now()
	got, err := (&Downloader{Driver: d}).Run(t.Context(), downloadJob(t.TempDir(), 1, "1", "X"), func(downloads.Update) {})
	if err != nil || time.Since(began) > 10*time.Second {
		t.Fatal(err, time.Since(began), asked())
	}
	if data, _ := os.ReadFile(got.File); string(data) != "second" {
		t.Errorf("%q, after asking %q", data, asked())
	}
}

// Whoever asks for a small file does not want a large one from elsewhere.
func TestWaitingForTheChosenQuality(t *testing.T) {
	impatient(t)
	withFetcher(t, `echo "$n" >>"$ASKED"; case "$*" in *"-N 2 "*) exit 0 ;; esac; `+refusing+`sleep 20; exit 1`)
	script, asked := servers(t)
	d, _ := another(t, strings.Replace(script, "export n\n", "export n\n[ $n = second ] && printf '480 not found, defaulting to best\\n' >&2 && sleep 1\n", 1))
	d.Store.LearnPick(1, store.Pick{Query: "X", Title: "X"})
	got, err := (&Downloader{Driver: d}).Run(t.Context(), downloadJob(t.TempDir(), 1, "1", "X"), func(downloads.Update) {})
	if data, _ := os.ReadFile(got.File); err != nil || string(data) != "first" || strings.ReplaceAll(asked(), "\n", " ") != "first first" {
		t.Errorf("%v, %q, after asking %q", err, data, asked())
	}
}

func TestWaitingWhenNobodyElseHasIt(t *testing.T) {
	impatient(t)
	withFetcher(t, `echo "$n" >>"$ASKED"; case "$*" in *"-N 2 "*) `+refusing+`exit 0 ;; esac; `+refusing+`sleep 20; exit 1`)
	script, asked := servers(t)
	d, _ := another(t, script)
	d.Store.LearnPick(1, store.Pick{Query: "X", Title: "X"})
	held := false
	got, err := (&Downloader{Driver: d}).Run(t.Context(), downloadJob(t.TempDir(), 1, "1", "X"), func(u downloads.Update) { held = held || u.Held })
	if err != nil {
		t.Fatal(err, asked())
	}
	if data, _ := os.ReadFile(got.File); string(data) != "first" || !held || strings.ReplaceAll(asked(), "\n", " ") != "first second first" {
		t.Errorf("%q, held %v, after asking %q", data, held, asked())
	}
}

// The server that was chosen may have no subtitles while another does.
func TestSubtitlesFromAnotherServer(t *testing.T) {
	ffmpeg := filepath.Join(t.TempDir(), "ffmpeg") // which says what the real one says of a plain video
	if err := os.WriteFile(ffmpeg, []byte("#!/bin/sh\nprintf \"Input #0, mov,mp4,m4a, from 'x':\\n  Duration: 00:24:00.00, start: 0\\n  Stream #0:0: Video: h264 (High), yuv420p, 854x480, 24 fps\\n\" >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := "[ \"$1\" = -d ] && printf film >\"$ANI_CLI_DOWNLOAD_DIR/X Episode 1.mp4\"\n" +
		"printf 'All links:\\n480p A >https://a.example/x.m3u8|||1||\\n1080p B >https://b.example/x.m3u8|||1||https://b.example/broken.vtt\\n1080p C >https://c.example/x.m3u8|||1||https://c.example/en.vtt\\nSelected link:\\n'\n" +
		"printf '1\\tal:1\\tX\\n' >>\"$ANI_CLI_HIST_DIR/ani-hsts\"\n"
	d, _ := another(t, script)
	d.Store.LearnPick(1, store.Pick{Query: "X", Title: "X"})
	text := "WEBVTT\n\n00:01.000 --> 00:02.000\nHello.\n"
	get := func(_ context.Context, _ string, l model.Link) ([]byte, error) {
		if l.Sub == "https://c.example/en.vtt" {
			return []byte(text), nil
		}
		return []byte("<html>not found"), nil
	}
	dl := &Downloader{Driver: d, FFmpeg: func() string { return ffmpeg }, Subtitles: get}
	got, err := dl.Run(t.Context(), downloadJob(t.TempDir(), 1, "1", "X"), func(downloads.Update) {})
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(got.Subs); string(data) != text || filepath.Base(got.Subs) != "X Episode 1.vtt" {
		t.Errorf("%+v holds %q", got, data)
	}
}

// A yt-dlp of the test's own, first in PATH.
func withFetcher(t *testing.T, script string) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, fetchName), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
}

func TestMannersComeLast(t *testing.T) {
	withFetcher(t, `echo "$@"; command -v yt-dlp`)
	d, _ := another(t, "yt-dlp 'a link' --fragment-retries infinite -N 16 >\"$ANI_CLI_DOWNLOAD_DIR/X Episode 1.mp4\"\n"+answer)
	d.Store.LearnPick(1, store.Pick{Query: "X", Title: "X"})
	got, err := (&Downloader{Driver: d}).Run(t.Context(), downloadJob(t.TempDir(), 1, "1", "X"), func(downloads.Update) {})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(got.File)
	said, path, _ := strings.Cut(string(data), "\n")
	if said != "a link --fragment-retries infinite -N 16 "+strings.Join(manners(false), " ") {
		t.Errorf("yt-dlp was asked for %q", said)
	}
	if strings.Contains(path, "serifu-run-") {
		t.Error("yt-dlp still finds us under its own name")
	}
}

func TestGivingUpLeavesNothing(t *testing.T) {
	withFetcher(t, `echo "ERROR: [download] Got error: HTTP Error 429: Too Many Requests. Giving up after 12 retries" >&2; exit 1`)
	d, _ := another(t, "yt-dlp x || { sleep 5; printf 'a film with holes' >\"$ANI_CLI_DOWNLOAD_DIR/X Episode 1.mp4\"; }\n"+answer)
	d.Store.LearnPick(1, store.Pick{Query: "X", Title: "X"})
	dir, began := t.TempDir(), time.Now()
	got, err := (&Downloader{Driver: d}).Run(t.Context(), downloadJob(dir, 1, "1", "X"), func(downloads.Update) {})
	if err != errRefused || time.Since(began) > 4*time.Second {
		t.Errorf("%+v, %v after %v", got, err, time.Since(began))
	}
	if left, _ := os.ReadDir(dir); len(left) > 0 {
		t.Errorf("left behind %v", left)
	}
}
