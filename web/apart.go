//go:build apart

// Package web holds the built front end, except in the package for the Mac: internal/data has it there.
package web

import "io/fs"

func Files() fs.FS { return nil }
