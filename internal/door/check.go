package door

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
)

// near are the addresses of a home, of Tailscale, and of this computer.
var near = func() (out []netip.Prefix) {
	for _, s := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", tailnet.String(), "127.0.0.0/8",
		"::1/128", "fc00::/7", "fe80::/10"} { // no connection of ours has the last three, but tailscale serve passes them on
		out = append(out, netip.MustParsePrefix(s))
	}
	return
}()

var tailnet = netip.MustParsePrefix("100.64.0.0/10")

func isNear(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	for _, p := range near {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func addrOf(a net.Addr) netip.AddrPort {
	if t, ok := a.(*net.TCPAddr); ok {
		return netip.AddrPortFrom(t.AddrPort().Addr().Unmap(), uint16(t.Port))
	}
	p, _ := netip.ParseAddrPort(a.String())
	return p
}

// How many connections there may be at once: in all, and from one other device. A browser opens six.
const (
	maxConns = 256
	maxFrom  = 48
)

// private is a listener that only takes connections from near by, and not too many. Anybody else is hung up
// on, without a word that would say what is here.
type private struct {
	net.Listener
	mu   sync.Mutex
	all  int
	from map[netip.Addr]int
}

// conn counts until it is closed. It has all that a TCP connection has, so that files are still sent by the
// system.
type conn struct {
	*net.TCPConn
	once sync.Once
	gone func()
}

func (c *conn) Close() error {
	c.once.Do(c.gone)
	return c.TCPConn.Close()
}

// count takes a connection, or nil when there are too many. All that tailscale serve passes on comes from
// this computer, so that has no limit of its own.
func (l *private) count(c net.Conn, from netip.Addr) net.Conn {
	t, ok := c.(*net.TCPConn)
	if !ok {
		return c
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.all >= maxConns || !from.IsLoopback() && l.from[from] >= maxFrom {
		return nil
	}
	l.all++
	l.from[from]++
	return &conn{TCPConn: t, gone: func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.all--
		if l.from[from]--; l.from[from] == 0 {
			delete(l.from, from)
		}
	}}
}

func (l *private) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		from := addrOf(c.RemoteAddr()).Addr()
		if isNear(from) || from.IsValid() && from == addrOf(c.LocalAddr()).Addr() { // or from here, by our own public address
			if c := l.count(c, from); c != nil {
				return c, nil
			}
		}
		c.Close()
	}
}

// fromHere says whether a request comes from this computer, which is also where tailscale serve passes on
// what came to it.
func fromHere(r *http.Request) bool {
	a, err := netip.ParseAddrPort(r.RemoteAddr)
	return err == nil && a.Addr().Unmap().IsLoopback()
}

// Far says that somebody from the internet comes in through a program on this computer, like Tailscale's
// funnel. They get no answer either.
func Far(r *http.Request) bool {
	if !fromHere(r) {
		return false
	}
	if r.Header.Get("Tailscale-Funnel-Request") != "" {
		return true
	}
	for _, list := range r.Header.Values("X-Forwarded-For") {
		for from := range strings.SplitSeq(list, ",") {
			if a, err := netip.ParseAddr(strings.TrimSpace(from)); err != nil || !isNear(a) {
				return true
			}
		}
	}
	return false
}

// Secure says whether the phone sees HTTPS. Only a program on this computer can put that in front of us.
func Secure(r *http.Request) bool {
	return fromHere(r) && r.Header.Get("X-Forwarded-Proto") == "https"
}

// Named says whether a request has this computer's own address or name on it. A page elsewhere can make its
// name lead here, but it can't make the browser say another one.
func (d *Door) Named(r *http.Request) bool {
	at, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok {
		return false
	}
	in := addrOf(at)
	if r.Host == in.String() {
		return true
	}
	name, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		name, port = r.Host, ""
	}
	name = strings.ToLower(name)
	if strings.HasSuffix(name, ".ts.net") {
		return fromHere(r)
	}
	local, _ := d.about.names(d.Names)
	return local != "" && name == local+".local" && port == portOf(in)
}

// SameOrigin says whether a request comes from a page of ours, or from none.
func SameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	scheme := "http"
	if Secure(r) {
		scheme = "https"
	}
	u, err := url.Parse(o)
	return err == nil && u.Scheme == scheme && u.Host != "" && strings.EqualFold(u.Host, r.Host)
}
