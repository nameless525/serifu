// Package doctor finds the programs Serifu works with, and can fetch its own copy of ani-cli.
package doctor

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"serifu/internal/anicli"
	"serifu/internal/fsx"
	"serifu/internal/model"
)

const officialScript = "https://raw.githubusercontent.com/pystardust/ani-cli/master/ani-cli"

type Doctor struct {
	Dir      string        // our own copy of ani-cli goes in here
	Flag     string        // --ani-cli
	Setting  func() string // the path in settings
	Source   string        // where the official script is; tests replace it
	OnChange func(model.Doctor)

	mu   sync.Mutex
	last model.Doctor
}

type spec struct {
	id, name, need, why string
	names               []string // executables to look for
	apps                []string // and full paths on a Mac
	version             []string // arguments that print the version
	brew, apt           string
}

var specs = []spec{
	{id: "ani-cli", name: "ani-cli", need: "required", why: "Finds the video. Nothing plays without it.",
		brew: "brew tap pystardust/ani-cli https://github.com/pystardust/ani-cli.git && brew trust pystardust/ani-cli && brew install ani-cli"},
	{id: "mpv", name: "mpv", need: "optional", why: "Plays outside the browser and keeps your place.", names: []string{"mpv"},
		apps: []string{"/Applications/mpv.app/Contents/MacOS/mpv"}, version: []string{"--version"}, brew: "brew install mpv", apt: "sudo apt install mpv"},
	{id: "iina", name: "IINA", need: "optional", why: "Plays outside the browser and keeps your place.", names: []string{"iina", "iina-cli"},
		apps: []string{"/Applications/IINA.app/Contents/MacOS/iina-cli"}, brew: "brew install --cask iina"},
	{id: "vlc", name: "VLC", need: "optional", why: "Plays outside the browser.", names: []string{"vlc"},
		apps: []string{"/Applications/VLC.app/Contents/MacOS/VLC"}, brew: "brew install --cask vlc", apt: "sudo apt install vlc"},
	{id: "syncplay", name: "Syncplay", need: "optional", why: "Watches in step with friends.", names: []string{"syncplay"},
		apps: []string{"/Applications/Syncplay.app/Contents/MacOS/syncplay"}, brew: "brew install --cask syncplay", apt: "sudo apt install syncplay"},
	{id: "ffmpeg", name: "ffmpeg", need: "downloads", why: "Puts downloads together.", names: []string{"ffmpeg", "ffmpeg9", "ffmpeg8", "ffmpeg7"},
		version: []string{"-version"}, brew: "brew install ffmpeg", apt: "sudo apt install ffmpeg"},
	{id: "yt-dlp", name: "yt-dlp", need: "optional", why: "Makes downloads faster.", names: []string{"yt-dlp"},
		version: []string{"--version"}, brew: "brew install yt-dlp", apt: "sudo apt install yt-dlp"},
	{id: "curl-impersonate", name: "curl-impersonate", need: "optional", why: "Helps when the source blocks ani-cli.",
		names: []string{"curl_firefox135", "curl_chrome136", "curl_chrome116", "curl_ff117"}, brew: "brew install curl-impersonate"},
}

func look(names, apps []string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			if p, err = filepath.Abs(p); err == nil {
				return p
			}
		}
		for _, d := range anicli.ExtraDirs {
			if p := filepath.Join(d, n); isFile(p) {
				return p
			}
		}
	}
	for _, p := range apps {
		if isFile(p) {
			return p
		}
	}
	return ""
}

func isFile(p string) bool {
	i, err := os.Stat(p)
	return err == nil && i.Mode().IsRegular()
}

func (d *Doctor) own() string { return filepath.Join(d.Dir, "ani-cli") }

// AniCli is the ani-cli to run: the one asked for, else the newer of the system's and our own.
func (d *Doctor) AniCli() string {
	for _, p := range []string{d.Flag, d.Setting()} {
		if p != "" {
			if p, err := filepath.Abs(p); err == nil && isFile(p) {
				return p
			}
		}
	}
	system, own := look([]string{"ani-cli"}, nil), d.own()
	if !isFile(own) {
		return system
	}
	if system == "" {
		return own
	}
	a, _ := anicli.Script(system)
	b, _ := anicli.Script(own)
	if newer(b, a) {
		return own
	}
	return system
}

// newer compares versions number by number.
func newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(x), len(y)) {
		var m, n int
		if i < len(x) {
			m, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			n, _ = strconv.Atoi(y[i])
		}
		if m != n {
			return m > n
		}
	}
	return false
}

// Tool finds a program by its id in the contract, "" when it is missing.
func (d *Doctor) Tool(id string) string {
	if id == "ani-cli" {
		return d.AniCli()
	}
	for _, s := range specs {
		if s.id == id {
			if runtime.GOOS != "darwin" {
				s.apps = nil
			}
			return look(s.names, s.apps)
		}
	}
	return ""
}

// scan looks for everything. Asking programs for their version is slow, so that is optional.
func (d *Doctor) scan(ctx context.Context, versions bool) model.Doctor {
	out := model.Doctor{Tools: make([]model.Tool, len(specs)), CheckedAt: time.Now().Unix()}
	var wg sync.WaitGroup
	for i, s := range specs {
		t := &out.Tools[i]
		*t = model.Tool{ID: s.id, Name: s.name, Need: s.need, Why: s.why, Path: d.Tool(s.id)}
		t.Found = t.Path != ""
		if runtime.GOOS == "darwin" {
			t.Install = s.brew
		} else {
			t.Install = s.apt
		}
		if s.id == "ani-cli" {
			t.Version, _ = anicli.Script(t.Path)
			t.Managed = true
			out.Ready = t.Found
		} else if versions && t.Found && s.version != nil {
			wg.Go(func() { t.Version = askVersion(ctx, t.Path, s.version) })
		}
	}
	wg.Wait()
	return out
}

var numberRe = regexp.MustCompile(`\d+(?:\.\d+)+`)

func askVersion(ctx context.Context, path string, args []string) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.WaitDelay = time.Second // a wrapper script's child may hold the pipe after the script is gone
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	first, _, _ := bytes.Cut(out, []byte("\n"))
	return string(numberRe.Find(first))
}

// Last is the most recent answer. The first is quick and leaves versions out.
func (d *Doctor) Last() model.Doctor {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.last.CheckedAt == 0 {
		d.last = d.scan(context.Background(), false)
	}
	return d.last
}

func (d *Doctor) Check(ctx context.Context) model.Doctor {
	now := d.scan(ctx, true)
	d.mu.Lock()
	changed := !slices.Equal(d.last.Tools, now.Tools)
	d.last = now
	d.mu.Unlock()
	if changed && d.OnChange != nil {
		d.OnChange(now)
	}
	return now
}

// Install fetches the official script into our own directory, or updates that copy.
func (d *Doctor) Install(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", cmp.Or(d.Source, officialScript), nil)
	if err != nil {
		return err
	}
	failed := func(err error) error {
		return model.Err("offline", "ani-cli couldn't be fetched from GitHub.", "Check your connection, or install it yourself. "+err.Error())
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return failed(errors.New("GitHub did not answer."))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return failed(fmt.Errorf("GitHub answered %d.", resp.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
	if err != nil {
		return failed(errors.New("The connection dropped."))
	}
	if len(data) > 1<<20 || !bytes.HasPrefix(data, []byte("#!/bin/sh")) || !bytes.Contains(data, []byte("\nversion_number=\"")) {
		return failed(errors.New("What arrived was not ani-cli."))
	}
	return fsx.WriteAtomic(d.own(), data, 0o755)
}
