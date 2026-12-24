//go:build rig && !windows

package main

import "os"

// SERIFU_RIG_PORT opens the browser's debugging port on this computer, for tests.
func init() {
	if port := os.Getenv("SERIFU_RIG_PORT"); port != "" {
		browserArgs = append(browserArgs, "--remote-debugging-address=127.0.0.1", "--remote-debugging-port="+port)
	}
}
