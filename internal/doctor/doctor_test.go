package doctor

import (
	"cmp"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"serifu/internal/anicli"
	"serifu/internal/host"
	"serifu/internal/host/hosttest"
	"serifu/internal/model"
)

func TestMain(m *testing.M) {
	hosttest.Main()
	os.Exit(m.Run())
}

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
	d := &Doctor{Dir: own, Settings: func() model.Settings { return model.Settings{AniCliPath: setting} }}
	if got := d.AniCli(); got != "" {
		t.Skipf("this computer has %s", got)
	}
	if d.Last().Ready {
		t.Error("not ready without ani-cli")
	}
	system := script(t, sys, "5.2.4")
	usual := system
	if host.OS == "windows" { // where whatever has that name is no script for our shell
		usual = ""
	}
	if d.AniCli() != usual {
		t.Error("the system's should be used, but not on Windows")
	}
	mine := script(t, own, "5.10.0")
	if d.AniCli() != mine {
		t.Error("our newer copy should be used")
	}
	script(t, sys, "5.10.0")
	if got := d.AniCli(); got != cmp.Or(usual, mine) {
		t.Errorf("the system's wins a tie, not %s", got)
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
	d := &Doctor{Dir: filepath.Join(t.TempDir(), "bin"), Source: src.URL}
	if err := d.Install(t.Context()); err != nil {
		t.Fatal(err)
	}
	if i, err := os.Stat(d.own()); err != nil || host.OS != "windows" && i.Mode().Perm() != 0o755 {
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
	log := filepath.Join(t.TempDir(), "pid")
	path := hosttest.Program(t, filepath.Join(t.TempDir(), "mpv"), "#!/bin/sh\nsh -c 'echo $$ >\"$1\"; sleep 60; :' x '"+log+"'\necho mpv 1.2.3\n")
	began := time.Now()
	askVersion(t.Context(), path, nil)
	if d := time.Since(began); d > 6*time.Second {
		t.Errorf("took %v", d)
	}
	data, _ := os.ReadFile(log)
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; host.Alive(pid); n++ {
		if n == 100 {
			t.Fatal("what it started lives on")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestOurCopyIsKeptUpToDate(t *testing.T) {
	body, asked := "", 0
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked++; w.Write([]byte(body)) }))
	t.Cleanup(src.Close)
	set := model.Settings{KeepAniCli: true}
	d := &Doctor{Dir: filepath.Join(t.TempDir(), "bin"), Settings: func() model.Settings { return set }, Source: src.URL}
	t.Setenv("PATH", t.TempDir())
	if d.AniCli() != "" {
		t.Skip("this computer has an ani-cli")
	}
	tomorrow := func() {
		past := time.Now().Add(-25 * time.Hour)
		os.Chtimes(filepath.Join(d.Dir, checkedFile), past, past)
	}
	try := func(what, answer string, changed bool, requests int, version string) {
		t.Helper()
		body, asked = answer, 0
		if got := d.renew(t.Context()); got != changed || asked != requests {
			t.Errorf("%s: %v after %d requests", what, got, asked)
		}
		if v, _ := anicli.Script(d.own()); v != version {
			t.Errorf("%s: now it is %q", what, v)
		}
	}
	text := func(v string) string { return "#!/bin/sh\n\nversion_number=\"" + v + "\"\n" }
	try("nobody asked for one", text("2.0"), false, 0, "")
	script(t, d.Dir, "1.0")
	try("a newer one", text("1.10"), true, 1, "1.10")
	try("the same day", text("1.11"), false, 0, "1.10")
	tomorrow()
	try("an older one", text("1.9"), false, 1, "1.10")
	tomorrow()
	try("a page of something else", "<html>", false, 1, "1.10")
	tomorrow()
	set.KeepAniCli = false
	try("switched off", text("1.11"), false, 0, "1.10")
	set.KeepAniCli, set.AniCliPath = true, script(t, t.TempDir(), "0.1")
	try("another was chosen", text("1.11"), false, 0, "1.10")
	set.AniCliPath = ""
	src.Close()
	try("no network", "", false, 0, "1.10")
	if i, err := os.Stat(filepath.Join(d.Dir, checkedFile)); err != nil || time.Since(i.ModTime()) < daily {
		t.Error("without an answer it is not asked for a day")
	}
}

func TestToolsBySystem(t *testing.T) {
	now := new(Doctor).Last()
	for _, tool := range now.Tools {
		if tool.ID == "yt-dlp" || tool.ID == "iina" && host.OS != "darwin" {
			t.Errorf("%s is no tool here", tool.ID)
		}
		if tool.Need == "optional" && tool.ID != "curl-impersonate" && tool.Install == "" {
			t.Errorf("no word on how to get %s", tool.ID)
		}
	}
	t.Setenv("ProgramFiles", `C:\Program Files`)
	t.Setenv("ProgramFiles(x86)", "")
	if got := expand(`${ProgramFiles}\VideoLAN\VLC\vlc.exe`); got != `C:\Program Files\VideoLAN\VLC\vlc.exe` {
		t.Error(got)
	}
	if got := expand(`${ProgramFiles(x86)}\Syncplay\Syncplay.exe`); got != "" {
		t.Error(got)
	}
}
