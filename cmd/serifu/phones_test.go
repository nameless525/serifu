package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"serifu/internal/host"
	"serifu/internal/model"
	"serifu/internal/qr"
)

func TestBlocks(t *testing.T) {
	code, err := qr.Encode("http://192.168.1.5:4650/pair#x")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(blocks(code, false), "\n"), "\n")
	size := len(code) + 8
	if len(lines) != (size+1)/2 {
		t.Fatalf("%d lines for %d rows", len(lines), size)
	}
	// Read it back: a full block is light above and below.
	for y := range code {
		for x := range code {
			c := []rune(lines[(y+4)/2])[x+4]
			light := c == '█' || c == '▀' && (y+4)%2 == 0 || c == '▄' && (y+4)%2 == 1
			if light == (code[y][x] == '1') {
				t.Fatalf("wrong at %d, %d", x, y)
			}
		}
	}
	for _, l := range lines[:2] {
		if strings.Trim(l, "█") != "" || len([]rune(l)) != size {
			t.Errorf("no quiet zone: %q", l)
		}
	}
	if s := blocks(code, true); strings.Count(s, "\x1b[0m\n") != len(lines) {
		t.Error("the colours go on after the line")
	}
}

func TestPhonesFromATerminal(t *testing.T) {
	if host.OS == "windows" {
		t.Skip("a signal has to end it")
	}
	state := t.TempDir()
	cmd := exec.Command(os.Args[0], "--port", "0", "--no-open", "--demo", "--state", state, "--phones", "--phones-at", "127.0.0.1:0")
	cmd.Env = append(os.Environ(), "SERIFU_TEST_MAIN=1", "GORACE=atexit_sleep_ms=0", "HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	var said strings.Builder
	for lines := bufio.NewReader(out); !strings.Contains(said.String(), "minutes."); {
		line, err := lines.ReadString('\n')
		said.WriteString(line)
		if err != nil {
			t.Fatal(said.String(), err)
		}
	}
	m := regexp.MustCompile(`open (http://127\.0\.0\.1:\d+)/pair on it\nand type (\d{3}) (\d{3})\. .* within 10 minutes`).FindStringSubmatch(said.String())
	if m == nil || !strings.Contains(said.String(), "█▀") {
		t.Fatalf("it said %s", said.String())
	}
	if got := send(t, "POST", m[1]+"/api/pair", `{"code":"`+m[2]+m[3]+`"}`); got != `{"next":"/"}` {
		t.Error(got)
	}
	url := regexp.MustCompile(`Serifu is at (\S+)`).FindStringSubmatch(said.String())[1]
	var v model.Phones
	if json.Unmarshal([]byte(send(t, "GET", url+"/api/phones", "")), &v); !v.On || len(v.Phones) != 1 {
		t.Errorf("%+v", v)
	}
	// A second copy asks the first.
	again := exec.Command(os.Args[0], "--no-open", "--state", state, "--phones")
	again.Env = cmd.Env
	if text, err := again.Output(); err != nil || !strings.Contains(string(text), "already running") || !strings.Contains(string(text), m[1]+"/pair") {
		t.Errorf("%v %s", err, text)
	}
}

func TestPhonesNotInTheApp(t *testing.T) {
	cmd := exec.Command(os.Args[0], "--app", "--phones", "--state", t.TempDir())
	cmd.Env = append(os.Environ(), "SERIFU_TEST_MAIN=1")
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err == nil || cmd.ProcessState.ExitCode() != 2 {
		t.Error(err)
	}
}
