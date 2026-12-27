package serve

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
)

const (
	logMost = 512 << 10 // when it is longer than this at the start,
	logKeep = 128 << 10 // this much of its end stays
)

// first keeps the old standard error. Without it Go would close it one day, the next file that is opened would
// get its number, and what C libraries write there would land in that file.
var first = os.Stderr

// OpenLog sends everything that anybody writes to serifu.log, for an app that has no terminal.
// The last words of a crash go there too.
func OpenLog(dir string) {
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
