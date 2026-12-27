//go:build !inside && !windows && !ownshell

package anicli

import "context"

// The other half of within.go, for systems that start programs quickly.

func within(string) bool { return false }

func (a runArgs) here(context.Context, start) (bool, error) {
	panic("this build has no shell of its own")
}
