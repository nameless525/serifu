package main

import "slices"

// The entries of the browser's context menu that make sense in an app. The rest is for browsers.
var menuKeeps = []string{"undo", "redo", "cut", "copy", "paste", "pasteAndMatchStyle", "selectAll", "emoji", "copyImage", "copyLinkLocation"}

// menuDrops says which entries go, by their names, "-" for a line. A line stays only between entries.
func menuDrops(names []string) []bool {
	drop := make([]bool, len(names))
	line := -1 // the last one that nothing has followed yet
	some := false
	for i, n := range names {
		switch {
		case n == "-":
			drop[i] = !some || line >= 0
			if !drop[i] {
				line = i
			}
		case slices.Contains(menuKeeps, n):
			some, line = true, -1
		default:
			drop[i] = true
		}
	}
	if line >= 0 {
		drop[line] = true
	}
	return drop
}
