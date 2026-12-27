//go:build unix && !darwin

package host

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The last is not for Macs, where each look into /home wakes the automounter, for 10 ms.
var usualDirs = []string{"/usr/local/bin", "/usr/bin", "/bin", "/home/linuxbrew/.linuxbrew/bin"}

func open(target string) error { return away(exec.Command("xdg-open", target)) }

// reveal asks the file manager over the desktop bus. Where nobody listens, the folder has to do.
func reveal(file string) error {
	cmd := exec.Command("dbus-send", "--session", "--print-reply", "--reply-timeout=2000", "--dest=org.freedesktop.FileManager1",
		"/org/freedesktop/FileManager1", "org.freedesktop.FileManager1.ShowItems", "array:string:"+fileURI(file), "string:")
	if cmd.Start() == nil {
		stop := time.AfterFunc(3*time.Second, func() { cmd.Process.Kill() })
		defer stop.Stop()
		if cmd.Wait() == nil {
			return nil
		}
	}
	return open(filepath.Dir(file))
}

// Chooser asks for a folder with what the desktop has for that, and gives "" when nobody chose one. It is
// nil where there is nothing.
func Chooser() func(ctx context.Context, dir string) (string, error) {
	program := Find("zenity", SearchDirs())
	args := func(dir string) []string {
		return []string{"--file-selection", "--directory", "--title=Where new downloads go", "--filename=" + dir + "/"}
	}
	if kde := Find("kdialog", SearchDirs()); kde != "" && (program == "" || strings.Contains(os.Getenv("XDG_CURRENT_DESKTOP"), "KDE")) {
		program, args = kde, func(dir string) []string { return []string{"--getexistingdirectory", dir} }
	}
	if program == "" {
		return nil
	}
	return func(ctx context.Context, dir string) (string, error) {
		if !filepath.IsAbs(dir) {
			dir, _ = Home()
		}
		out, err := exec.CommandContext(ctx, program, args(filepath.Clean(dir))...).Output()
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 { // closed without an answer
			return "", nil
		}
		return strings.TrimRight(string(out), "\n"), err
	}
}

// toldDir reads what the desktop calls the folder, which is in the person's own language.
func toldDir(d userDir, home string) string {
	config, err := of("config")
	if err != nil {
		return ""
	}
	list, _ := os.ReadFile(filepath.Join(config, "user-dirs.dirs"))
	return xdgDir(string(list), d.xdg, home)
}

func localName() string    { return "" }
func friendlyName() string { return "" }

// KeepAwake keeps the computer from going to sleep by itself until release is called. What holds it awake
// is a program that reads from us, so it ends with us too, however that happens.
func KeepAwake() (release func()) {
	program := Find("systemd-inhibit", SearchDirs())
	if OnPhone() || program == "" {
		return func() {}
	}
	cmd := exec.Command(program, "--what=idle:sleep", "--who=Serifu", "--why=A phone is watching", "--mode=block", "cat")
	in, err := cmd.StdinPipe()
	if err != nil || cmd.Start() != nil {
		return func() {}
	}
	ended := make(chan struct{})
	go func() { defer close(ended); _ = cmd.Wait() }()
	return func() {
		in.Close()
		select {
		case <-ended:
		case <-time.After(time.Second):
			_ = cmd.Process.Kill()
		}
	}
}
