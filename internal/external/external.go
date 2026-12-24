// Package external opens an episode in mpv, IINA, VLC or Syncplay, with the same flags ani-cli
// would use, and follows along where the player allows it.
package external

import (
	"bufio"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"serifu/internal/host"
	"serifu/internal/model"
	"serifu/internal/server"
)

type Players struct {
	Find func(id string) string // path of a player, "" when it is missing
}

var names = map[string]string{"mpv": "mpv", "iina": "IINA", "vlc": "VLC", "syncplay": "Syncplay"}

func (p Players) Play(e server.External) error {
	name, ok := names[e.Player]
	if !ok {
		return model.BadRequest("That isn't a player Serifu knows.")
	}
	path := p.Find(e.Player)
	if path == "" {
		return model.Err("no_player", name+" isn't installed.", "Install it, then check again in Settings.")
	}
	dir, err := os.MkdirTemp("", "serifu-play-") // 0700, so nobody else can drive the player
	if err != nil {
		return err
	}
	socket := host.Socket(dir)
	cmd := exec.Command(path, arguments(e, socket, e.Player == "iina" && host.Running("IINA"))...)
	host.Detach(cmd) // the player outlives Serifu
	if err := cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return model.Err("no_player", name+" can't be started.", err.Error())
	}
	exited := make(chan struct{})
	go func() {
		if err := cmd.Wait(); err != nil {
			slog.Info("player ended", "player", e.Player, "err", err)
		}
		close(exited)
	}()
	go func() {
		defer os.RemoveAll(dir)
		w := &watcher{report: e.Report, pos: e.Pos}
		w.tell("playing")
		if e.Player == "mpv" || e.Player == "iina" {
			w.follow(socket, exited)
		} else {
			<-exited
		}
		w.tell("closed")
	}()
	return nil
}

// arguments mirrors play_episode in ani-cli 5.2.4, plus where to start and the control socket.
func arguments(e server.External, socket string, iinaOpen bool) []string {
	l := e.Link
	start := strconv.FormatFloat(e.Pos, 'f', 1, 64)
	var a []string
	add := func(when bool, s string) {
		if when {
			a = append(a, s)
		}
	}
	raw := l.HLS && l.Sub == ""
	switch e.Player {
	case "mpv", "syncplay":
		add(e.Player == "syncplay", l.URL)
		add(e.Player == "syncplay", "--")
		add(true, "--referrer="+l.Referer)
		add(l.Origin != "", "--http-header-fields=Origin: "+l.Origin)
		add(raw, "--demuxer-lavf-format=hls")
		add(l.Audio != "", "--audio-file="+l.Audio)
		add(l.Sub != "", "--sub-file="+l.Sub)
		add(e.Pos > 0, "--start="+start)
		add(true, "--force-media-title="+e.Title)
		add(e.Player == "mpv", "--input-ipc-server="+socket)
		add(e.Player == "mpv", l.URL)
	case "iina":
		// mpv splits these lists on ":", so the addresses have to be escaped.
		escape := func(s string) string { return strings.ReplaceAll(s, ":", `\:`) }
		add(true, "--mpv-referrer="+l.Referer)
		add(l.Origin != "", "--mpv-http-header-fields=Origin: "+l.Origin)
		add(raw, "--mpv-demuxer-lavf-format=hls")
		add(l.Audio != "", "--mpv-audio-files="+escape(l.Audio))
		add(l.Sub != "", "--mpv-sub-files="+escape(l.Sub))
		add(e.Pos > 0, "--mpv-start="+start)
		add(true, "--no-stdin")
		add(!iinaOpen, "--keep-running") // with a window already open this would hang
		add(true, "--mpv-input-ipc-server="+socket)
		add(true, "--mpv-force-media-title="+e.Title)
		add(true, l.URL)
	case "vlc":
		add(true, "--http-referrer="+l.Referer)
		add(true, "--play-and-exit")
		add(e.Pos > 0, "--start-time="+start)
		add(true, "--meta-title="+e.Title)
		add(true, l.URL)
		slaves := strings.Trim(l.Sub+"#"+l.Audio, "#")
		add(slaves != "", ":input-slave="+slaves)
	}
	return a
}

// watcher turns mpv's property changes into a few reports.
type watcher struct {
	report   func(state string, pos, dur float64)
	pos, dur float64
	paused   bool
	last     time.Time
}

func (w *watcher) tell(state string) {
	w.last = time.Now()
	w.report(state, w.pos, w.dur)
}

// follow reads mpv's JSON socket until the player goes away.
func (w *watcher) follow(socket string, exited <-chan struct{}) {
	var c io.ReadWriteCloser
	for i := 0; c == nil; i++ {
		var err error
		if c, err = host.Dial(socket); err == nil {
			break
		}
		select {
		case <-exited:
			return
		case <-time.After(100 * time.Millisecond):
		}
		if i == 200 { // it never opened the socket, so only its end can be seen
			<-exited
			return
		}
	}
	defer c.Close()
	go func() { // IINA's launcher may exit while the window lives on, so give the socket a moment
		<-exited
		if c, ok := c.(net.Conn); ok {
			c.SetReadDeadline(time.Now().Add(12 * time.Hour))
		}
	}()
	for i, p := range []string{"time-pos", "duration", "pause"} {
		cmd, _ := json.Marshal(map[string]any{"command": []any{"observe_property", i + 1, p}})
		if _, err := c.Write(append(cmd, '\n')); err != nil {
			slog.Info("the player does not listen", "err", err)
			return
		}
	}
	lines := bufio.NewScanner(c)
	lines.Buffer(make([]byte, 0, 4096), 1<<20)
	defer func() {
		if err := lines.Err(); err != nil {
			slog.Info("the player can't be heard any more", "err", err)
		}
	}()
	for lines.Scan() {
		var m struct {
			Event, Name string
			Data        json.RawMessage
		}
		if json.Unmarshal(lines.Bytes(), &m) != nil || m.Event != "property-change" {
			continue
		}
		var x float64
		switch m.Name {
		case "time-pos":
			if json.Unmarshal(m.Data, &x) == nil && x > 0 {
				w.pos = x
				if !w.paused && time.Since(w.last) >= time.Second {
					w.tell("playing")
				}
			}
		case "duration":
			if json.Unmarshal(m.Data, &x) == nil && x > 0 {
				w.dur = x
			}
		case "pause":
			var p bool
			if json.Unmarshal(m.Data, &p) == nil && p != w.paused {
				w.paused = p
				w.tell(map[bool]string{true: "paused", false: "playing"}[p])
			}
		}
	}
}
