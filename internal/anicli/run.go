package anicli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"serifu/internal/host"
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
	title  string   // and what it calls that show
	err    *model.Error
	pages  [keepFirst]page // what the source answered to the first requests, when that may be kept
	old    bool            // one of its pages was from earlier
	stood  bool            // the servers were not really asked
}

type runArgs struct {
	query  string
	want   want
	mode   model.Mode
	flags  []string
	env    []string
	lines  func(string) // called with each line of output as it comes
	quick  bool         // stand in for curl, even when there is one
	fetch  bool         // and for yt-dlp, see manners
	ffmpeg string       // the real one, "" when there is none
	shed   string       // where stand-ins are kept from run to run, see stands
	calm   bool         // the server has refused before
	skip   []string     // hosts of servers that are not to be listed. Needs quick
	asked  *string      // is told the host yt-dlp fetched from, or nil
	stand  bool         // and answer for the servers
	pages  []page       // and for the source, once each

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
	names := slices.Clone(bridgeNames)
	if host.Find(tput, filepath.SplitList(searchPath())) == "" {
		names = append(names, tput)
	}
	if a.fetch {
		more, err := a.fetching(dir, script)
		if err != nil {
			return nil, err
		}
		names = append(names, more...)
	}
	tell := &telephone{spotted: a.spotted}
	if a.stand && a.spotted != nil {
		if err := tell.open(); err != nil {
			return nil, err
		}
		defer tell.close()
	}
	more, err := a.standIn(dir, script, tell)
	if err != nil {
		return nil, err
	}
	bin, err := stands(self, dir, a.shed, append(names, more...))
	if err != nil {
		return nil, err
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
	name, args, err := command(script, args)
	if err != nil {
		return nil, model.Err("no_ani_cli", "ani-cli can't be started.", err.Error())
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(environ(bin),
		"ANI_CLI_MENU="+filepath.Join(bin, bridgeName+host.Exe),
		"ANI_CLI_HIST_DIR="+dir,
		"ANI_CLI_LOG=0",
		"TERM=xterm",
		runEnv+"="+dir,
		binEnv+"="+bin,
	)
	cmd.Env = append(cmd.Env, a.env...)
	host.Group(cmd) // so that stopping it also stops the curl or ffmpeg it is waiting for
	cmd.WaitDelay = 2 * time.Second
	stdout, stderr := &capture{lines: a.lines}, &capture{lines: a.lines}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err = host.Start(cmd); err == nil {
		err = cmd.Wait()
		host.EndGroup(cmd) // whatever it left running in the background
	}
	tell.close()
	if a.asked != nil {
		host, _ := os.ReadFile(filepath.Join(dir, askedFile))
		*a.asked = string(host)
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
			o.id, o.title = h[len(h)-1].ID, h[len(h)-1].Title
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

// standIn returns the names under which we answer for curl, and leaves the stand-ins what they need.
func (a runArgs) standIn(dir, script string, tell *telephone) ([]string, error) {
	text, _ := os.ReadFile(script)
	e := errand{Real: curls(text, searchPath()), Plain: !a.quick, Stand: a.stand, Tell: tell.address(), Secret: tell.secret, Skip: a.skip}
	if len(e.Real) == 0 {
		e.Real["curl"] = "" // then it is us, all the way
	} else if !a.quick {
		return nil, nil
	}
	data, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, curlFile), data, 0o600); err != nil {
		return nil, err
	}
	for _, p := range a.pages {
		if err := os.WriteFile(filepath.Join(dir, keptFile+p.key), p.body, 0o600); err != nil {
			return nil, err
		}
	}
	return slices.Collect(maps.Keys(e.Real)), nil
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
		name, _, _ := strings.Cut(e, "=")
		if name = strings.ToUpper(name); !strings.HasPrefix(name, "ANI_CLI_") && name != "PATH" && name != "TERM" {
			env = append(env, e)
		}
	}
	return append(env, "PATH="+bin+string(filepath.ListSeparator)+searchPath(), "BB_GLOBBING=0") // or busybox would take a "?" in a title for a pattern
}

// searchPath is PATH, with the tools that came with Serifu in front.
func searchPath() string {
	return strings.Join(append(host.ToolDirs(), host.SearchDirs()...), string(filepath.ListSeparator))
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
	version = Version(data)
	if m := agentRe.FindSubmatch(data); m != nil {
		agent = string(m[1])
	}
	return version, agent
}

// Version reads the version out of the text of an ani-cli script.
func Version(script []byte) string {
	if m := versionRe.FindSubmatch(script); m != nil {
		return string(m[1])
	}
	return ""
}
