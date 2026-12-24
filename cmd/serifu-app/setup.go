// The window of Serifu on Windows and Linux, with the server inside. docs/SPEC.md, section 15.
// The Mac has a program of its own, in app/, and this one behaves like it.
package main

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"serifu/internal/host"
	"serifu/internal/serve"
)

var version = "dev"

var began = time.Now()

// setup is how this copy was started. Tests set variables to stay away from the real library.
type setup struct {
	server serve.Config
	apart  bool   // another library, or another port: not the copy that people use
	keep   string // the folder for the window's own things
}

func readSetup() (setup, error) {
	s := setup{server: serve.Config{Version: version, AnyPort: true, State: os.Getenv("SERIFU_STATE"), Demo: os.Getenv("SERIFU_DEMO") != ""}}
	if port := os.Getenv("SERIFU_PORT"); port != "" {
		s.server.Port, _ = strconv.Atoi(port)
	}
	s.apart = s.server.State != "" || s.server.Port != 0 || s.server.Demo
	var err error
	switch {
	case s.server.State != "":
		s.keep, err = filepath.Abs(s.server.State)
	case s.apart: // the demo throws its library away, and another port is still the real one
		s.keep = filepath.Join(os.TempDir(), "serifu-apart")
	default:
		s.keep, err = host.LibraryDir()
	}
	if err == nil {
		err = os.MkdirAll(s.keep, 0o700)
	}
	return s, err
}

// profile is where the browser part keeps its things.
func (s setup) profile() string { return filepath.Join(s.keep, "window") }

// forgetArgs reads what the uninstaller asks for: --forget library, downloads, or both with a comma.
func forgetArgs(args []string) (library, downloads, ok bool) {
	if len(args) != 2 || args[0] != "--forget" {
		return false, false, false
	}
	for _, what := range strings.Split(args[1], ",") {
		switch strings.TrimSpace(what) {
		case "library":
			library = true
		case "downloads":
			downloads = true
		default:
			return false, false, false
		}
	}
	return library, downloads, true
}

// forget runs instead of the window when the program was called with --forget.
func forget() {
	if len(os.Args) < 2 || os.Args[1] != "--forget" {
		return
	}
	library, downloads, ok := forgetArgs(os.Args[1:])
	if !ok {
		os.Exit(1)
	}
	if s, err := readSetup(); library && err == nil {
		letGo(filepath.Join(s.profile(), "EBWebView", "lockfile"), 8*time.Second)
	}
	if err := serve.Forget(os.Getenv("SERIFU_STATE"), library, downloads); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// letGo waits until the browser part has ended, which it does a moment after our window. It has this
// file only for as long as it runs, and until then Windows keeps its folder.
func letGo(file string, most time.Duration) {
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if _, err := os.Lstat(file); err != nil {
			return
		}
	}
}

// freeName is a name that nothing in the folder has yet: "Show 5.png", "Show 5 2.png" and so on.
func freeName(dir, name string) string {
	name = strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '-'
		}
		return r
	}, name)
	ext := filepath.Ext(name)
	stem := strings.TrimLeft(strings.TrimSuffix(name, ext), ". ")
	for len(stem) > 200 { // in bytes, because Linux allows a name 255 of them
		_, last := utf8.DecodeLastRuneInString(stem)
		stem = stem[:len(stem)-last]
	}
	stem = cmp.Or(strings.TrimRight(stem, ". "), "Picture")
	for n := 1; ; n++ {
		full := stem
		if n > 1 {
			full += " " + strconv.Itoa(n)
		}
		full = filepath.Join(dir, full+ext)
		if _, err := os.Lstat(full); err != nil || n > 9999 {
			return full
		}
	}
}

// isOurs says whether an address belongs to the page of this server.
func isOurs(server, address string) bool {
	return server != "" && (address == server || strings.HasPrefix(address, server+"/"))
}
