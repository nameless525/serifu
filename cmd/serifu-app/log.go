package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"
)

const (
	logMost = 512 << 10 // when it is longer than this at the start,
	logKeep = 128 << 10 // this much of its end stays
)

// openLog sends everything that anybody writes to serifu.log, because a window has no terminal.
// The last words of a crash go there too.
func openLog(dir string) {
	path := filepath.Join(dir, "serifu.log")
	trimLog(path)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	os.Stderr = f
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
	slog.SetDefault(slog.New(slog.NewTextHandler(f, nil)))
}

func trimLog(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || info.Size() <= logMost {
		return
	}
	if _, err = f.Seek(-logKeep, io.SeekEnd); err != nil {
		return
	}
	end, err := io.ReadAll(f)
	f.Close() // Windows does not write to what is open
	if err == nil {
		_ = os.WriteFile(path, end, 0o600)
	}
}

// trace writes down how long after the start something happened.
func trace(what string, more ...any) {
	slog.Info(what, append(more, "ms", time.Since(began).Milliseconds())...)
}

// report writes down what went wrong. Most of what the window asks of the system can fail without harm.
func report(what string, err error) bool {
	if err != nil {
		slog.Warn(what, "err", err)
	}
	return err == nil
}
