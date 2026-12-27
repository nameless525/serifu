//go:build !inside

package anicli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"serifu/internal/host"
)

// inside says that this build runs ani-cli within its own process, see inside.go.
const inside = false

// start runs the script as a program. good is whether that found nothing wrong.
func (a runArgs) start(ctx context.Context, s start) (good bool, err error) {
	self, err := os.Executable()
	if err != nil {
		return false, err
	}
	bin, err := stands(self, s.dir, a.shed, s.names)
	if err != nil {
		return false, err
	}
	name, args, err := command(s.script, s.args)
	if err != nil {
		return false, err
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = s.dir
	cmd.Env = append(s.env,
		"PATH="+bin+string(filepath.ListSeparator)+searchPath(),
		"BB_GLOBBING=0", // or busybox would take a "?" in a title for a pattern
		"ANI_CLI_MENU="+filepath.Join(bin, bridgeName+host.Exe),
		runEnv+"="+s.dir,
		binEnv+"="+bin,
	)
	cmd.Env = append(cmd.Env, a.env...)
	host.Group(cmd) // so that stopping it also stops the curl or ffmpeg it is waiting for
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdout, cmd.Stderr = s.out, s.errs
	if err = host.Start(cmd); err == nil {
		err = cmd.Wait()
		host.EndGroup(cmd) // whatever it left running in the background
	}
	var exit *exec.ExitError
	switch {
	case errors.Is(err, exec.ErrWaitDelay): // it ended well, and only a leftover held the pipes open
		return true, nil
	case errors.As(err, &exit):
		return false, nil
	}
	return err == nil, err
}

// Fits says whether a script can be run here. Programs run whatever they are.
func Fits(old string, new []byte) bool { return true }
