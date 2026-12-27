//go:build unix

package serve

import (
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"syscall"
	"testing"
	"time"
)

// What Go had as standard error must stay open for the C libraries in the process.
func TestTheLogLeavesStandardErrorOpen(t *testing.T) {
	was, plain, flags := slog.Default(), log.Writer(), log.Flags()
	stderr := os.Stderr
	copied, err := syscall.Dup(2)
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = os.NewFile(uintptr(copied), "stderr")
	first = os.Stderr
	t.Cleanup(func() {
		first, os.Stderr = stderr, stderr
		slog.SetDefault(was)
		log.SetOutput(plain)
		log.SetFlags(flags)
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
	})
	dir := t.TempDir()
	OpenLog(dir)
	slog.Info("hello")
	for range 5 {
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := syscall.Write(copied, nil); err != nil {
		t.Error("it was closed:", err)
	}
	if text, _ := os.ReadFile(filepath.Join(dir, "serifu.log")); len(text) == 0 {
		t.Error("nothing in the log")
	}
}
