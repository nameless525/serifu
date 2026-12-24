package relay

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"syscall"
	"time"
)

var errPrivate = errors.New("refused: not a public address")

// special are ranges netip calls global that are not: shared NAT, and IPv6 that carries an IPv4
// address (compatible, local NAT64, Teredo, 6to4) or is an old kind of private address.
var special = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("::/96"), netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("fec0::/10"),
}

var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// public is checked on the address actually dialled, after DNS, so neither a hostname nor a
// redirect can point the relay at this computer or the network around it.
func public(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if b := a.As16(); nat64.Contains(a) {
		a = netip.AddrFrom4([4]byte(b[12:])) // NAT64 carries an IPv4 address inside
	}
	return a.IsGlobalUnicast() && !a.IsPrivate() && !a.IsLoopback() && !a.IsLinkLocalUnicast() &&
		!(a.Is4() && a.As4()[0] == 0) && !slices.ContainsFunc(special, func(p netip.Prefix) bool { return p.Contains(a) })
}

func checkAddr(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !public(ap.Addr()) {
		return errPrivate
	}
	return nil
}

func newTransport(allowPrivate bool) *http.Transport {
	d := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	if !allowPrivate {
		d.Control = checkAddr
	}
	return &http.Transport{
		DialContext:           d.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   12,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		ReadBufferSize:        32 << 10,
		// A page of headers is plenty. The default lets a server send 10 MB of them.
		MaxResponseHeaderBytes: 256 << 10,
	}
}
