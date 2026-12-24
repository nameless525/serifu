//go:build !windows && !linux

package main

import (
	"fmt"
	"os"

	"serifu/internal/serve"
)

func main() {
	serve.Bridge()
	fmt.Fprintln(os.Stderr, "This is Serifu's window for Windows and Linux. On a Mac, open Serifu.app. Elsewhere, use the serifu command.")
	os.Exit(2)
}
