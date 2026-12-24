package hosttest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func junction(to, from string) error {
	out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.FromSlash(from), filepath.FromSlash(to)).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}

// keep has the file open the way a player has.
func keep(t testing.TB, file string) {
	p, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.CloseHandle(h) })
}

func hide(t testing.TB, dir string) {
	const everyone = "*S-1-1-0"
	if out, err := exec.Command("icacls", dir, "/deny", everyone+":(RD)").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Cleanup(func() { exec.Command("icacls", dir, "/remove:d", everyone).Run() })
	if _, err := os.ReadDir(dir); err == nil {
		t.Fatal("the folder can still be read")
	}
}
