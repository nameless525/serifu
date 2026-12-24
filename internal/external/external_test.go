package external

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"serifu/internal/host"
	"serifu/internal/model"
	"serifu/internal/server"
)

// This binary doubles as the fake player: it records its arguments and speaks enough of mpv's
// JSON protocol to be followed.
func TestMain(m *testing.M) {
	if out := os.Getenv("FAKE_PLAYER_LOG"); out != "" {
		fakePlayer(out)
		return
	}
	os.Exit(m.Run())
}

func fakePlayer(out string) {
	os.WriteFile(out, []byte(strings.Join(os.Args[1:], "\n")), 0o600)
	for _, a := range os.Args[1:] {
		_, path, ok := strings.Cut(a, "input-ipc-server=")
		if !ok {
			continue
		}
		c, err := accept(path)
		if err != nil {
			os.WriteFile(out+".err", []byte(err.Error()), 0o600)
			os.Exit(1)
		}
		in := bufio.NewScanner(c)
		for range 3 {
			in.Scan()
		}
		fmt.Fprintln(c, `{"request_id":0,"error":"success"}`)
		fmt.Fprintln(c, `{"event":"property-change","id":2,"name":"duration","data":1440.0}`)
		fmt.Fprintln(c, `{"event":"property-change","id":1,"name":"time-pos","data":61.5}`)
		fmt.Fprintln(c, `{"event":"property-change","id":3,"name":"pause","data":true}`)
		fmt.Fprintln(c, `{"event":"property-change","id":1,"name":"time-pos","data":null}`)
		time.Sleep(50 * time.Millisecond)
	}
}

var hls = model.Link{URL: "https://v.example/x.m3u8", Referer: "https://r.example/", Origin: "https://r.example", HLS: true, Audio: "https://v.example/a.m3u8", Sub: "https://v.example/s.vtt"}

func TestArguments(t *testing.T) {
	bare := model.Link{URL: "https://v.example/x.m3u8", HLS: true}
	for _, c := range []struct {
		player string
		link   model.Link
		pos    float64
		want   []string
	}{
		{"mpv", hls, 90, []string{"--referrer=https://r.example/", "--http-header-fields=Origin: https://r.example", "--audio-file=https://v.example/a.m3u8", "--sub-file=https://v.example/s.vtt", "--start=90.0", "--force-media-title=-x; rm Episode 1", "--input-ipc-server=/s", "https://v.example/x.m3u8"}},
		{"mpv", bare, 0, []string{"--referrer=", "--demuxer-lavf-format=hls", "--force-media-title=-x; rm Episode 1", "--input-ipc-server=/s", "https://v.example/x.m3u8"}},
		{"iina", hls, 90, []string{"--mpv-referrer=https://r.example/", "--mpv-http-header-fields=Origin: https://r.example", `--mpv-audio-files=https\://v.example/a.m3u8`, `--mpv-sub-files=https\://v.example/s.vtt`, "--mpv-start=90.0", "--no-stdin", "--keep-running", "--mpv-input-ipc-server=/s", "--mpv-force-media-title=-x; rm Episode 1", "https://v.example/x.m3u8"}},
		{"vlc", hls, 90, []string{"--http-referrer=https://r.example/", "--play-and-exit", "--start-time=90.0", "--meta-title=-x; rm Episode 1", "https://v.example/x.m3u8", ":input-slave=https://v.example/s.vtt#https://v.example/a.m3u8"}},
		{"vlc", bare, 0, []string{"--http-referrer=", "--play-and-exit", "--meta-title=-x; rm Episode 1", "https://v.example/x.m3u8"}},
		{"syncplay", hls, 0, []string{"https://v.example/x.m3u8", "--", "--referrer=https://r.example/", "--http-header-fields=Origin: https://r.example", "--audio-file=https://v.example/a.m3u8", "--sub-file=https://v.example/s.vtt", "--force-media-title=-x; rm Episode 1"}},
	} {
		got := arguments(server.External{Player: c.player, Link: c.link, Title: "-x; rm Episode 1", Pos: c.pos}, "/s", false)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.player, got, c.want)
		}
	}
	if a := arguments(server.External{Player: "iina", Link: hls}, "/s", true); slices.Contains(a, "--keep-running") {
		t.Error("--keep-running hangs when IINA is already open")
	}
}

func TestFollowsThePlayer(t *testing.T) {
	log := filepath.Join(t.TempDir(), "argv")
	t.Setenv("FAKE_PLAYER_LOG", log)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	type seen struct {
		state    string
		pos, dur float64
	}
	got := make(chan seen, 10)
	p := Players{Find: func(string) string { return self }}
	if err := p.Play(server.External{Player: "mpv", Link: hls, Title: "T Episode 1", Pos: 60, Report: func(s string, pos, dur float64) { got <- seen{s, pos, dur} }}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []seen{{"playing", 60, 0}, {"paused", 61.5, 1440}, {"closed", 61.5, 1440}} {
		select {
		case g := <-got:
			if g != want {
				why, _ := os.ReadFile(log + ".err")
				t.Fatalf("got %+v, want %+v. The player says: %s", g, want, why)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no %q report", want.state)
		}
	}
	argv, _ := os.ReadFile(log)
	_, rest, _ := strings.Cut(string(argv), "--input-ipc-server=")
	socket, _, _ := strings.Cut(rest, "\n")
	if host.OS == "windows" {
		socket = filepath.Join(os.TempDir(), filepath.Base(socket), "s")
	}
	for range 50 {
		if _, err := os.Stat(filepath.Dir(socket)); err != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the socket directory is still there")
}

func TestMissingPlayer(t *testing.T) {
	p := Players{Find: func(string) string { return "" }}
	if err := model.AsError(p.Play(server.External{Player: "vlc"})); err.Code != "no_player" {
		t.Error(err)
	}
	if err := model.AsError(p.Play(server.External{Player: "/bin/sh"})); err.Code != "bad_request" {
		t.Error(err)
	}
}
