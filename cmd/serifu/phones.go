package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"serifu/internal/host"
	"serifu/internal/model"
)

// letIn turns on the way in for phones and prints a code for one. It asks the server the way its page does,
// because that may be another copy that has the library.
func letIn(url string, out io.Writer, colours bool) error {
	var p model.Phones
	if err := tell(http.MethodPut, url+"/api/phones", map[string]bool{"on": true}, &p); err != nil {
		return err
	}
	if p.Problem != "" {
		return errors.New(p.Problem)
	}
	var c model.PhoneCode
	if err := tell(http.MethodPost, url+"/api/phones/code", struct{}{}, &c); err != nil {
		return err
	}
	fmt.Fprintf(out, "\n%s\nScan this with your phone's camera. Or open %s on it\nand type %s %s. That lets in one phone, within %d minutes.\n",
		blocks(c.QR, colours), strings.Split(c.URL, "#")[0], c.Code[:3], c.Code[3:], int(time.Until(time.Unix(c.Until, 0)).Round(time.Minute).Minutes()))
	return nil
}

// tell sends something to the server and reads its answer.
func tell(method, url string, v, answer any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	// No proxy: this never leaves the computer.
	resp, err := (&http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		var e struct{ Error model.Error }
		if json.Unmarshal(data, &e) != nil || e.Error.Message == "" {
			return errors.New(resp.Status)
		}
		return errors.New(strings.TrimSpace(e.Error.Message + " " + e.Error.Hint))
	}
	return json.Unmarshal(data, answer)
}

// blocks draws a QR code with two rows of it in each line. With colours it is black on white wherever it is
// shown. Without, it is right on a dark background, and most cameras read it on a light one too.
func blocks(code []string, colours bool) string {
	const quiet = 4
	size := len(code) + 2*quiet
	light := func(x, y int) bool {
		x, y = x-quiet, y-quiet
		return x < 0 || y < 0 || y >= len(code) || x >= len(code[y]) || code[y][x] != '1'
	}
	var b strings.Builder
	for y := 0; y < size; y += 2 {
		if colours {
			b.WriteString("\x1b[38;5;231;48;5;16m")
		}
		for x := range size {
			switch top, bottom := light(x, y), y+1 < size && light(x, y+1); {
			case top && bottom:
				b.WriteRune('█')
			case top:
				b.WriteRune('▀')
			case bottom:
				b.WriteRune('▄')
			default:
				b.WriteByte(' ')
			}
		}
		if colours {
			b.WriteString("\x1b[0m")
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// inColour says whether standard output is a terminal that knows colours.
func inColour() bool {
	i, err := os.Stdout.Stat()
	return err == nil && i.Mode()&os.ModeCharDevice != 0 && os.Getenv("TERM") != "dumb" && (host.OS != "windows" || os.Getenv("WT_SESSION") != "")
}
