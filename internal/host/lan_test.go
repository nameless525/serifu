package host

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestKeepAwake(t *testing.T) {
	var holding func() bool // whether something of ours is running for it
	switch OS {
	case "darwin":
		holding = func() bool {
			return exec.Command("pgrep", "-P", strconv.Itoa(os.Getpid()), "-x", "caffeinate").Run() == nil
		}
	case "linux":
		dir := t.TempDir()
		mark := filepath.Join(dir, "held")
		script := "#!/bin/sh\necho x >'" + mark + "'\ncat\nrm '" + mark + "'\n"
		if err := os.WriteFile(filepath.Join(dir, "systemd-inhibit"), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
		holding = func() bool { _, err := os.Stat(mark); return err == nil }
	default:
		KeepAwake()() // a thread of ours does it, and nobody else can tell
		return
	}
	is := func(want bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); holding() != want; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("held awake: %v", !want)
			}
		}
	}
	release := KeepAwake()
	is(true)
	release()
	is(false)
}

func TestNamesOfThisComputer(t *testing.T) {
	if n := LocalName(); n != strings.ToLower(n) || strings.ContainsAny(n, ". /") {
		t.Error("not a name for an address")
	}
	if ComputerName() == "" {
		t.Error("it has none")
	}
}
