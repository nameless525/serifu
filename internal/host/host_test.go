package host

import (
	"bytes"
	"encoding/binary"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The tests run this binary as other programs.
func TestMain(m *testing.M) {
	switch os.Getenv("HOST_TEST") {
	case "parent": // starts a child that outlives it, and says who that is
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "HOST_TEST=child")
		if child.Start() == nil {
			os.Stdout.WriteString(strconv.Itoa(child.Process.Pid) + "\n")
		}
		if len(os.Args) > 1 {
			os.Exit(0)
		}
		time.Sleep(time.Minute)
	case "child":
		time.Sleep(time.Minute)
	case "become":
		os.Setenv("HOST_TEST", "end")
		code, _ := Become(os.Args[1], os.Args[1:], os.Environ())
		os.Exit(code)
	case "end":
		os.Stdout.WriteString(strings.Join(os.Args[1:], "|"))
		os.Exit(7)
	default:
		os.Exit(m.Run())
	}
}

func again(t *testing.T, as string, args ...string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), self, args...)
	cmd.Env = append(os.Environ(), "HOST_TEST="+as)
	return cmd
}

func TestStoppingAGroup(t *testing.T) {
	for _, ends := range []bool{false, true} {
		cmd := again(t, "parent")
		if ends { // by itself, with the child left over
			cmd.Args = append(cmd.Args, "go")
		}
		Group(cmd)
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.WaitDelay = time.Second
		if err := Start(cmd); err != nil {
			t.Fatal(err)
		}
		time.Sleep(500 * time.Millisecond)
		if !ends {
			if err := cmd.Cancel(); err != nil {
				t.Error(err)
			}
		}
		_ = cmd.Wait()
		EndGroup(cmd)
		pid, err := strconv.Atoi(strings.TrimSpace(out.String()))
		if err != nil {
			t.Fatal(err)
		}
		for n := 0; Alive(pid); n++ {
			if n == 100 {
				t.Fatalf("ends=%v: the child lives on", ends)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	nobody := exec.CommandContext(t.Context(), filepath.Join(t.TempDir(), "nobody"))
	Group(nobody)
	if Start(nobody) == nil {
		t.Error("started nothing")
	}
	EndGroup(nobody)
}

func TestBecome(t *testing.T) {
	self, _ := os.Executable()
	cmd := again(t, "become", self, "a b", `"q"\`, "")
	out, _ := cmd.Output()
	if string(out) != `a b|"q"\|` || cmd.ProcessState.ExitCode() != 7 {
		t.Errorf("%q %v", out, cmd.ProcessState)
	}
}

func TestLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	open := func() *os.File {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	a, b := open(), open()
	if got, err := Lock(a); !got || err != nil {
		t.Fatal(got, err)
	}
	a.WriteString("4649\n")
	if got, err := Lock(b); got || err != nil {
		t.Error("two have it", err)
	}
	said := make([]byte, 5)
	if _, err := b.ReadAt(said, 0); err != nil || string(said) != "4649\n" {
		t.Errorf("the other can't read it: %q %v", said, err)
	}
	a.Close()
	if got, err := Lock(b); !got || err != nil {
		t.Error("it is not let go", err)
	}
}

func TestNobodyToDial(t *testing.T) {
	if c, err := Dial(Socket(t.TempDir())); c != nil || err == nil {
		t.Errorf("%v %v", c, err)
	}
}

func TestToolDirs(t *testing.T) {
	root := t.TempDir()
	at := func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
	for _, d := range []string{"tools", "App/Contents/Helpers", "App/Contents/Resources/tools"} {
		os.MkdirAll(at(d), 0o755)
	}
	if got := toolDirs(at("Serifu"), "linux"); !slices.Equal(got, []string{at("tools")}) {
		t.Errorf("%v", got)
	}
	if got := toolDirs(at("App/Contents/Helpers/serifu"), "darwin"); !slices.Equal(got, []string{at("App/Contents/Helpers"), at("App/Contents/Resources/tools")}) {
		t.Errorf("%v", got)
	}
	if got := toolDirs(at("App/serifu"), "windows"); len(got) != 0 {
		t.Errorf("%v", got)
	}
}

func TestFind(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "tool"+Exe), nil, 0o755)
	os.WriteFile(filepath.Join(dir, "text"), nil, 0o644)
	os.Mkdir(filepath.Join(dir, "folder"+Exe), 0o755)
	if got := Find("tool", []string{"relative", dir}); Name(got) != "tool" {
		t.Errorf("%q", got)
	}
	for _, n := range []string{"text", "folder", "nothing"} {
		if got := Find(n, []string{dir}); got != "" {
			t.Errorf("%q", got)
		}
	}
	for _, d := range SearchDirs() {
		if !filepath.IsAbs(d) {
			t.Errorf("%q", d)
		}
	}
}

func TestLinks(t *testing.T) {
	self, _ := os.Executable()
	dir := t.TempDir()
	if err := Links(self, dir, []string{"one", "two"}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"one", "two"} {
		cmd := exec.Command(filepath.Join(dir, n+Exe), "x")
		cmd.Env = append(os.Environ(), "HOST_TEST=end")
		Quiet(cmd)
		if out, _ := cmd.Output(); string(out) != "x" {
			t.Errorf("%s: %q", n, out)
		}
		if err := os.Remove(filepath.Join(dir, n+Exe)); err != nil { // though this very program is running
			t.Error(err)
		}
	}
}

func TestReplaceAndFree(t *testing.T) {
	a, b := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	os.WriteFile(a, []byte("new"), 0o600)
	os.WriteFile(b, []byte("old"), 0o600)
	open, _ := os.Open(b)
	time.AfterFunc(50*time.Millisecond, func() { open.Close() })
	if err := Replace(a, b); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(b); string(got) != "new" {
		t.Errorf("%q", got)
	}
	if n, err := Free(filepath.Dir(b)); err != nil || n < 1<<20 {
		t.Error(n, err)
	}
	if _, err := Free(filepath.Join(filepath.Dir(b), "no such")); err == nil {
		t.Error("room in a folder that isn't there")
	}
}

func TestRevealArguments(t *testing.T) {
	if got := selecting(`C:\Windows\explorer.exe`, `C:\Films\A, B & C\Ep 1.mp4`); got != `"C:\Windows\explorer.exe" /select,"C:\Films\A, B & C\Ep 1.mp4"` {
		t.Error(got)
	}
	if got := fileURI("/films/A, B #1?/ü.mp4"); got != "file:///films/A%2C%20B%20%231%3F/%C3%BC.mp4" {
		t.Error(got)
	}
}

func TestOpenRefuses(t *testing.T) {
	file := filepath.Join(t.TempDir(), "program.exe")
	os.WriteFile(file, nil, 0o755)
	for _, s := range []string{"", ".", file, "file:///etc", "javascript:1", "calc", "http://", "ms-settings:x"} {
		if Open(s) == nil {
			t.Errorf("opened %q", s)
		}
	}
	if Reveal(filepath.Join(t.TempDir(), "gone")) == nil {
		t.Error("showed nothing")
	}
}

func TestInherited(t *testing.T) {
	b := binary.LittleEndian.AppendUint32(nil, 4)
	b = append(b, 1, 0x41, 0, 1)
	for _, h := range []uint64{0x10, 0x20, 0x30, 0x40} {
		b = binary.LittleEndian.AppendUint64(b, h)
	}
	if got := inherited(b); got != [3]uint64{0x10, 0x20, 0} {
		t.Errorf("%x", got)
	}
	for _, bad := range [][]byte{nil, {1}, b[:20], {255, 255, 255, 255, 1, 2, 3}, {255, 255, 255, 127}} {
		if got := inherited(bad); got != [3]uint64{} {
			t.Errorf("%x: %x", bad, got)
		}
	}
}

func TestRunning(t *testing.T) {
	other := again(t, "child") // the search leaves out whoever started it
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	defer other.Wait()
	defer other.Process.Kill()
	time.Sleep(100 * time.Millisecond)
	if name := Name(other.Path); !Running(name) || Running("serifu-nobody") {
		t.Errorf("it can't tell that %s is running", name)
	}
}

func TestTestsStayAwayFromHome(t *testing.T) {
	real, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]func() (string, error){"home": Home, "ani-cli's home": ShellHome, "videos": VideosDir, "pictures": PicturesDir, "library": LibraryDir} {
		if dir, err := f(); err != nil || !strings.HasPrefix(dir, filepath.Join(os.TempDir(), "serifu-tests-")) {
			t.Errorf("%s of a real person: %s %v, who lives in %s", name, dir, err, real)
		}
	}
	mine := t.TempDir()
	t.Setenv("HOME", mine)
	t.Setenv("USERPROFILE", mine)
	if dir, _ := Home(); dir != mine {
		t.Errorf("a test chose its own, and got %s", dir)
	}
	// That only helps while everybody asks here.
	err = filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || p == filepath.Join("..", "host", "host.go") {
			return err
		}
		data, err := os.ReadFile(p)
		for _, name := range []string{"UserHomeDir", "UserConfigDir", "UserCacheDir"} {
			if strings.Contains(string(data), "os."+name) {
				t.Errorf("%s asks for os.%s, and a test could end up there", p, name)
			}
		}
		return err
	})
	if err != nil {
		t.Error(err)
	}
}

func TestDirectoriesOfAPerson(t *testing.T) {
	list := "# a comment\nXDG_VIDEOS_DIR=\"$HOME/Filme\"\nXDG_PICTURES_DIR=\"/data/Bilder\"\nXDG_MUSIC_DIR=\"$HOME/\"\n"
	for name, want := range map[string]string{"XDG_VIDEOS_DIR": "/home/a/Filme", "XDG_PICTURES_DIR": "/data/Bilder", "XDG_MUSIC_DIR": "/home/a", "XDG_DESKTOP_DIR": ""} {
		if got := filepath.ToSlash(xdgDir(list, name, "/home/a")); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
	if OS == "windows" {
		for _, d := range []userDir{videos, pictures} {
			if dir := toldDir(d, ""); !filepath.IsAbs(dir) {
				t.Errorf("Windows says %q", dir)
			}
		}
	}
}
