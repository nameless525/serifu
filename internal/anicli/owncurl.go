package anicli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"serifu/internal/relay"
)

// Some systems have no curl, or a slow one. Then we are it, as far as ani-cli needs one.

// curlTransport is the same for every request, so that connections stay open from one page to the next.
// Tests replace it, to reach a server of their own.
var curlTransport = eachWay(false)

func eachWay(allowPrivate bool) func(unpack bool) *http.Transport {
	way := func(unpack bool) func() *http.Transport {
		return sync.OnceValue(func() *http.Transport {
			t := relay.Transport(allowPrivate)
			t.DisableCompression = !unpack
			return t
		})
	}
	plain, packed := way(false), way(true)
	return func(unpack bool) *http.Transport {
		if unpack {
			return packed()
		}
		return plain()
	}
}

// curlLine is what a command line of curl asks for.
type curlLine struct {
	url      *url.URL
	raw      string // the same as it was given
	head     http.Header
	data     []string // the parts of a query or a form
	get      bool     // data goes into the address
	method   string
	follow   bool
	fail     bool // an HTTP error is an error
	withBody bool // but what came with it is still printed
	talk     bool // say what went wrong
	unpack   bool
	limit    time.Duration
	file     string // where to write, "" to print
	tail     string // what to print afterwards
	simple   bool   // nothing but what ani-cli needs to read a page
}

// What curl says at its end.
const (
	curlUsage   = 2
	curlAddress = 3
	curlName    = 6
	curlConnect = 7
	curlShort   = 18
	curlHTTP    = 22
	curlWrite   = 23
	curlTime    = 28
	curlLoop    = 47
	curlReceive = 56
)

// readCurl reads a command line of curl. It takes no part of one that it doesn't know.
func readCurl(args []string) (o curlLine, err error) {
	o.head, o.simple = http.Header{}, true
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			if err := o.address(a); err != nil {
				return o, err
			}
			continue
		}
		flags := []string{a}
		if !strings.HasPrefix(a, "--") { // "-fsSL", or "-m10"
			flags = nil
			for j := 1; j < len(a); j++ {
				flags = append(flags, a[j:j+1])
				if strings.Contains(shortValues, a[j:j+1]) {
					if rest := a[j+1:]; rest != "" {
						args = append(args[:i+1:i+1], append([]string{rest}, args[i+1:]...)...)
					}
					break
				}
			}
		}
		for _, f := range flags {
			if o.flag(f) {
				continue
			}
			if i++; i == len(args) {
				return o, errors.New("option " + a + ": requires parameter")
			}
			if err := o.value(f, args[i]); err != nil {
				return o, err
			}
		}
	}
	return o, nil
}

const shortValues = "mAeHwdoXb"

func (o *curlLine) address(s string) error {
	u, err := url.Parse(s)
	if o.url != nil || err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return errors.New("one web address, please")
	}
	o.url, o.raw = u, s
	return nil
}

// flag takes an option that stands alone.
func (o *curlLine) flag(f string) bool {
	switch f {
	case "s", "--silent":
	case "S", "--show-error":
		o.talk = true
	case "L", "--location":
		o.follow = true
	case "G", "--get":
		o.get = true
	case "--compressed":
		o.unpack = true
	case "f", "--fail":
		o.fail, o.simple = true, false
	case "--fail-with-body":
		o.fail, o.withBody, o.simple = true, true, false
	default:
		return false
	}
	return true
}

// value takes an option and what comes after it.
func (o *curlLine) value(f, v string) error {
	switch f {
	case "m", "--max-time":
		s, err := strconv.ParseFloat(v, 64)
		if err != nil || !(s >= 0 && s < 1e6) {
			return errors.New("a time is in seconds")
		}
		o.limit = time.Duration(s * float64(time.Second))
	case "--connect-timeout": // ours is short enough
	case "A", "--user-agent":
		o.head.Set("User-Agent", v)
	case "e", "--referer":
		o.head.Set("Referer", v)
	case "H", "--header":
		name, text, ok := strings.Cut(v, ":")
		if strings.HasPrefix(v, "@") || !ok {
			return errors.New("that header is not one")
		}
		o.head.Set(strings.TrimSpace(name), strings.TrimSpace(text))
	case "w", "--write-out":
		o.tail = v
	case "d", "--data":
		if strings.HasPrefix(v, "@") {
			return errors.New("no files, please")
		}
		o.data = append(o.data, v)
	case "--data-urlencode":
		name, text, named := strings.Cut(v, "=")
		if strings.Contains(name, "@") {
			return errors.New("no files, please")
		}
		if !named {
			name, text = "", v
		}
		if text = strings.ReplaceAll(url.QueryEscape(text), "+", "%20"); name != "" {
			text = name + "=" + text
		}
		o.data = append(o.data, text)
	case "o", "--output":
		if o.simple = false; v != "-" {
			o.file = v
		}
	case "X", "--request":
		o.method, o.simple = v, false
	case "b", "--cookie":
		if !strings.Contains(v, "=") {
			return errors.New("no files, please")
		}
		o.head.Set("Cookie", v)
		o.simple = false
	default:
		return errors.New("option " + f + " is unknown to Serifu")
	}
	return nil
}

// ownCurl does what a command line asks for, as curl would. status is what the server said, or 0.
func (c caller) ownCurl(args []string, out, errs io.Writer) (status, code int) {
	o, err := readCurl(args)
	if o.file != "" && !filepath.IsAbs(o.file) {
		o.file = filepath.Join(c.at, o.file)
	}
	if err == nil && o.url == nil {
		err = errors.New("no address")
	}
	if err != nil {
		fmt.Fprintln(errs, "curl: "+err.Error())
		return 0, curlUsage
	}
	status, code, err = o.fetch(c.ctx, out)
	if err != nil && o.talk {
		fmt.Fprintf(errs, "curl: (%d) %v\n", code, err)
	}
	tail := strings.ReplaceAll(o.tail, codeVar, fmt.Sprintf("%03d", status))
	io.WriteString(out, strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\r`, "\r").Replace(tail))
	return status, code
}

func (o *curlLine) fetch(ctx context.Context, out io.Writer) (status, code int, err error) {
	if o.limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, o.limit)
		defer cancel()
	}
	u, data, method := *o.url, strings.Join(o.data, "&"), "GET"
	var body io.Reader
	if data != "" && o.get {
		u.RawQuery = strings.TrimPrefix(u.RawQuery+"&"+data, "&")
	} else if data != "" {
		method, body = "POST", strings.NewReader(data)
		if o.head.Get("Content-Type") == "" {
			o.head.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	}
	req, err := http.NewRequestWithContext(ctx, cmp.Or(o.method, method), u.String(), body)
	if err != nil {
		return 0, curlAddress, err
	}
	req.Header = o.head
	for name, v := range map[string]string{"Accept": "*/*", "User-Agent": "curl/8.0"} {
		if req.Header.Get(name) == "" {
			req.Header.Set(name, v)
		}
	}
	client := relay.Client(curlTransport(o.unpack))
	rules := client.CheckRedirect
	client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if !o.follow {
			return http.ErrUseLastResponse
		}
		if o.head.Get("Referer") == "" { // Go would say where it comes from, and curl doesn't
			r.Header.Del("Referer")
		}
		return rules(r, via)
	}
	resp, err := client.Do(req)
	if resp != nil { // also with a redirect it will not follow
		defer resp.Body.Close()
		status = resp.StatusCode
	}
	if err != nil {
		return status, whyNot(err, status), errors.Unwrap(err)
	}
	if o.fail && status >= 400 {
		if o.withBody {
			_, _ = io.Copy(out, resp.Body)
		}
		return status, curlHTTP, fmt.Errorf("The requested URL returned error: %d", status)
	}
	if o.file != "" {
		f, err := os.Create(o.file)
		if err != nil {
			return status, curlWrite, err
		}
		defer f.Close()
		out = f
	}
	if _, err := io.Copy(out, resp.Body); err != nil {
		var broken *os.PathError
		if errors.As(err, &broken) {
			return status, curlWrite, err
		}
		if code = whyNot(err, status); errors.Is(err, io.ErrUnexpectedEOF) {
			code = curlShort
		} else if code == curlConnect {
			code = curlReceive
		}
		return status, code, err
	}
	return status, 0, nil
}

func whyNot(err error, status int) int {
	var dns *net.DNSError
	var slow net.Error
	switch {
	case errors.As(err, &slow) && slow.Timeout():
		return curlTime
	case errors.As(err, &dns):
		return curlName
	case status >= 300 && status < 400:
		return curlLoop
	}
	return curlConnect
}
