package anicli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"serifu/internal/model"
	"serifu/internal/store"
)

const maxOutput = 4 << 20

// outcome is everything one run left behind.
type outcome struct {
	links  []model.Link
	eps    []string
	menu   []string // the "N title" lines, empty when a lone result skipped the menu
	picked string   // the line the bridge chose
	id     int      // the AniList id ani-cli really picked, from its history
	err    *model.Error
	pages  [keepFirst]page // what the source answered to the first requests, when that may be kept
	old    bool            // one of its pages was from earlier
	stood  bool            // the servers were not really asked
}

type runArgs struct {
	query string
	want  want
	mode  model.Mode
	flags []string
	env   []string
	lines func(string) // called with each line of output as it comes
	quick bool         // stand in for curl
	fetch bool         // and for yt-dlp, see manners
	calm  bool         // the server has refused before
	skip  []string     // hosts of servers that are not to be listed. Needs quick
	asked *string      // is told the host yt-dlp fetched from, or nil
	stand bool         // and answer for the servers
	pages []page       // and for the source, once each

	spotted func(agent string, l model.Link) // hears of each server that was answered for, or nil
}

// run starts ani-cli once in a private directory of its own. The error is only for being stopped;
// what ani-cli itself complained about is in outcome.err.
func run(ctx context.Context, script string, a runArgs) (*outcome, error) {
	dir, err := os.MkdirTemp("", "serifu-run-") // 0700
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	bin := filepath.Join(dir, binDir)
	if err := os.Mkdir(bin, 0o700); err != nil {
		return nil, err
	}
	for _, n := range bridgeNames {
		if err := os.Symlink(self, filepath.Join(bin, n)); err != nil {
			return nil, err
		}
	}
	if a.fetch && lookIn(searchPath(), fetchName) != "" {
		if err := os.Symlink(self, filepath.Join(bin, fetchName)); err != nil {
			return nil, err
		}
		if a.calm {
			if err := mark(dir, calmFile); err != nil {
				return nil, err
			}
		}
	}
	if a.quick {
		if err := a.standIn(dir, self, script); err != nil {
			return nil, err
		}
	}
	w, err := json.Marshal(a.want)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, wantFile), w, 0o600); err != nil {
		return nil, err
	}

	args := append(slices.Clone(a.flags), cleanQuery(a.query))
	if a.mode == model.Dub {
		args = append(args, "--dub")
	}
	cmd := exec.CommandContext(ctx, script, args...)
	if i, err := os.Stat(script); err == nil && i.Mode()&0o111 == 0 {
		cmd = exec.CommandContext(ctx, "/bin/sh", append([]string{script}, args...)...)
	}
	cmd.Dir = dir
	cmd.Env = append(environ(bin),
		"ANI_CLI_MENU="+filepath.Join(bin, bridgeName),
		"ANI_CLI_HIST_DIR="+dir,
		"ANI_CLI_LOG=0",
		"TERM=xterm",
		runEnv+"="+dir,
	)
	cmd.Env = append(cmd.Env, a.env...)
	// Its own process group, so that stopping it also stops the curl or ffmpeg it is waiting for.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	stdout, stderr := &capture{lines: a.lines}, &capture{lines: a.lines}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	stop := func() {}
	if a.stand && a.spotted != nil {
		if stop, err = a.listen(cmd); err != nil {
			return nil, err
		}
	}
	err = cmd.Run()
	stop()
	if a.asked != nil {
		host, _ := os.ReadFile(filepath.Join(dir, askedFile))
		*a.asked = string(host)
	}
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // whatever it left running in the background
	}
	if errors.Is(err, exec.ErrWaitDelay) { // it ended well, and only a leftover held the pipes open
		err = nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return nil, model.Err("no_ani_cli", "ani-cli can't be started.", err.Error())
	}

	o := &outcome{links: parseLinks(stdout.String()), menu: readLines(dir, animeFile), eps: episodes(readLines(dir, epsFile))}
	if p := readLines(dir, pickFile); len(p) == 1 {
		o.picked = p[0]
	}
	if data, err := os.ReadFile(filepath.Join(dir, "ani-hsts")); err == nil {
		if h := store.ParseHistory(data); len(h) > 0 {
			o.id = h[len(h)-1].ID
			if len(o.eps) == 0 {
				o.eps = []string{h[len(h)-1].Ep} // a lone episode skips the menu
			}
		}
	}
	if a.quick {
		o.look(dir, a.pages)
	}
	if err != nil {
		o.err = explain(stderr.String())
	}
	return o, nil
}

// listen gives the stand-ins a pipe to tell of servers through. The returned function closes it.
func (a runArgs) listen(cmd *exec.Cmd) (stop func(), err error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.ExtraFiles = []*os.File{w} // number tellTo
	done := make(chan struct{})
	go func() {
		defer close(done)
		in := bufio.NewScanner(r)
		for n := 0; in.Scan() && n < maxLinks; n++ {
			var t tip
			if json.Unmarshal(in.Bytes(), &t) == nil && web(t.URL) != "" {
				a.spotted(t.Agent, model.Link{URL: t.URL, Referer: web(t.Referer), Origin: web(t.Origin), HLS: true})
			}
		}
		_, _ = io.Copy(io.Discard, r) // or a script that says too much would wait for ever
	}()
	return func() {
		w.Close()
		r.Close()
		<-done
	}, nil
}

// standIn puts us where ani-cli looks for curl.
func (a runArgs) standIn(dir, self, script string) error {
	text, _ := os.ReadFile(script)
	e := errand{Real: curls(text, searchPath()), Stand: a.stand, Tell: a.stand && a.spotted != nil, Skip: a.skip}
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, curlFile), data, 0o600); err != nil {
		return err
	}
	for _, p := range a.pages {
		if err := os.WriteFile(filepath.Join(dir, keptFile+p.key), p.body, 0o600); err != nil {
			return err
		}
	}
	for name := range e.Real {
		if err := os.Symlink(self, filepath.Join(dir, binDir, name)); err != nil {
			return err
		}
	}
	return nil
}

// look finds out what the stand-ins did. The last page a run asked for is never kept, because that
// is the episode's own and its links do not last.
func (o *outcome) look(dir string, given []page) {
	exists := func(name string) bool { _, err := os.Lstat(filepath.Join(dir, name)); return err == nil }
	o.stood = exists(stoodFile)
	for _, p := range given {
		o.old = o.old || p.old && !exists(keptFile+p.key)
	}
	for n := range o.pages {
		if !exists(pageFile + strconv.Itoa(n+2)) {
			break
		}
		data, _ := os.ReadFile(filepath.Join(dir, pageFile+strconv.Itoa(n+1)))
		if key, body, ok := bytes.Cut(data, []byte("\n")); ok {
			o.pages[n] = page{key: string(key), body: body}
		}
	}
}

// cleanQuery makes a title safe as an argument: ani-cli has no "--", so a leading dash must go.
func cleanQuery(s string) string {
	s = strings.TrimLeft(strings.Join(strings.Fields(s), " "), "- ")
	if s == "" {
		return "untitled"
	}
	return s
}

// environ is our own environment without the person's ani-cli settings, which could change the
// menu, the player or the output we rely on.
func environ(bin string) []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "ANI_CLI_") && !strings.HasPrefix(e, "PATH=") && !strings.HasPrefix(e, "TERM=") {
			env = append(env, e)
		}
	}
	return append(env, "PATH="+bin+":"+searchPath())
}

// searchPath is PATH with the directories a program started from the desktop often lacks.
func searchPath() string {
	path := os.Getenv("PATH")
	for _, d := range ExtraDirs {
		if !slices.Contains(filepath.SplitList(path), d) {
			path += ":" + d
		}
	}
	return path
}

// ExtraDirs are searched after PATH: a program started from the desktop often lacks them.
var ExtraDirs = extraDirs()

func extraDirs() []string {
	dirs := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if runtime.GOOS != "darwin" { // on a Mac each look into /home wakes the automounter, for 10 ms
		dirs = append(dirs, "/home/linuxbrew/.linuxbrew/bin")
	}
	return dirs
}

func readLines(dir, name string) []string {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || len(data) == 0 {
		return nil
	}
	return strings.Split(string(data), "\n")
}

// episodes drops anything that is not an episode number, and an absurd number of them.
func episodes(lines []string) []string {
	lines = slices.DeleteFunc(lines, func(l string) bool { return !model.ValidEp(l) })
	return lines[:min(len(lines), 5000)]
}

// capture keeps output up to a limit and passes on whole lines, where "\r" also ends a line
// because that is how progress is printed.
type capture struct {
	bytes.Buffer
	part  []byte
	lines func(string)
}

func (c *capture) Write(p []byte) (int, error) {
	if room := maxOutput - c.Len(); room > 0 {
		c.Buffer.Write(p[:min(len(p), room)])
	}
	if c.lines != nil {
		c.part = append(c.part, p...)
		for {
			i := bytes.IndexAny(c.part, "\r\n")
			if i < 0 {
				break
			}
			if i > 0 {
				c.lines(string(c.part[:i]))
			}
			c.part = c.part[i+1:]
		}
		if len(c.part) > 64<<10 {
			c.part = nil
		}
	}
	return len(p), nil
}

// ReadFrom hides bytes.Buffer's, which would bypass Write.
func (c *capture) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{c}, r)
}

var (
	agentRe   = regexp.MustCompile(`(?m)^agent="([^"$]+)"`)
	versionRe = regexp.MustCompile(`(?m)^version_number="([0-9][^"]*)"`)
)

// Script reads the version and User-Agent out of an ani-cli script without running it.
func Script(path string) (version, agent string) {
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return "", ""
	}
	if m := versionRe.FindSubmatch(data); m != nil {
		version = string(m[1])
	}
	if m := agentRe.FindSubmatch(data); m != nil {
		agent = string(m[1])
	}
	return version, agent
}
