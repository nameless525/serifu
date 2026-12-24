package anicli

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"serifu/internal/model"
)

var (
	ansiRe = regexp.MustCompile(`\x1b(?:\[[0-9;?]*[A-Za-z]|[78=>]|[()][A-Za-z0-9])`)
	redRe  = regexp.MustCompile(`\x1b\[1;31m([^\x1b\n]*)`)
	urlRe  = regexp.MustCompile(`https?://\S+`)
	needRe = regexp.MustCompile(`Program (\S+) not found|(ffmpeg) not found`)
)

const maxLinks = 200 // many times what any title has, and every server is probed at once

func plain(s string) string { return strings.ReplaceAll(ansiRe.ReplaceAllString(s, ""), "\r", "") }

// parseLinks reads the block between "All links:" and "Selected link:". Each line is
// "quality server >url|referer|origin|hls|audio|subtitles".
func parseLinks(out string) []model.Link {
	_, block, ok := strings.Cut(plain(out), "All links:\n")
	if !ok {
		return nil
	}
	block, _, _ = strings.Cut(block, "\nSelected link:")
	var links []model.Link
	for line := range strings.Lines(block) {
		line = strings.TrimSpace(line)
		i := strings.Index(line, " >http")
		if i < 0 {
			continue
		}
		quality, server, _ := strings.Cut(line[:i], " ")
		f := append(strings.Split(line[i+2:], "|"), "", "", "", "", "")
		l := model.Link{Height: height(quality), Server: strings.TrimSpace(server), URL: f[0], Referer: web(f[1]), Origin: web(f[2]), HLS: f[3] == "1", Audio: web(f[4]), Sub: web(f[5])}
		if web(l.URL) == "" {
			continue
		}
		if l.Server == "" {
			l.Server = "Unnamed"
		}
		if links = append(links, l); len(links) == maxLinks {
			break
		}
	}
	return links
}

// web returns s if it is an http address and "" otherwise, so that nothing else can reach a
// player's command line or the relay.
func web(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || strings.ContainsFunc(s, unicode.IsControl) {
		return ""
	}
	return strings.TrimSpace(s)
}

func height(q string) int {
	end := strings.IndexFunc(q, func(r rune) bool { return r < '0' || r > '9' })
	if end < 0 {
		end = len(q)
	}
	n, _ := strconv.Atoi(q[:end])
	return n
}

// explain turns ani-cli's last complaint into an error for the person watching.
func explain(stderr string) *model.Error {
	last := ""
	if m := redRe.FindAllStringSubmatch(stderr, -1); len(m) > 0 {
		last = strings.TrimSpace(m[len(m)-1][1])
	} else if l := strings.Fields(plain(stderr)); len(l) > 0 {
		rows := strings.Split(strings.TrimSpace(plain(stderr)), "\n")
		last = strings.TrimSpace(rows[len(rows)-1])
	}
	for _, r := range []struct {
		say string
		err *model.Error
	}{
		{"No results found!", ErrNoMatch},
		{"Invalid anime selection", ErrNoMatch},
		{"No exact match found", ErrNoMatch},
		{"No sources found for", ErrNoSources},
		{"but no valid sources", ErrNoSources},
		{"Episode not released", ErrNotOut},
		{"Episodes not released yet!", ErrNotOut},
		{"Invalid episode", ErrNotOut},
		{"Blocked by cloudflare", ErrBlocked},
		{"HTTP 403", ErrBlocked},
		{"Connection error", ErrOffline},
	} {
		if strings.Contains(last, r.say) {
			return r.err
		}
	}
	if m := needRe.FindStringSubmatch(last); m != nil {
		return model.Err("no_ani_cli", "ani-cli needs "+m[1]+m[2]+", and it isn't installed.", "Install it, then check again in Settings.")
	}
	last = strings.TrimSpace(urlRe.ReplaceAllString(last, "its source"))
	if strings.Contains(last, "Request failed") {
		return model.Err("offline", "ani-cli's source gave an error.", last)
	}
	return model.Err("unknown", "ani-cli stopped without an answer.", last)
}
