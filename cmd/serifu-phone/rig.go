//go:build inside && rig

package main

import "os"

// A build for tests takes the made-up source of packaging/test, see internal/relay/rig.go. A variable set
// by the app would come too late for Go to see it.
func init() { os.Setenv("SERIFU_RIG", "1") }
