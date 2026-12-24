// Package subs reads subtitle files and works out what is said and when.
package subs

import (
	"cmp"
	"encoding/binary"
	"errors"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"serifu/internal/model"
)

var ErrFormat = errors.New("not a subtitle file")

// Parse reads VTT, SRT or ASS/SSA, told apart by content.
func Parse(data []byte) (model.CueTrack, error) {
	s := strings.ReplaceAll(decode(data), "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	head := strings.TrimSpace(s[:min(len(s), 4096)])
	t := model.CueTrack{}
	switch {
	case strings.HasPrefix(head, "WEBVTT"):
		t.Source = "vtt"
		parseTimed(s, &t)
	case strings.HasPrefix(head, "[Script Info]") || strings.Contains(head, "[V4") || strings.Contains(s, "[Events]"):
		t.Source = "ass"
		parseASS(s, &t)
	case strings.Contains(head, "-->"):
		t.Source = "srt"
		parseTimed(s, &t)
	default:
		return t, ErrFormat
	}
	t.Cues, t.Signs = tidy(t.Cues), tidy(t.Signs)
	return t, nil
}

func decode(b []byte) string {
	if len(b) >= 2 && (b[0] == 0xff && b[1] == 0xfe || b[0] == 0xfe && b[1] == 0xff) {
		var order binary.ByteOrder = binary.LittleEndian
		if b[0] == 0xfe {
			order = binary.BigEndian
		}
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, order.Uint16(b[i:]))
		}
		return string(utf16.Decode(u))
	}
	s := strings.TrimPrefix(string(b), "\ufeff")
	if utf8.ValidString(s) {
		return s
	}
	r := make([]rune, len(b)) // Latin-1 is the likeliest thing an invalid file is
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

// parseTimed handles VTT and SRT, which differ only in the decimal mark and cue settings.
func parseTimed(s string, t *model.CueTrack) {
	lines := strings.Split(s, "\n")
	for i := 0; i < len(lines); i++ {
		from, rest, ok := strings.Cut(lines[i], "-->")
		if !ok {
			continue
		}
		start, ok1 := clock(from)
		f := strings.Fields(rest)
		if len(f) == 0 || !ok1 {
			continue
		}
		end, ok2 := clock(f[0])
		if !ok2 || end <= start {
			continue
		}
		var body []string
		for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
			i++
			body = append(body, lines[i])
		}
		raw := strings.Join(body, "\n")
		c := model.Cue{S: start, E: end, Top: topSetting(f[1:])}
		if an := anRe.FindStringSubmatch(raw); an != nil {
			c.Top = an[1] >= "7"
		}
		c.T, c.I = plain(raw)
		if c.T == "" {
			continue
		}
		if strings.ContainsAny(c.T, "♪♫") || drawRe.MatchString(raw) || moveRe.MatchString(raw) {
			t.Signs = append(t.Signs, c)
		} else {
			t.Cues = append(t.Cues, c)
		}
	}
}

func topSetting(settings []string) bool {
	for _, s := range settings {
		v, ok := strings.CutPrefix(s, "line:")
		if !ok {
			continue
		}
		v, _, _ = strings.Cut(v, ",")
		if p, isPct := strings.CutSuffix(v, "%"); isPct {
			n, err := strconv.ParseFloat(p, 64)
			return err == nil && n < 100.0/3
		}
		n, err := strconv.Atoi(v) // a row number, counted from the top; negative counts from the bottom
		return err == nil && n >= 0 && n <= 5
	}
	return false
}

func clock(s string) (float64, bool) {
	p := strings.Split(strings.Replace(strings.TrimSpace(s), ",", ".", 1), ":")
	if len(p) < 2 || len(p) > 3 {
		return 0, false
	}
	t := 0.0
	for _, x := range p {
		n, err := strconv.ParseFloat(x, 64)
		if err != nil || !(n >= 0 && n <= 1e5) { // written so that NaN fails too
			return 0, false
		}
		t = t*60 + n
	}
	return t, true
}

var (
	anRe    = regexp.MustCompile(`\\an([1-9])`)
	moveRe  = regexp.MustCompile(`\\(pos|move|k[fo]?\d|K\d)`)
	drawRe  = regexp.MustCompile(`\\p[1-9]`)
	spaceRe = regexp.MustCompile(`[ \t\x{a0}]+`)
	wordRe  = regexp.MustCompile(`[A-Z]?[a-z]+|[A-Z]+`)
)

// plain strips markup and reports whether most of the text was italic.
func plain(raw string) (string, bool) {
	raw = strings.NewReplacer(`\N`, "\n", `\n`, " ", `\h`, " ").Replace(raw)
	var b strings.Builder
	italic, drawing := false, false
	slanted, total := 0, 0
	put := func(s string) {
		if drawing {
			return
		}
		n := len(strings.TrimSpace(s))
		total += n
		if italic {
			slanted += n
		}
		b.WriteString(s)
	}
	// Where the next "}" is, and the next ">" or line end. Each is looked for once, or a file full of
	// openings that never close would take hours.
	brace, angle := -1, -1
	next := func(known *int, from int, any string) int {
		if *known < from {
			if *known = len(raw); from < len(raw) {
				if i := strings.IndexAny(raw[from:], any); i >= 0 {
					*known = from + i
				}
			}
		}
		return *known
	}
	for at := 0; at < len(raw); {
		i := strings.IndexAny(raw[at:], "{<")
		if i < 0 {
			put(raw[at:])
			break
		}
		put(raw[at : at+i])
		at += i
		var end int
		if raw[at] == '{' {
			end = next(&brace, at, "}")
		} else {
			end = next(&angle, at, ">\n")
		}
		if end == len(raw) || raw[end] == '\n' { // it never closes, so it is text
			put(raw[at : at+1])
			at++
			continue
		}
		tag := raw[at : end+1]
		at = end + 1
		switch {
		case tag == "<i>" || strings.HasPrefix(tag, "<i.") || strings.Contains(tag, `\i1`):
			italic = true
		case tag == "</i>" || strings.Contains(tag, `\i0`):
			italic = false
		}
		if tag[0] == '{' {
			if drawRe.MatchString(tag) {
				drawing = true
			} else if strings.Contains(tag, `\p0`) {
				drawing = false
			}
		}
	}
	var out []string
	for l := range strings.SplitSeq(html.UnescapeString(b.String()), "\n") {
		if l = strings.TrimSpace(spaceRe.ReplaceAllString(l, " ")); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n"), total > 0 && slanted*2 > total
}

type assStyle struct{ italic, top bool }

func parseASS(s string, t *model.CueTrack) {
	styles := map[string]assStyle{}
	var section string
	var format []string
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			section, format = strings.ToLower(line), nil
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		switch key {
		case "Format":
			format = strings.Split(strings.ToLower(strings.ReplaceAll(val, " ", "")), ",")
		case "Style":
			f := fields(format, val)
			an, _ := strconv.Atoi(f["alignment"])
			top := an >= 7
			if !strings.Contains(section, "v4+") { // SSA numbers its corners differently
				top = an >= 5 && an <= 7
			}
			styles[f["name"]] = assStyle{italic: f["italic"] == "-1" || f["italic"] == "1", top: top}
		case "Dialogue":
			f := fields(format, val)
			start, ok1 := clock(f["start"])
			end, ok2 := clock(f["end"])
			raw := f["text"]
			if !ok1 || !ok2 || end <= start || raw == "" {
				continue
			}
			style := styles[strings.TrimPrefix(f["style"], "*")]
			c := model.Cue{S: start, E: end, Top: style.top}
			if an := anRe.FindStringSubmatch(raw); an != nil {
				c.Top = an[1] >= "7"
			}
			if style.italic && !strings.Contains(raw, `\i0`) {
				raw = `{\i1}` + raw
			}
			c.T, c.I = plain(raw)
			if c.T == "" {
				continue
			}
			if signStyle(f["style"]) || moveRe.MatchString(raw) || drawRe.MatchString(raw) || strings.ContainsAny(c.T, "♪♫") {
				t.Signs = append(t.Signs, c)
			} else {
				t.Cues = append(t.Cues, c)
			}
		}
	}
}

func fields(format []string, val string) map[string]string {
	if len(format) == 0 {
		return nil
	}
	m := make(map[string]string, len(format))
	for i, v := range strings.SplitN(val, ",", len(format)) {
		m[format[i]] = strings.TrimSpace(v)
	}
	return m
}

// signStyle looks at whole words so that "Default-Top" is not an "op" and "Subtitle" is not a "title".
func signStyle(name string) bool {
	for _, w := range wordRe.FindAllString(name, -1) {
		switch strings.ToLower(w) {
		case "sign", "signs", "title", "titles", "op", "ed", "opening", "ending", "song", "songs",
			"karaoke", "kara", "lyrics", "romaji", "kanji", "note", "notes":
			return true
		}
	}
	return false
}

// tidy sorts, and joins the same line shown twice or in back-to-back pieces.
func tidy(cues []model.Cue) []model.Cue {
	slices.SortStableFunc(cues, func(a, b model.Cue) int {
		return cmp.Or(cmp.Compare(a.S, b.S), cmp.Compare(a.E, b.E))
	})
	out := make([]model.Cue, 0, len(cues))
	last := map[string]int{}
	for _, c := range cues {
		if i, ok := last[c.T]; ok && c.S <= out[i].E+0.1 {
			out[i].E = max(out[i].E, c.E)
			continue
		}
		last[c.T] = len(out)
		out = append(out, c)
	}
	return out
}
