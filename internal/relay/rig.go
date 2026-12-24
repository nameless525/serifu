//go:build rig

package relay

import (
	"net/netip"
	"os"
)

// rigged lets a made-up source on this computer through, for the tests of the finished packages. No
// package that is given to anyone is built with this.
func rigged(a netip.Addr) bool {
	return os.Getenv("SERIFU_RIG") != "" && a.Unmap().IsLoopback()
}
