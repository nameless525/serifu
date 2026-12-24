package anicli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"serifu/internal/downloads"
	"serifu/internal/fetch/fetchtest"
	"serifu/internal/host/hosttest"
	"serifu/internal/model"
	"serifu/internal/relay"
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

func init() { fetchClient = relay.Client(relay.Transport(true)) } // in the stand-ins too

// filmServer has a film of ten seconds whose first picture is number first.
type filmServer struct {
	*httptest.Server
	first  int
	refuse func(piece int) bool // is asked before piece number so and so, counted from 1

	mu     sync.Mutex
	lists  int // how often ani-cli has looked here, which it does once each time it runs
	asked  int
	busy   int
	most   int
	agents map[string]bool
}

func (s *filmServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, ".m3u8") {
		if r.Referer() == "" { // it is not the one that fetches
			s.mu.Lock()
			s.lists++
			s.mu.Unlock()
		}
		list := "#EXTM3U\n"
		for i := range 25 {
			list += fmt.Sprintf("#EXTINF:0.4,\n/%d.ts\n", i)
		}
		io.WriteString(w, list+"#EXT-X-ENDLIST\n")
		return
	}
	s.mu.Lock()
	s.asked++
	s.busy++
	s.most = max(s.most, s.busy)
	s.agents[r.UserAgent()+" "+r.Referer()] = true
	refused := s.refuse != nil && s.refuse(s.asked)
	s.mu.Unlock()
	time.Sleep(3 * time.Millisecond)
	s.mu.Lock()
	s.busy--
	s.mu.Unlock()
	if refused {
		http.Error(w, "too many", http.StatusForbidden)
		return
	}
	i, _ := strconv.Atoi(strings.TrimSuffix(r.URL.Path[1:], ".ts"))
	w.Write(fetchtest.TS(s.first+i*4, s.first+i*4+4, fetchtest.Early+float64(i)*0.4, true, true))
}

// from says whose film a file is: the server's whose pictures it has, all of them.
func from(t *testing.T, file string, servers ...*filmServer) int {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for n, s := range servers {
		whole := true
		for i := range 100 {
			whole = whole && bytes.Contains(data, bytes.Repeat(fetchtest.Mark(s.first+i), 90))
		}
		if whole {
			return n
		}
	}
	return -1
}

// Two servers and a source. ani-cli takes the first server that answers it, as 5.2.4 does.
func servers(t *testing.T) (script string, a, b *filmServer) {
	serve := func(first int) *filmServer {
		s := &filmServer{first: first, agents: map[string]bool{}}
		s.Server = httptest.NewServer(s)
		t.Cleanup(s.Close)
		return s
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "the page") }))
	t.Cleanup(site.Close)
	a, b = serve(0), serve(1000)
	return "agent=\"Mozilla/5.0 of the script\"\ncurl -s " + site.URL + "/watch >/dev/null || exit 1\n" +
		"for s in " + a.URL + " " + b.URL + "; do curl -s $s/i.m3u8 >/dev/null && link=$s/i.m3u8 && break; done\n" +
		"[ -n \"$link\" ] || { echo 'No sources found for sub!' >&2; exit 1; }\n" +
		"[ $s = " + b.URL + " ] && second=1\n" +
		"yt-dlp --ffmpeg-location \"$(command -v ffmpeg)\" --referer http://r.example/ \"$link\" --no-skip-unavailable-fragments --fragment-retries infinite -N 16 " +
		"-P \"$ANI_CLI_DOWNLOAD_DIR\" -P \"temp:$ANI_CLI_TMP_DIR\" -o 'X Episode 1.mp4' || { sleep 60; printf 'a film with holes' >\"$ANI_CLI_DOWNLOAD_DIR/X Episode 1.mp4\"; }\n" + answer, a, b
}

func impatient(t *testing.T) {
	was := patience
	patience = 150 * time.Millisecond
	t.Cleanup(func() { patience = was })
}

func download(t *testing.T, script, dir string, progress func(downloads.Update)) (downloads.Saved, error) {
	t.Helper()
	ffmpeg := fetchtest.FFmpeg(t)
	d, _ := another(t, script)
	d.Store.LearnPick(1, store.Pick{Query: "X", Title: "X"})
	return (&Downloader{Driver: d, FFmpeg: func() string { return ffmpeg }}).Run(t.Context(), downloadJob(dir, 1, "1", "X"), progress)
}

func TestFetchingAFilm(t *testing.T) {
	script, a, b := servers(t)
	pct := 0.0
	got, err := download(t, script, t.TempDir(), func(u downloads.Update) {
		if u.Pct != nil {
			pct = *u.Pct
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if from(t, got.File, a, b) != 0 || pct != 100 || got.Film == nil || got.Film.Height != 16 || a.asked != 25 {
		t.Errorf("%+v at %v%% after %d requests", got, pct, a.asked)
	}
	if want := "Mozilla/5.0 of the script http://r.example/"; !a.agents[want] || len(a.agents) != 1 {
		t.Errorf("%v", a.agents)
	}
}

// ani-cli gives ffmpeg the addresses when the sound is separate, or when there is no yt-dlp.
func TestFetchingForFFmpeg(t *testing.T) {
	script, a, b := servers(t)
	i, j := strings.Index(script, "yt-dlp "), strings.Index(script, "-o 'X")
	k := strings.Index(script[j:], "||") + j
	script = script[:i] + `ffmpeg -hide_banner -h demuxer=hls 2>/dev/null | grep -q extension_picky && picky="-extension_picky 0"
		ffmpeg $picky -referer http://r.example/ -headers "" -loglevel error -stats -i "$link" $picky -referer http://r.example/ -headers "" -i "$link" -c copy "$ANI_CLI_DOWNLOAD_DIR/X Episode 1.mp4" ` + script[k:]
	got, err := download(t, script, t.TempDir(), func(downloads.Update) {})
	if err != nil {
		t.Fatal(err)
	}
	if from(t, got.File, a, b) != 0 || a.asked != 50 {
		t.Errorf("%+v after %d requests", got, a.asked)
	}
}

func TestAnotherServerTakesOver(t *testing.T) {
	impatient(t)
	script, a, b := servers(t)
	a.refuse = func(n int) bool { return n > 12 }
	began := time.Now()
	got, err := download(t, script, t.TempDir(), func(downloads.Update) {})
	if err != nil || time.Since(began) > 45*time.Second {
		t.Fatal(err, time.Since(began))
	}
	if from(t, got.File, a, b) != 1 || a.asked > 12+8+6 {
		t.Errorf("not the film of the second server, after asking the first %d times", a.asked)
	}
}

// Whoever asks for a small file does not want a large one from elsewhere.
func TestWaitingForTheChosenQuality(t *testing.T) {
	impatient(t)
	script, a, b := servers(t)
	a.refuse = func(n int) bool {
		if a.lists > 1 && a.busy > calmly {
			t.Errorf("%d at once", a.busy)
		}
		return a.lists == 1 && n > 12
	}
	script = strings.Replace(script, "second=1\n", "printf '480 not found, defaulting to best\\n' >&2 && sleep 1\n", 1)
	got, err := download(t, script, t.TempDir(), func(downloads.Update) {})
	if err != nil || from(t, got.File, a, b) != 0 || b.asked != 0 {
		t.Errorf("%v, after asking the second %d times", err, b.asked)
	}
}

func TestWaitingWhenNobodyElseHasIt(t *testing.T) {
	impatient(t)
	script, a, b := servers(t)
	held, back := false, 0
	a.refuse = func(n int) bool {
		if a.lists == 1 {
			return n > 12
		}
		back++ // five pieces, and then none until the person has been told
		return back > 5 && !held && back < 5+10
	}
	b.refuse = func(int) bool { return true }
	got, err := download(t, script, t.TempDir(), func(u downloads.Update) {
		a.mu.Lock()
		defer a.mu.Unlock()
		held = held || u.Held && a.lists > 1
	})
	if err != nil || from(t, got.File, a, b) != 0 || !held || b.asked == 0 {
		t.Errorf("%v, held %v, after asking the second %d times", err, held, b.asked)
	}
}

// The server that was chosen may have no subtitles while another does.
func TestSubtitlesFromAnotherServer(t *testing.T) {
	// It says what the real one says of a plain video.
	t.Run("made up", func(t *testing.T) {
		otherSubtitles(t, "printf film", hosttest.Program(t, filepath.Join(t.TempDir(), "ffmpeg"), "#!/bin/sh\nprintf \"Input #0, mov,mp4,m4a, from 'x':\\n  Duration: 00:24:00.00, start: 0\\n  Stream #0:0: Video: h264 (High), yuv420p, 854x480, 24 fps\\n\" >&2\nexit 1\n"))
	})
	t.Run("real", func(t *testing.T) {
		film := filepath.Join(t.TempDir(), "film")
		if err := os.WriteFile(film, bytes.Join(fetchtest.Pieces(4), nil), 0o600); err != nil {
			t.Fatal(err)
		}
		otherSubtitles(t, "cat '"+film+"'", fetchtest.FFmpeg(t))
	})
}

func otherSubtitles(t *testing.T, film, ffmpeg string) {
	t.Helper()
	script := "[ \"$1\" = -d ] && " + film + " >\"$ANI_CLI_DOWNLOAD_DIR/X Episode 1.mp4\"\n" +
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

// What no server can send must neither come from ffmpeg nor leave anything.
func TestGivingUpLeavesNothing(t *testing.T) {
	script, a, _ := servers(t)
	list := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "#EXTM3U\n#EXT-X-KEY:METHOD=SAMPLE-AES,URI=\"x\"\n#EXTINF:4,\nx.ts\n#EXT-X-ENDLIST\n")
	}))
	defer list.Close()
	i := strings.Index(script, "curl")
	j := strings.Index(script, "yt-dlp ")
	dir, began := t.TempDir(), time.Now()
	got, err := download(t, script[:i]+"link="+list.URL+"/i.m3u8\n"+script[j:], dir, func(downloads.Update) {})
	if err == nil || !strings.Contains(err.Error(), "copy protected") || time.Since(began) > 45*time.Second || a.asked > 0 {
		t.Errorf("%+v, %v after %v", got, err, time.Since(began))
	}
	if left, _ := os.ReadDir(dir); len(left) > 0 {
		t.Errorf("left behind %v", left)
	}
}

func TestWhatEndsADownload(t *testing.T) {
	for _, c := range []struct {
		line string
		calm bool
		want string
	}{
		{"ERROR: [download] Got error: HTTP Error 429: Too Many Requests. Giving up after 12 retries", true, errRefused.Message},
		{"ERROR: [download] Got error: the connection broke. Giving up after 12 retries", false, errLeave.Error()},
		{"ERROR: [download] Got error: the connection broke. Giving up after 12 retries", true, errStopped.Message},
		{"ERROR: [serifu] This is protected.", true, "This is protected."},
		{"ERROR: [serifu] This is protected.", false, errLeave.Error()},
		{"ERROR: [disk] no space left on device", false, "The video can't be saved."},
	} {
		quits := 0
		f := &follower{calm: c.calm, progress: func(downloads.Update) {}, quit: func() { quits++ }, now: time.Now}
		f.line(c.line)
		if _, err := f.end(); err == nil || !strings.Contains(err.Error(), c.want) || quits != 1 {
			t.Errorf("%q: %v", c.line, err)
		}
	}
}
