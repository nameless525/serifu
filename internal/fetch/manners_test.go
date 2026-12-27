package fetch

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func says(code int, w http.ResponseWriter) bool { w.WriteHeader(code); return true }

func isPiece(r *http.Request) bool { return strings.HasPrefix(r.URL.Path, "/p") }

// A server that lets thirty pieces through a minute, and no more for asking.
func TestAWindow(t *testing.T) {
	s := serve(t)
	s.hls(pieces(240))
	minute := 60 * second
	var opened time.Time
	served, refused := 0, 0
	s.odd = func(w http.ResponseWriter, r *http.Request, _ int) bool {
		if !isPiece(r) {
			return false
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if time.Since(opened) > minute {
			opened, served = time.Now(), 0
		}
		if served++; served > 30 {
			refused++
			return says(429, w)
		}
		return false
	}
	held := 0
	file, err := s.get(t.Context(), "/v.m3u8", func(f *Film) {
		f.Tell = func(p Progress) {
			if p.Trouble != nil {
				held++
			}
		}
	})
	must(t, err)
	has(t, file, 2400)
	if refused == 0 || refused > 40 {
		t.Errorf("asked %d times for nothing", refused)
	}
}

func TestExpiredLinks(t *testing.T) {
	for _, code := range []int{403, 404} {
		s := serve(t)
		s.hls(pieces(80))
		s.odd = func(w http.ResponseWriter, r *http.Request, n int) bool { return n > 11 && says(code, w) }
		_, err := s.get(t.Context(), "/v.m3u8")
		var g *GaveUp
		if !errors.As(err, &g) || !strings.Contains(err.Error(), "Got error: HTTP Error "+strconv.Itoa(code)) {
			t.Fatal(err)
		}
		if n := len(s.asked) - 11; n > mostAtOnce+triesAll {
			t.Errorf("%d: asked %d times for nothing", code, n)
		}
		if code == 403 { // 1+2+4+8+16 and then 30 each
			if took := s.when[len(s.when)-1].Sub(s.when[11]); took < 150*second {
				t.Errorf("it gave up after only %v s", took/second)
			}
		}
	}
	s := serve(t)
	s.odd = func(w http.ResponseWriter, _ *http.Request, _ int) bool { return says(403, w) }
	if _, err := s.get(t.Context(), "/v.m3u8"); err == nil || !strings.Contains(err.Error(), "403") || len(s.asked) != triesAll {
		t.Error(err, len(s.asked))
	}
}

func TestOnePieceIsNeverThere(t *testing.T) {
	s := serve(t)
	s.hls(pieces(40))
	s.odd = func(w http.ResponseWriter, r *http.Request, _ int) bool {
		return r.URL.Path == "/p7.ts" && says(503, w)
	}
	if _, err := s.get(t.Context(), "/v.m3u8"); err == nil || !strings.Contains(err.Error(), "503") || s.count("/p7.ts") != triesAll {
		t.Error(err, s.count("/p7.ts"))
	}
}

func TestRetryAfter(t *testing.T) {
	s := serve(t)
	s.hls(pieces(20))
	var at time.Time
	refused := ""
	s.odd = func(w http.ResponseWriter, r *http.Request, n int) bool {
		if n != 5 {
			return false
		}
		s.mu.Lock()
		at, refused = time.Now(), r.URL.Path
		s.mu.Unlock()
		w.Header().Set("Retry-After", "60")
		return says(429, w)
	}
	file, err := s.get(t.Context(), "/v.m3u8")
	must(t, err)
	has(t, file, 200)
	for i, w := range s.when { // the others may have been under way, see TestNobodySlipsThroughAClosingGate
		if d := w.Sub(at); s.asked[i] == refused && d > 0 && d < 60*second {
			t.Errorf("asked again after %d s", d/second)
		}
	}

	s = serve(t)
	s.odd = func(w http.ResponseWriter, _ *http.Request, _ int) bool {
		w.Header().Set("Retry-After", "7200")
		return says(429, w)
	}
	if _, err := s.get(t.Context(), "/v.m3u8"); err == nil || len(s.asked) != 1 {
		t.Error("nobody waits two hours:", err, len(s.asked))
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if d := retryAfter(http.Header{"Retry-After": {now.Add(time.Minute).Format(http.TimeFormat)}}, now); d != time.Minute {
		t.Error(d)
	}
}

// cut sends a part of what it should and breaks the connection.
func cut(w http.ResponseWriter, b []byte, from, to int) {
	w.Header().Set("Content-Length", strconv.Itoa(len(b)-from))
	if from > 0 {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(b)-1, len(b)))
		w.WriteHeader(206)
	}
	w.Write(b[from:to])
	w.(http.Flusher).Flush()
	panic(http.ErrAbortHandler)
}

func start(r *http.Request) int {
	n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Range"), "bytes="), "-"))
	return n
}

func TestBreaks(t *testing.T) {
	s := serve(t)
	ps := pieces(20)
	s.hls(ps)
	resumed := 0
	s.odd = func(w http.ResponseWriter, r *http.Request, _ int) bool {
		if !isPiece(r) {
			return false
		}
		b, from := s.files[r.URL.Path], start(r)
		if from > 0 {
			s.mu.Lock()
			resumed++
			s.mu.Unlock()
		}
		if s.count(r.URL.Path) < 3 {
			cut(w, b, from, from+(len(b)-from)/3)
		}
		return false
	}
	file, err := s.get(t.Context(), "/v.m3u8")
	must(t, err)
	has(t, file, 200)
	if resumed < 10 {
		t.Errorf("only %d pieces went on where they broke off", resumed)
	}

	// A server that says there is more than it ever sends.
	s = serve(t)
	s.hls(ps)
	s.odd = func(w http.ResponseWriter, r *http.Request, _ int) bool {
		if r.URL.Path == "/p3.ts" {
			b := s.files[r.URL.Path]
			cut(w, append(b[:len(b):len(b)], 1, 2, 3), 0, len(b))
		}
		return false
	}
	if _, err := s.get(t.Context(), "/v.m3u8"); err == nil || !strings.Contains(err.Error(), "broke") {
		t.Error(err)
	}
}

// Another file at the same address must not be sewn onto the first half of the old one.
func TestAFileThatChanges(t *testing.T) {
	s := serve(t)
	ps := pieces(4)
	s.hls(ps)
	s.odd = func(w http.ResponseWriter, r *http.Request, _ int) bool {
		if r.URL.Path != "/p1.ts" {
			return false
		}
		b := append(ts(20, 40, 700, true, true), ps[1]...)
		switch s.count("/p1.ts") {
		case 1:
			cut(w, b, 0, 5000)
		case 2:
			if start(r) != 5000 {
				t.Error("it did not go on")
			}
		}
		return false
	}
	file, err := s.get(t.Context(), "/v.m3u8")
	must(t, err)
	has(t, file, 40)
}

func TestNoAnswerWorthTheName(t *testing.T) {
	for name, odd := range map[string]func(http.ResponseWriter){
		"nothing": func(http.ResponseWriter) {},
		"a page":  func(w http.ResponseWriter) { fmt.Fprint(w, "<!DOCTYPE html><p>Too many requests") },
		"words":   func(w http.ResponseWriter) { fmt.Fprint(w, `{"error":"slow down"}`) },
	} {
		s := serve(t)
		s.hls(pieces(20))
		for _, forever := range []bool{false, true} {
			before := s.count("/p4.ts")
			s.odd = func(w http.ResponseWriter, r *http.Request, _ int) bool {
				if r.URL.Path == "/p4.ts" && (forever || s.count("/p4.ts") < 3) {
					odd(w)
					return true
				}
				return false
			}
			file, err := s.get(t.Context(), "/v.m3u8")
			if !forever {
				must(t, err)
				has(t, file, 200)
			} else if n := s.count("/p4.ts") - before; err == nil || n != triesFew {
				t.Errorf("%s: %v after %d", name, err, n)
			}
		}
	}
}

func TestASilentServer(t *testing.T) {
	s := serve(t)
	s.hls(pieces(12))
	s.odd = func(w http.ResponseWriter, r *http.Request, _ int) bool {
		if r.URL.Path == "/p2.ts" && s.count("/p2.ts") == 1 {
			b := s.files[r.URL.Path]
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			w.Write(b[:3000])
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
				t.Error("it waited for ever")
			}
			return true
		}
		return false
	}
	file, err := s.get(t.Context(), "/v.m3u8")
	must(t, err)
	has(t, file, 120)
}

// Nobody says how long a piece is, and the connection just ends.
func TestAnOldServer(t *testing.T) {
	s := serve(t)
	s.hls(pieces(12))
	s.odd = func(w http.ResponseWriter, r *http.Request, _ int) bool {
		if !isPiece(r) {
			return false
		}
		b := s.files[r.URL.Path]
		if s.count(r.URL.Path) == 1 {
			b = b[:len(b)/2+7]
		}
		conn, _, _ := w.(http.Hijacker).Hijack()
		fmt.Fprint(conn, "HTTP/1.0 200 OK\r\n\r\n")
		conn.Write(b)
		conn.Close()
		return true
	}
	file, err := s.get(t.Context(), "/v.m3u8")
	must(t, err)
	has(t, file, 120)
}

func TestTwoThousandPieces(t *testing.T) {
	s := serve(t)
	list, n := "#EXTM3U\n", 2000
	for i := range n {
		name := fmt.Sprintf("/p%d.ts", i)
		s.files[name] = ts(i, i+1, early+float64(i)/pictures, true, true)
		list += "#EXTINF:0.1,\n" + name + "\n"
	}
	s.list(list + "#EXT-X-ENDLIST\n")
	var told []Progress
	file, err := s.get(t.Context(), "/v.m3u8", func(f *Film) { f.Tell = func(p Progress) { told = append(told, p) } })
	must(t, err)
	has(t, file, n)
	last := Progress{}
	for _, p := range told {
		if p.Pct < last.Pct || p.Piece < last.Piece {
			t.Errorf("%+v after %+v", p, last)
		}
		last = p
	}
	if last.Pct != 100 || last.Piece != n || last.Pieces != n {
		t.Errorf("%+v", last)
	}
}

func TestCalm(t *testing.T) {
	s := serve(t)
	s.hls(pieces(20))
	s.late = 5 * time.Millisecond
	_, err := s.get(t.Context(), "/v.m3u8", func(f *Film) { f.AtOnce = 2 })
	must(t, err)
	if s.most != 2 {
		t.Errorf("%d at once", s.most)
	}
}

// Whoever watches has to hear of every standstill: of a refusal, and of a server that takes the next
// request and says nothing.
func TestAStandstillIsTold(t *testing.T) {
	for name, refuse := range map[string]bool{"silence": false, "a refusal, then silence": true} {
		s := serve(t)
		s.hls(pieces(20))
		var mu sync.Mutex
		var told []string
		standing := false // a second is 10 ms here, and a busy computer may well be silent for a few before
		enough := make(chan struct{})
		s.odd = func(w http.ResponseWriter, r *http.Request, _ int) bool {
			if r.URL.Path != "/p5.ts" {
				return false
			}
			if refuse && s.count("/p5.ts") == 1 {
				return says(429, w)
			}
			mu.Lock()
			standing = true
			mu.Unlock()
			select { // says nothing until the download has said so, three times
			case <-enough:
				return false
			case <-r.Context().Done():
				return true
			}
		}
		file, err := s.get(t.Context(), "/v.m3u8", func(f *Film) {
			f.AtOnce = 1 // so that nothing else comes meanwhile
			f.Tell = func(p Progress) {
				mu.Lock()
				defer mu.Unlock()
				if p.Trouble != nil && standing && len(told) < 3 {
					if told = append(told, p.Trouble.Error()); len(told) == 3 {
						close(enough)
					}
				}
			}
		})
		must(t, err)
		has(t, file, 200)
		want := errQuiet.Error()
		if refuse {
			want = "HTTP Error 429: Too Many Requests"
		}
		if !slices.Equal(told, []string{want, want, want}) {
			t.Errorf("%s: %q", name, told)
		}
	}
}
