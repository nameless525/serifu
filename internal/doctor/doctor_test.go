package doctor

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func script(t *testing.T, dir, version string) string {
	t.Helper()
	p := filepath.Join(dir, "ani-cli")
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n\nversion_number=\""+version+"\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWhichAniCli(t *testing.T) {
	sys, own := t.TempDir(), t.TempDir()
	t.Setenv("PATH", sys)
	setting := ""
	d := &Doctor{Dir: own, Setting: func() string { return setting }}
	if got := d.AniCli(); got != "" {
		t.Skipf("this computer has %s", got)
	}
	if d.Last().Ready {
		t.Error("not ready without ani-cli")
	}
	system := script(t, sys, "5.2.4")
	if d.AniCli() != system {
		t.Error("the system's should be used")
	}
	mine := script(t, own, "5.10.0")
	if d.AniCli() != mine {
		t.Error("our newer copy should be used")
	}
	script(t, sys, "5.10.0")
	if d.AniCli() != system {
		t.Error("the system's wins a tie")
	}
	setting = script(t, t.TempDir(), "1.0")
	if d.AniCli() != setting {
		t.Error("the setting should win")
	}
	now := d.Check(t.Context())
	if !now.Ready || now.Tools[0].Version != "1.0" || now.Tools[0].Path != setting {
		t.Errorf("%+v", now.Tools[0])
	}
	d.Flag = mine
	if d.AniCli() != mine {
		t.Error("the flag should win over everything")
	}
}

func TestInstall(t *testing.T) {
	body, code := "#!/bin/sh\n\nversion_number=\"7.0.0\"\n", 200
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code); w.Write([]byte(body)) }))
	defer src.Close()
	d := &Doctor{Dir: filepath.Join(t.TempDir(), "bin"), Setting: func() string { return "" }, Source: src.URL}
	if err := d.Install(t.Context()); err != nil {
		t.Fatal(err)
	}
	if i, err := os.Stat(d.own()); err != nil || i.Mode().Perm() != 0o755 {
		t.Errorf("%v %v", i, err)
	}
	for _, bad := range []struct {
		body string
		code int
	}{{"<html>404</html>", 200}, {"#!/bin/sh\nrm -rf x\n", 200}, {body, 500}} {
		body, code = bad.body, bad.code
		if d.Install(t.Context()) == nil {
			t.Errorf("accepted %q", bad.body)
		}
	}
	if data, _ := os.ReadFile(d.own()); string(data) != "#!/bin/sh\n\nversion_number=\"7.0.0\"\n" {
		t.Error("a bad answer replaced a good copy")
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"5.2.10", "5.2.9", true}, {"5.2", "5.2.0", false}, {"6", "5.9.9", true}, {"", "1", false}, {"1", "", true}} {
		if newer(c.a, c.b) != c.want {
			t.Errorf("newer(%q, %q)", c.a, c.b)
		}
	}
}

// Some programs are wrapper scripts. Stopping one leaves its child, which must not hold up the check.
func TestStuckWrapperIsGivenUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mpv")
	os.WriteFile(path, []byte("#!/bin/sh\nsleep 12\necho mpv 1.2.3\n"), 0o755)
	began := time.Now()
	askVersion(t.Context(), path, nil)
	if d := time.Since(began); d > 6*time.Second {
		t.Errorf("took %v", d)
	}
}
