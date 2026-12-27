package main

import (
	"log/slog"
	"time"
)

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
