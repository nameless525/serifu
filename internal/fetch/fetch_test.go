package fetch

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func lock(b, key []byte, iv [16]byte) []byte {
	n := 16 - len(b)%16
	b = append(bytes.Clone(b), bytes.Repeat([]byte{byte(n)}, n)...)
	c, _ := aes.NewCipher(key)
	cipher.NewCBCEncrypter(c, iv[:]).CryptBlocks(b, b)
	return b
}

func TestAPlaylist(t *testing.T) {
	s := serve(t)
	s.hls(pieces(20))
	file, err := s.get(t.Context(), "/v.m3u8")
	must(t, err)
	has(t, file, 200)
	if n := len(s.asked); n != 11 || s.most > mostAtOnce {
		t.Errorf("%d requests, %d at once", n, s.most)
	}
}

func TestHeadersAndTokens(t *testing.T) {
	s := serve(t)
	ps := pieces(4)
	s.files["/a/list.m3u8"] = []byte("\ufeff#EXTM3U\r\n#EXT-X-STREAM-INF:BANDWIDTH=9,RESOLUTION=640x360\r\nlow/v.m3u8?t=1\r\n#EXT-X-STREAM-INF:BANDWIDTH=8,RESOLUTION=1920x1080,CODECS=\"avc1.4d,mp4a.40.2\"\r\n../b/v.m3u8?t=2&x=a%2Fb\r\n#EXT-X-STREAM-INF:BANDWIDTH=80,CODECS=\"mp4a.40.2\"\r\nsound.m3u8\r\n")
	s.files["/b/v.m3u8"] = []byte("#EXTM3U\r\n#EXTINF:2\r\n0.ts?k=1\r\n\r\n#EXTINF:2,title, with commas\r\n//" + strings.TrimPrefix(s.URL, "http://") + "/c/1.ts?k=2\r\n#EXT-X-ENDLIST")
	s.files["/b/0.ts"], s.files["/c/1.ts"] = ps[0], ps[1]
	want := map[string]string{"/b/v.m3u8": "t=2&x=a%2Fb", "/b/0.ts": "k=1", "/c/1.ts": "k=2"}
	s.odd = func(w http.ResponseWriter, r *http.Request, _ int) bool {
		if r.Header.Get("Referer") != "https://r.example/" || r.Header.Get("Origin") != "https://o.example" || r.UserAgent() != "me" || r.URL.RawQuery != want[r.URL.Path] {
			t.Errorf("%s %v", r.URL, r.Header)
		}
		return false
	}
	file, err := s.get(t.Context(), "/a/list.m3u8", func(f *Film) { f.Referer, f.Origin, f.Agent = "https://r.example/", "https://o.example", "me" })
	must(t, err)
	has(t, file, 40)
}

func TestLockedPieces(t *testing.T) {
	k1, k2 := []byte("0123456789abcdef"), []byte("fedcba9876543210")
	s := serve(t)
	ps := pieces(8)
	iv := [16]byte{15: 0x2a, 0: 1}
	var seq [16]byte
	binary.BigEndian.PutUint64(seq[8:], 9)
	s.files["/k1"] = k1
	s.files["/0"], s.files["/1"] = lock(ps[0], k1, iv), lock(ps[1], k1, iv)
	s.files["/2"], s.files["/3"] = lock(ps[2], k2, seq), ps[3]
	s.list("#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:7\n#EXT-X-KEY:METHOD=AES-128,URI=\"k1\",IV=0X0100000000000000000000000000002A\n#EXTINF:2,\n0\n#EXTINF:2,\n1\n" +
		"#EXT-X-KEY:METHOD=AES-128,URI=\"data:text/plain;base64," + base64.StdEncoding.EncodeToString(k2) + "\"\n#EXTINF:2,\n2\n#EXT-X-KEY:METHOD=NONE\n#EXTINF:2,\n3\n#EXT-X-ENDLIST\n")
	file, err := s.get(t.Context(), "/v.m3u8")
	must(t, err)
	has(t, file, 80)
	if s.count("/k1") != 1 {
		t.Error("a key is only asked for once")
	}

	s.files["/k1"] = k2
	if _, err := s.get(t.Context(), "/v.m3u8"); err != errKey {
		t.Errorf("with the wrong key: %v", err)
	}
}

func TestBytesOfOneFile(t *testing.T) {
	s := serve(t)
	ps := pieces(6)
	s.files["/all"] = append([]byte("something else"), bytes.Join(ps, nil)...)
	s.list(fmt.Sprintf("#EXTM3U\n#EXTINF:2,\n#EXT-X-BYTERANGE:%d@14\nall\n#EXTINF:2,\n#EXT-X-BYTERANGE:%d\nall\n#EXT-X-BYTERANGE:%d\n#EXTINF:2,\nall\n#EXT-X-ENDLIST\n", len(ps[0]), len(ps[1]), len(ps[2])))
	file, err := s.get(t.Context(), "/v.m3u8")
	must(t, err)
	has(t, file, 60)

	s.odd = func(w http.ResponseWriter, r *http.Request, _ int) bool { r.Header.Del("Range"); return false }
	file, err = s.get(t.Context(), "/v.m3u8")
	must(t, err)
	has(t, file, 60)
}

func TestMP4Pieces(t *testing.T) {
	head, ps := fragments(t, 8)
	s := serve(t)
	s.files["/init"], s.files["/again"] = head, head
	s.files["/all"] = append(bytes.Clone(head), bytes.Join(ps, nil)...)
	plain, ranged, at := "#EXTM3U\n#EXT-X-MAP:URI=\"init\"\n", fmt.Sprintf("#EXTM3U\n#EXT-X-MAP:URI=\"all\",BYTERANGE=\"%d@0\"\n", len(head)), len(head)
	for i, p := range ps {
		s.files[fmt.Sprint("/", i)] = p
		at0, _ := boxStarts(p, clocks(in(head, "moov")))
		seconds := early + 8 - at0
		if i+1 < len(ps) {
			next, _ := boxStarts(ps[i+1], clocks(in(head, "moov")))
			seconds = next - at0
		}
		if i == 2 { // says that all starts anew, though nothing does
			plain += "#EXT-X-DISCONTINUITY\n#EXT-X-MAP:URI=\"again\"\n"
		}
		plain += fmt.Sprintf("#EXTINF:%.3f,\n%d\n", seconds, i)
		ranged += fmt.Sprintf("#EXTINF:%.3f,\n#EXT-X-BYTERANGE:%d@%d\nall\n", seconds, len(p), at)
		at += len(p)
	}
	for _, list := range []string{plain, ranged} {
		s.list(list + "#EXT-X-ENDLIST\n")
		file, err := s.get(t.Context(), "/v.m3u8")
		must(t, err)
		has(t, file, 80)
	}
}

// The clock of each part starts anew, as with something put in between.
func TestTheClockStartsAnew(t *testing.T) {
	s := serve(t)
	s.files["/0"], s.files["/1"] = ts(0, 20, 50, true, true), ts(20, 40, 52, true, true)
	s.files["/2"], s.files["/3"] = ts(40, 60, 3, true, true), ts(60, 80, 5, true, true)
	s.files["/4"] = ts(80, 100, 9000, true, true)
	s.list("#EXTM3U\n#EXTINF:2,\n0\n#EXT-X-DISCONTINUITY\n#EXTINF:2,\n1\n#EXT-X-DISCONTINUITY\n#EXTINF:2,\n2\n#EXTINF:2,\n3\n#EXT-X-DISCONTINUITY\n#EXTINF:2,\n4\n#EXT-X-ENDLIST\n")
	file, err := s.get(t.Context(), "/v.m3u8")
	must(t, err)
	has(t, file, 100)
}

func TestSeparateSound(t *testing.T) {
	s := serve(t)
	list := func(name string, make func(from, to int) []byte) {
		text := "#EXTM3U\n"
		for i := range 5 {
			s.files[fmt.Sprintf("/%s%d", name, i)] = make(i*20, i*20+20)
			text += fmt.Sprintf("#EXTINF:2,\n%s%d\n", name, i)
		}
		s.files["/"+name+".m3u8"] = []byte(text + "#EXT-X-ENDLIST\n")
	}
	list("v", func(from, to int) []byte { return ts(from, to, early+float64(from)/perSecond, true, false) })
	list("a", func(from, to int) []byte { return ts(from, to, early+float64(from)/perSecond, false, true) })
	list("r", func(from, to int) []byte { // nothing around it, and a tag before each piece
		return append([]byte("ID3\x04\x00\x00\x00\x00\x00\x00"), bytes.Repeat(silence(), 86)...)
	})
	s.files["/m.m3u8"] = []byte("#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"x\",NAME=\"other\",URI=\"nowhere.m3u8\"\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"x\",NAME=\"main\",DEFAULT=YES,URI=\"a.m3u8\"\n#EXT-X-STREAM-INF:BANDWIDTH=1,AUDIO=\"x\"\nv.m3u8\n")
	for _, c := range []struct{ video, audio string }{{"/v.m3u8", "/a.m3u8"}, {"/v.m3u8", "/r.m3u8"}, {"/m.m3u8", ""}} {
		file, err := s.get(t.Context(), c.video, func(f *Film) {
			if c.audio != "" {
				f.Audio = s.URL + c.audio
			}
		})
		must(t, err)
		has(t, file, 100)
		if m, err := lookMP4(file); err != nil || math.Abs(m.sound-10) > 0.2 {
			t.Errorf("%v: %+v, %v", c, m, err)
		}
	}
}

func TestPiecesInDisguise(t *testing.T) {
	s := serve(t)
	ps := pieces(6)
	for i := range ps {
		ps[i] = append([]byte("\x89PNG\r\n\x1a\nG\x00\x00G some small picture"), ps[i]...)
	}
	s.hls(ps)
	file, err := s.get(t.Context(), "/v.m3u8")
	must(t, err)
	has(t, file, 60)
}

func TestPlainFiles(t *testing.T) {
	dir := t.TempDir()
	from, early, late, broken := filepath.Join(dir, "ts"), filepath.Join(dir, "e.mp4"), filepath.Join(dir, "l.mp4"), filepath.Join(dir, "f.mp4")
	must(t, os.WriteFile(from, bytes.Join(pieces(20), nil), 0o600))
	run(t, "-i", from, "-c", "copy", "-movflags", "+faststart", early)
	run(t, "-i", from, "-c", "copy", late)
	run(t, "-i", from, "-c", "copy", "-bsf:a", "aac_adtstoasc", "-movflags", "frag_keyframe+empty_moov", broken)
	s := serve(t)
	for _, file := range []string{from, early, late, broken} {
		s.files["/film"], _ = os.ReadFile(file)
		got, err := s.get(t.Context(), "/film?token=1")
		must(t, err)
		has(t, got, 200)
	}

	// Large enough to come in stretches. What is added is a box that means nothing.
	b, _ := os.ReadFile(early)
	b = append(binary.BigEndian.AppendUint32(b, 40<<20), "free"...)
	b = append(b, make([]byte, 40<<20-8)...)
	s.files["/film"] = b
	var last Progress
	got, err := s.get(t.Context(), "/film", func(f *Film) { f.Tell = func(p Progress) { last = p } })
	must(t, err)
	if same, _ := os.ReadFile(got); !bytes.Equal(same, b) {
		t.Error("it is not the same file")
	}
	if last.Pct != 100 || last.Pieces != 0 || last.Total != int64(len(b)) || last.Guess {
		t.Errorf("%+v", last)
	}
}

func TestWhatCannotBeFetched(t *testing.T) {
	piece := "#EXTINF:2,\n/p0.ts\n"
	for name, c := range map[string]struct {
		list string
		want string
	}{
		"protected": {"#EXTM3U\n#EXT-X-KEY:METHOD=SAMPLE-AES,URI=\"skd://x\",KEYFORMAT=\"com.apple.streamingkeydelivery\"\n" + piece + "#EXT-X-ENDLIST", "copy protected"},
		"other key": {"#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"x\",KEYFORMAT=\"other\"\n" + piece + "#EXT-X-ENDLIST", "copy protected"},
		"live":      {"#EXTM3U\n" + piece, "still being broadcast"},
		"gap":       {"#EXTM3U\n" + piece + "#EXT-X-GAP\n" + piece + "#EXT-X-ENDLIST", "only a part"},
		"empty":     {"#EXTM3U\n#EXT-X-ENDLIST", "makes no sense"},
		"endless":   {"#EXTM3U\n#EXTINF:1e300,\n/p0.ts\n#EXT-X-ENDLIST", "makes no sense"},
		"not web":   {"#EXTM3U\n#EXTINF:2,\nfile:///etc/passwd\n#EXT-X-ENDLIST", "leads nowhere"},
		"variables": {"#EXTM3U\n#EXTINF:2,\n{$x}/a\n#EXT-X-ENDLIST", "can't read yet"},
		"too short": {"#EXTM3U\n#EXTINF:20,\n/p0.ts\n#EXTINF:2.5,\n/p1.ts\n#EXT-X-ENDLIST", "Only 4 of 22 seconds"},
	} {
		s := serve(t)
		s.hls(pieces(4))
		s.list(c.list)
		_, err := s.get(t.Context(), "/v.m3u8")
		var u Unfit
		if !errors.As(err, &u) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	vod := "#EXTM3U\n#EXT-X-PLAYLIST-TYPE:VOD\n" + piece
	base, _ := url.Parse("https://v.example/a/")
	if _, err := parse([]byte(vod), base); err != nil {
		t.Error("this one is over, and says so another way:", err)
	}
}

func TestOnlyPublicAddresses(t *testing.T) {
	s := serve(t)
	s.hls(pieces(2))
	if _, err := s.get(t.Context(), "/v.m3u8", func(f *Film) { f.Client = nil }); err != errAddress {
		t.Error(err)
	}
	if len(s.asked) > 0 {
		t.Error("it was asked all the same")
	}
}

func TestStopping(t *testing.T) {
	s := serve(t)
	s.hls(pieces(40))
	s.late = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	s.odd = func(_ http.ResponseWriter, _ *http.Request, n int) bool {
		if n == 12 {
			cancel()
		}
		return false
	}
	began := time.Now()
	if _, err := s.get(ctx, "/v.m3u8"); !errors.Is(err, context.Canceled) || time.Since(began) > 3*time.Second {
		t.Error(err, time.Since(began))
	}
	n := s.count("")
	if time.Sleep(50 * time.Millisecond); s.count("") != n || n > 25 {
		t.Errorf("%d requests, then %d", n, s.count(""))
	}
}
