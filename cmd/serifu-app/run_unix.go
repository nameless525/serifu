//go:build !windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"serifu/internal/host"
	"serifu/internal/serve"
)

func tracing() bool { return os.Getenv("SERIFU_TRACE") != "" }

// run is the whole of Serifu on Linux: the server, and a window for its page.
func run(find func(setup) []browser, w patience) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	// Whoever reads what we write may be gone before the library is saved.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	s, err := readSetup()
	if err != nil {
		return err
	}
	s.server.Window = true
	k := &keeper{ctx: ctx, start: func() (face, error) { return serve.Start(ctx, s.server) }}
	if err = k.begin(); err != nil {
		var older *serve.Older
		switch {
		case ctx.Err() != nil:
			return nil // told to stop while it waited
		case errors.As(err, &older):
			return fmt.Errorf("Serifu is still running somewhere else. That is version %s, and this is %s. Close the other one, then try again.", older.Version, version)
		}
		return fmt.Errorf("Serifu couldn’t start: %w", err)
	}
	trace("server ready", "url", k.now().URL(), "joined", k.now().Joined())
	shown := false
	for _, b := range find(s) {
		if shown = b.window(ctx, k.now, w); shown {
			break
		}
	}
	if !shown && ctx.Err() == nil {
		if tab(ctx, k.now, w, host.Open) != nil {
			err = errors.New("Serifu shows its page in a browser, and none was found. Install Chrome, Chromium or Firefox, then try again.")
		}
	}
	stop()
	return errors.Join(err, k.end())
}

// keeper starts the server again when it is gone: ours after a fault, or another copy's after its end,
// because then the library is ours.
type keeper struct {
	ctx   context.Context
	start func() (face, error)

	mu   sync.Mutex
	face face
	done chan struct{}
	err  error
}

func (k *keeper) now() face {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.face
}

func (k *keeper) begin() error {
	f, err := k.start()
	if err != nil {
		return err
	}
	k.face, k.done = f, make(chan struct{})
	go k.watch()
	return nil
}

func (k *keeper) watch() {
	defer close(k.done)
	for falls := 0; ; falls++ {
		began := time.Now()
		k.err = k.now().Wait()
		if k.ctx.Err() != nil {
			return
		}
		if time.Since(began) > time.Minute {
			falls = 0
		}
		report("the server", k.err)
		if falls >= 3 {
			return
		}
		f, err := k.start()
		if err != nil {
			k.err = err
			return
		}
		trace("server ready again", "url", f.URL(), "joined", f.Joined())
		k.mu.Lock()
		k.face = f
		k.mu.Unlock()
	}
}

// end waits until all is saved.
func (k *keeper) end() error {
	select {
	case <-k.done:
		return k.err
	case <-time.After(8 * time.Second):
		return errors.New("the server did not stop in time")
	}
}

// say shows a message, with the first of these programs that is there.
func say(words string) {
	fmt.Fprintln(os.Stderr, words)
	for _, c := range [][]string{{"zenity", "--error", "--title=Serifu", "--no-markup", "--text=" + words}, {"kdialog", "--title", "Serifu", "--error", words},
		{"notify-send", "Serifu", words}, {"xmessage", "-center", words}} {
		if path := host.Find(c[0], host.SearchDirs()); path != "" {
			cmd := exec.Command(path, c[1:]...)
			host.Quiet(cmd)
			if cmd.Run() == nil {
				return
			}
		}
	}
}
