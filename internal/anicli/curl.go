package anicli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"serifu/internal/host"
)

// Serifu also stands where ani-cli looks for curl. What goes to its source goes to the real curl, by
// way of the pages kept from earlier runs. The playlists of the servers are not fetched at all:
// ani-cli reads them one after another, and the relay is about to read them all at once.

const (
	curlFile  = "curl.json"
	siteFile  = "site"  // the host of the run's first request
	stoodFile = "stood" // there once an answer was not the real thing
	pageFile  = "page-" // and a number: the command line and the answer of each request to the site
	keptFile  = "kept-" // and the command line: an answer from an earlier run, good for one request
	keepFirst = 2       // the search and the episode list
	maxPage   = 4 << 20 // of one kept answer
	lone      = "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\nx\n#EXT-X-ENDLIST\n"
)

// curlNames is where ani-cli 5.2.4 looks, for a script that does not say.
var curlNames = []string{"curl_firefox135", "curl_chrome136", "curl_chrome116", "curl_ff117", "curl"}

var curlRe = regexp.MustCompile(`dep_ch_failover "([\w.,-]*\bcurl[\w.,-]*)"`)

// curls finds the real programs behind the names a script may call curl by.
func curls(script []byte, path string) map[string]string {
	names := curlNames
	if m := curlRe.FindSubmatch(script); m != nil {
		names = strings.Split(string(m[1]), ",")
	}
	real := map[string]string{}
	for _, n := range names {
		if n == "" || slices.Contains(bridgeNames, n) {
			continue
		}
		if p := host.Find(n, filepath.SplitList(path)); p != "" {
			real[n] = p
		}
	}
	return real
}

// errand is what a run tells its stand-ins for curl.
type errand struct {
	Real   map[string]string `json:"real"`             // name → the program that would have been found, "" when that is us
	Plain  bool              `json:"plain,omitempty"`  // only do what curl would
	Stand  bool              `json:"stand,omitempty"`  // answer for the servers
	Tell   string            `json:"tell,omitempty"`   // and tell of them at this address
	Secret string            `json:"secret,omitempty"` // after saying this
	Skip   []string          `json:"skip,omitempty"`   // hosts of servers that are to look dead
}

// request is a curl command line that does nothing but fetch one address and print it.
type request struct {
	url  *url.URL
	tip  tip
	data bool   // it carries a query of its own
	tail string // what to print after the answer
}

// parseCurl reads a command line. ok is false for anything more than that.
func parseCurl(args []string) (r request, ok bool) {
	o, err := readCurl(args)
	if err != nil || o.url == nil {
		return r, false
	}
	r = request{url: o.url, tip: tip{URL: o.raw, Agent: o.head.Get("User-Agent"), Referer: o.head.Get("Referer"), Origin: o.head.Get("Origin")},
		data: len(o.data) > 0, tail: o.tail}
	return r, o.simple && o.method == "" && (o.get || !r.data)
}

const codeVar = "%{http_code}"

// status reads the HTTP status out of what curl printed, when the command line asked for it at the end.
func (r request) status(out []byte) string {
	if !strings.HasSuffix(r.tail, codeVar) || len(out) < 3 {
		return ""
	}
	return string(out[len(out)-3:])
}

// standIn is the answer for a server: a playlist without variants, which ani-cli passes on as it is.
func (r request) standIn() (string, bool) {
	tail := strings.ReplaceAll(r.tail, codeVar, "200")
	plain := !strings.ContainsAny(tail, `%\@`)
	return lone + tail, plain && !r.data && strings.Contains(strings.ToLower(r.url.EscapedPath()+"?"+r.url.RawQuery), ".m3u8")
}

// caller is whoever asks for a page: until when, and in which folder. "" is the one this process is in.
type caller struct {
	ctx    context.Context
	at     string
	within bool // the script runs in this process, and we are not one of its own
}

// curl answers in the place of the program called name.
func (c caller) curl(dir, name string, args []string, out, errs io.Writer) int {
	var e errand
	data, err := os.ReadFile(filepath.Join(dir, curlFile))
	if err == nil {
		err = json.Unmarshal(data, &e)
	}
	real, known := e.Real[name]
	if err != nil || !known {
		fmt.Fprintln(errs, "serifu: there is no "+name+" to stand in for")
		return 127
	}
	if e.Plain {
		return c.become(dir, real, name, args, out, errs)
	}
	r, ok := parseCurl(args)
	host := ""
	if ok {
		host = r.url.Host
	}
	switch site, first := c.siteOf(dir, host); {
	case !ok || site == "":
	case !first && host != site && len(e.Skip) > 0:
		return c.pass(dir, real, name, args, host, e.Skip, out, errs)
	case !first && host != site:
		if body, plain := r.standIn(); e.Stand && plain && mark(dir, stoodFile) == nil {
			r.tip.tell(e.Tell, e.Secret)
			io.WriteString(out, body)
			return 0
		}
	default:
		return c.ask(dir, real, name, args, r, out, errs)
	}
	return c.become(dir, real, name, args, out, errs)
}

// pass gets a server's playlist for ani-cli, unless the server or the video in it is on one of the hosts
// to skip. ani-cli then goes on without that server.
func (c caller) pass(dir, real, name string, args []string, host string, skip []string, out, errs io.Writer) int {
	const failed = 22 // what curl says of an HTTP error
	if slices.Contains(skip, host) {
		return failed
	}
	var body bytes.Buffer
	if code := c.through(dir, real, name, args, &body, errs); code != 0 {
		return code
	}
	for _, h := range skip {
		if bytes.Contains(body.Bytes(), []byte("//"+h+"/")) {
			return failed
		}
	}
	out.Write(body.Bytes())
	return 0
}

// unlike is set once the real curl got a page that we didn't. From then on it is asked at once.
var unlike atomic.Bool

// through gets a page and returns what a shell would make of the end of curl. Within this process we ask
// ourselves, because the connection then stays open for the next page, and only leave it to the real curl
// when that comes to nothing. One that acts as a browser is always better at it.
func (c caller) through(dir, real, name string, args []string, out, errs io.Writer) int {
	if real == "" {
		_, code := c.ownCurl(args, out, errs)
		return code
	}
	r, page := parseCurl(args)
	if !c.within || !page || host.Name(name) != "curl" || unlike.Load() {
		return c.program(dir, real, name, args, out, errs)
	}
	var body bytes.Buffer
	status, code := c.ownCurl(args, &body, io.Discard)
	if (code != 0 || status/100 != 2) && c.ctx.Err() == nil {
		body.Reset()
		if code = c.program(dir, real, name, args, &body, errs); code == 0 && strings.HasPrefix(r.status(body.Bytes()), "2") {
			slog.Info("the real curl gets further than ours", "status", status)
			unlike.Store(true)
		}
	}
	out.Write(body.Bytes())
	return code
}

// program runs the real one.
func (c caller) program(dir, real, name string, args []string, out, errs io.Writer) int {
	cmd := exec.CommandContext(c.ctx, real, args...)
	cmd.Args[0] = name
	cmd.Env = pastUs(dir)
	cmd.Stdout, cmd.Stderr = out, errs
	if c.within { // outside, the run that started us sees to it that nothing outlives it
		cmd.Dir = c.at
		return ended(errs, group(cmd))
	}
	cmd.Stdin = os.Stdin
	host.Quiet(cmd)
	return ended(errs, cmd.Run())
}

// group runs a program so that stopping it also stops what it has started.
func group(cmd *exec.Cmd) error {
	host.Group(cmd)
	cmd.WaitDelay = 2 * time.Second
	err := host.Start(cmd)
	if err == nil {
		err = cmd.Wait()
		host.EndGroup(cmd) // whatever it left running in the background
	}
	if errors.Is(err, exec.ErrWaitDelay) { // it ended well, and only a leftover held the pipes open
		return nil
	}
	return err
}

func ended(errs io.Writer, err error) int {
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return host.Exit(exit)
	case err != nil:
		fmt.Fprintln(errs, "serifu: "+err.Error())
		return 126
	}
	return 0
}

var naming sync.Mutex

// siteOf returns the host of the run's first request, which is ani-cli's source. It is "" when that
// request was not understood, and then nothing is stood in for.
func (c caller) siteOf(dir, host string) (site string, first bool) {
	naming.Lock() // for those of this process. The others have files to go by
	defer naming.Unlock()
	path := filepath.Join(dir, siteFile)
	if data, err := os.ReadFile(path); err == nil {
		return string(data), false
	}
	if c.within { // no others, and Android makes no links
		return host, os.WriteFile(path, []byte(host), 0o600) == nil
	}
	// Written aside and then linked, so that whoever finds it finds all of it.
	own := path + "." + strconv.Itoa(os.Getpid())
	if os.WriteFile(own, []byte(host), 0o600) == nil && os.Link(own, path) == nil {
		return host, true
	}
	data, _ := os.ReadFile(path)
	return string(data), false
}

func mark(dir, name string) error { return os.WriteFile(filepath.Join(dir, name), nil, 0o600) }

// sum names a command line. The same one gets the same page, and it holds the address, the search
// and the browser ani-cli claims to be.
func sum(name string, args []string) string {
	h := sha256.Sum256([]byte(name + "\x00" + strings.Join(args, "\x00")))
	return hex.EncodeToString(h[:16])
}

// ask gets a page from the source, or a kept one. The first pages of a run are left for the driver,
// which decides later whether they are worth keeping.
func (c caller) ask(dir, real, name string, args []string, r request, out, errs io.Writer) int {
	n, key := 1, sum(name, args)
	for ; ; n++ { // take the next number
		f, err := os.OpenFile(filepath.Join(dir, pageFile+strconv.Itoa(n)), os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			f.Close()
			break
		}
		if !errors.Is(err, fs.ErrExist) {
			return c.become(dir, real, name, args, out, errs)
		}
	}
	kept := filepath.Join(dir, keptFile+key)
	if data, err := os.ReadFile(kept); err == nil && os.Remove(kept) == nil {
		out.Write(data)
		return 0
	}
	if n > keepFirst {
		return c.become(dir, real, name, args, out, errs)
	}
	var body bytes.Buffer
	if code := c.through(dir, real, name, args, io.MultiWriter(out, &body), errs); code != 0 {
		return code
	}
	if code := r.status(body.Bytes()); len(code) == 3 && code[0] == '2' && body.Len() <= maxPage {
		_ = os.WriteFile(filepath.Join(dir, pageFile+strconv.Itoa(n)), append([]byte(key+"\n"), body.Bytes()...), 0o600)
	}
	return 0
}

// become leaves the rest to the real program, whose end is ours.
func (c caller) become(dir, real, name string, args []string, out, errs io.Writer) int {
	if real == "" || c.within { // this process is all of Serifu then, so nothing may take its place
		return c.through(dir, real, name, args, out, errs)
	}
	code, err := host.Become(real, append([]string{name}, args...), pastUs(dir))
	if err != nil {
		fmt.Fprintln(errs, "serifu: "+err.Error())
	}
	return code
}

// pastUs is the environment without our directory in PATH, so that a curl which is itself a script
// finds the real programs.
func pastUs(dir string) []string {
	env, bin := os.Environ(), binOf(dir)
	for i, e := range env {
		if name, path, _ := strings.Cut(e, "="); strings.EqualFold(name, "PATH") {
			dirs := slices.DeleteFunc(filepath.SplitList(path), func(d string) bool { return filepath.Clean(d) == filepath.Clean(bin) })
			env[i] = name + "=" + strings.Join(dirs, string(filepath.ListSeparator))
		}
	}
	return env
}
