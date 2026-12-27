//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func put(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestBrowsers(t *testing.T) {
	root := t.TempDir()
	p := places{dirs: []string{root + "/bin", root + "/snap/bin"}, snaps: []string{root + "/snap/bin"}, flatpaks: []string{root + "/flatpak/app"}, home: "/home/me", profile: "/p"}
	names := func() (out []string) {
		for _, b := range p.browsers() {
			out = append(out, b.name)
		}
		return
	}
	if got := names(); got != nil {
		t.Fatalf("found %v in nothing", got)
	}
	put(t, root+"/bin/chromium-browser", "")
	put(t, root+"/bin/firefox", "")
	if got := p.browsers(); len(got) != 1 || got[0].name != "chromium-browser" || got[0].profile != "/p" {
		t.Errorf("got %+v", got)
	}
	put(t, root+"/snap/bin/chromium", "")
	if got := p.browsers(); len(got) != 1 || got[0].profile != "/home/me/snap/chromium/common/serifu" {
		t.Errorf("the command only starts the snap: %+v", got)
	}
	if err := os.MkdirAll(root+"/flatpak/app/com.google.Chrome", 0o700); err != nil {
		t.Fatal(err)
	}
	if got := names(); !slices.Equal(got, []string{"chromium (snap)"}) {
		t.Errorf("without flatpak: %v", got)
	}
	put(t, root+"/bin/flatpak", "")
	put(t, root+"/bin/brave-browser", "")
	put(t, root+"/bin/google-chrome", "")
	if got := names(); !slices.Equal(got, []string{"google-chrome", "com.google.Chrome", "brave-browser", "chromium (snap)"}) {
		t.Errorf("got %v", got)
	}
	b := p.browsers()[1]
	if got := b.args("http://x"); !slices.Equal(got[:4], []string{"run", "com.google.Chrome", "--app=http://x", "--user-data-dir=/home/me/.var/app/com.google.Chrome/data/serifu"}) {
		t.Errorf("got %v", got)
	}
}

func TestBrowserKeepsItsSize(t *testing.T) {
	b := browser{"x", []string{"x"}, t.TempDir()}
	sized := func() bool { return slices.Contains(b.args("http://x"), "--window-size=1280,820") }
	if !sized() {
		t.Error("the first window has no size")
	}
	put(t, b.profile+"/Default/Preferences", `{"browser":{"app_window_placement":{"_127.0.0.1_/":{}}}}`)
	if sized() {
		t.Error("the size from the last time is lost")
	}
}

// fakeFace is a server with as many pages as the test says.
type fakeFace struct {
	pages, loads, phones atomic.Int32
	joined               bool
	ended                chan struct{}
}

func (f *fakeFace) URL() string        { return "http://127.0.0.1:1" }
func (f *fakeFace) Joined() bool       { return f.joined }
func (f *fakeFace) Viewers() int       { return int(f.pages.Load()) }
func (f *fakeFace) Downloading() int   { return int(f.loads.Load()) }
func (f *fakeFace) Watching() []string { return make([]string, f.phones.Load()) }
func (f *fakeFace) Wait() error        { <-f.ended; return nil }

var quick = patience{look: 5 * time.Millisecond, handover: 400 * time.Millisecond, failure: 100 * time.Millisecond, closing: 60 * time.Millisecond, arrival: 400 * time.Millisecond, lonely: 150 * time.Millisecond}

func shell(t *testing.T, script string) browser {
	dir := t.TempDir()
	return browser{"fake", []string{put(t, dir+"/browser", "#!/bin/sh\n"+script+"\n")}, dir + "/profile"}
}

// show runs a window in the background and says when it was over.
func show(t *testing.T, ctx context.Context, b browser, f *fakeFace) func(least, most time.Duration, want bool) {
	began, over := time.Now(), make(chan bool, 1)
	go func() { over <- b.window(ctx, func() face { return f }, quick) }()
	return func(least, most time.Duration, want bool) {
		t.Helper()
		select {
		case got := <-over:
			if took := time.Since(began); got != want || took < least {
				t.Errorf("answered %v after %v, want %v after %v", got, took, want, least)
			}
		case <-time.After(most):
			t.Errorf("still there after %v", most)
		}
	}
}

const ms = time.Millisecond

func TestWindowStaysAsLongAsItsProgram(t *testing.T) {
	f := &fakeFace{}
	over := show(t, t.Context(), shell(t, `sleep 0.5`), f)
	f.pages.Store(1)
	time.Sleep(200 * ms)
	f.pages.Store(0) // asleep, or being loaded again
	over(500*ms, 3*time.Second, true)
}

func TestWindowHandedOver(t *testing.T) {
	f := &fakeFace{}
	over := show(t, t.Context(), shell(t, `exit 0`), f)
	time.Sleep(200 * ms)
	f.pages.Store(1)
	time.Sleep(300 * ms)
	f.pages.Store(0)
	time.Sleep(20 * ms) // a reload
	f.pages.Store(1)
	time.Sleep(200 * ms)
	f.pages.Store(0)
	over(700*ms, 3*time.Second, true)
}

// The program that was started may be a script that leaves the browser running and ends.
func TestWindowOfAChildIsNotStopped(t *testing.T) {
	f := &fakeFace{}
	done := filepath.Join(t.TempDir(), "done")
	over := show(t, t.Context(), shell(t, `(sleep 0.4; touch '`+done+`') >/dev/null 2>&1 &`), f)
	f.pages.Store(1)
	time.Sleep(800 * ms)
	if _, err := os.Stat(done); err != nil {
		t.Error("the child was stopped")
	}
	f.pages.Store(0)
	over(800*ms, 3*time.Second, true)
}

func TestWindowThatNeverCame(t *testing.T) {
	over := show(t, t.Context(), shell(t, `exit 1`), &fakeFace{})
	over(100*ms, 390*ms+time.Second, false)
	over = show(t, t.Context(), shell(t, `exit 0`), &fakeFace{})
	over(400*ms, 3*time.Second, false)
	b := browser{"none", []string{"/nowhere/browser"}, t.TempDir()}
	if b.window(t.Context(), func() face { return &fakeFace{} }, quick) {
		t.Error("a browser that is not there showed something")
	}
}

func TestWindowOfAnotherCopy(t *testing.T) {
	over := show(t, t.Context(), shell(t, `exit 0`), &fakeFace{joined: true})
	over(0, 350*ms+time.Second, true)
}

func TestWindowIsToldToClose(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	f := &fakeFace{}
	b := shell(t, `trap 'echo saved > "$0.saved"; exit 0' TERM; echo ready > "$0.ready"; while :; do sleep 0.05; done`)
	over := show(t, ctx, b, f)
	f.pages.Store(1)
	for range 200 {
		if _, err := os.Stat(b.command[0] + ".ready"); err == nil {
			break
		}
		time.Sleep(10 * ms)
	}
	stop()
	over(0, 3*time.Second, true)
	if got, _ := os.ReadFile(b.command[0] + ".saved"); strings.TrimSpace(string(got)) != "saved" {
		t.Error("it had no time to save")
	}
}

func TestTab(t *testing.T) {
	f := &fakeFace{}
	f.loads.Store(1)
	opened := ""
	time.AfterFunc(300*ms, func() { f.loads.Store(0); f.pages.Store(1) })
	time.AfterFunc(500*ms, func() { f.pages.Store(0) })
	began := time.Now()
	now := func() face { return f }
	quiet := func(_ context.Context, words string) { t.Errorf("it said %q", words) }
	if err := tab(t.Context(), now, quick, func(u string) error { opened = u; return nil }, quiet); err != nil || opened != f.URL() {
		t.Error(opened, err)
	}
	if took := time.Since(began); took < 640*ms {
		t.Errorf("it was over after %v", took)
	}
	if err := tab(t.Context(), now, quick, func(string) error { return errors.New("no program") }, quiet); err == nil || !strings.Contains(err.Error(), "browser") {
		t.Error(err)
	}
}

// A phone that watches keeps Serifu open when the last page here has gone.
func TestTabWhileAPhoneWatches(t *testing.T) {
	f := &fakeFace{}
	f.pages.Store(1)
	f.phones.Store(1)
	time.AfterFunc(50*ms, func() { f.pages.Store(0) })
	time.AfterFunc(500*ms, func() { f.phones.Store(0) })
	began := time.Now()
	if err := tab(t.Context(), func() face { return f }, quick, func(string) error { return nil }, func(context.Context, string) {}); err != nil {
		t.Error(err)
	}
	if took := time.Since(began); took < 500*ms {
		t.Errorf("it was over after %v", took)
	}
}

func TestTabThatNobodyOpened(t *testing.T) {
	open := func(string) error { return nil }
	f := &fakeFace{}
	f.loads.Store(1) // no reason to stay unseen
	said := 0
	err := tab(t.Context(), func() face { return f }, quick, open, func(_ context.Context, words string) {
		if said++; !strings.Contains(words, "browser") {
			t.Errorf("it said %q", words)
		}
		time.Sleep(100 * ms)
	})
	if said != 1 || !errors.Is(err, errTold) {
		t.Errorf("said %d times, then %v", said, err)
	}
}

func TestTabInASlowBrowser(t *testing.T) {
	f := &fakeFace{}
	taken := make(chan bool, 1)
	time.AfterFunc(700*ms, func() { f.pages.Store(1) })
	time.AfterFunc(900*ms, func() { f.pages.Store(0) })
	err := tab(t.Context(), func() face { return f }, quick, func(string) error { return nil }, func(ctx context.Context, _ string) {
		select {
		case <-ctx.Done():
			taken <- true
		case <-time.After(3 * time.Second):
			taken <- false
		}
	})
	if err != nil || !<-taken {
		t.Errorf("the message stayed over the page: %v", err)
	}
}

// A notification can't be closed by the page, and says nothing about whether the browser is still coming.
func TestTabAfterANotification(t *testing.T) {
	f, w := &fakeFace{}, quick
	w.lonely = 700 * ms
	time.AfterFunc(800*ms, func() { f.pages.Store(1) })
	time.AfterFunc(900*ms, func() { f.pages.Store(0) })
	if err := tab(t.Context(), func() face { return f }, w, func(string) error { return nil }, func(context.Context, string) {}); err != nil {
		t.Errorf("it didn’t wait for a slow browser: %v", err)
	}
}

func TestKeeper(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	first, second := &fakeFace{joined: true, ended: make(chan struct{})}, &fakeFace{ended: make(chan struct{})}
	next := []*fakeFace{first, second}
	k := &keeper{ctx: ctx, start: func() (face, error) { f := next[0]; next = next[1:]; return f, nil }}
	if err := k.begin(); err != nil || k.now() != first {
		t.Fatal(err)
	}
	close(first.ended) // the other copy was closed, and its library is ours
	for range 100 {
		if k.now() == second {
			break
		}
		time.Sleep(5 * ms)
	}
	if k.now() != second {
		t.Fatal("nobody serves the page")
	}
	stop()
	close(second.ended)
	if err := k.end(); err != nil {
		t.Error(err)
	}
}
