package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// The test program itself plays ffmpeg here.
func init() {
	switch os.Getenv("SERIFU_TEST_FFMPEG") {
	case "says":
		os.Stdout.WriteString("out " + os.Args[1])
		os.Stderr.WriteString("errs")
		os.Exit(3)
	case "waits":
		time.Sleep(time.Minute)
	}
}

func TestAProgram(t *testing.T) {
	t.Setenv("SERIFU_TEST_FFMPEG", "says")
	var out, errs bytes.Buffer
	if code, err := Run(t.Context(), os.Args[0], []string{"-i"}, nil, &out, &errs); code != 3 || err != nil || out.String() != "out -i" || errs.String() != "errs" {
		t.Errorf("%d %v %q %q", code, err, &out, &errs)
	}
	if code, err := Run(t.Context(), "/no/such/ffmpeg", nil, nil, nil, nil); code != unstarted || err == nil {
		t.Errorf("%d %v", code, err)
	}
	t.Setenv("SERIFU_TEST_FFMPEG", "waits")
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if code, err := Run(ctx, os.Args[0], nil, nil, nil, nil); code == 0 || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%d %v", code, err)
	}
}

func TestLinked(t *testing.T) {
	code, err := Run(t.Context(), Inside, []string{"-version"}, nil, nil, nil)
	if Linked() != (err == nil) || Linked() != (code == 0) {
		t.Errorf("%v: %d %v", Linked(), code, err)
	}
}
