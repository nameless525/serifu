package fetch

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"serifu/internal/fetch/fetchtest"
	"serifu/internal/relay"
)

const (
	pictures = fetchtest.PerSecond
	early    = fetchtest.Early
)

func TestMain(m *testing.M) {
	second = 10 * time.Millisecond
	os.Exit(m.Run())
}

var (
	ts, pieces, mark, silence = fetchtest.TS, fetchtest.Pieces, fetchtest.Mark, fetchtest.Silence
	realFFmpeg                = fetchtest.FFmpeg
)

func run(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command(realFFmpeg(t), append([]string{"-nostdin", "-v", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// fragments is the same film as mp4: what stands before, and the pieces.
func fragments(t *testing.T, seconds int, more ...string) (head []byte, out [][]byte) {
	dir := t.TempDir()
	in, to := filepath.Join(dir, "in"), filepath.Join(dir, "out.mp4")
	if err := os.WriteFile(in, bytes.Join(pieces(seconds), nil), 0o600); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"-i", in, "-c", "copy", "-copyts", "-bsf:a", "aac_adtstoasc"}, more...)
	run(t, append(args, "-frag_duration", "2000000", "-movflags", "empty_moov+default_base_moof", to)...)
	b, err := os.ReadFile(to)
	if err != nil {
		t.Fatal(err)
	}
	for len(b) > 0 {
		n := binary.BigEndian.Uint32(b)
		switch name := string(b[4:8]); {
		case name == "moof":
			out = append(out, b[:n:n])
		case len(out) == 0:
			head = append(head, b[:n]...)
		case name == "mdat":
			out[len(out)-1] = append(out[len(out)-1], b[:n]...)
		}
		b = b[n:]
	}
	return head, out
}

// ---- a server

type server struct {
	*httptest.Server
	t     *testing.T
	files map[string][]byte
	odd   func(w http.ResponseWriter, r *http.Request, n int) bool // does something else with request n
	late  time.Duration

	mu    sync.Mutex
	asked []string // paths, in order
	when  []time.Time
	busy  int
	most  int
}

func serve(t *testing.T) *server {
	s := &server{t: t, files: map[string][]byte{}}
	s.Server = httptest.NewServer(s)
	t.Cleanup(s.Close)
	return s
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.asked, s.when = append(s.asked, r.URL.Path), append(s.when, time.Now())
	n := len(s.asked)
	s.busy++
	s.most = max(s.most, s.busy)
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.busy--; s.mu.Unlock() }()
	if s.late > 0 {
		time.Sleep(s.late)
	}
	if s.odd != nil && s.odd(w, r, n) {
		return
	}
	b, ok := s.files[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

func (s *server) count(path string) (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.asked {
		if strings.Contains(a, path) {
			n++
		}
	}
	return n
}

// hls puts a playlist of two-second pieces at /v.m3u8.
func (s *server) hls(pieces [][]byte) {
	list := "#EXTM3U\n#EXT-X-TARGETDURATION:2\n"
	for i, p := range pieces {
		name := fmt.Sprintf("/p%d.ts", i)
		s.files[name] = p
		list += "#EXTINF:2.000,\n" + name + "\n"
	}
	s.files["/v.m3u8"] = []byte(list + "#EXT-X-ENDLIST\n")
}

func (s *server) list(text string) { s.files["/v.m3u8"] = []byte(text) }

var local = relay.Client(relay.Transport(true))

// get fetches path from the server into a folder of its own, and checks that nothing else is left there.
func (s *server) get(ctx context.Context, path string, change ...func(*Film)) (file string, err error) {
	s.t.Helper()
	dir := s.t.TempDir()
	f := Film{URL: s.URL + path, Out: filepath.Join(dir, "a film.mp4"), Temp: filepath.Join(dir, "tmp"), FFmpeg: realFFmpeg(s.t), Client: local}
	for _, c := range change {
		c(&f)
	}
	err = Get(ctx, f)
	left := 0
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() || strings.Contains(d.Name(), "fetch-") {
			left++
		}
		return nil
	})
	if want := map[bool]int{true: 1}[err == nil]; left != want {
		s.t.Errorf("%d files are left, not %d", left, want)
	}
	return f.Out, err
}

// has checks that a film has every picture from 0 to n, once and in order, and lasts as long as they do.
func has(t *testing.T, file string, n int) {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var data []byte
	box(b, func(name string, body []byte) bool {
		if name == "mdat" {
			data = body
		}
		return true
	})
	for i := range n {
		at := bytes.Index(data, bytes.Repeat(mark(i), 96))
		if at < 0 {
			t.Fatalf("picture %d of %d is missing or out of order", i, n)
		}
		data = data[at+4*96:]
	}
	if bytes.Contains(data, bytes.Repeat([]byte{0xf2, 0xf1}, 1)) && bytes.Contains(data, []byte{0xf2, 0xf1, 1}) {
		t.Error("there are more pictures than there should be")
	}
	m, err := lookMP4(file)
	if want := float64(n) / pictures; err != nil || m.seconds < want-0.3 || m.seconds > want+0.3 || !m.early {
		t.Errorf("%+v, %v: want %v s", m, err, want)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
