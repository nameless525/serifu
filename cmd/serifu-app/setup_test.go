package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestForgetArgs(t *testing.T) {
	for args, want := range map[string][3]bool{
		"--forget library":           {true, false, true},
		"--forget downloads":         {false, true, true},
		"--forget library,downloads": {true, true, true},
		"--forget":                   {},
		"--forget all":               {},
		"--forget library,":          {},
		"--forget library more":      {},
	} {
		library, downloads, ok := forgetArgs(strings.Fields(args))
		if got := [3]bool{library, downloads, ok}; got != want {
			t.Errorf("%s: %v, want %v", args, got, want)
		}
	}
}

func TestFreeName(t *testing.T) {
	dir := t.TempDir()
	name := "Some Show 5 12-30.png"
	for _, want := range []string{name, "Some Show 5 12-30 2.png", "Some Show 5 12-30 3.png"} {
		got := freeName(dir, name)
		if filepath.Base(got) != want {
			t.Fatalf("got %q, want %q", got, want)
		}
		if err := os.WriteFile(got, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for in, want := range map[string]string{
		`..\..\evil.png`:                  "-..-evil.png",
		"a/b:c?.png":                      "a-b-c-.png",
		".png":                            "Picture.png",
		"":                                "Picture",
		strings.Repeat("長", 200) + ".png": strings.Repeat("長", 120) + ".png",
	} {
		if got := freeName(dir, in); got != filepath.Join(dir, want) {
			t.Errorf("%q became %q", in, got)
		}
	}
}

func TestIsOurs(t *testing.T) {
	const server = "http://127.0.0.1:4649"
	for address, want := range map[string]bool{
		server:                          true,
		server + "/":                    true,
		server + "/watch/1/2?mode=sub":  true,
		"http://127.0.0.1:46490/":       false,
		"http://127.0.0.1:4649.evil.x/": false,
		"https://127.0.0.1:4649/":       false,
		"about:blank":                   false,
	} {
		if isOurs(server, address) != want {
			t.Errorf("%s: want %v", address, want)
		}
	}
	if isOurs("", "/") {
		t.Error("without a server nothing is ours")
	}
}

func TestMenuDrops(t *testing.T) {
	for in, want := range map[string]string{
		"back forward reload - saveAs print - inspectElement": "",
		"undo redo - cut copy paste - selectAll - share":      "undo redo - cut copy paste - selectAll",
		"- - copy - webSelect - webCapture - selectAll - -":   "copy - selectAll",
		"openLinkInNewWindow copyLinkLocation -":              "copyLinkLocation",
	} {
		names := strings.Fields(in)
		stay := []string{}
		for i, drop := range menuDrops(names) {
			if !drop {
				stay = append(stay, names[i])
			}
		}
		if !reflect.DeepEqual(stay, strings.Fields(want)) {
			t.Errorf("%s: left %v", in, stay)
		}
	}
}

func TestTrimLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "serifu.log")
	trimLog(path) // not there yet
	whole := strings.Repeat("x", logMost) + "the end"
	if err := os.WriteFile(path, []byte(whole), 0o600); err != nil {
		t.Fatal(err)
	}
	trimLog(path)
	if got, _ := os.ReadFile(path); len(got) != logKeep || !strings.HasSuffix(string(got), "the end") {
		t.Errorf("%d bytes are left", len(got))
	}
}
