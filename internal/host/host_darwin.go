package host

import "os/exec"

var usualDirs = []string{"/opt/homebrew/bin", "/usr/local/bin"}

func open(target string) error { return exec.Command("open", target).Run() }

func reveal(file string) error { return exec.Command("open", "-R", file).Run() }
