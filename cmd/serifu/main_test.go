package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"serifu/internal/anicli"
	"serifu/internal/host"
	"serifu/internal/host/hosttest"
)

// The tests run this binary as Serifu, and ani-cli runs it as its menu.
func TestMain(m *testing.M) {
	hosttest.Main()
	if anicli.IsBridge() || os.Getenv("SERIFU_TEST_MAIN") != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

type copyOf struct {
	*exec.Cmd
	line   string // the first one it printed
	url    string
	stdin  io.WriteCloser
	stderr *strings.Builder
	ended  chan error
}

// launch starts Serifu on a free port. url stays empty when it gives up instead.
func launch(t *testing.T, state string, flags ...string) *copyOf {
	t.Helper()
	c := &copyOf{Cmd: exec.Command(os.Args[0], append([]string{"--port", "0", "--no-open", "--state", state}, flags...)...), stderr: &strings.Builder{}, ended: make(chan error, 1)}
	c.Env = append(os.Environ(), "SERIFU_TEST_MAIN=1", "GORACE=atexit_sleep_ms=0", "ANI_CLI_HIST_DIR="+t.TempDir(),
		"HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1") // nothing here may reach the network
	c.Stderr = c.stderr
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if c.stdin, err = c.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	c.line, _ = bufio.NewReader(out).ReadString('\n')
	if _, c.url, _ = strings.Cut(strings.TrimSpace(c.line), "Serifu is at "); c.url == "" {
		var said struct{ URL string }
		if json.Unmarshal([]byte(c.line), &said) == nil {
			c.url = said.URL
		}
	}
	go func() { c.ended <- c.Wait() }()
	t.Cleanup(func() { c.Process.Kill() })
	return c
}

// start is launch for a copy that end is to stop. Windows has no signal for that, but the end of standard
// input does it too.
func start(t *testing.T, state string, flags ...string) *copyOf {
	t.Helper()
	if host.OS == "windows" {
		flags = append(flags, "--app")
	}
	return launch(t, state, flags...)
}

func (c *copyOf) end(t *testing.T) time.Duration {
	t.Helper()
	began := time.Now()
	if host.OS == "windows" {
		c.stdin.Close()
	} else {
		c.Process.Signal(syscall.SIGTERM)
	}
	select {
	case err := <-c.ended:
		if err != nil {
			t.Errorf("ended with %v: %s", err, c.stderr)
		}
	case <-time.After(15 * time.Second):
		t.Error("it does not end")
	}
	return time.Since(began)
}

func send(t *testing.T, method, url, body string) string {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return string(data)
}

// hold takes the library in dir as another copy would, with this written in the lock.
func hold(t *testing.T, dir, written string) *os.File {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	if got, err := host.Lock(f); !got {
		t.Fatal(err)
	}
	f.WriteString(written)
	return f
}

// pretend answers /api/health like a Serifu of some version, and returns its port.
func pretend(t *testing.T, version string) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"app":"serifu","version":"`+version+`"}`)
	}))
	t.Cleanup(s.Close)
	_, port, _ := strings.Cut(strings.TrimPrefix(s.URL, "http://"), ":")
	return port
}

// Each copy keeps the library in memory and writes all of it, so two would undo each other's work.
func TestTheSecondCopyJoinsTheFirst(t *testing.T) {
	state := t.TempDir()
	a := start(t, state)
	b := launch(t, state)
	if err := <-b.ended; err != nil || b.line != "Serifu is already running at "+a.url+"\n" {
		t.Errorf("%v: %q %s", err, b.line, b.stderr)
	}
	c := launch(t, state, "--app")
	if err := <-c.ended; err != nil || c.line != `{"joined":true,"url":"`+a.url+`","version":"dev"}`+"\n" {
		t.Errorf("%v: %q %s", err, c.line, c.stderr)
	}

	// Started again while the old one is closing, it waits and has the last change.
	send(t, "PUT", a.url+"/api/settings", `{"speed":1.5}`)
	a.end(t)
	f := hold(t, state, "")
	time.AfterFunc(150*time.Millisecond, func() { f.Close() }) // before it asks port 4649, where a real one may be
	d := start(t, state)
	if got := send(t, "GET", d.url+"/api/settings", ""); !strings.Contains(got, `"speed":1.5`) {
		t.Errorf("settings = %s", got)
	}
	d.end(t)
	if left, _ := os.ReadFile(filepath.Join(state, "lock")); len(left) > 0 {
		t.Errorf("a closed copy left %q in the lock", left)
	}
}

func TestAnotherVersionIsNotJoined(t *testing.T) {
	state := t.TempDir()
	port := pretend(t, "0.0.9")
	hold(t, state, port+"\n")
	a := launch(t, state, "--app")
	if err := <-a.ended; err == nil || a.line != `{"error":"older","url":"http://127.0.0.1:`+port+`","version":"0.0.9"}`+"\n" {
		t.Errorf("%v: %q", err, a.line)
	}
	b := launch(t, state)
	if err := <-b.ended; err != nil || !strings.Contains(b.line, "0.0.9 is already running at http://127.0.0.1:"+port) {
		t.Errorf("%v: %q", err, b.line)
	}
}

// A port left by a copy that crashed may belong to anybody by now.
func TestAStalePortIsNotTrusted(t *testing.T) {
	state := t.TempDir()
	os.WriteFile(filepath.Join(state, "lock"), []byte(pretend(t, "dev")+"\n"), 0o600)
	a := start(t, state)
	if a.url == "" {
		t.Fatalf("%q %s", a.line, a.stderr)
	}
	a.end(t)
}

func TestTheAppsServer(t *testing.T) {
	taken, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	_, port, _ := net.SplitHostPort(taken.Addr().String())
	state := t.TempDir()
	c := launch(t, state, "--app", "--port", port)
	var said struct {
		URL, Version, Error string
		Joined              bool
	}
	if err := json.Unmarshal([]byte(c.line), &said); err != nil || said.Joined || said.Version != "dev" || strings.HasSuffix(said.URL, ":"+port) {
		t.Fatalf("%v: %q %s", err, c.line, c.stderr)
	}
	send(t, "PUT", said.URL+"/api/settings", `{"speed":2.5}`)
	c.stdin.Close() // the app is gone
	select {
	case err := <-c.ended:
		if err != nil {
			t.Errorf("ended with %v: %s", err, c.stderr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it outlives the app")
	}
	if data, _ := os.ReadFile(filepath.Join(state, "settings.json")); !strings.Contains(string(data), "2.5") {
		t.Errorf("the last change is not on disk: %s", data)
	}

	file := filepath.Join(t.TempDir(), "file")
	os.WriteFile(file, nil, 0o600)
	bad := launch(t, filepath.Join(file, "x"), "--app")
	if err := <-bad.ended; err == nil || !strings.HasPrefix(bad.line, `{"error":"`) {
		t.Errorf("%v: %q", err, bad.line)
	}
}

// Closing in the middle of a search and with a page open stops ani-cli and all it started.
// With the shell that this build takes by itself, which on Windows is our own.
func TestClosingStopsALookup(t *testing.T) {
	hosttest.NeedsShell(t)
	state, tmp := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	mark := filepath.Join(t.TempDir(), "mark")
	script := filepath.Join(t.TempDir(), "ani-cli")
	os.WriteFile(script, []byte("#!/bin/sh\nversion_number=\"1.0\"\necho x >'"+mark+"'\nx=$(sleep 300)\necho y >'"+mark+"'\n"), 0o755)
	os.WriteFile(filepath.Join(state, "library.json"), []byte(`{"titles":{"1":{"show":{"id":1,"title":{"main":"X"},"genres":[]},"status":"planned"}}}`), 0o600)
	s := start(t, state, "--ani-cli", script)
	go http.Post(s.url+"/api/play", "application/json", strings.NewReader(`{"id":1,"ep":"1","mode":"sub"}`))
	ran := false
	for range 200 {
		if data, _ := os.ReadFile(mark); len(data) > 0 {
			ran = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !ran {
		t.Fatal("ani-cli never ran")
	}
	if d := s.end(t); d > 5*time.Second {
		t.Errorf("closing took %v", d)
	}
	if left, _ := filepath.Glob(filepath.Join(tmp, "serifu-run-*")); len(left) > 0 {
		t.Errorf("left behind %v", left)
	}
}

func TestClosingLeavesNothingBehind(t *testing.T) {
	hosttest.NeedsShell(t)
	t.Setenv("SERIFU_SHELL", "system") // the other one has no processes that could be left
	state, tmp := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	pidFile := filepath.Join(t.TempDir(), "pid")
	script := filepath.Join(t.TempDir(), "ani-cli")
	os.WriteFile(script, []byte("#!/bin/sh\nversion_number=\"1.0\"\n(trap '' TERM HUP INT; sleep 300) &\necho $! >'"+pidFile+"'\nwait\n"), 0o755)
	os.WriteFile(filepath.Join(state, "library.json"), []byte(`{"titles":{"1":{"show":{"id":1,"title":{"main":"X"},"genres":[]},"status":"planned"}}}`), 0o600)
	s := start(t, state, "--ani-cli", script)
	page, err := http.Get(s.url + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer page.Body.Close()
	go http.Post(s.url+"/api/play", "application/json", strings.NewReader(`{"id":1,"ep":"1","mode":"sub"}`))
	pid := 0
	for range 200 {
		data, _ := os.ReadFile(pidFile)
		if pid, _ = strconv.Atoi(strings.TrimSpace(string(data))); pid > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pid == 0 {
		t.Fatal("ani-cli never ran")
	}
	send(t, "PUT", s.url+"/api/settings", `{"speed":2.5}`) // changed at the last moment
	if d := s.end(t); d > 5*time.Second {
		t.Errorf("closing took %v", d)
	}
	time.Sleep(50 * time.Millisecond)
	if host.Alive(pid) {
		t.Error("ani-cli's child is still running")
		if p, err := os.FindProcess(pid); err == nil {
			p.Kill()
		}
	}
	if left, _ := filepath.Glob(filepath.Join(tmp, "serifu-run-*")); len(left) > 0 {
		t.Errorf("left behind %v", left)
	}
	if data, _ := os.ReadFile(filepath.Join(state, "settings.json")); !strings.Contains(string(data), "2.5") {
		t.Errorf("the last change is not on disk: %s", data)
	}
}
