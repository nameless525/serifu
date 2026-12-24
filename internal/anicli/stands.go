package anicli

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"serifu/internal/host"
)

// The folders in the library that belong to this package.
const (
	Pages    = "pages"
	StandIns = "stand-ins"
)

const (
	runEnv = "SERIFU_RUN" // the private directory of the run a stand-in belongs to
	binEnv = "SERIFU_BIN" // where the stand-ins are, first on PATH
	binDir = "bin"        // in the run's directory, unless they are kept for every run
	tput   = "tput"
)

// shortcuts are the names that need no program behind them. ani-cli moves the cursor with tput, which
// busybox has not, and gives up on that quietly.
var shortcuts = map[string]string{tput: "#!/bin/sh\nexit 1\n"}

var making sync.Mutex // held while the lasting ones are looked at or made

// stands makes our program answer under these names, in a directory that nothing else is in. Links cost
// nothing, so each run gets its own. Where only copies will do there is one set in shed for all of them.
func stands(self, dir, shed string, names []string) (bin string, err error) {
	bin = filepath.Join(dir, binDir)
	if host.Symlinks || shed == "" {
		return bin, fill(self, bin, names)
	}
	making.Lock()
	defer making.Unlock()
	i, err := os.Stat(self)
	if err != nil {
		return "", err
	}
	slices.Sort(names)
	short := func(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:6]) }
	ours := short(fmt.Sprint(self, i.Size(), i.ModTime().UnixNano())) + "-"
	bin = filepath.Join(shed, ours+short(strings.Join(names, " ")))
	if whole(bin, names) {
		return bin, nil
	}
	_ = os.RemoveAll(bin)
	if old, err := os.ReadDir(shed); err == nil {
		for _, e := range old { // from before an update
			if !strings.HasPrefix(e.Name(), ours) {
				_ = os.RemoveAll(filepath.Join(shed, e.Name()))
			}
		}
	}
	if err := os.MkdirAll(shed, 0o700); err != nil {
		return "", err
	}
	part, err := os.MkdirTemp(shed, ours+"part-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(part)
	made := filepath.Join(part, binDir)
	if err := fill(self, made, names); err != nil {
		return "", err
	}
	if err := host.Replace(made, bin); err != nil && !whole(bin, names) { // else another run was faster
		return "", err
	}
	return bin, nil
}

func fill(self, bin string, names []string) error {
	if err := os.Mkdir(bin, 0o700); err != nil {
		return err
	}
	var links []string
	for _, n := range names {
		if text, ok := shortcuts[n]; !ok {
			links = append(links, n)
		} else if err := os.WriteFile(filepath.Join(bin, n), []byte(text), 0o700); err != nil {
			return err
		}
	}
	return host.Links(self, bin, links)
}

// whole says whether they are all still there. Virus scanners take what they please.
func whole(bin string, names []string) bool {
	return !slices.ContainsFunc(names, func(n string) bool { return !standsAs(bin, n) })
}

func standsAs(bin, name string) bool {
	_, err := os.Lstat(filepath.Join(bin, name+host.Exe))
	if shortcuts[name] != "" {
		_, err = os.Lstat(filepath.Join(bin, name))
	}
	return err == nil
}

// binOf is where the stand-ins of a run are.
func binOf(dir string) string { return cmp.Or(os.Getenv(binEnv), filepath.Join(dir, binDir)) }

// IsBridge says whether this process was started by ani-cli, as its menu or in the place of another
// program: under one of the names that a run has made.
func IsBridge() bool {
	dir := os.Getenv(runEnv)
	return dir != "" && standsAs(binOf(dir), host.Name(os.Args[0]))
}

// command runs the script. Where nobody can run a script by itself, a shell has to be named.
func command(script string, args []string) (name string, all []string, err error) {
	if host.IsProgram(script) {
		return script, args, nil
	}
	shell := host.Shell()
	if len(shell) == 0 {
		return "", nil, errors.New("The shell that came with Serifu is gone. Install Serifu again.")
	}
	return shell[0], append(append(slices.Clone(shell[1:]), script), args...), nil
}
