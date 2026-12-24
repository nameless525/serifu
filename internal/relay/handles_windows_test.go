package relay

import (
	"syscall"
	"testing"
)

// descriptors is how many files and connections this program has open. Windows only counts all handles, and
// some of those belong to Go's threads, which come when they like and stay. So this asks each what it is.
func descriptors(t *testing.T) (n int) {
	t.Helper()
	const highest, step = 1 << 16, 4
	for h := syscall.Handle(step); h < highest; h += step {
		if kind, err := syscall.GetFileType(h); err == nil && kind != syscall.FILE_TYPE_UNKNOWN {
			n++
		}
	}
	return n
}
