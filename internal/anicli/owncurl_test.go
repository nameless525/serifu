package anicli

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"serifu/internal/host"
	"serifu/internal/relay"
)

func here(t *testing.T) caller { return caller{ctx: t.Context()} }

func website(t *testing.T, f http.HandlerFunc) string {
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	return s.URL
}

func TestReadCurl(t *testing.T) {
	line := func(s string) []string { return strings.Split(s, " ") }
	o, err := readCurl(append(line("-fsSL -A Agent/1 -e https://r.example/ -m10 --max-time 2.5 https://a.example/s.vtt?x=1 -o"), `C:\a b\x.vtt`, "-H", "Origin: https://r.example"))
	if err != nil || !o.fail || !o.follow || !o.talk || o.simple || o.limit != 2500*time.Millisecond || o.file != `C:\a b\x.vtt` || o.raw != "https://a.example/s.vtt?x=1" ||
		o.head.Get("User-Agent") != "Agent/1" || o.head.Get("Referer") != "https://r.example/" || o.head.Get("Origin") != "https://r.example" {
		t.Errorf("%+v %v", o, err)
	}
	o, err = readCurl([]string{"-sLw", " %{http_code}", "https://a.example/search", "--get", "--data-urlencode", "q=a+b & ü=c", "-d", "x=1", "--data-urlencode", "="})
	if err != nil || !o.simple || !o.get || strings.Join(o.data, "&") != "q=a%2Bb%20%26%20%C3%BC%3Dc&x=1&" || o.tail != " %{http_code}" {
		t.Errorf("%+v %v", o, err)
	}
	for _, bad := range []string{"-K file https://a.example/", "-m", "-m x https://a.example/", "-m NaN https://a.example/", "-H @file https://a.example/", "-d @file https://a.example/",
		"--data-urlencode q@file https://a.example/", "-b jar https://a.example/", "file:///etc/passwd", "https://a.example/ https://b.example/", "-T x", "--upload-file x"} {
		if o, err := readCurl(line(bad)); err == nil {
			t.Errorf("%s: %+v", bad, o)
		}
	}
}

// Only what needs no server on this computer, because our curl refuses those like the relay does.
func TestOwnCurlRefusesThisComputer(t *testing.T) {
	asked := false
	site := website(t, func(http.ResponseWriter, *http.Request) { asked = true })
	for _, u := range []string{site, "http://localhost" + site[strings.LastIndex(site, ":"):], "http://10.0.0.1/", "http://169.254.169.254/"} {
		var out, errs bytes.Buffer
		if code := here(t).ownCurl([]string{"-sSL", "-w", " %{http_code}", u}, &out, &errs); code != curlConnect || out.String() != " 000" || errs.Len() == 0 {
			t.Errorf("%s: %d %q %q", u, code, out.String(), errs.String())
		}
	}
	if asked {
		t.Error("it went there")
	}
	var out, errs bytes.Buffer
	if code := here(t).ownCurl([]string{"-s", "http://no.such.host.invalid/"}, &out, &errs); code != curlName || out.Len()+errs.Len() != 0 {
		t.Errorf("%d %q %q", code, out.String(), errs.String())
	}
	if code := here(t).ownCurl([]string{"--nonsense"}, &out, &errs); code != curlUsage {
		t.Error(code)
	}
}

// The best judge of what curl does is curl.
func TestOwnCurlIsLikeCurl(t *testing.T) {
	real := host.Find("curl", host.SearchDirs())
	if real == "" {
		t.Skip("there is no curl to compare with")
	}
	was := curlTransport
	curlTransport = func() *http.Transport { return relay.Transport(true) }
	t.Cleanup(func() { curlTransport = was })
	site := website(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/moved":
			http.Redirect(w, r, "/echo?moved", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/bad":
			http.Error(w, "no such thing", 404)
		case "/slow":
			w.Write([]byte("half"))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "/short":
			w.Header().Set("Content-Length", "100")
			w.Write([]byte("only this"))
		default:
			h := r.Header
			io.WriteString(w, strings.Join([]string{r.Method, r.URL.String(), h.Get("User-Agent"), h.Get("Referer"), h.Get("Origin"), h.Get("Accept"), h.Get("Accept-Encoding"), h.Get("Content-Type"), h.Get("Cookie"), string(body)}, "|"))
		}
	})
	dir := t.TempDir()
	const w = " %{http_code}"
	for _, args := range [][]string{
		{"-sL", "-A", "Agent/1", "--max-time", "10", "-w", w, "/echo", "--get", "--data-urlencode", "q=Kaguya-sama:+Love/War? (ü)"},
		{"-sL", "-A", "Agent/1", "-w", w, "-H", "Origin: https://o.example", "-H", "Referer: https://r.example/", "/echo?ep=1"},
		{"-s", "-A", "a", "-G", "/echo?x=1", "--data", "q=a+b"},
		{"-s", "-A", "a", "/echo", "-d", "a=1", "-d", "b=2", "-b", "c=1"},
		{"-s", "-A", "a", "-X", "PUT", "/echo"},
		{"-sL", "-A", "a", "-w", w, "/moved"},
		{"-s", "-A", "a", "-w", w + "\\n", "/moved"},
		{"-sL", "-w", w, "/bad"},
		{"-fsSL", "-w", w, "/bad"},
		{"--fail-with-body", "-s", "-w", w, "/bad"},
		{"-s", "--max-time", "0.3", "-w", w, "/slow"},
		{"-s", "-w", w, "/short"},
		{"-fsSL", "-A", "Agent/1", "-e", "https://r.example/", "-H", "Origin: https://o.example", "--max-time", "10", "/echo", "-o", filepath.Join(dir, "Söng 1.vtt")},
		{"-fsSL", "/echo", "-o", filepath.Join(dir, "no", "such", "folder")},
		{"-sL", "/loop"},
	} {
		for i, a := range args {
			if strings.HasPrefix(a, "/") && !strings.HasPrefix(a, dir) {
				args[i] = site + a
			}
		}
		result := func(out string) string { // with what is in the file, and either way of writing a space
			data, _ := os.ReadFile(filepath.Join(dir, "Söng 1.vtt"))
			os.Remove(filepath.Join(dir, "Söng 1.vtt"))
			return strings.NewReplacer("%20", "+", "%2B", "+").Replace(strings.ToLower(out + string(data)))
		}
		data, err := exec.Command(real, args...).Output()
		code := 0
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
		want := result(string(data))
		var out, errs bytes.Buffer
		got := here(t).ownCurl(args, &out, &errs)
		if have := result(out.String()); got != code || have != want {
			t.Errorf("%q\n got %d %q\nwant %d %q", args, got, have, code, want)
		}
		if strings.Contains(args[0], "S") != (errs.Len() > 0) && code != 0 {
			t.Errorf("%q said %q", args, errs.String())
		}
	}
}
