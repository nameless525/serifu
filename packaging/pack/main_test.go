package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func put(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

// members takes an ar archive apart, as dpkg does.
func members(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	if !bytes.HasPrefix(data, []byte("!<arch>\n")) {
		t.Fatal("not an ar archive")
	}
	out := map[string][]byte{}
	for data = data[8:]; len(data) > 0; {
		n, err := strconv.Atoi(strings.TrimSpace(string(data[48:58])))
		if err != nil || string(data[58:60]) != "`\n" {
			t.Fatalf("bad header %q", data[:60])
		}
		out[strings.TrimSpace(string(data[:16]))] = data[60 : 60+n]
		data = data[60+n+n%2:]
	}
	return out
}

func TestDeb(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no modes and other links, and no .deb is made there")
	}
	root, out := t.TempDir(), filepath.Join(t.TempDir(), "x.deb")
	put(t, filepath.Join(root, "DEBIAN/control"), "Package: x\nVersion: VERSION\nInstalled-Size: SIZE\n", 0o644)
	put(t, filepath.Join(root, "DEBIAN/postinst"), "#!/bin/sh\n", 0o755)
	put(t, filepath.Join(root, "usr/lib/x/x"), strings.Repeat("x", 3000), 0o755)
	os.MkdirAll(filepath.Join(root, "usr/bin"), 0o755)
	os.Symlink("../lib/x/x", filepath.Join(root, "usr/bin/x"))
	if err := deb(out, "1.2.3", root); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(out)
	m := members(t, data)
	if string(m["debian-binary"]) != "2.0\n" {
		t.Error("no version of the format")
	}
	got := map[string]string{}
	for _, part := range []string{"control.tar.gz", "data.tar.gz"} {
		z, err := gzip.NewReader(bytes.NewReader(m[part]))
		if err != nil {
			t.Fatal(part, err)
		}
		for r := tar.NewReader(z); ; {
			h, err := r.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if h.Uid != 0 || h.Uname != "root" {
				t.Errorf("%s belongs to %s", h.Name, h.Uname)
			}
			body, _ := io.ReadAll(r)
			got[h.Name] = strconv.FormatInt(h.Mode, 8) + " " + h.Linkname + string(body)
		}
	}
	for name, want := range map[string]string{
		"./control": "644 Package: x\nVersion: 1.2.3\nInstalled-Size: 3\n", "./postinst": "755 #!/bin/sh\n",
		"./usr/bin/x": "777 ../lib/x/x", "./usr/lib/x/": "755 ",
	} {
		if got[name] != want {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
	if !strings.HasSuffix(got["./md5sums"], "  usr/lib/x/x\n") {
		t.Errorf("sums: %q", got["./md5sums"])
	}
	if _, there := got["./DEBIAN/"]; there {
		t.Error("DEBIAN would be installed")
	}
}

func TestBuildsForTestsAreFound(t *testing.T) {
	dir := t.TempDir()
	put(t, filepath.Join(dir, "main.go"), "package main\n\nfunc main() {}\n", 0o644)
	build := func(name string, args ...string) string {
		out := filepath.Join(t.TempDir(), name)
		cmd := exec.Command("go", append(append([]string{"build"}, args...), "-o", out, filepath.Join(dir, "main.go"))...)
		if text, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s", text)
		}
		return out
	}
	good := build("good")
	if err := programs([]string{good}); err != nil {
		t.Error(err)
	}
	if programs([]string{build("bad", "-tags", "rig")}) == nil {
		t.Error("a build with the tag got through")
	}
	put(t, good, "… SERIFU_RIG …", 0o755)
	if programs([]string{good}) == nil {
		t.Error("a program that takes orders got through")
	}
	if programs([]string{dir}) == nil {
		t.Error("nothing to check is not a pass")
	}
}

func TestSizes(t *testing.T) {
	small, large := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	put(t, small, "x", 0o644)
	put(t, large, strings.Repeat("x", most+1), 0o644)
	if sizes([]string{small}) != nil || sizes([]string{small, large}) == nil {
		t.Error("the limit is not kept")
	}
}
