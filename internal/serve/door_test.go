package serve

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"serifu/internal/door"
	"serifu/internal/model"
)

func call[T any](t *testing.T, method, url, body string) (v T) {
	t.Helper()
	r, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || json.Unmarshal(data, &v) != nil {
		t.Fatalf("%s: %d %s", url, resp.StatusCode, data)
	}
	return v
}

// Nothing is open until somebody says so, and then it is open again the next time.
func TestTheSecondDoor(t *testing.T) {
	state := t.TempDir()
	run := func() (*Server, func()) {
		ctx, stop := context.WithCancel(t.Context())
		s, err := Start(ctx, Config{Port: -1, State: state, Version: "1", Demo: true, PhonesAt: "127.0.0.1:0"})
		if err != nil {
			t.Fatal(err)
		}
		return s, func() { stop(); s.Wait() }
	}
	s, end := run()
	if v := call[model.Phones](t, "GET", s.URL()+"/api/phones", ""); v.On || len(v.Ways) != 0 {
		t.Errorf("%+v", v)
	}
	if _, err := os.Stat(filepath.Join(state, door.File)); err == nil {
		t.Error("something is written down before anybody has asked for it")
	}
	v := call[model.Phones](t, "PUT", s.URL()+"/api/phones", `{"on":true}`)
	if !v.On || len(v.Ways) != 1 || !strings.HasPrefix(v.Ways[0].URL, "http://127.0.0.1:") {
		t.Fatalf("%+v", v)
	}
	if n := s.Watching(); len(n) != 0 {
		t.Error(n)
	}
	end()
	if r, err := http.Get(v.Ways[0].URL + "/api/health"); err == nil {
		r.Body.Close()
		t.Error("open after the end")
	}
	s, end = run()
	defer end()
	call[map[string]string](t, "GET", v.Ways[0].URL+"/api/health", "")
	if again := call[model.Phones](t, "GET", s.URL()+"/api/phones", ""); !again.On || again.Ways[0] != v.Ways[0] {
		t.Errorf("%+v", again)
	}
}

func TestWhereTheSecondDoorIs(t *testing.T) {
	for at, want := range map[string]door.Config{
		"":                 {},
		"127.0.0.1:0":      {Host: "127.0.0.1", Port: -1},
		"192.168.1.5:4660": {Host: "192.168.1.5", Port: 4660},
		":4660":            {Port: 4660},
		"0.0.0.0:4660":     {Port: 4660},
	} {
		d, err := (&Config{PhonesAt: at}).door()
		if err != nil || d.Host != want.Host || d.Port != want.Port {
			t.Errorf("%q: %+v %v", at, d, err)
		}
	}
	for _, at := range []string{"4660", "x:4660", "127.0.0.1", "127.0.0.1:", "127.0.0.1:70000", "[::1]:4660", "tea-kettle.local:4660"} {
		if _, err := (&Config{PhonesAt: at}).door(); err == nil {
			t.Errorf("%q is fine", at)
		}
	}
}

// The apps for phones have no way in for others.
func TestAppsForPhonesHaveOneDoor(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	s, err := Start(ctx, Config{Port: -1, State: t.TempDir(), Version: "1", Demo: true, App: "android"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { stop(); s.Wait() }()
	r, err := http.Get(s.URL() + "/api/phones")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 404 || s.Watching() != nil {
		t.Error(r.StatusCode)
	}
}
