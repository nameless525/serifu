package anicli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	runEnv     = "SERIFU_RUN" // the private directory of the run a bridge belongs to
	binDir     = "bin"        // in it, and first on PATH: everything we answer for
	bridgeName = "serifu-menu"
	wantFile   = "want.json"
	animeFile  = "anime.txt"
	pickFile   = "pick.txt"
	epsFile    = "episodes.txt"
)

// Without a terminal, ani-cli prefers dmenu and then rofi over the menu it was told to use, so
// the bridge answers to those names too.
var bridgeNames = []string{bridgeName, "dmenu", "rofi"}

// IsBridge says whether this process was started by ani-cli, as its menu or as its curl: under one
// of the names in the run's own directory.
func IsBridge() bool {
	dir := os.Getenv(runEnv)
	if dir == "" {
		return false
	}
	_, err := os.Lstat(filepath.Join(dir, binDir, filepath.Base(os.Args[0])))
	return err == nil
}

// Bridge does what ani-cli asked for under the name this process was started by.
func Bridge(dir string, args []string, in io.Reader, out io.Writer) int {
	name := filepath.Base(os.Args[0])
	if name == fetchName && IsBridge() {
		return fetch(dir, args, os.Stderr)
	}
	if !slices.Contains(bridgeNames, name) && IsBridge() {
		return curl(dir, name, args, out, os.Stderr)
	}
	return menu(dir, args, in, out)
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
