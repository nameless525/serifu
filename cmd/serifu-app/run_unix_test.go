//go:build !windows

package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The whole of it with the made-up world, and a script in place of the browser.
func apart(t *testing.T) string {
	state := t.TempDir()
	t.Setenv("SERIFU_STATE", state)
	t.Setenv("SERIFU_DEMO", "1")
	t.Setenv("SERIFU_PORT", "-1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9") // no test asks the network
	return state
}

func TestRunEndsWithItsWindow(t *testing.T) {
	state := apart(t)
	bad, good := shell(t, `exit 1`), shell(t, `for a; do case $a in --app=*) url=${a#--app=};; esac; done
echo "$@" > "$0.args"
curl -sN --max-time 1 "$url/api/events" > "$0.events" &
exit 0`)
	page := make(chan string, 1)
	find := func(s setup) []browser {
		if s.profile() != filepath.Join(state, "window") {
			t.Errorf("the profile is in %s", s.profile())
		}
		go func() {
			for range 300 {
				if args, _ := os.ReadFile(good.command[0] + ".args"); len(args) > 0 {
					url := strings.TrimPrefix(strings.Fields(string(args))[0], "--app=")
					body := ""
					if r, err := http.Get(url + "/"); err == nil {
						b, _ := io.ReadAll(r.Body)
						r.Body.Close()
						body = string(b)
					}
					page <- body
					return
				}
				time.Sleep(10 * ms)
			}
			page <- ""
		}()
		return []browser{bad, good}
	}
	began := time.Now()
	if err := run(find, quick); err != nil {
		t.Error(err)
	}
	if took := time.Since(began); took < time.Second || took > 8*time.Second {
		t.Errorf("it was over after %v", took)
	}
	if got := <-page; !strings.Contains(got, "<html") {
		t.Errorf("the window got %.80q", got)
	}
	if events, _ := os.ReadFile(good.command[0] + ".events"); len(events) == 0 {
		t.Error("the page heard nothing")
	}
}

func TestRunEndsWithTheSession(t *testing.T) {
	apart(t)
	b := shell(t, `trap 'exit 0' TERM; echo > "$0.ready"; while :; do sleep 0.05; done`)
	go func() {
		for range 500 {
			if _, err := os.Stat(b.command[0] + ".ready"); err == nil {
				break
			}
			time.Sleep(10 * ms)
		}
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}()
	began := time.Now()
	if err := run(func(setup) []browser { return []browser{b} }, quick); err != nil {
		t.Error(err)
	}
	if took := time.Since(began); took > 8*time.Second {
		t.Errorf("it took %v", took)
	}
}
