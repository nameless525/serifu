// Package hosttest lets tests write programs as shell scripts on every system.
package hosttest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"serifu/internal/host"
)

const text = ".script"

// Main comes first in every TestMain. Windows runs no scripts, so there a test's program is a copy of the
// test itself, with the script beside it. SERIFU_BUSYBOX has to say where the shell is.
func Main() {
	self, err := os.Executable()
	script := strings.TrimSuffix(self, host.Exe) + text
	if _, serr := os.Stat(script); host.Symlinks || err != nil || serr != nil {
		return
	}
	shell := host.Shell()
	code, _ := host.Become(shell[0], append(append(shell, script), os.Args[1:]...), os.Environ())
	os.Exit(code)
}

// NeedsShell skips a test where there is none.
func NeedsShell(t testing.TB) {
	t.Helper()
	if len(host.Shell()) == 0 {
		t.Skip("set SERIFU_BUSYBOX to the busybox that comes with Serifu")
	}
}

// Program makes one that runs a script, and returns its path.
func Program(t testing.TB, path, script string) string {
	t.Helper()
	NeedsShell(t)
	err := os.MkdirAll(filepath.Dir(path), 0o755)
	if host.Symlinks {
		if err == nil {
			err = os.WriteFile(path, []byte(script), 0o755)
		}
	} else {
		var self string
		if self, err = os.Executable(); err == nil {
			if err = os.WriteFile(path+text, []byte(script), 0o600); err == nil {
				_ = os.Remove(path + host.Exe)
				err = host.Links(self, filepath.Dir(path), []string{filepath.Base(path)})
			}
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	return path + host.Exe
}

// Path is a PATH with these folders in front of the usual ones.
func Path(dirs ...string) string {
	return strings.Join(append(dirs, os.Getenv("PATH")), string(filepath.ListSeparator))
}

// Link makes from a symbolic link to a file or a folder. Where only some may do that, the test ends here.
func Link(t testing.TB, to, from string) {
	t.Helper()
	if err := os.Symlink(filepath.FromSlash(to), filepath.FromSlash(from)); err != nil {
		if host.Symlinks {
			t.Fatal(err)
		}
		t.Skip(err)
	}
}

// Junction makes from another way into the folder to, by the means that everybody has on Windows.
func Junction(t testing.TB, to, from string) {
	t.Helper()
	if err := junction(to, from); err != nil {
		t.Fatal(err)
	}
}

// Keep makes sure that a file can't be deleted before the test is over.
func Keep(t testing.TB, file string) { t.Helper(); keep(t, file) }

// Hide makes a folder unreadable for the rest of the test.
func Hide(t testing.TB, dir string) { t.Helper(); hide(t, dir) }

// JSON is a string as JSON has it, with its quotes. The paths of Windows are full of backslashes.
func JSON(s string) string {
	data, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(data)
}
