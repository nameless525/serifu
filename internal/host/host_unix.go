//go:build unix

package host

import (
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// Exe is how the names of programs end.
const Exe = ""

// MaxPath is how long a path may be for programs that know no better, 0 when that is no concern.
const MaxPath = 0

// Symlinks says whether anyone may make them.
const Symlinks = true

// Quiet starts cmd without a window of its own.
func Quiet(cmd *exec.Cmd) {}

// Group is Quiet, and stopping cmd stops all that it started. Start it with host.Start.
func Group(cmd *exec.Cmd) {
	attr(cmd).Setpgid = true
	cmd.Cancel = func() error { return killGroup(cmd) }
}

// Start starts what Group has prepared.
func Start(cmd *exec.Cmd) error { return cmd.Start() }

// EndGroup stops what is left of a group after Wait, and has to be called.
func EndGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = killGroup(cmd)
	}
}

func killGroup(cmd *exec.Cmd) error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }

// Detach lets cmd outlive Serifu.
func Detach(cmd *exec.Cmd) { attr(cmd).Setsid = true }

func attr(cmd *exec.Cmd) *syscall.SysProcAttr {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	return cmd.SysProcAttr
}

// Become turns this process into another program, or where that can't be done runs it and says how it
// ended.
func Become(program string, argv, env []string) (code int, err error) {
	return 126, syscall.Exec(program, argv, env)
}

// Exit is what a shell would make of the end of a program.
func Exit(e *exec.ExitError) int {
	if ws, ok := e.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return e.ExitCode()
}

// Alive says whether a process is still there.
func Alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// Running says whether a program with this name is running.
func Running(program string) bool { return exec.Command("pgrep", "-x", program).Run() == nil }

// Socket is where a program that is given a private directory of its own should listen.
func Socket(dir string) string { return filepath.Join(dir, "s") }

// Dial connects to a Socket.
func Dial(socket string) (io.ReadWriteCloser, error) { return net.Dial("unix", socket) }

// Free is the room that is left on the disk with dir, in bytes.
func Free(dir string) (int64, error) {
	var v syscall.Statfs_t
	if err := syscall.Statfs(dir, &v); err != nil {
		return 0, err
	}
	return int64(v.Bavail) * int64(v.Bsize), nil
}

// Lock takes a file for this process without waiting. got is false when another has it. It lets go
// when f closes. An error means that this disk has no locks.
func Lock(f *os.File) (got bool, err error) {
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == syscall.EWOULDBLOCK {
		return false, nil
	}
	return err == nil, err
}

// Replace moves a file to the place of another.
func Replace(from, to string) error { return os.Rename(from, to) }

// IsProgram says whether a file can be run.
func IsProgram(path string) bool {
	i, err := os.Stat(path)
	return err == nil && i.Mode().IsRegular() && i.Mode()&0o111 != 0
}

// Links makes a program answer under other names in dir.
func Links(program, dir string, names []string) error {
	for _, n := range names {
		if err := os.Symlink(program, filepath.Join(dir, n)); err != nil {
			return err
		}
	}
	return nil
}

// Shell is how to start one: the script and its arguments follow.
func Shell() []string { return []string{"/bin/sh"} }

// Std makes sure that os.Stdin, os.Stdout and os.Stderr are the ones we were given.
func Std() {}
