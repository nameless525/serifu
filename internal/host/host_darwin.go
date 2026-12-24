package host

import (
	"context"
	"os/exec"
)

var usualDirs = []string{"/opt/homebrew/bin", "/usr/local/bin"}

func open(target string) error { return exec.Command("open", target).Run() }

func reveal(file string) error { return exec.Command("open", "-R", file).Run() }

// Chooser is nil: the app asks for folders itself.
func Chooser() func(ctx context.Context, dir string) (string, error) { return nil }

func toldDir(userDir, string) string { return "" }
