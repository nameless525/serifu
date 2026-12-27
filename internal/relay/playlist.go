package relay

import (
	"bytes"
	"cmp"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"serifu/internal/model"
)

var (
	// Players accept an address without quotes and with space around the sign, so this does too.
	uriRe  = regexp.MustCompile(`URI[\s\p{Z}\x{feff}]*=[\s\p{Z}\x{feff}]*("[^"]*"|[^,]*)`)
	infRe  = regexp.MustCompile(`^#EXTINF:\s*([0-9.]+)`)
	sizeRe = regexp.MustCompile(`RESOLUTION=\d+x(\d+)`)
)

// IsPlaylist goes by the first bytes of a file.
func IsPlaylist(b []byte) bool {
	return bytes.HasPrefix(bytes.TrimLeft(bytes.TrimPrefix(b, []byte("\ufeff")), " \t\r\n"), []byte("#EXTM3U"))
}

func isMaster(b []byte) bool { return bytes.Contains(b, []byte("#EXT-X-STREAM-INF")) }

// lineEnds are what JavaScript counts as the end of a line, and so what hls.js does.
var lineEnds = strings.NewReplacer("\r", "\n", "\u2028", "\n", "\u2029", "\n")

// rewrite replaces every URI in a playlist with what link returns for its absolute form.
func rewrite(body []byte, base *url.URL, link func(abs string) string) []byte {
	var out bytes.Buffer
	out.Grow(len(body))
	asked := 0
	abs := func(ref string) string {
		if asked++; asked > maxTargets {
			return "data:,"
		}
		if ref = Resolve(base, ref); ref == "" {
			return "data:," // nothing playable, and nothing that could leave this computer
		}
		return link(ref)
	}
	for line := range strings.Lines(lineEnds.Replace(strings.TrimPrefix(string(body), "\ufeff"))) {
		line = strings.TrimRight(line, "\n")
		switch t := strings.TrimSpace(line); {
		case t == "":
			continue
		case !strings.HasPrefix(t, "#"):
			line = abs(t)
		case !strings.HasPrefix(t, "#EXT") || strings.HasPrefix(t, "#EXT-X-DATERANGE") || strings.HasPrefix(t, "#EXT-X-CONTENT-STEERING"):
			continue // comments, ad markers, and what may name other hosts later
		case strings.HasPrefix(t, "#EXTINF"):
			line = "#EXTINF:0," // only the length: hls.js reads an address after it as the segment's
			if m := infRe.FindStringSubmatch(t); m != nil {
				line = "#EXTINF:" + m[1] + ","
			}
		case strings.Contains(t, "URI"):
			line = uriRe.ReplaceAllStringFunc(t, func(m string) string {
				ref := strings.Trim(uriRe.FindStringSubmatch(m)[1], `" `)
				if !strings.HasPrefix(ref, "data:") {
					ref = abs(ref)
				}
				return `URI="` + ref + `"`
			})
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.Bytes()
}

// inspect finds the first piece in a playlist, and how long all of them are.
func inspect(body []byte, base *url.URL) (first string, dur float64) {
	for line := range strings.Lines(string(body)) {
		line = strings.TrimSpace(line)
		if m := infRe.FindStringSubmatch(line); m != nil {
			if d, err := strconv.ParseFloat(m[1], 64); err == nil && d < 1e5 { // hundreds of digits would make infinity
				dur += d
			}
		} else if first == "" && line != "" && line[0] != '#' {
			first = Resolve(base, line)
		}
	}
	return
}

// Resolve makes an address absolute. It returns "" for anything but the web.
func Resolve(base *url.URL, ref string) string {
	u, err := base.Parse(strings.TrimSpace(ref))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return u.String()
}

var codecsRe = regexp.MustCompile(`[:,]CODECS="([^"]+)"`)
var pictureRe = regexp.MustCompile(`avc|hvc|hev|vp0?[89]|av01|dvh|vvc|mp4v`)

// Picture says whether one of these codecs is for a picture.
func Picture(codecs string) bool { return pictureRe.MatchString(codecs) }

// unfold turns a link to a master playlist into a link to each quality in it, with the sound that
// goes along: the default one, else the first. Variants that are only sound don't count: we can't tell the
// player what they are, and it would take one for a good picture.
func unfold(body []byte, base *url.URL, l model.Link) []model.Link {
	var out []model.Link
	audio, seen, chosen, height, next := "", false, false, 0, false
	sound := false
	for line := range strings.Lines(lineEnds.Replace(string(body))) {
		switch line = strings.TrimSpace(line); {
		case strings.HasPrefix(line, "#EXT-X-MEDIA:") && strings.Contains(line, "TYPE=AUDIO"):
			def := strings.Contains(line, "DEFAULT=YES")
			if seen && (chosen || !def) {
				continue
			}
			seen, chosen, audio = true, def, "" // without an address of its own it is in with the picture
			if m := uriRe.FindStringSubmatch(line); m != nil {
				audio = Resolve(base, strings.Trim(m[1], `" `))
			}
		case strings.HasPrefix(line, "#EXT-X-STREAM-INF:"):
			next, height = true, 0
			if m := sizeRe.FindStringSubmatch(line); m != nil {
				height, _ = strconv.Atoi(m[1])
			}
			c := codecsRe.FindStringSubmatch(line)
			sound = height == 0 && c != nil && !Picture(c[1])
		case next && line != "" && line[0] != '#':
			next = false
			if u := Resolve(base, line); u != "" && !sound && len(out) < maxVariants {
				v := l
				v.URL, v.Height = u, cmp.Or(height, l.Height)
				out = append(out, v)
			}
		}
	}
	for i := range out {
		out[i].Audio = cmp.Or(audio, l.Audio)
	}
	return out
}

// master writes the playlist the page loads first: every quality of one server, with its separate
// audio track when it has one.
func master(links []model.Link, link func(url string) string) []byte {
	var out bytes.Buffer
	out.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n")
	groups := map[string]string{}
	for _, l := range links {
		if l.Audio != "" && groups[l.Audio] == "" {
			g := "a" + strconv.Itoa(len(groups))
			groups[l.Audio] = g
			fmt.Fprintf(&out, "#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=%q,NAME=\"Audio\",DEFAULT=YES,AUTOSELECT=YES,URI=%q\n", g, link(l.Audio))
		}
	}
	for _, l := range links {
		fmt.Fprintf(&out, "#EXT-X-STREAM-INF:BANDWIDTH=%d", bandwidth(l.Height))
		if l.Height > 0 {
			fmt.Fprintf(&out, ",RESOLUTION=%dx%d", (l.Height*16/9+1)&^1, l.Height)
		}
		if g := groups[l.Audio]; g != "" {
			fmt.Fprintf(&out, ",AUDIO=%q", g)
		}
		out.WriteString("\n" + link(l.URL) + "\n")
	}
	return out.Bytes()
}

// bandwidth is a typical rate for a height. The real one is not known, and only the order and
// rough size matter for choosing a quality.
func bandwidth(height int) int {
	switch {
	case height >= 2160:
		return 14_000_000
	case height >= 1440:
		return 9_000_000
	case height >= 1080:
		return 5_000_000
	case height >= 720:
		return 2_800_000
	case height >= 480:
		return 1_400_000
	case height > 0:
		return 800_000
	}
	return 3_000_000
}
