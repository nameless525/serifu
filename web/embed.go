//go:build !apart

// Package web holds the built front end.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Files is web/dist. It may hold only .keep, so that the binary builds before the page ever has.
func Files() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // the directory is embedded, so this cannot happen
	}
	return sub
}
