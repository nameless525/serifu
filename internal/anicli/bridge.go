package anicli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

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
	name, ctx := host.Name(os.Args[0]), context.Background()
	if !IsBridge() {
		name = bridgeName
	}
	if name == fetchName || slices.Contains(filmNames, name) {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
	}
	return stand(ctx, name, dir, "", args, in, out, os.Stderr)
}

// stand answers under one of the names of a run. dir is the run's directory, and at is where the script is
// now, or "" when that is where this process is too.
func stand(ctx context.Context, name, dir, at string, args []string, in io.Reader, out, errs io.Writer) int {
	switch {
	case slices.Contains(bridgeNames, name):
		return menu(dir, args, in, out)
	case name == fetchName:
		return tool(dir, args).YtDlp(ctx, args, out, errs)
	case slices.Contains(filmNames, name):
		return tool(dir, args).Run(ctx, args, out, errs)
	default:
		return caller{ctx, at}.curl(dir, name, args, out, errs)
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
