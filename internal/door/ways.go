package door

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"serifu/internal/host"
	"serifu/internal/model"
)

const (
	aboutFor = time.Minute
	patience = time.Second // with Tailscale. Its plain address does too
)

// about is what this computer is called, asked for at most once a minute.
type about struct {
	mu              sync.Mutex
	local, computer string
	at              time.Time

	serve   string // the address that tailscale serve gives our port
	servePt int
	serveAt time.Time
}

func (a *about) names(ask func() (string, string)) (local, computer string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.at.IsZero() || time.Since(a.at) > aboutFor {
		if ask == nil {
			ask = func() (string, string) { return host.LocalName(), host.ComputerName() }
		}
		a.local, a.computer = ask()
		a.local, a.at = strings.ToLower(a.local), time.Now()
	}
	return a.local, a.computer
}

// Computer is what the owner calls this computer.
func (d *Door) Computer() string { _, name := d.about.names(d.Names); return name }

// Local is the address with the .local name, for a phone that came by a number from the router. "" when that
// would be no better.
func (d *Door) Local(r *http.Request) string {
	at, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok || d.Host != "" || Secure(r) {
		return ""
	}
	in := addrOf(at)
	name, _ := d.about.names(d.Names)
	// Tailscale's address works everywhere, and the name only at home.
	if name == "" || r.Host != in.String() || tailnet.Contains(in.Addr()) {
		return ""
	}
	return "http://" + name + ".local:" + portOf(in)
}

func portOf(a netip.AddrPort) string { return strconv.Itoa(int(a.Port())) }

// ways are the addresses a phone can come to, the best first. They are worked out each time, because
// computers move from network to network.
func (d *Door) ways(port int) (out []model.PhoneWay) {
	at := func(a netip.Addr) string { return "http://" + netip.AddrPortFrom(a, uint16(port)).String() }
	if only, err := netip.ParseAddr(d.Host); err == nil && !only.IsUnspecified() {
		kind := "home"
		if tailnet.Contains(only) {
			kind = "tailscale"
		}
		return []model.PhoneWay{{Kind: kind, URL: at(only)}}
	}
	home, tail := pick(interfaces(), usual())
	if home.IsValid() {
		out = append(out, model.PhoneWay{Kind: "home", URL: at(home)})
	}
	if tail.IsValid() {
		out = append(out, model.PhoneWay{Kind: "tailscale", URL: cmp.Or(d.about.served(port), at(tail))})
	}
	return out
}

// ---- addresses

type iface struct {
	name  string
	point bool // it leads to one other end only, as tunnels do
	addrs []netip.Addr
}

func interfaces() (out []iface) {
	all, _ := net.Interfaces()
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		x := iface{name: i.Name, point: i.Flags&net.FlagPointToPoint != 0}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Unmap().Is4() {
				x.addrs = append(x.addrs, p.Addr().Unmap())
			}
		}
		out = append(out, x)
	}
	return out
}

// usual is our address on the way to the internet. Nothing is sent to find that out, and the address asked
// for is one that is nobody's.
func usual() netip.Addr {
	c, err := net.Dial("udp4", "203.0.113.1:9")
	if err != nil {
		return netip.Addr{}
	}
	defer c.Close()
	a, _ := netip.ParseAddrPort(c.LocalAddr().String())
	return a.Addr().Unmap()
}

var (
	tunnels = []string{"utun", "tun", "tap", "wg", "ppp", "ipsec", "zt", "tailscale"}
	// What programs for virtual machines and containers make. Real networks may go through one too, and then
	// it has the way to the internet.
	virtual = []string{"docker", "br-", "veth", "virbr", "vmnet", "vboxnet", "bridge", "lxc", "lxd", "podman", "cni", "vethernet", "virtualbox", "vmware"}
)

// pick finds the address that phones at home can reach, and the one that Tailscale gave us.
func pick(all []iface, usual netip.Addr) (home, tail netip.Addr) {
	rank := func(i iface, a netip.Addr) int {
		is := func(names []string) bool {
			return slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(strings.ToLower(i.name), n) })
		}
		switch {
		case !isNear(a) || i.point || is(tunnels):
			return 0
		case a == usual:
			return 3
		case is(virtual):
			return 0
		case a.IsLinkLocalUnicast(): // no router gave us one
			return 1
		}
		return 2
	}
	best := 0
	for _, i := range all {
		for _, a := range i.addrs {
			if tailnet.Contains(a) {
				if !tail.IsValid() {
					tail = a
				}
			} else if n := rank(i, a); n > best {
				home, best = a, n
			}
		}
	}
	return
}

// ---- Tailscale. It is only read, never changed.

// served is the https address that leads to our port, "" when there is none.
func (a *about) served(port int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.serveAt.IsZero() || time.Since(a.serveAt) > aboutFor || a.servePt != port {
		a.serve, a.servePt, a.serveAt = "", port, time.Now()
		if program := tailscale(); program != "" {
			a.serve = leading(status(program, patience), port)
		}
	}
	return a.serve
}

func tailscale() string {
	if p := host.Find("tailscale", host.SearchDirs()); p != "" {
		return p
	}
	for _, p := range []string{"/Applications/Tailscale.app/Contents/MacOS/Tailscale", filepath.Join(os.Getenv("ProgramFiles"), "Tailscale", "tailscale.exe")} {
		if filepath.IsAbs(p) && host.IsProgram(p) {
			return p
		}
	}
	return ""
}

func status(program string, within time.Duration) []byte {
	ctx, cancel := context.WithTimeout(context.Background(), within)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "serve", "status", "--json")
	cmd.Env = append(os.Environ(), "TAILSCALE_BE_CLI=1") // on a Mac it is the app itself, which must not open
	var out bytes.Buffer
	cmd.WaitDelay, cmd.Stdout = 100*time.Millisecond, &out
	host.Group(cmd) // it may be a launcher, and what that started must not live on
	defer host.EndGroup(cmd)
	if host.Start(cmd) != nil || cmd.Wait() != nil {
		return nil
	}
	return out.Bytes()
}

type serving struct {
	TCP map[string]struct{ HTTPS bool }
	Web map[string]struct {
		Handlers map[string]struct{ Proxy string }
	}
	Foreground map[string]serving
}

// leading finds the address in what tailscale serve says.
func leading(said []byte, port int) string {
	var s serving
	if json.Unmarshal(said, &s) != nil {
		return ""
	}
	all := []serving{s}
	for _, f := range s.Foreground {
		all = append(all, f)
	}
	var found []string
	for _, s := range all {
		for at, web := range s.Web {
			name, p, err := net.SplitHostPort(at)
			if err != nil || !strings.HasSuffix(name, ".ts.net") || !s.TCP[p].HTTPS {
				continue
			}
			to := web.Handlers["/"].Proxy
			if !strings.Contains(to, "://") {
				to = "http://" + to
			}
			u, err := url.Parse(to)
			if err != nil || u.Scheme != "http" || u.Port() != strconv.Itoa(port) || !slices.Contains([]string{"127.0.0.1", "localhost"}, u.Hostname()) || strings.Trim(u.Path, "/") != "" {
				continue
			}
			if p != "443" {
				name = at
			}
			found = append(found, "https://"+name)
		}
	}
	slices.SortFunc(found, func(a, b string) int { return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b)) })
	if len(found) == 0 {
		return ""
	}
	return found[0]
}
