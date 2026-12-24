package fetch

import (
	"cmp"
	"encoding/binary"
	"encoding/hex"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"serifu/internal/relay"
)

const (
	maxPieces = 60_000
	maxLength = 1e5 // seconds of one piece. Hundreds of digits would make infinity
)

// piece is one request: a piece of a playlist, what has to stand before such pieces, or a stretch of
// a plain file.
type piece struct {
	url      string
	off, len int64 // the bytes of it that are wanted, all when len is 0
	seconds  float64
	key      string // address of the AES-128 key, "" for none
	iv       [16]byte
	jump     bool // the clock may start anew here
	head     bool // an EXT-X-MAP

	n    int // its place in the track
	of   *track
	file string
	k    []byte // what is at key
	have int64  // bytes of it on disk
	most int64  // that there ever were
	size int64  // of the whole piece, once the server has said
	etag string
	twin int64 // the size it had when nobody could say whether that was all
	pad  int   // bytes to leave out at the start: a picture that a transport stream hides behind
	kind kind
	done bool
}

var attrRe = regexp.MustCompile(`([A-Z0-9-]+)\s*=\s*("[^"]*"|[^",]*)`)

func attrs(line string) map[string]string {
	m := map[string]string{}
	_, list, _ := strings.Cut(line, ":")
	for _, a := range attrRe.FindAllStringSubmatch(list, -1) {
		m[a[1]] = strings.Trim(strings.TrimSpace(a[2]), `"`)
	}
	return m
}

// lines are what is on each line of a playlist, without what surrounds it.
func lines(body []byte) []string {
	var out []string
	for l := range strings.Lines(strings.ReplaceAll(strings.TrimPrefix(string(body), "\ufeff"), "\r", "\n")) {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func isMaster(body []byte) bool { return strings.Contains(string(body), "#EXT-X-STREAM-INF") }

// best chooses from a master playlist: the tallest picture, then one that plays everywhere, then the
// highest rate. audio is "" when the sound is in with the picture.
func best(body []byte, base *url.URL) (video, audio string, err error) {
	type variant struct {
		url, group         string
		height, avc, width int
		rate               int
		sound              bool
	}
	var top *variant
	better := func(a, b *variant) bool {
		if a.sound != b.sound {
			return b.sound
		}
		return cmp.Or(cmp.Compare(a.height, b.height), cmp.Compare(a.width, b.width), cmp.Compare(a.avc, b.avc), cmp.Compare(a.rate, b.rate)) > 0
	}
	sounds := map[string]string{} // group → address
	chosen := map[string]bool{}
	var next *variant
	for _, l := range lines(body) {
		switch {
		case strings.HasPrefix(l, "#EXT-X-MEDIA:"):
			a := attrs(l)
			g, def := a["GROUP-ID"], a["DEFAULT"] == "YES"
			if _, seen := sounds[g]; a["TYPE"] != "AUDIO" || seen && (chosen[g] || !def) {
				continue
			}
			sounds[g], chosen[g] = "", def
			if a["URI"] != "" {
				if sounds[g] = relay.Resolve(base, a["URI"]); sounds[g] == "" {
					return "", "", errAddress
				}
			}
		case strings.HasPrefix(l, "#EXT-X-STREAM-INF:"):
			a := attrs(l)
			next = &variant{group: a["AUDIO"]}
			next.rate, _ = strconv.Atoi(a["BANDWIDTH"])
			w, h, _ := strings.Cut(a["RESOLUTION"], "x")
			next.width, _ = strconv.Atoi(w)
			next.height, _ = strconv.Atoi(h)
			codecs := a["CODECS"]
			if codecs == "" || strings.Contains(codecs, "avc") {
				next.avc = 1
			}
			next.sound = next.height == 0 && codecs != "" && !videoCodecRe.MatchString(codecs)
		case l[0] != '#' && next != nil:
			if next.url = relay.Resolve(base, l); next.url != "" && (top == nil || better(next, top)) {
				top = next
			}
			next = nil
		}
	}
	if top == nil {
		return "", "", errAddress
	}
	return top.url, sounds[top.group], nil
}

var videoCodecRe = regexp.MustCompile(`avc|hvc|hev|vp0?[89]|av01|dvh|vvc|mp4v`)

// parse reads a playlist of pieces. It refuses what can't be fetched whole.
func parse(body []byte, base *url.URL) ([]*piece, error) {
	var (
		out     []*piece
		seconds = -1.0
		rng     string
		rangeAt = map[string]int64{} // where the next range of an address starts when it doesn't say
		keyURL  string
		iv      *[16]byte
		locked  bool
		seq     uint64
		jump    bool
		gap     bool
		over    bool
		last    string // the EXT-X-MAP in force
	)
	stretch := func(p *piece, r string) error {
		if r == "" {
			return nil
		}
		n, at, given := strings.Cut(r, "@")
		var err1, err2 error
		p.len, err1 = strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		p.off = rangeAt[p.url]
		if given {
			p.off, err2 = strconv.ParseInt(strings.TrimSpace(at), 10, 64)
		}
		if err1 != nil || err2 != nil || p.len <= 0 || p.off < 0 || p.off > math.MaxInt64-p.len {
			return errPlaylist
		}
		rangeAt[p.url] = p.off + p.len
		return nil
	}
	add := func(p *piece) error {
		if locked {
			return errProtected
		}
		if p.url == "" {
			return errAddress
		}
		if p.key = keyURL; p.key != "" {
			if iv != nil {
				p.iv = *iv
			} else {
				binary.BigEndian.PutUint64(p.iv[8:], seq)
			}
		}
		if out = append(out, p); len(out) > maxPieces {
			return errPlaylist
		}
		return nil
	}
	for _, l := range lines(body) {
		if strings.Contains(l, "{$") {
			return nil, Unfit("The server's playlist is of a kind that Serifu can't read yet.")
		}
		tag, value, _ := strings.Cut(l, ":")
		switch tag {
		case "#EXTINF":
			n, _, _ := strings.Cut(value, ",")
			d, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
			if err != nil || !(d >= 0 && d < maxLength) {
				return nil, errPlaylist
			}
			seconds = d
		case "#EXT-X-BYTERANGE":
			rng = value
		case "#EXT-X-MEDIA-SEQUENCE":
			seq, _ = strconv.ParseUint(strings.TrimSpace(value), 10, 64)
		case "#EXT-X-DISCONTINUITY":
			jump = true
		case "#EXT-X-GAP":
			gap = true
		case "#EXT-X-ENDLIST":
			over = true
		case "#EXT-X-PLAYLIST-TYPE":
			over = over || strings.TrimSpace(value) == "VOD"
		case "#EXT-X-KEY":
			a := attrs(l)
			keyURL, iv, locked = "", nil, false
			if a["METHOD"] == "NONE" {
				continue
			}
			if a["METHOD"] != "AES-128" || cmp.Or(a["KEYFORMAT"], "identity") != "identity" {
				locked = true
				continue
			}
			if keyURL = a["URI"]; !strings.HasPrefix(keyURL, "data:") {
				if keyURL = relay.Resolve(base, keyURL); keyURL == "" {
					return nil, errAddress
				}
			}
			if s := a["IV"]; s != "" {
				s = strings.TrimPrefix(strings.ToLower(s), "0x")
				if len(s) > 32 {
					return nil, errPlaylist
				}
				b, err := hex.DecodeString(strings.Repeat("0", 32-len(s)) + s)
				if err != nil {
					return nil, errPlaylist
				}
				iv = (*[16]byte)(b)
			}
		case "#EXT-X-MAP":
			a := attrs(l)
			p := &piece{url: relay.Resolve(base, a["URI"]), head: true}
			if a["URI"] == "" {
				return nil, errPlaylist
			}
			if err := stretch(p, a["BYTERANGE"]); err != nil {
				return nil, err
			}
			if same := p.url + " " + a["BYTERANGE"]; same != last {
				last = same
				if err := add(p); err != nil {
					return nil, err
				}
			}
		default:
			if l[0] == '#' {
				continue
			}
			if seconds < 0 {
				return nil, errPlaylist
			}
			if gap {
				return nil, Unfit("The server has only a part of this episode.")
			}
			p := &piece{url: relay.Resolve(base, l), seconds: seconds, jump: jump}
			if err := stretch(p, rng); err != nil {
				return nil, err
			}
			if err := add(p); err != nil {
				return nil, err
			}
			seq++
			seconds, rng, jump = -1, "", false
		}
	}
	switch {
	case len(out) == 0 || out[len(out)-1].head:
		return nil, errPlaylist
	case !over: // what is there now may not be all of it
		return nil, Unfit("This is still being broadcast, so it can't be downloaded yet.")
	}
	return out, nil
}
