package main

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"

	"serifu/internal/host"
	"serifu/internal/serve"
)

// The page where Microsoft gives the runtime to everybody.
const runtimePage = "https://developer.microsoft.com/microsoft-edge/webview2/consumer/"

// app is the window, the page in it and the server behind that. All of it belongs to one thread, which
// Windows and WebView2 insist on. Whatever comes from elsewhere goes through w.post.
type app struct {
	s      setup
	memory memory
	w      window
	page   page
	mark   mark
	bar    *taskbar

	server *serve.Server
	stop   context.CancelFunc
	ended  chan struct{} // closed when the server has saved and is gone
	falls  []time.Time

	wantFull   bool // F11, whatever the page does
	leaving    bool
	asking     *question // what is open over the window
	closeAfter bool      // the installer could not wait for the answer
}

func main() {
	serve.Bridge()
	forget()
	runtime.LockOSThread()
	if err := run(); err != nil {
		report("the end", err)
		os.Exit(1)
	}
}

func run() error {
	setProcessDpiAwarenessContext.Call(perMonitorAwareV2) // the manifest says so too, where there is one
	s, err := readSetup()
	a := &app{s: s}
	if err != nil {
		a.ask("Serifu can’t use its folder.", err.Error(), 0, "Close Serifu")
		return err
	}
	id := uintptr(crc32.ChecksumIEEE([]byte(strings.ToLower(s.keep)))) | 1
	if err = claim(id); errors.Is(err, errAlreadyOpen) {
		return nil
	}
	serve.OpenLog(s.keep)
	report("being the only one", err)
	trace("start", "version", version, "keep", s.keep)
	if !s.apart { // the same as in the shortcuts, so that they share one button
		setAppUserModelID.Call(uintptr(unsafe.Pointer(text("Serifu.Serifu"))))
	}
	if hr, _, _ := oleInitialize.Call(0); !report("COM", failed(hr)) {
		return failed(hr)
	}
	if !a.haveRuntime() {
		return nil
	}

	a.memory = recall(s.keep, systemRoom())
	a.page.a, a.mark.a = a, a
	a.start() // gets ready while the window opens
	a.w.onSize = func(minimized bool) {
		a.page.show(!minimized)
		if !minimized {
			a.page.fit()
			a.mark.fit()
		}
	}
	a.w.onMove = a.page.moved
	a.w.onFocus = a.page.focus
	a.w.onClose = a.close
	a.w.onEnd = a.end
	a.w.onF11 = a.toggleFull
	a.w.onForward = func() {
		a.w.comeForward()
		if h := a.popup(); h != 0 {
			setForegroundWindow.Call(h)
		}
	}
	a.w.onOther = func(msg uint32) {
		if a.bar != nil && msg == a.bar.created {
			a.bar.show(a.bar.n, a.bar.part)
		}
	}
	if err = a.w.open(a.memory, id); err != nil {
		a.ask("Serifu couldn’t open its window.", err.Error(), 0, "Close Serifu")
		return err
	}
	trace("window visible")
	a.bar = newTaskbar(a.w.hwnd)
	a.page.create()
	startTests(a)
	loop()
	trace("closed")
	return nil
}

// haveRuntime makes sure of WebView2. Windows 11 has it, and Windows 10 nearly always.
func (a *app) haveRuntime() bool {
	for {
		v, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
		if report("looking for WebView2", err) && v != "" {
			trace("WebView2", "version", v)
			return true
		}
		switch a.ask("Serifu needs Microsoft Edge WebView2.", "It is a free part of Windows that shows Serifu’s page, and it is missing here. Get it from Microsoft, install it, then try again.",
			0, "Open the download page", "Try again", "Close") {
		case 0:
			report("the download page", host.Open(runtimePage))
		case 1:
		default:
			return false
		}
	}
}

/* ---------- the server ---------- */

func (a *app) start() {
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	a.server, a.stop, a.ended = nil, stop, ended
	c := a.s.server
	go func() {
		defer close(ended)
		s, err := serve.Start(ctx, c)
		if err != nil {
			a.w.post(func() { a.notStarted(err) })
			return
		}
		a.w.post(func() { a.started(s) })
		err = s.Wait()
		a.w.post(func() { a.serverGone(err) })
	}()
}

func (a *app) started(s *serve.Server) {
	if a.leaving {
		return
	}
	trace("server ready", "url", s.URL(), "joined", s.Joined())
	a.server = s
	a.page.open(s.URL())
}

func (a *app) notStarted(err error) {
	if a.leaving {
		return
	}
	report("the server", err)
	var older *serve.Older
	if errors.As(err, &older) {
		a.explain("Serifu is still running somewhere else.", fmt.Sprintf("That is version %s, and this is %s. Close the other one, then try again.", older.Version, version), a.start)
		return
	}
	a.explain("Serifu couldn’t start.", err.Error(), a.start)
}

// serverGone starts it again without a word, unless that keeps happening. When the library was another
// copy's and that one is gone, it is ours now.
func (a *app) serverGone(err error) {
	if a.leaving {
		return
	}
	report("the server", err)
	now := time.Now()
	recent := a.falls[:0]
	for _, t := range a.falls {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	a.falls = append(recent, now)
	trace("server gone", "times", len(a.falls))
	if len(a.falls) <= 3 {
		a.start()
		return
	}
	a.falls = nil
	words := "It left no message."
	if err != nil {
		words = "The last thing it said: " + err.Error()
	}
	a.explain("Serifu keeps stopping.", words, a.start)
}

// explain says what is wrong. The person tries again or gives up.
func (a *app) explain(title, words string, again func()) {
	switch a.ask(title, words, 0, "Try again", "Close Serifu") {
	case 0:
		again()
	default:
		a.close(false)
	}
}

/* ---------- what the page and the keys want ---------- */

// tone gives the window the colour of what is in it. The player is black in every theme.
func (a *app) tone() {
	c := a.memory.Room
	if a.page.player.Open {
		c = room{"#000000", true}
	}
	if c != a.w.room {
		a.w.paint(c)
		a.page.paint(c)
		a.mark.draw()
	}
}

func (a *app) refit() { a.w.fillScreen(a.wantFull || a.page.full) }

// toggleFull is F11. When the player fills the screen by itself, that is what to leave.
func (a *app) toggleFull() {
	if a.page.full {
		a.wantFull = false
		a.page.eval("document.exitFullscreen()")
		return
	}
	a.wantFull = !a.wantFull
	a.refit()
}

// folder asks for a folder and tells the page its path, or nothing when the person changed their mind.
func (a *app) folder(dir string) {
	if a.asking != nil {
		if a.asking.Title != folderTitle { // asked twice, and answered once
			a.page.tell("serifu:folder", nil)
		}
		return
	}
	path, err := a.chooseFolder(dir)
	report("choosing a folder", err)
	if path == "" {
		a.page.tell("serifu:folder", nil)
		return
	}
	a.page.tell("serifu:folder", path)
}

func (a *app) remember() {
	if a.w.hwnd != 0 {
		a.memory.Place = a.w.place()
	}
	report("remembering the window", a.memory.save())
}

/* ---------- ending ---------- */

func (a *app) close(ask bool) {
	if a.asking != nil {
		if !ask && !a.closeAfter { // whoever opened it has to be let go first
			a.closeAfter = true
			a.dismiss(-1)
		}
		return
	}
	if a.leaving || ask && !a.mayClose() {
		return
	}
	a.leaving = true
	a.remember()
	a.page.leave(func() {
		showWindow.Call(a.w.hwnd, swHide)
		trace("page left")
		a.page.drop()
		a.stop()
		ended := a.ended
		go func() {
			select {
			case <-ended:
				trace("server stopped")
			case <-time.After(7 * time.Second):
				trace("the server did not stop in time")
			}
			a.w.post(func() {
				destroyWindow.Call(a.w.hwnd)
				postQuitMessage.Call(0)
			})
		}()
	})
}

func (a *app) mayClose() bool {
	if a.server == nil {
		return true
	}
	if names := a.server.Watching(); len(names) > 0 && a.ask(stillWatching(names), "If you close Serifu now, it stops there too.", 1, "Close Serifu", "Keep it open") != 0 {
		return false
	}
	n := a.server.Downloading()
	if n == 0 {
		return true
	}
	title, words := "An episode is still downloading.", "If you close Serifu now, it goes on the next time you open it."
	if n > 1 {
		title, words = fmt.Sprintf("%d episodes are still downloading.", n), "If you close Serifu now, they go on the next time you open it."
	}
	return a.ask(title, words, 1, "Close Serifu", "Keep downloading") == 0
}

// stillWatching says which phones are.
func stillWatching(names []string) string {
	if len(names) == 1 {
		return names[0] + " is still watching."
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1] + " are still watching."
}

// end is for when Windows shuts down. The process may be gone as soon as this returns, so everything
// happens here.
func (a *app) end() {
	trace("the session ends")
	a.leaving = true
	a.remember()
	left := false
	a.page.leave(func() { left = true })
	pump(func() bool { return left }, 600*time.Millisecond)
	a.stop()
	select {
	case <-a.ended:
	case <-time.After(3500 * time.Millisecond):
	}
	trace("closed")
	os.Exit(0)
}

// pictures is the folder for saved pictures. Windows is asked, because it may be in OneDrive or on another disk.
func pictures() string {
	if dir := os.Getenv("SERIFU_PICTURES"); dir != "" {
		return dir
	}
	if dir, err := windows.KnownFolderPath(windows.FOLDERID_Pictures, 0); err == nil {
		return filepath.Join(dir, "Serifu")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Pictures", "Serifu")
}
