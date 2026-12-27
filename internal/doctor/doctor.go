// Package doctor finds the programs Serifu works with, and can fetch its own copy of ani-cli.
package doctor

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"serifu/internal/anicli"
	"serifu/internal/ffmpeg"
	"serifu/internal/fsx"
	"serifu/internal/host"
	"serifu/internal/model"
)

const officialScript = "https://raw.githubusercontent.com/pystardust/ani-cli/master/ani-cli"

type Doctor struct {
	Dir      string                // our own copy of ani-cli goes in here
	Flag     string                // --ani-cli
	Settings func() model.Settings // nil when nobody can have set anything
	Source   string                // where the official script is; tests replace it
	OnChange func(model.Doctor)

	mu   sync.Mutex
	last model.Doctor
}

type spec struct {
	id, name, need, why string
	names               []string            // executables to look for
	apps                map[string][]string // and full paths, by system
	version             []string            // arguments that print the version
	install             map[string]string   // a command to copy, by system
	only                []string            // the systems it is for, all when empty
}

const brew, apt, winget = "darwin", "linux", "windows"

var specs = []spec{
	{id: "ani-cli", name: "ani-cli", need: "required", why: "Finds the video. Nothing plays without it.", install: map[string]string{
		brew: "brew tap pystardust/ani-cli https://github.com/pystardust/ani-cli.git && brew trust pystardust/ani-cli && brew install ani-cli"}},
	{id: "mpv", name: "mpv", need: "optional", why: "Plays outside the app and keeps your place.", names: []string{"mpv"}, version: []string{"--version"},
		apps: map[string][]string{
			"darwin": {"/Applications/mpv.app/Contents/MacOS/mpv"},
			"windows": {`${ProgramFiles}\mpv\mpv.exe`, `${ProgramFiles}\MPV Player\mpv.exe`, `${LocalAppData}\Programs\mpv\mpv.exe`,
				`${LocalAppData}\Microsoft\WinGet\Links\mpv.exe`, `${UserProfile}\scoop\apps\mpv\current\mpv.exe`},
		},
		install: map[string]string{brew: "brew install mpv", apt: "sudo apt install mpv", winget: "winget install shinchiro.mpv"}},
	{id: "iina", name: "IINA", need: "optional", why: "Plays outside the app and keeps your place.", names: []string{"iina", "iina-cli"}, only: []string{"darwin"},
		apps: map[string][]string{"darwin": {"/Applications/IINA.app/Contents/MacOS/iina-cli"}}, install: map[string]string{brew: "brew install --cask iina"}},
	{id: "vlc", name: "VLC", need: "optional", why: "Plays outside the app.", names: []string{"vlc"},
		apps: map[string][]string{
			"darwin":  {"/Applications/VLC.app/Contents/MacOS/VLC"},
			"windows": {`${ProgramFiles}\VideoLAN\VLC\vlc.exe`, `${ProgramFiles(x86)}\VideoLAN\VLC\vlc.exe`, `${UserProfile}\scoop\apps\vlc\current\vlc.exe`},
		},
		install: map[string]string{brew: "brew install --cask vlc", apt: "sudo apt install vlc", winget: "winget install VideoLAN.VLC"}},
	{id: "syncplay", name: "Syncplay", need: "optional", why: "Watches in step with friends.", names: []string{"syncplay"},
		apps: map[string][]string{
			"darwin":  {"/Applications/Syncplay.app/Contents/MacOS/syncplay"},
			"windows": {`${ProgramFiles(x86)}\Syncplay\Syncplay.exe`, `${ProgramFiles}\Syncplay\Syncplay.exe`},
		},
		install: map[string]string{brew: "brew install --cask syncplay", apt: "sudo apt install syncplay", winget: "winget install Syncplay.Syncplay"}},
	{id: "ffmpeg", name: "ffmpeg", need: "downloads", why: "Puts downloads together.", names: []string{"ffmpeg", "ffmpeg9", "ffmpeg8", "ffmpeg7"},
		version: []string{"-version"}, install: map[string]string{brew: "brew install ffmpeg", apt: "sudo apt install ffmpeg", winget: "winget install Gyan.FFmpeg"}},
	{id: "curl-impersonate", name: "curl-impersonate", need: "optional", why: "Helps when the source blocks ani-cli.", only: []string{"darwin", "linux"},
		names: []string{"curl_firefox135", "curl_chrome136", "curl_chrome116", "curl_ff117"}, install: map[string]string{brew: "brew install curl-impersonate"}},
}

func (s spec) here() bool {
	if host.OnPhone() { // nothing can be started, so only what is inside counts
		return s.id == "ani-cli" || s.id == "ffmpeg"
	}
	return len(s.only) == 0 || slices.Contains(s.only, host.OS)
}

func (s spec) look() string {
	if s.id == "ffmpeg" && ffmpeg.Linked() {
		return ffmpeg.Inside
	}
	dirs := append(host.ToolDirs(), host.SearchDirs()...)
	for _, n := range s.names {
		if p := host.Find(n, dirs); p != "" {
			return p
		}
	}
	for _, p := range s.apps[host.OS] {
		if p = expand(p); host.IsProgram(p) {
			return p
		}
	}
	return ""
}

// expand puts the environment into a path. "" when something in it is not known.
func expand(p string) string {
	known := true
	p = os.Expand(p, func(name string) string {
		v := os.Getenv(name)
		known = known && v != ""
		return v
	})
	if !known {
		return ""
	}
	return p
}

func isFile(p string) bool {
	i, err := os.Stat(p)
	return err == nil && i.Mode().IsRegular()
}

func (d *Doctor) own() string { return filepath.Join(d.Dir, "ani-cli") }

func (d *Doctor) settings() model.Settings {
	if d.Settings == nil {
		return model.Settings{}
	}
	return d.Settings()
}

// asked is the ani-cli that somebody chose, by flag or in the settings.
func (d *Doctor) asked() string {
	for _, p := range []string{d.Flag, d.settings().AniCliPath} {
		if p != "" {
			if p, err := filepath.Abs(p); err == nil && isFile(p) {
				return p
			}
		}
	}
	return ""
}

// ours are the copies that Serifu may replace with a newer one: what came with it, and its own.
func (d *Doctor) ours() (out []string) {
	for _, dir := range append(host.ToolDirs(), d.Dir) {
		if p := filepath.Join(dir, "ani-cli"); dir != "" && isFile(p) {
			out = append(out, p)
		}
	}
	return out
}

// AniCli is the ani-cli to run: the one asked for, else the newest of the system's and ours.
func (d *Doctor) AniCli() string {
	if p := d.asked(); p != "" {
		return p
	}
	all := d.ours()
	if host.OS != "windows" { // there, what goes by that name starts it with another shell
		if p := host.Find("ani-cli", host.SearchDirs()); p != "" {
			all = append([]string{p}, all...)
		}
	}
	best, version := "", ""
	for _, p := range all {
		if v, _ := anicli.Script(p); best == "" || newer(v, version) {
			best, version = p, v
		}
	}
	return best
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
		if s.id == id && s.here() {
			return s.look()
		}
	}
	return ""
}

// scan looks for everything. Asking programs for their version is slow, so that is optional.
func (d *Doctor) scan(ctx context.Context, versions bool) model.Doctor {
	mine := slices.DeleteFunc(slices.Clone(specs), func(s spec) bool { return !s.here() })
	out := model.Doctor{Tools: make([]model.Tool, len(mine)), CheckedAt: time.Now().Unix()}
	var wg sync.WaitGroup
	for i, s := range mine {
		t := &out.Tools[i]
		*t = model.Tool{ID: s.id, Name: s.name, Need: s.need, Why: s.why, Path: d.Tool(s.id), Install: s.install[host.OS]}
		t.Found = t.Path != ""
		t.Bundled = t.Found && (t.Path == ffmpeg.Inside || slices.Contains(host.ToolDirs(), filepath.Dir(t.Path)))
		if s.id == "ani-cli" {
			t.Version, _ = anicli.Script(t.Path)
			t.Managed = true
			t.Bundled = t.Bundled || t.Path == d.own() && len(d.ours()) > 1 // newer than the one that came along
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
	var out bytes.Buffer
	if path == ffmpeg.Inside {
		if code, err := ffmpeg.Run(ctx, path, args, nil, &out, nil); code != 0 || err != nil {
			return ""
		}
		return number(out.Bytes())
	}
	cmd := exec.CommandContext(ctx, path, args...)
	host.Group(cmd) // a wrapper script's child must not live on, nor hold the pipe
	defer host.EndGroup(cmd)
	cmd.WaitDelay = time.Second
	cmd.Stdout = &out
	if host.Start(cmd) != nil || cmd.Wait() != nil {
		return ""
	}
	return number(out.Bytes())
}

// number is the version in the first line of what a program said.
func number(said []byte) string {
	first, _, _ := bytes.Cut(said, []byte("\n"))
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
	data, err := d.fetch(ctx)
	if err != nil {
		return model.Err("offline", "ani-cli couldn't be fetched from GitHub.", "Check your connection, or install it yourself. "+err.Error())
	}
	if now := d.AniCli(); now != "" && !anicli.Fits(now, data) {
		return model.Err("no_ani_cli", "The newest ani-cli doesn't run on a phone yet.", "The one that came with Serifu stays.")
	}
	return fsx.WriteAtomic(d.own(), data, 0o755)
}

var errSilent = errors.New("GitHub did not answer.")

// fetch gets the official script, and makes sure that it is one.
func (d *Doctor) fetch(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", cmp.Or(d.Source, officialScript), nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, errSilent
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered %d.", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
	if err != nil {
		return nil, errors.New("The connection dropped.")
	}
	if len(data) > 1<<20 || !bytes.HasPrefix(data, []byte("#!/bin/sh")) || anicli.Version(data) == "" {
		return nil, errors.New("What arrived was not ani-cli.")
	}
	return data, nil
}

// ---- keeping our copy up to date

const (
	checkedFile = "checked" // its time says when GitHub was last asked
	daily       = 24 * time.Hour
	firstLook   = 20 * time.Second // after the start, which has better things to do
)

// Watch looks for everything at once, and then for newer versions of our ani-cli until ctx ends.
func (d *Doctor) Watch(ctx context.Context) {
	d.Check(ctx)
	for wait := firstLook; ; wait = time.Hour {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
		if d.renew(ctx) {
			d.Check(ctx)
		}
	}
}

// renew fetches a newer script when the one in use is ours to replace. When that doesn't work out,
// tomorrow is another day.
func (d *Doctor) renew(ctx context.Context) bool {
	stamp, now := filepath.Join(d.Dir, checkedFile), d.AniCli()
	if i, err := os.Stat(stamp); err == nil && time.Since(i.ModTime()).Abs() < daily {
		return false
	}
	if !d.settings().KeepAniCli || d.asked() != "" || !slices.Contains(d.ours(), now) {
		return false
	}
	data, err := d.fetch(ctx)
	if err == errSilent { // no network, so again in an hour
		return false
	}
	_ = fsx.WriteAtomic(stamp, nil, 0o600)
	old, _ := anicli.Script(now)
	if err == nil && newer(anicli.Version(data), old) && !anicli.Fits(now, data) {
		err = errors.New("the newer one needs programs that this device doesn't have")
	}
	if err == nil && newer(anicli.Version(data), old) {
		if err = fsx.WriteAtomic(d.own(), data, 0o755); err == nil {
			slog.Info("fetched a newer ani-cli", "version", anicli.Version(data), "instead of", old)
			return true
		}
	}
	if err != nil {
		slog.Info("ani-cli stays as it is", "err", err)
	}
	return false
}
