//go:build unix

package hosttest

import (
	"os"
	"path/filepath"
	"testing"
)

func junction(to, from string) error { return os.Symlink(to, from) }

func keep(t testing.TB, file string) { closed(t, filepath.Dir(file), 0o500) }

func hide(t testing.TB, dir string) { closed(t, dir, 0) }

func closed(t testing.TB, dir string, mode os.FileMode) {
	if os.Getuid() == 0 {
		t.Skip("nothing is closed to root")
	}
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
}
