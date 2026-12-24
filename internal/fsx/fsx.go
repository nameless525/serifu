// Package fsx holds the few file habits everything here shares: atomic writes and safe names.
package fsx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"serifu/internal/host"
)

// WriteAtomic replaces path in one step, so a crash of Serifu never leaves half a file.
func WriteAtomic(path string, data []byte, mode os.FileMode) error {
	return write(path, data, mode, false)
}

// WriteDurable also waits until the data is on the disk, so that losing power does not leave an
// empty file either. That takes milliseconds, so it is for what cannot be fetched again.
func WriteDurable(path string, data []byte, mode os.FileMode) error {
	return write(path, data, mode, true)
}

func write(path string, data []byte, mode os.FileMode, sync bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil && sync {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return host.Replace(f.Name(), path)
}

func ReadJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// reserved are names that Windows takes for devices, whatever comes after a dot.
var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|conin\$|conout\$|(com|lpt)[0-9¹²³]) *(\.|$)`)

var (
	apartRe    = regexp.MustCompile(`\s+[:/\\|*][\s:/\\|*]*|[:/\\|*]+\s[\s:/\\|*]*`)
	togetherRe = regexp.MustCompile(`[:/\\|*]+`)
	spaceRe    = regexp.MustCompile(`\s+`)
)

// Natural writes what no file name may have the way a person would: "Road: What/If?" is "Road - What-If".
func Natural(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '<':
			return '('
		case r == '>':
			return ')'
		case r == '"':
			return '\''
		case unicode.IsSpace(r):
			return ' '
		case r == '?' || unicode.IsControl(r) || r == utf8.RuneError:
			return -1
		}
		return r
	}, s)
	s = strings.Trim(s, ` :/\|*`)
	return spaceRe.ReplaceAllString(togetherRe.ReplaceAllString(apartRe.ReplaceAllString(s, " - "), "-"), " ")
}

// SafeName makes a title usable as a file name on any system.
func SafeName(s string) string { return usable(Natural(strings.TrimLeft(s, ` .:/\|*`))) }

// OldName is what SafeName said until 1.1, for the folders that are there already.
func OldName(s string) string {
	return usable(strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || unicode.IsControl(r) || r == utf8.RuneError {
			return '_'
		}
		return r
	}, s))
}

func usable(s string) string {
	if s = strings.Trim(cut(strings.Trim(s, " ."), 120), " ."); s == "" {
		return "untitled"
	}
	if reserved.MatchString(s) {
		return "_" + s
	}
	return s
}

// cut leaves whole letters of s, at most n bytes.
func cut(s string, n int) string {
	for len(s) > n {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return s
}

// Shorten makes the name of a file fit into n bytes. What tells episodes apart is at its end, so it
// loses the end of the title.
func Shorten(name string, n int) string {
	if len(name) <= n {
		return name
	}
	at := strings.LastIndex(name, " Episode ")
	if at < 0 || len(name)-at > n/2 {
		at = len(name) - len(filepath.Ext(name))
	}
	return strings.TrimRight(cut(name[:at], max(n-len(name)+at, 1)), " .") + name[at:]
}
