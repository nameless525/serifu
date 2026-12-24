package main

import (
	"bytes"
	"debug/pe"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

// An icon with one picture of four bytes.
var tiny = []byte{0, 0, 1, 0, 1, 0, 16, 16, 0, 0, 1, 0, 32, 0, 4, 0, 0, 0, 22, 0, 0, 0, 'i', 'c', 'o', 'n'}

func TestGoLinksIt(t *testing.T) {
	dir := t.TempDir()
	data, err := build("1.2.3", tiny)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "rsrc_windows_amd64.syso"), data, 0o644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644)
	cmd := exec.Command("go", "build", "-o", "x.exe", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0", "GOFLAGS=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	f, err := pe.Open(filepath.Join(dir, "x.exe"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s := f.Section(".rsrc")
	if s == nil {
		t.Fatal("no resources in the program")
	}
	body, _ := s.Data()
	var version bytes.Buffer
	for _, c := range utf16.Encode([]rune("ProductVersion")) {
		version.Write([]byte{byte(c), byte(c >> 8)})
	}
	for _, want := range [][]byte{[]byte("icon"), []byte("PerMonitorV2"), []byte(`version="1.2.3.0"`), version.Bytes()} {
		if !bytes.Contains(body, want) {
			t.Errorf("%q is missing", want)
		}
	}
}

func TestWhatIsWrongIsRefused(t *testing.T) {
	if _, err := build("dev", tiny); err == nil {
		t.Error("dev is not a version")
	}
	if _, err := build("1.0.0", tiny[:20]); err == nil {
		t.Error("an icon that ends early")
	}
}
