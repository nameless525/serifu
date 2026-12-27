//go:build inside || windows || ownshell

package anicli

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"serifu/internal/host/hosttest"
	"serifu/internal/shell"
)

// The scripts here call awk, which ani-cli doesn't.
func init() {
	extra = map[string]shell.Program{"awk": func(ctx context.Context, c shell.Call) int {
		cmd := exec.CommandContext(ctx, "awk", c.Args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = c.In, c.Out, c.Err
		if cmd.Run() != nil {
			return 1
		}
		return 0
	}}
}

// needsOwnShell is for what only happens where there is a choice.
func needsOwnShell(t *testing.T) {
	t.Helper()
	if inside {
		t.Skip("there is no other shell")
	}
	if !shell.Sound() {
		t.Skip("this build has the shell library as it came, see packaging/phone/shell.go")
	}
	t.Setenv("SERIFU_SHELL", "own")
}

// Our own shell must never cost anyone an episode: what it can't do, the system's does.
func TestTheSystemsShellHelpsOut(t *testing.T) {
	needsOwnShell(t)
	for name, script := range map[string]string{
		"calls what we haven't": "cksum </dev/null >/dev/null || { printf '\\033[1;31mNo results found!\\033[0m\\n' >&2; exit 1; }\n" + answer,
		"can't be read":         "if false; then echo \"${x@}\"; fi\n" + answer,
	} {
		d, _ := driver(t)
		path := filepath.Join(t.TempDir(), "ani-cli")
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho x >>\"$FAKE_LOG\"\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
		d.Path = func() string { return path }
		if w := d.way(path); !w.quick || !w.within || w.proven {
			t.Errorf("%s: at first %+v", name, w)
		}
		if r, err := d.Find(t.Context(), query(1, "1", "X")); err != nil || len(r.Links) != 1 {
			t.Errorf("%s: %+v %v", name, r, err)
		}
		if w := d.way(path); w.quick || w.within {
			t.Errorf("%s: then %+v, so each lookup would take two runs", name, w)
		}
	}
}

func TestOwnShellProvesItself(t *testing.T) {
	needsOwnShell(t)
	d, log := driver(t)
	path := filepath.Join(t.TempDir(), "ani-cli")
	write := func(more string) {
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho \"$*\" >>\"$FAKE_LOG\"\n[ \"$1\" != none ] || { printf '\\033[1;31mNo results found!\\033[0m\\n' >&2; exit 1; }\n"+answer+more), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("")
	d.Path = func() string { return path }
	if _, err := d.Find(t.Context(), query(1, "1", "none")); err != ErrNoMatch || len(runs(t, log)) != 2 {
		t.Errorf("before, somebody else should look too: %v, %d runs", err, len(runs(t, log)))
	}
	find(t, d, query(1, "1", "X"))
	if w := d.way(path); !w.quick || !w.within || !w.proven {
		t.Errorf("after it has found one: %+v", w)
	}
	before := len(runs(t, log))
	if _, err := d.Find(t.Context(), query(1, "1", "none")); err != ErrNoMatch || len(runs(t, log)) != before+1 {
		t.Errorf("then its word counts: %v, %d runs", err, len(runs(t, log))-before)
	}
	d.shelf().distrust(path)
	if w := d.way(path); w.quick || !w.within {
		t.Errorf("when the short cuts fail, the shell is not to blame: %+v", w)
	}
	write("# a new version\n")
	if w := d.way(path); !w.quick || !w.within || w.proven {
		t.Errorf("with a new version: %+v", w)
	}
}

// Within this process we ask for pages ourselves, over one connection. A source that doesn't like that gets the
// real curl, and from then on only that.
func TestOwnCurlFirst(t *testing.T) {
	needsOwnShell(t)
	was := curlTransport
	curlTransport = eachWay(true)
	defer func() { curlTransport = was; unlike.Store(false) }()
	var asked, lines atomic.Int32
	refuse := false
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if refuse {
			w.WriteHeader(403)
		}
		fmt.Fprint(w, "from the server, "+r.UserAgent())
	}))
	s.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			lines.Add(1)
		}
	}
	s.Start()
	defer s.Close()
	dir := t.TempDir()
	real := hosttest.Program(t, filepath.Join(dir, "real"), "#!/bin/sh\nprintf 'from curl 200'\n")
	get := func(name string) string {
		var out strings.Builder
		c := caller{ctx: t.Context(), at: dir, within: true}
		if code := c.through(dir, real, name, []string{"-sL", "-A", "Me/1", "-w", " %{http_code}", s.URL}, &out, io.Discard); code != 0 {
			t.Errorf("exit code %d", code)
		}
		return out.String()
	}
	for range 3 {
		if got := get("curl"); got != "from the server, Me/1 200" {
			t.Errorf("%q", got)
		}
	}
	if asked.Load() != 3 || lines.Load() != 1 {
		t.Errorf("%d requests over %d connections", asked.Load(), lines.Load())
	}
	if got := get("curl_firefox135"); got != "from curl 200" {
		t.Errorf("one that acts as a browser comes first: %q", got)
	}
	refuse = true
	for range 2 {
		if got := get("curl"); got != "from curl 200" {
			t.Errorf("%q", got)
		}
	}
	if asked.Load() != 4 {
		t.Errorf("%d requests, and the source had said no", asked.Load())
	}
}

// How long a lookup takes both ways, with the real ani-cli and packaging/test/source, which has to be running.
// SERIFU_TEST_CLI is what "source patch" made. Nothing fails here but a lookup.
func TestLookupTime(t *testing.T) {
	needsOwnShell(t)
	cli := os.Getenv("SERIFU_TEST_CLI")
	if cli == "" {
		t.Skip("SERIFU_TEST_CLI is not set")
	}
	was := curlTransport
	curlTransport = eachWay(true)
	defer func() { curlTransport = was; unlike.Store(false) }()
	for _, shell := range []string{"system", "own"} {
		t.Setenv("SERIFU_SHELL", shell)
		d, _ := driver(t)
		d.Path = func() string { return cli }
		for _, what := range []string{"a new show", "a known show"} {
			var took []time.Duration
			for range 7 {
				if what == "a new show" {
					d.shelf().forget(1)
				}
				began := time.Now()
				find(t, d, query(1, "2", "Cowboy Bebop"))
				took = append(took, time.Since(began).Round(time.Millisecond))
			}
			first := took[0]
			slices.Sort(took)
			t.Logf("one lookup took %v with the %s shell, %s (first %v, slowest %v)", took[3], shell, what, first, took[6])
		}
	}
}
