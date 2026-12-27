//go:build inside

package anicli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"serifu/internal/shell"
)

func init() {
	startable = func() string { return os.Getenv("PATH") }
	extra = map[string]shell.Program{"awk": func(ctx context.Context, c shell.Call) int {
		cmd := exec.CommandContext(ctx, "awk", c.Args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = c.In, c.Out, c.Err
		if cmd.Run() != nil {
			return 1
		}
		return 0
	}}
}

// A new script that needs a program nobody has here must not take the place of one that works.
func TestFits(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	old := write("old", "curl x | sed s/a/b/; mpv y &\nyt-dlp z; dmenu\n")
	for text, want := range map[string]bool{
		"curl x | grep y | sort; mpv z": true, "curl x | openssl enc": false, "x=$(node -e 1)": false, "if [ a": false, "f() { vlc; }; f": false,
	} {
		if got := Fits(old, []byte(text)); got != want {
			t.Errorf("%s: %v", text, got)
		}
	}
	if Fits(filepath.Join(dir, "none"), []byte("curl x")) {
		t.Error("nothing to compare it with")
	}
}
