package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"serifu/internal/host"
)

// running is another copy of Serifu that has the library.
type running struct{ url, version string }

// library is the right to use a library. Each copy holds all of it in memory and writes all of it,
// so two at once would undo each other's changes. The file also says at which port its owner is.
type library struct{ f *os.File }

const lockFile = "lock"

// patience is how long a copy that is just starting or closing is waited for.
const patience = 5 * time.Second

// claim takes the library in dir, or finds the copy that has it.
func claim(ctx context.Context, dir, version string) (*library, *running, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, lockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, nil, err
	}
	l := &library{f}
	for began := time.Now(); ; {
		// An error means that the disk has no locks, and then there is nothing to go by.
		if got, err := host.Lock(f); got || err != nil {
			l.publish(0) // what a copy that crashed left behind
			return l, nil, nil
		}
		waited := time.Since(began)
		var r *running
		if port := l.port(); port > 0 {
			r = ask(port)
		}
		if r == nil && waited > patience/20 {
			// Up to 0.1.0 the port was not written down. One of our own version would have done it by now.
			if r = ask(UsualPort); r != nil && r.version == version {
				r = nil
			}
		}
		if r != nil {
			l.release()
			return nil, r, nil
		}
		if waited > patience {
			l.release()
			return nil, nil, fmt.Errorf("another Serifu is already using %s. Close it, or give this one another place with --state", dir)
		}
		select {
		case <-ctx.Done():
			l.release()
			return nil, nil, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// released waits until nobody has the library in dir any more.
func released(ctx context.Context, dir string) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
		f, err := os.OpenFile(filepath.Join(dir, lockFile), os.O_RDWR, 0o600)
		if err != nil {
			return
		}
		got, err := host.Lock(f)
		f.Close()
		if got || err != nil {
			return
		}
	}
}

func (l *library) release() { l.f.Close() }

// publish writes down where the owner of the library answers. 0 means nowhere.
func (l *library) publish(port int) {
	_ = l.f.Truncate(0)
	if port > 0 {
		_, _ = l.f.WriteAt([]byte(strconv.Itoa(port)+"\n"), 0)
	}
}

func (l *library) port() int {
	data := make([]byte, 16)
	n, _ := l.f.ReadAt(data, 0)
	line, _, whole := strings.Cut(string(data[:n]), "\n")
	port, err := strconv.Atoi(line)
	if !whole || err != nil || port < 1 || port > 65535 {
		return 0
	}
	return port
}

func address(port int) string { return "http://127.0.0.1:" + strconv.Itoa(port) }

// ask returns nil when no Serifu answers at the port.
func ask(port int) *running {
	// No proxy: this never leaves the computer.
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get(address(port) + "/api/health")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var v struct{ App, Version string }
	if json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&v) != nil || v.App != "serifu" {
		return nil
	}
	return &running{address(port), v.Version}
}
