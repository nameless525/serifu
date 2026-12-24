//go:build unix && !darwin

package host

import (
	"os/exec"
	"path/filepath"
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
