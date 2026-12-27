package phone

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"serifu/internal/host"
	"serifu/internal/model"
)

func TestMain(m *testing.M) {
	for _, v := range []string{"HTTP_PROXY", "HTTPS_PROXY"} { // nothing here may reach the network
		os.Setenv(v, "http://127.0.0.1:1")
	}
	os.Exit(m.Run())
}

func TestPhone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("not a phone: the log can't be deleted while it is open, and paths look different")
	}
	dir := t.TempDir()
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	c := Config{State: filepath.Join(dir, "state"), Tools: filepath.Join(dir, "tools"), Videos: filepath.Join(dir, "videos"),
		Pictures: filepath.Join(dir, "pictures"), Temp: filepath.Join(dir, "temp"), Name: "This tablet", Zone: "Asia/Tokyo", Port: -1, Version: "1"}
	os.MkdirAll(filepath.Join(c.Temp, "serifu-run-1"), 0o700)
	os.MkdirAll(c.Tools, 0o700)
	os.WriteFile(filepath.Join(c.Tools, "ani-cli"), []byte("#!/bin/sh\nversion_number=\"5.2.4\"\n"), 0o600)

	p := New()
	if _, err := p.Start(Config{}); err == nil {
		t.Error("started nowhere")
	}
	address, err := p.Start(c)
	if err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(c.Temp, "*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	if time.Local.String() != "Asia/Tokyo" || !host.OnPhone() || host.Computer() != "This tablet" {
		t.Error(time.Local, host.Computer())
	}

	base, _, _ := strings.Cut(address, "/?")
	ask := func(c *http.Client, path string) (int, string) {
		resp, err := c.Get(base + path)
		if err != nil {
			return 0, err.Error()
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(data)
	}
	stranger := &http.Client{}
	for _, path := range []string{"/", "/api/boot", "/api/health", "/stills/x", "/?key=wrong", "/api/boot?key=" + p.key} {
		if code, _ := ask(stranger, path); code != http.StatusForbidden {
			t.Errorf("a stranger got %s: %d", path, code)
		}
	}
	jar, _ := cookiejar.New(nil)
	app := &http.Client{Jar: jar}
	if resp, err := app.Get(address); err != nil || resp.StatusCode != http.StatusOK || resp.Request.URL.RawQuery != "" {
		t.Error(resp, err)
	}
	// The key never stays in the address, not even an old one and when we know the app already.
	for _, key := range []string{p.key, "old"} {
		if resp, err := app.Get(base + "/title/1?from=home&key=" + key); err != nil || resp.StatusCode != http.StatusOK || resp.Request.URL.RequestURI() != "/title/1?from=home" {
			t.Error(key, resp, err)
		}
	}
	code, text := ask(app, "/api/doctor")
	var d model.Doctor
	if err := json.Unmarshal([]byte(text), &d); err != nil || code != http.StatusOK || !d.Ready || len(d.Tools) != 2 || !d.Tools[0].Bundled || d.Tools[0].Version != "5.2.4" {
		t.Errorf("%d %s", code, text)
	}
	if _, text = ask(app, "/api/settings"); !strings.Contains(text, `"downloadDir":"`+c.Videos+`"`) {
		t.Error(text)
	}

	// Coming back to the front finds it as it was, also when the system took the port away.
	if again, err := p.Start(c); err != nil || again != address {
		t.Error(again, err)
	}
	c.Port = 0 // now that it has one it stays with that
	if err := p.server.Reopen(); err != nil {
		t.Error(err)
	}
	if again, err := p.Start(c); err != nil || again != address {
		t.Error(again, err)
	}
	p.Stop()
	if code, _ := ask(app, "/api/health"); code != 0 {
		t.Error("still there")
	}
	if again, err := p.Start(c); err != nil || again != address {
		t.Error(again, err)
	}
	p.Stop()
	p.Stop()
}

func TestNews(t *testing.T) {
	p := New()
	pct := 40.0
	job := func(key, state string) *model.Download {
		d := &model.Download{Key: key, Title: model.Title{Main: "Lantern Road"}, Ep: "3", State: state}
		if state == "downloading" {
			d.Pct = &pct
		}
		return d
	}
	for _, c := range []struct {
		key, state string
		want       []string
	}{
		{"old", "done", nil},
		{"a", "queued", []string{`{"ep":"3","held":false,"n":1,"title":"Lantern Road","type":"downloads"}`}},
		{"b", "queued", []string{`{"ep":"3","held":false,"n":2,"title":"Lantern Road","type":"downloads"}`}},
		{"a", "downloading", []string{`{"ep":"3","held":false,"n":2,"pct":40,"title":"Lantern Road","type":"downloads"}`}},
		{"a", "done", []string{`{"ep":"3","key":"a","title":"Lantern Road","type":"downloaded"}`, `{"ep":"3","held":false,"n":1,"title":"Lantern Road","type":"downloads"}`}},
		{"b", "failed", []string{`{"ep":"3","error":"","key":"b","title":"Lantern Road","type":"undownloaded"}`, `{"n":0,"type":"downloads"}`}},
		{"b", "", nil},
		{"c", "finding", []string{`{"ep":"3","held":false,"n":1,"title":"Lantern Road","type":"downloads"}`}},
		{"c", "cancelled", []string{`{"n":0,"type":"downloads"}`}},
	} {
		if c.state == "" {
			p.download(c.key, nil)
		} else {
			p.download(c.key, job(c.key, c.state))
		}
		if len(p.news) != len(c.want) {
			t.Fatalf("%s %s: %d", c.key, c.state, len(p.news))
		}
		for _, w := range c.want {
			if got := string(p.Next()); got != w {
				t.Errorf("%s %s: %s", c.key, c.state, got)
			}
		}
	}
	for range 100 { // nobody listens
		p.download("d", job("d", "queued"))
	}
}
