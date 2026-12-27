package serve

import (
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"serifu/internal/downloads"
)

func TestTrimLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "serifu.log")
	trimLog(path) // not there yet
	whole := strings.Repeat("x", logMost) + "the end"
	if err := os.WriteFile(path, []byte(whole), 0o600); err != nil {
		t.Fatal(err)
	}
	trimLog(path)
	if got, _ := os.ReadFile(path); len(got) != logKeep || !strings.HasSuffix(string(got), "the end") {
		t.Errorf("%d bytes are left", len(got))
	}
}

// What a phone's update does to the library.
func TestFollow(t *testing.T) {
	state, was, now := t.TempDir(), filepath.FromSlash("/apps/1/Videos"), filepath.FromSlash("/apps/2/Videos")
	path := func(p ...string) string { return strings.ReplaceAll(filepath.Join(p...), `\`, `\\`) }
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(state, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string { data, _ := os.ReadFile(filepath.Join(state, name)); return string(data) }
	if err := follow(state, was); err != nil || read(folderFile) != was { // the first start ever
		t.Fatal(err, read(folderFile))
	}
	settings := `{"downloadDir":"` + path(was) + `","at":12345678901234567}`
	write("settings.json", settings)
	if err := follow(state, was); err != nil || read("settings.json") != settings {
		t.Error("changed for nothing", err)
	}
	write(downloads.List, `[{"file":"`+path(was, "A", "1.mp4")+`","title":"`+path(was)+`x"}]`)
	if err := follow(state, now); err != nil {
		t.Fatal(err)
	}
	if got, want := read("settings.json"), `{"at":12345678901234567,"downloadDir":"`+path(now)+`"}`; got != want {
		t.Errorf("%s, not %s", got, want)
	}
	if got, want := read(downloads.List), `[{"file":"`+path(now, "A", "1.mp4")+`","title":"`+path(was)+`x"}]`; got != want {
		t.Errorf("%s, not %s", got, want)
	}
	write("settings.json", "not JSON")
	if err := follow(state, was); err != nil || read("settings.json") != "not JSON" {
		t.Error(err, read("settings.json"))
	}
}

// A phone takes the port of an app that sleeps, and the page must not notice.
func TestSturdy(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &sturdy{ln: ln, again: true}
	hs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "here") })}
	ended := make(chan error, 1)
	go func() { ended <- hs.Serve(s) }()
	ask := func() string {
		c := &http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
		resp, err := c.Get("http://" + ln.Addr().String())
		if err != nil {
			return err.Error()
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return string(data)
	}
	for i := range 3 {
		if got := ask(); got != "here" {
			t.Errorf("%d: %s", i, got)
		}
		if i == 1 {
			if err := s.reopen(); err != nil {
				t.Error(err)
			}
			continue
		}
		inner, _ := s.now()
		inner.Close() // as the system would
		eventually(t, "it listens again", func() bool { return ask() == "here" })
	}
	hs.Close()
	if err := <-ended; err != http.ErrServerClosed {
		t.Error(err)
	}
	if s.reopen() == nil {
		t.Error("back from the dead")
	}
}
