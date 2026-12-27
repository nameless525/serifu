package host

import (
	"context"
	"os"
	"os/exec"
	"strconv"
)

var usualDirs = []string{"/opt/homebrew/bin", "/usr/local/bin"}

func open(target string) error { return exec.Command("open", target).Run() }

func reveal(file string) error { return exec.Command("open", "-R", file).Run() }

// Chooser is nil: the app asks for folders itself.
func Chooser() func(ctx context.Context, dir string) (string, error) { return nil }

func toldDir(userDir, string) string { return "" }

func localName() string    { return asked("/usr/sbin/scutil", "--get", "LocalHostName") }
func friendlyName() string { return asked("/usr/sbin/scutil", "--get", "ComputerName") }

// KeepAwake keeps the computer from going to sleep by itself until release is called. The screen may go
// dark. It ends with us too, however that happens.
func KeepAwake() (release func()) {
	cmd := exec.Command("/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()))
	if OnPhone() || cmd.Start() != nil {
		return func() {}
	}
	return func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }
}
