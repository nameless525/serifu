package anicli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"serifu/internal/host"
)

const (
	bridgeName = "serifu-menu"
	wantFile   = "want.json"
	animeFile  = "anime.txt"
	pickFile   = "pick.txt"
	epsFile    = "episodes.txt"
)

// Without a terminal, ani-cli prefers dmenu and then rofi over the menu it was told to use, so
// the bridge answers to those names too.
var bridgeNames = []string{bridgeName, "dmenu", "rofi"}

// Bridge does what ani-cli asked for under the name this process was started by.
func Bridge(dir string, args []string, in io.Reader, out io.Writer) int {
	switch name := host.Name(os.Args[0]); {
	case slices.Contains(bridgeNames, name) || !IsBridge():
		return menu(dir, args, in, out)
	case name == fetchName:
		return fetch(dir, args, out, os.Stderr)
	case slices.Contains(filmNames, name):
		return film(dir, name, args, out, os.Stderr)
	default:
		return curl(dir, name, args, out, os.Stderr)
	}
}

// menu answers one ani-cli menu: choices on in, the pick on out. What it saw is left in the run
// directory for the driver.
func menu(dir string, args []string, in io.Reader, out io.Writer) int {
	data, err := io.ReadAll(io.LimitReader(in, 4<<20))
	if err != nil {
		return 1
	}
	var lines []string
	for l := range strings.Lines(string(data)) {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	var w want
	raw, err := os.ReadFile(filepath.Join(dir, wantFile))
	if err != nil || json.Unmarshal(raw, &w) != nil {
		return 1
	}
	keep := func(name, content string) { _ = os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600) }

	prompt := strings.Join(args, " ")
	pick := "quit"
	switch {
	case strings.Contains(prompt, "Select anime"):
		keep(animeFile, strings.Join(lines, "\n"))
		line, score := choose(lines, w)
		if score < plausible {
			return 1
		}
		keep(pickFile, line)
		pick = line
	case strings.Contains(prompt, "Select episode"):
		keep(epsFile, strings.Join(lines, "\n"))
		if !slices.Contains(lines, w.Ep) {
			return 1
		}
		pick = w.Ep
	}
	io.WriteString(out, pick+"\n")
	return 0
}
