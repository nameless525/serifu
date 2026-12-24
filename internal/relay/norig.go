//go:build !rig

package relay

import "net/netip"

func rigged(netip.Addr) bool { return false }
