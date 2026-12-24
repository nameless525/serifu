package serve

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	Bridge()
	for _, v := range []string{"HTTP_PROXY", "HTTPS_PROXY"} { // nothing here may reach the network
		os.Setenv(v, "http://127.0.0.1:1")
	}
	for _, v := range []string{"ANI_CLI_HIST_DIR", "XDG_STATE_HOME"} { // nor read what somebody watched
		os.Unsetenv(v)
	}
	os.Exit(m.Run())
}

func open(t *testing.T, state, version string) (*Server, context.CancelFunc, error) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	s, err := Start(ctx, Config{Port: -1, State: state, Version: version, AniCli: filepath.Join(state, "none")})
	return s, stop, err
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	for range 250 {
		if f() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("not in five seconds: " + what)
}

func TestJoining(t *testing.T) {
	state := t.TempDir()
	a, stop, err := open(t, state, "1")
	if err != nil || a.Joined() {
		t.Fatal(a, err)
	}
	b, leave, err := open(t, state, "1")
	if err != nil || !b.Joined() || b.URL() != a.URL() || b.Viewers()+b.Downloading() != 0 {
		t.Fatalf("%+v %v", b, err)
	}
	var older *Older
	if _, _, err := open(t, state, "2"); !errors.As(err, &older) || older.URL != a.URL() || older.Version != "1" {
		t.Errorf("%v", err)
	}
	c, give, _ := open(t, state, "1")
	give()
	if err := c.Wait(); err != nil {
		t.Error(err)
	}

	page, err := http.Get(a.URL() + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "one page is open", func() bool { return a.Viewers() == 1 })
	page.Body.Close()
	eventually(t, "no page is open", func() bool { return a.Viewers() == 0 })

	freed := make(chan error, 1)
	go func() { freed <- b.Wait() }()
	select {
	case <-freed:
		t.Error("the library is still taken")
	case <-time.After(700 * time.Millisecond):
	}
	stop()
	if err := a.Wait(); err != nil {
		t.Error(err)
	}
	select {
	case err := <-freed:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("it did not notice that the library is free")
	}
	leave()
	if d, stop, err := open(t, state, "1"); err != nil || d.Joined() {
		t.Error(d, err)
	} else {
		stop()
		d.Wait()
	}
}

func TestTheDemoLeavesNothing(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	ctx, stop := context.WithCancel(t.Context())
	s, err := Start(ctx, Config{Port: -1, Demo: true, Version: "1", Window: true})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(s.URL() + "/api/boot")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(data), `"window":{`) {
		t.Error("the page is not told that it is in a window")
	}
	stop()
	if err := s.Wait(); err != nil {
		t.Error(err)
	}
	if left, _ := filepath.Glob(filepath.Join(tmp, "serifu-demo-*")); len(left) > 1 || len(left) == 1 && !strings.HasSuffix(left[0], "-cache") {
		t.Errorf("left %v", left)
	}
}
