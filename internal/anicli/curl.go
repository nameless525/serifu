package anicli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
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
		for _, dir := range filepath.SplitList(path) {
			p := filepath.Join(dir, n)
			if i, err := os.Stat(p); filepath.IsAbs(p) && err == nil && i.Mode().IsRegular() && i.Mode()&0o111 != 0 {
				real[n] = p
				break
			}
		}
	}
	return real
}

// errand is what a run tells its stand-ins for curl.
type errand struct {
	Real  map[string]string `json:"real"`  // name → the program that would have been found
	Stand bool              `json:"stand"` // answer for the servers
	Tell  bool              `json:"tell"`  // and tell of them on the pipe
	Skip  []string          `json:"skip"`  // hosts of servers that are to look dead
}

// tip is one line on that pipe: a server ani-cli is about to list.
type tip struct {
	URL     string `json:"url"`
	Agent   string `json:"agent"`
	Referer string `json:"referer"`
	Origin  string `json:"origin"`
}

const tellTo = 3 // the number of the pipe, the first after stderr

// request is a curl command line that does nothing but fetch one address and print it.
type request struct {
	url  *url.URL
	tip  tip
	data bool   // it carries a query of its own
	tail string // what to print after the answer
}

// parseCurl reads a command line. ok is false for anything it does not know in full.
func parseCurl(args []string) (r request, ok bool) {
	get := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "-s", "-S", "-L", "-sL", "-Ls", "-sS", "-sSL", "--silent", "--show-error", "--location", "--compressed":
			continue
		case "-G", "--get":
			get = true
			continue
		}
		if !strings.HasPrefix(a, "-") {
			u, err := url.Parse(a)
			if r.url != nil || err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
				return r, false
			}
			r.url, r.tip.URL = u, a
			continue
		}
		if i++; i == len(args) {
			return r, false
		}
		switch a {
		case "-m", "--max-time", "--connect-timeout":
		case "-A", "--user-agent":
			r.tip.Agent = args[i]
		case "-e", "--referer":
			r.tip.Referer = args[i]
		case "-H", "--header":
			if strings.HasPrefix(args[i], "@") { // a file
				return r, false
			}
			switch name, value, _ := strings.Cut(args[i], ":"); strings.ToLower(name) {
			case "referer":
				r.tip.Referer = strings.TrimSpace(value)
			case "origin":
				r.tip.Origin = strings.TrimSpace(value)
			}
		case "-w", "--write-out":
			r.tail = args[i]
		case "-d", "--data", "--data-urlencode":
			if name, _, _ := strings.Cut(args[i], "="); strings.Contains(name, "@") { // a file
				return r, false
			}
			r.data = true
		default:
			return r, false
		}
	}
	return r, r.url != nil && (get || !r.data)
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

// curl answers in the place of the program called name.
func curl(dir, name string, args []string, out, errs io.Writer) int {
	var e errand
	data, err := os.ReadFile(filepath.Join(dir, curlFile))
	if err != nil || json.Unmarshal(data, &e) != nil || e.Real[name] == "" {
		fmt.Fprintln(errs, "serifu: there is no "+name+" to stand in for")
		return 127
	}
	real := e.Real[name]
	r, ok := parseCurl(args)
	host := ""
	if ok {
		host = r.url.Host
	}
	switch site, first := siteOf(dir, host); {
	case !ok || site == "":
	case !first && host != site && len(e.Skip) > 0:
		return pass(dir, real, name, args, host, e.Skip, out, errs)
	case !first && host != site:
		if body, plain := r.standIn(); e.Stand && plain && mark(dir, stoodFile) == nil {
			if line, err := json.Marshal(r.tip); e.Tell && err == nil {
				_, _ = os.NewFile(tellTo, "").Write(append(line, '\n'))
			}
			io.WriteString(out, body)
			return 0
		}
	default:
		return ask(dir, real, name, args, r, out, errs)
	}
	return become(dir, real, name, args, errs)
}

// pass gets a server's playlist for ani-cli, unless the server or the video in it is on one of the hosts
// to skip. ani-cli then goes on without that server.
func pass(dir, real, name string, args []string, host string, skip []string, out, errs io.Writer) int {
	const failed = 22 // what curl says of an HTTP error
	if slices.Contains(skip, host) {
		return failed
	}
	var body bytes.Buffer
	if code := through(dir, real, name, args, &body, errs); code != 0 {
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

// through runs the real program and returns what a shell would make of its end.
func through(dir, real, name string, args []string, out, errs io.Writer) int {
	cmd := exec.Command(real, args...)
	cmd.Args[0] = name
	cmd.Env = pastUs(dir)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, out, errs
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return exit.ExitCode()
	case err != nil:
		fmt.Fprintln(errs, "serifu: "+err.Error())
		return 126
	}
	return 0
}

// siteOf returns the host of the run's first request, which is ani-cli's source. It is "" when that
// request was not understood, and then nothing is stood in for.
func siteOf(dir, host string) (site string, first bool) {
	path := filepath.Join(dir, siteFile)
	if data, err := os.ReadFile(path); err == nil {
		return string(data), false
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
func ask(dir, real, name string, args []string, r request, out, errs io.Writer) int {
	n, key := 1, sum(name, args)
	for ; ; n++ { // take the next number
		f, err := os.OpenFile(filepath.Join(dir, pageFile+strconv.Itoa(n)), os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			f.Close()
			break
		}
		if !errors.Is(err, fs.ErrExist) {
			return become(dir, real, name, args, errs)
		}
	}
	kept := filepath.Join(dir, keptFile+key)
	if data, err := os.ReadFile(kept); err == nil && os.Remove(kept) == nil {
		out.Write(data)
		return 0
	}
	if n > keepFirst {
		return become(dir, real, name, args, errs)
	}
	var body bytes.Buffer
	if code := through(dir, real, name, args, io.MultiWriter(out, &body), errs); code != 0 {
		return code
	}
	if code := r.status(body.Bytes()); len(code) == 3 && code[0] == '2' && body.Len() <= maxPage {
		_ = os.WriteFile(filepath.Join(dir, pageFile+strconv.Itoa(n)), append([]byte(key+"\n"), body.Bytes()...), 0o600)
	}
	return 0
}

// become turns this process into the real program. It only returns when that fails.
func become(dir, real, name string, args []string, errs io.Writer) int {
	syscall.CloseOnExec(tellTo)
	err := syscall.Exec(real, append([]string{name}, args...), pastUs(dir))
	fmt.Fprintln(errs, "serifu: "+err.Error())
	return 126
}

// pastUs is the environment without our directory in PATH, so that a curl which is itself a script
// finds the real programs.
func pastUs(dir string) []string {
	env := os.Environ()
	for i, e := range env {
		if path, ok := strings.CutPrefix(e, "PATH="); ok {
			env[i] = "PATH=" + strings.TrimPrefix(path, filepath.Join(dir, binDir)+":")
		}
	}
	return env
}
