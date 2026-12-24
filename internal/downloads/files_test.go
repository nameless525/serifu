package downloads

import (
	"bytes"
	"cmp"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"serifu/internal/fetch/fetchtest"
	"serifu/internal/host"
	"serifu/internal/host/hosttest"
	"serifu/internal/model"
)

// done is a queue holding one finished episode with this file, as if read from an earlier day.
func done(t *testing.T, now, dir, file, subs string) *Queue {
	t.Helper()
	q := Open(filepath.Join(t.TempDir(), "downloads.json"), &fake{}, func() string { return now })
	j := job("1")
	j.Key, j.State, j.File, j.Dir, j.Subs = "1-1-sub", "done", file, dir, subs
	q.jobs = []*Job{&j}
	return q
}

func put(t *testing.T, path string) string {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func there(path string) bool { _, err := os.Lstat(path); return err == nil }

func TestDeletingAFile(t *testing.T) {
	type place struct{ dir, out string }
	for name, c := range map[string]struct {
		make    func(p place) (dir, file string) // what the download remembers
		now     func(p place) string             // the download folder of today, if it is another
		refused bool
		gone    []string // paths under dir
		stay    []string // paths under dir, or under out when they start with a slash
	}{
		"empty show folder": {
			make: func(p place) (string, string) { return p.dir, put(t, p.dir+"/Show/1.mp4") },
			gone: []string{"Show"}, stay: []string{"."},
		},
		"show folder with more in it": {
			make: func(p place) (string, string) { put(t, p.dir+"/Show/2.mp4"); return p.dir, put(t, p.dir+"/Show/1.mp4") },
			gone: []string{"Show/1.mp4"}, stay: []string{"Show/2.mp4"},
		},
		"no show folder": {
			make: func(p place) (string, string) { return p.dir, put(t, p.dir+"/1.mp4") },
			gone: []string{"1.mp4"}, stay: []string{"."},
		},
		"missing file": {
			make: func(p place) (string, string) { return p.dir, p.dir + "/Show/1.mp4" },
			stay: []string{"."},
		},
		"missing folder": {
			make: func(p place) (string, string) { return p.dir + "/unplugged", p.dir + "/unplugged/Show/1.mp4" },
			stay: []string{"."},
		},
		"outside": {
			make:    func(p place) (string, string) { return p.dir, put(t, p.out+"/Show/1.mp4") },
			refused: true, stay: []string{"/Show/1.mp4"},
		},
		"outside by dots": {
			make: func(p place) (string, string) {
				put(t, p.out+"/1.mp4")
				return p.dir, p.dir + "/../" + filepath.Base(p.out) + "/1.mp4"
			},
			refused: true, stay: []string{"/1.mp4"},
		},
		"a link": {
			make: func(p place) (string, string) {
				os.MkdirAll(p.dir+"/Show", 0o755)
				hosttest.Link(t, put(t, p.out+"/1.mp4"), p.dir+"/Show/1.mp4")
				return p.dir, p.dir + "/Show/1.mp4"
			},
			refused: true, stay: []string{"Show/1.mp4", "/1.mp4"},
		},
		"through a linked folder": {
			make: func(p place) (string, string) {
				put(t, p.out+"/1.mp4")
				hosttest.Junction(t, p.out, p.dir+"/Show")
				return p.dir, p.dir + "/Show/1.mp4"
			},
			refused: true, stay: []string{"Show", "/1.mp4"},
		},
		"a directory": {
			make: func(p place) (string, string) {
				os.MkdirAll(p.dir+"/Show/1.mp4", 0o755)
				return p.dir, p.dir + "/Show/1.mp4"
			},
			refused: true, stay: []string{"Show/1.mp4"},
		},
		"the folder itself": {
			make:    func(p place) (string, string) { return p.dir, p.dir },
			refused: true, stay: []string{"."},
		},
		"older, in the folder of today": {
			make: func(p place) (string, string) { return "", put(t, p.dir+"/Show/1.mp4") },
			gone: []string{"Show"}, stay: []string{"."},
		},
		"older, and the folder has changed": {
			make:    func(p place) (string, string) { return "", put(t, p.dir+"/Show/1.mp4") },
			now:     func(p place) string { return p.out },
			refused: true, stay: []string{"Show/1.mp4"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := place{t.TempDir(), t.TempDir()}
			dir, file := c.make(p)
			now := p.dir
			if c.now != nil {
				now = c.now(p)
			}
			q := done(t, now, dir, file, "")
			err := q.Remove("1-1-sub", true)
			if (err != nil) != c.refused || len(q.List()) == 1 != c.refused {
				t.Errorf("refused %v, want %v, %d left in the list", err, c.refused, len(q.List()))
			}
			if err != nil && model.AsError(err).Code != "bad_request" {
				t.Errorf("%#v", err)
			}
			for _, x := range c.gone {
				if there(filepath.Join(p.dir, x)) {
					t.Errorf("%s is still there", x)
				}
			}
			for _, x := range c.stay {
				if strings.HasPrefix(x, "/") {
					x = p.out + x
				} else {
					x = filepath.Join(p.dir, x)
				}
				if !there(x) {
					t.Errorf("%s is gone", x)
				}
			}
		})
	}
}

// A subtitle file next to the video came with it, so it goes with it. Nothing else does.
func TestDeletingTheSubtitlesToo(t *testing.T) {
	dir := t.TempDir()
	file, subs, other := put(t, dir+"/Show/1.mp4"), put(t, dir+"/Show/1.vtt"), put(t, dir+"/Other/1.vtt")
	if err := done(t, dir, dir, file, other).Remove("1-1-sub", true); err != nil || there(file) || !there(subs) || !there(other) {
		t.Errorf("%v", err)
	}
	put(t, file)
	if err := done(t, dir, dir, file, subs).Remove("1-1-sub", true); err != nil || there(dir+"/Show") {
		t.Errorf("%v", err)
	}
}

func TestMissingFiles(t *testing.T) {
	dir := t.TempDir()
	q := Open(filepath.Join(t.TempDir(), "downloads.json"), &fake{}, func() string { return dir })
	var told []model.Download
	q.Notify(func(_ string, d *model.Download) {
		if d != nil {
			told = append(told, *d)
		}
	})
	go q.Start(t.Context())
	q.Add(job("1"))
	d := wait(t, q, "1-1-sub", "done")
	if j, ok := q.Finished("1-1-sub"); d.Missing || !ok || j.Dir != dir {
		t.Fatalf("%+v", j)
	}
	q.Add(job("1"))
	if q.List()[0].State != "done" {
		t.Error("it is here, so there is nothing to do")
	}
	for name, again := range map[string]func(){"add": func() { q.Add(job("1")) }, "retry": func() { q.Retry("1-1-sub") }} {
		os.Remove(d.File)
		if _, ok := q.Finished("1-1-sub"); ok || !q.List()[0].Missing {
			t.Errorf("%s: %+v", name, q.List()[0])
		}
		if s, err := q.Space(); err != nil || s.Used != 0 {
			t.Errorf("%+v, %v", s, err)
		}
		again()
		if d := wait(t, q, "1-1-sub", "done"); d.Missing || !there(d.File) || len(q.List()) != 1 {
			t.Errorf("%s: %+v", name, d)
		}
	}
	if s, err := q.Space(); err != nil || s.Used != 5 || s.Free <= 0 || s.Dir != dir {
		t.Errorf("%+v, %v", s, err)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, d := range told {
		if d.Missing {
			t.Errorf("told %+v", d)
		}
	}
}

func TestSpaceBeforeTheFolderIsThere(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "not", "yet")
	q := Open(filepath.Join(t.TempDir(), "downloads.json"), &fake{}, func() string { return dir })
	if s, err := q.Space(); err != nil || s.Dir != dir || s.Free <= 0 || s.Used != 0 || there(dir) {
		t.Errorf("%+v, %v", s, err)
	}
}

func TestOnlyRegularFilesOfTheQueueAreOpened(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	put(t, dir+"/Show/1.mp4")
	put(t, out+"/1.mp4")
	hosttest.Junction(t, out, dir+"/Linked")
	hosttest.Link(t, out+"/1.mp4", dir+"/Show/2.mp4")
	for file, ok := range map[string]bool{dir + "/Show/1.mp4": true, dir + "/Show/2.mp4": false, dir + "/Linked/1.mp4": false, dir + "/Show": false, out + "/1.mp4": false, "": false} {
		f, _, err := done(t, dir, dir, file, "").OpenFile("1-1-sub")
		if (err == nil) != ok {
			t.Errorf("%q: %v", file, err)
		}
		if err == nil {
			f.Close()
		}
	}
}

// Both languages used to get the same file name, and only the later one is really there.
func TestOneFileHasOneOwner(t *testing.T) {
	dir := t.TempDir()
	file, path := put(t, dir+"/Show/1.mp4"), filepath.Join(t.TempDir(), "downloads.json")
	os.WriteFile(path, []byte(`[{"id":1,"ep":"1","mode":"dub","state":"done","at":20,"file":"`+filepath.ToSlash(file)+`"},{"id":1,"ep":"1","mode":"sub","state":"done","at":10,"file":"`+filepath.ToSlash(file)+`"}]`), 0o600)
	for _, d := range Open(path, &fake{}, t.TempDir).List() {
		if d.Missing != (d.Mode == model.Sub) {
			t.Errorf("%+v", d)
		}
	}
}

func TestShowIsRemembered(t *testing.T) {
	q := Open(filepath.Join(t.TempDir(), "downloads.json"), &fake{}, t.TempDir)
	j := job("1")
	j.Title.Main, j.Names = "Boat Song", []string{"Boat Song", "Funa Uta"}
	q.Add(j)
	if s, full, ok := q.Show(1); !ok || full || s.ID != 1 || s.Title.Main != "Boat Song" || len(s.Names) != 2 {
		t.Errorf("%+v %v %v", s, full, ok)
	}
	j.Ep, j.Show = "2", &model.Show{Card: model.Card{ID: 1, Title: j.Title, Episodes: 12}}
	q.Add(j)
	if s, full, ok := q.Show(1); !ok || !full || s.Episodes != 12 || len(s.Names) != 2 {
		t.Errorf("%+v %v %v", s, full, ok)
	}
	if _, _, ok := q.Show(2); ok {
		t.Error("nothing is known about 2")
	}
}

func TestReadLook(t *testing.T) {
	const mov = "Input #0, mov,mp4,m4a,3gp,3g2,mj2, from 'x.mp4':\n  Duration: 01:23:45.50, start: 0.000000, bitrate: 1 kb/s\n"
	for s, want := range map[string]Film{
		mov + "  Stream #0:0[0x1](und): Video: h264 (High) (avc1 / 0x31637661), yuv420p(tv, bt709, progressive), 1920x1080 [SAR 1:1 DAR 16:9], 24 fps\n  Stream #0:2[0x3](eng): Subtitle: mov_text (tx3g / 0x67337874)\n": {Seconds: 5025.5, Height: 1080, Text: true},
		mov + "  Stream #0:0[0x1](und): Video: hevc (Main 10) (hev1 / 0x31766568), yuv420p10le(tv), 1280x720, 24 fps\n":                                                                                                   {Seconds: 5025.5, Height: 720, hevc: true, odd: true},
		mov + "  Stream #0:0[0x1](und): Video: hevc (Main) (hvc1 / 0x31637668), yuv420p(tv), 1280x720, 24 fps\n":                                                                                                          {Seconds: 5025.5, Height: 720, hevc: true},
		"Input #0, mpegts, from 'x.mp4':\n  Duration: N/A, bitrate: N/A\n  Stream #0:0[0x100]: Video: h264 (Main) ([27][0][0][0] / 0x001B), yuv420p, 640x360, 24 fps\n":                                                   {Height: 360, odd: true},
	} {
		if f, ok := readLook(s); !ok || f != want {
			t.Errorf("%+v from\n%s", f, s)
		}
	}
	if _, ok := readLook("x.mp4: Invalid data found when processing input\n"); ok {
		t.Error("that was no video")
	}
}

func run(t *testing.T, ffmpeg string, args ...string) string {
	t.Helper()
	out, err := exec.Command(ffmpeg, append([]string{"-nostdin", "-v", "error"}, args...)...).CombinedOutput()
	if err != nil {
		return cmp.Or(strings.TrimSpace(string(out)), err.Error())
	}
	return ""
}

// The same with the real ffmpeg, which can be the small one that comes with Serifu.
func TestFitAndText(t *testing.T) {
	ffmpeg, dir := fetchtest.FFmpeg(t), t.TempDir()
	stream, vtt, file := filepath.Join(dir, "in.ts"), filepath.Join(dir, "s.vtt"), filepath.Join(dir, "x: ü.mp4")
	if host.OS == "windows" {
		file = filepath.Join(dir, "x ü.mp4")
	}
	film := bytes.Join(fetchtest.Pieces(4), nil)
	os.WriteFile(stream, film, 0o600)
	os.WriteFile(vtt, []byte("WEBVTT\n\n00:01.000 --> 00:02.000\nThe kettle is still broken.\n"), 0o600)
	if problem := run(t, ffmpeg, "-i", stream, "-i", vtt, "-map", "0", "-map", "1", "-c", "copy", "-bsf:a", "aac_adtstoasc", "-c:s", "mov_text", file); problem != "" {
		t.Fatal(problem)
	}
	if f := Fit(t.Context(), ffmpeg, file); f == nil || !f.Text || f.odd || f.Height == 0 || f.Seconds < 3 || f.Seconds > 5 {
		t.Fatalf("%+v", f)
	}
	if s, err := Text(t.Context(), ffmpeg, file); err != nil || !strings.HasPrefix(string(s), "WEBVTT") || !strings.Contains(string(s), "kettle") {
		t.Errorf("%q, %v", s, err)
	}
	// A stream that only goes by the name of an mp4 is made into one.
	os.WriteFile(file, film, 0o600)
	if f := Fit(t.Context(), ffmpeg, file); f == nil || !f.odd || f.Text {
		t.Errorf("%+v", f)
	}
	if again, ok := Look(t.Context(), ffmpeg, file); !ok || again.odd || again.Seconds < 3 {
		t.Errorf("%+v", again)
	}
	if left, _ := os.ReadDir(dir); len(left) != 3 {
		t.Errorf("left behind %v", left)
	}
}

// HEVC as it comes out of a stream, with subtitles in it. Only a large ffmpeg can make that.
func TestFitHEVC(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg here that can make the clip")
	}
	dir := t.TempDir()
	vtt, file := filepath.Join(dir, "s.vtt"), filepath.Join(dir, "x.mp4")
	os.WriteFile(vtt, []byte("WEBVTT\n\n00:01.000 --> 00:02.000\nThe kettle is still broken.\n"), 0o600)
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc=size=128x72:rate=10:duration=3", "-i", vtt, "-c:v", "libx265", "-x265-params", "log-level=none", "-pix_fmt", "yuv420p",
		"-tag:v", "hev1", "-c:s", "mov_text", file).CombinedOutput(); err != nil {
		t.Skipf("this ffmpeg can't make the clip: %s", out)
	}
	f := Fit(t.Context(), ffmpeg, file)
	if f == nil || !f.Text || f.Height != 72 || f.Seconds < 2 || f.Seconds > 4 {
		t.Fatalf("%+v", f)
	}
	if again, ok := Look(t.Context(), ffmpeg, file); !ok || again.odd || !again.Text {
		t.Errorf("%+v", again)
	}
	r, _ := os.Open(file)
	defer r.Close()
	head, _ := io.ReadAll(io.LimitReader(r, 4096))
	if !strings.Contains(string(head), "moov") {
		t.Error("the index is not at the front")
	}
	if left, _ := os.ReadDir(dir); len(left) != 2 {
		t.Errorf("left behind %v", left)
	}
	if s, err := Text(t.Context(), ffmpeg, file); err != nil || !strings.HasPrefix(string(s), "WEBVTT") || !strings.Contains(string(s), "kettle") {
		t.Errorf("%q, %v", s, err)
	}
	if Fit(t.Context(), "", file) != nil {
		t.Error("nothing is known without ffmpeg")
	}
	if _, err := Text(t.Context(), ffmpeg, vtt+"x"); err == nil {
		t.Error("there is no such file")
	}
}

func TestStoppedAtTheLastMoment(t *testing.T) {
	dir := t.TempDir()
	q := Open(filepath.Join(t.TempDir(), "downloads.json"), &fake{}, func() string { return dir })
	go q.Start(t.Context())
	q.Add(job("7"))
	for end := time.Now().Add(5 * time.Second); !there(dir+"/Show/Episode 7.mp4") && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	if err := q.Remove("1-7-sub", true); err != nil {
		t.Fatal(err)
	}
	q.Add(job("1")) // runs once the other has ended
	wait(t, q, "1-1-sub", "done")
	if wait(t, q, "1-7-sub", "cancelled"); there(dir + "/Show/Episode 7.mp4") {
		t.Error("the file of a stopped download was left behind")
	}
}
