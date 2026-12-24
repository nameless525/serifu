//go:build unix

package relay

import (
	"os"
	"testing"
)

// descriptors is how many files and connections this program has open.
func descriptors(t *testing.T) int {
	t.Helper()
	d, err := os.Open("/dev/fd")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	names, _ := d.Readdirnames(-1)
	return len(names)
}
