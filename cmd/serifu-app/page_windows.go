package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/webviewloader"

	"serifu/internal/host"
)

// Numbers of functions in WebView2.idl, counted through what each interface inherits.
const (
	envCreateController = 3

	controllerPutVisible     = 4
	controllerPutBounds      = 6
	controllerMoveFocus      = 12
	controllerOnKey          = 19
	controllerParentMoved    = 23
	controllerClose          = 24
	controllerGetView        = 25
	controller2PutBackground = 27
	controller4PutDrop       = 37

	viewSettings          = 3
	viewSource            = 4
	viewNavigate          = 5
	viewOnNavigation      = 7
	viewOnContent         = 9
	viewOnNavigated       = 15
	viewOnFrameNavigation = 17
	viewOnPermission      = 23
	viewOnProcessFailed   = 25
	viewAddScript         = 27
	viewExecuteScript     = 29
	viewOnMessage         = 34
	viewOnNewWindow       = 44
	viewOnTitle           = 46
	viewTitle             = 48
	viewOnFullScreen      = 52
	viewFullScreen        = 54
	view4OnDownload       = 75
	view11OnContextMenu   = 100
)

// What the browser is started with. A build for tests adds to it.
var browserArgs = []string{"--autoplay-policy=no-user-gesture-required"}

// What the page finds before its own scripts run: the mark, and the same way to talk to us as on the
// Mac. The page may not have its first element yet, but it has one before any script of its own runs.
const startScript = `if (window === top) {
	const v = chrome.webview, mark = () => { const e = document.documentElement; if (e) e.dataset.app = "win"; return !!e };
	if (!mark()) new MutationObserver((_, o) => { if (mark()) o.disconnect() }).observe(document, { childList: true });
	window.webkit = { messageHandlers: { serifu: { postMessage: (m) => v.postMessage(m) } } };
	new PerformanceObserver((l, o) => { if (l.getEntriesByName("first-contentful-paint").length) { o.disconnect(); v.postMessage({ type: "painted" }) } })
		.observe({ type: "paint", buffered: true });
}`

// told is anything the page says. docs/SPEC.md, section 12.
type told struct {
	Type     string   `json:"type"`
	BG       string   `json:"bg"`
	Dark     bool     `json:"dark"`
	Open     bool     `json:"open"`
	Playing  bool     `json:"playing"`
	Controls bool     `json:"controls"`
	N        int      `json:"n"`
	Part     *float64 `json:"part"`
	Dir      string   `json:"dir"`
}

// page is the web view, which only ever shows the page of our own server.
type page struct {
	a                     *app
	env, controller, view *com

	server string // the address of ours, "" until it is there
	ready  bool   // the view is there and has its script
	alive  bool   // the page is there and can be told what to do
	full   bool   // something in it fills the screen
	player told
	left   func()

	round   int // counts the views, so that a late answer for an old one is not taken for the new
	tries   int
	retries int
	crashes []time.Time
}

type environmentDone func(hr webviewloader.HRESULT, env *com)

func (f environmentDone) EnvironmentCompleted(hr webviewloader.HRESULT, env *webviewloader.ICoreWebView2Environment) webviewloader.HRESULT {
	f(hr, (*com)(unsafe.Pointer(env)))
	return 0
}

/* ---------- making it ---------- */

func (p *page) create() {
	p.a.mark.begin()
	if wait > 0 && p.tries == 0 {
		p.tries++
		p.a.w.after(wait, p.create)
		return
	}
	p.round++
	round := p.round
	// Set here, because the call for it comes after the first white frame.
	os.Setenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR", "FF"+strings.TrimPrefix(p.a.w.room.BG, "#"))
	err := webviewloader.CreateCoreWebView2EnvironmentWithOptions(environmentDone(func(hr webviewloader.HRESULT, env *com) {
		if p.round != round || p.a.leaving {
			return
		}
		if err := failed(uintptr(uint32(hr))); err != nil || env == nil {
			p.notMade(fmt.Errorf("the environment: %w", orUnknown(err)))
			return
		}
		trace("environment made")
		env.addRef()
		p.env = env
		h := handle(func(hr, controller uintptr) {
			if p.round != round || p.a.leaving {
				return
			}
			if err := failed(hr); err != nil || controller == 0 {
				p.notMade(fmt.Errorf("the controller: %w", orUnknown(err)))
				return
			}
			p.made(asObject(controller))
		})
		defer h.drop()
		if err := env.call(envCreateController, p.a.w.hwnd, uintptr(unsafe.Pointer(h))); err != nil {
			p.notMade(fmt.Errorf("the controller: %w", err))
		}
	}), webviewloader.WithUserDataFolder(p.a.s.profile()), webviewloader.WithAdditionalBrowserArguments(strings.Join(browserArgs, " ")))
	if err != nil {
		p.notMade(fmt.Errorf("the environment: %w", err))
	}
}

func orUnknown(err error) error {
	if err == nil {
		return fmt.Errorf("no reason given")
	}
	return err
}

// notMade tries again, because the last copy's browser may still be closing.
func (p *page) notMade(err error) {
	report("making the web view", err)
	p.drop()
	if p.tries++; p.tries < 4 {
		p.a.w.after(700*time.Millisecond, p.create)
		return
	}
	p.tries = 0
	p.a.w.post(func() {
		if p.a.ask("Serifu couldn’t show its page.", "Microsoft Edge WebView2 did not start: "+err.Error()+".\nRestarting the PC often helps.", 0, "Try again", "Close Serifu") == 0 {
			p.create()
		} else {
			p.a.close(false)
		}
	})
}

func (p *page) made(controller *com) {
	view, err := controller.object(controllerGetView)
	if err != nil {
		p.notMade(fmt.Errorf("the view: %w", err))
		return
	}
	controller.addRef()
	p.controller, p.view, p.tries = controller, view, 0
	trace("web view made")
	p.paint(p.a.w.room)
	p.a.mark.raise()
	p.fit()
	report("showing the web view", controller.call(controllerPutVisible, number(!p.a.w.minimized())))
	if c4, err := controller.as("97D418D5-A426-4E49-A151-E1A10F327D9E"); err == nil {
		_ = c4.call(controller4PutDrop, 0) // a file dropped on the window would open in place of the page
		c4.release()
	}
	p.settle()
	p.listen()

	round := p.round
	h := handle(func(hr, _ uintptr) {
		if p.round != round {
			return
		}
		report("the start script", failed(hr))
		trace("web view ready")
		p.ready = true
		if p.server != "" {
			p.open(p.server)
		}
	})
	defer h.drop()
	report("the start script", view.call(viewAddScript, uintptr(unsafe.Pointer(text(startScript))), uintptr(unsafe.Pointer(h))))
	p.focus()
}

// settle turns off what belongs to browsers.
func (p *page) settle() {
	s, err := p.view.object(viewSettings)
	if !report("the settings", err) {
		return
	}
	defer s.release()
	const devTools, statusBar, hostObjects, zoom, errorPage = 12, 10, 16, 18, 20
	_ = s.call(devTools, number(forTests))
	for _, slot := range []int{statusBar, hostObjects, zoom, errorPage} {
		report("a setting", s.call(slot, 0))
	}
	const browserKeys, passwords, autofill, pinch, swipe = 24, 26, 28, 30, 32
	for _, x := range []struct {
		id    string
		slots []int
	}{
		{"FDB5AB74-AF33-4854-84F0-0A631DEB5EBA", []int{browserKeys}},
		{"CB56846C-4168-4D53-B04F-03B6D6796FF2", []int{passwords, autofill}},
		{"183E7052-1D03-43A0-AB99-98E043B66B39", []int{pinch}},
		{"11CB3ACD-9BC8-43B8-83BF-F40753714F87", []int{swipe}},
	} {
		newer, err := s.as(x.id)
		if err != nil {
			continue // an older runtime
		}
		for _, slot := range x.slots {
			report("a setting", newer.call(slot, 0))
		}
		newer.release()
	}
}

// drop forgets the view. The rest of what it still says is not heard any more.
func (p *page) drop() {
	p.round++
	p.ready, p.alive = false, false
	if p.controller != nil {
		report("closing the web view", p.controller.call(controllerClose))
	}
	p.view.release()
	p.controller.release()
	p.env.release()
	p.view, p.controller, p.env = nil, nil, nil
}

/* ---------- its place and colour ---------- */

func (p *page) fit() {
	if p.controller == nil {
		return
	}
	r := clientRect(p.a.w.hwnd)
	report("the size of the web view", p.controller.call(controllerPutBounds, uintptr(unsafe.Pointer(&r))))
}

func (p *page) focus() {
	if p.controller != nil {
		const programmatic = 0
		_ = p.controller.call(controllerMoveFocus, programmatic)
	}
}

func (p *page) show(on bool) {
	if p.controller != nil {
		_ = p.controller.call(controllerPutVisible, number(on))
	}
}

func (p *page) moved() {
	if p.controller != nil {
		_ = p.controller.call(controllerParentMoved)
	}
}

func (p *page) paint(c room) {
	r, g, b, ok := c.rgb()
	if !ok || p.controller == nil {
		return
	}
	c2, err := p.controller.as("C979903E-D4CA-4228-92EB-47EE3FA96EAB")
	if err != nil {
		return
	}
	defer c2.release()
	const opaque = 0xFF // in the order alpha, red, green, blue
	_ = c2.call(controller2PutBackground, uintptr(opaque|uint32(r)<<8|uint32(g)<<16|uint32(b)<<24))
}

/* ---------- loading ---------- */

func (p *page) isOurs(address string) bool { return isOurs(p.server, address) }

// open shows the page of this server, at the place where it was.
func (p *page) open(server string) {
	place := "/"
	if p.view != nil {
		if old := p.view.str(viewSource); p.isOurs(old) {
			if u, err := url.Parse(old); err == nil {
				place = u.RequestURI()
			}
		}
	}
	p.server = server
	if !p.ready {
		return
	}
	load := func() {
		report("opening the page", p.view.call(viewNavigate, uintptr(unsafe.Pointer(text(server+place)))))
	}
	if p.alive { // the last server is gone, but the page may still know what it could not save
		p.leave(load)
	} else if wait > 0 {
		p.a.w.after(wait, load)
		wait = 0
	} else {
		load()
	}
}

// leave lets the page save the place. It gets half a second.
func (p *page) leave(done func()) {
	if !p.alive {
		done()
		return
	}
	once := func() {
		if done != nil {
			f := done
			done, p.left = nil, nil
			f()
		}
	}
	p.left = once
	p.eval(`Promise.resolve().then(() => window.serifuLeave?.()).catch(() => {}).then(() => chrome.webview.postMessage({ type: "left" }))`)
	p.a.w.after(500*time.Millisecond, once)
}

func (p *page) eval(js string) {
	if p.view != nil {
		report("a script", p.view.call(viewExecuteScript, uintptr(unsafe.Pointer(text(js))), 0))
	}
}

func (p *page) tell(event string, detail any) {
	if data, err := json.Marshal(detail); err == nil && p.alive {
		p.eval(fmt.Sprintf(`window.dispatchEvent(new CustomEvent(%q, { detail: %s }))`, event, data))
	}
}

// gone starts the page again after a crash, without a word unless that keeps happening.
func (p *page) gone(browser bool) {
	p.alive, p.full, p.player = false, false, told{}
	p.a.tone()
	p.a.refit()
	p.a.bar.show(0, -1)
	now := time.Now()
	recent := p.crashes[:0]
	for _, t := range p.crashes {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	p.crashes = append(recent, now)
	trace("page gone", "times", len(p.crashes), "browser", browser)
	again := func() {
		if browser {
			p.drop()
			p.create()
		} else if p.server != "" {
			p.open(p.server)
		}
	}
	if len(p.crashes) <= 3 {
		again()
		return
	}
	p.crashes = nil
	p.a.explain("Serifu keeps stopping.", "The page stopped working several times in a row.", again)
}

/* ---------- what it says ---------- */

// listen hears of everything the view does. What opens a window of its own or takes the view away is
// put off, because WebView2 waits for the answer.
func (p *page) listen() {
	v, round := p.view, p.round
	later := func(f func()) {
		p.a.w.post(func() {
			if p.round == round {
				f()
			}
		})
	}
	v.on(viewOnMessage, "messages", func(_, b uintptr) {
		args := asObject(b)
		if p.isOurs(args.str(3)) {
			p.received(args.str(4), later)
		}
	})
	navigation := func(_, b uintptr) {
		args := asObject(b)
		const uri, byPerson, cancel = 3, 4, 8
		address := args.str(uri)
		if p.isOurs(address) || address == "about:blank" {
			return
		}
		_ = args.call(cancel, 1)
		trace("not opened here", "address", address)
		if args.num(byPerson) != 0 {
			later(func() { openOutside(address) })
		}
	}
	v.on(viewOnNavigation, "navigation", navigation)
	v.on(viewOnFrameNavigation, "frames", navigation)
	v.on(viewOnContent, "content", func(_, b uintptr) {
		const isError = 3
		if asObject(b).num(isError) != 0 {
			return
		}
		trace("page arrived")
		// A new page starts from nothing, and says so only when there is something.
		p.alive, p.player = true, told{}
		p.a.tone()
		p.a.bar.show(0, -1)
	})
	v.on(viewOnNavigated, "loading", func(_, b uintptr) {
		const success, status, cancelled = 3, 4, 14
		args := asObject(b)
		if args.num(success) != 0 {
			trace("page loaded")
			p.retries = 0
			p.a.w.after(3*time.Second, func() { // it should have said that it has painted
				if p.round == round && p.alive && p.a.mark.on {
					trace("no word of a first paint")
					p.a.mark.end()
				}
			})
			return
		}
		why := args.num(status)
		trace("page not loaded", "status", why)
		if why == cancelled || p.server == "" {
			return
		}
		p.alive = false
		if p.retries++; p.retries <= 5 {
			p.a.w.after(time.Duration(p.retries)*200*time.Millisecond, func() {
				if p.round == round && !p.alive && !p.a.leaving {
					p.open(p.server)
				}
			})
			return
		}
		p.retries = 0
		later(func() {
			p.a.explain("Serifu’s page did not open.", fmt.Sprintf("WebView2 says error %d.", why), func() { p.open(p.server) })
		})
	})
	v.on(viewOnNewWindow, "new windows", func(_, b uintptr) {
		args := asObject(b)
		const uri, handled, byPerson = 3, 6, 8
		_ = args.call(handled, 1)
		address := args.str(uri)
		if args.num(byPerson) == 0 {
			return
		}
		later(func() {
			if p.isOurs(address) {
				report("opening the page", p.view.call(viewNavigate, uintptr(unsafe.Pointer(text(address)))))
			} else {
				openOutside(address)
			}
		})
	})
	v.on(viewOnTitle, "the title", func(_, _ uintptr) { p.a.w.title(p.view.str(viewTitle)) })
	v.on(viewOnFullScreen, "full screen", func(_, _ uintptr) {
		full := p.view.num(viewFullScreen) != 0
		later(func() { p.full = full; p.a.refit() })
	})
	v.on(viewOnPermission, "permissions", func(_, b uintptr) {
		const kind, state, allow, deny = 4, 7, 1, 2
		const severalDownloads, autoplay = 7, 9
		args := asObject(b)
		answer := uintptr(deny)
		if k := args.num(kind); k == severalDownloads || k == autoplay {
			answer = allow
		}
		_ = args.call(state, answer)
	})
	v.on(viewOnProcessFailed, "crashes", func(_, b uintptr) {
		const browserExited, pageExited = 0, 1
		kind := asObject(b).num(3)
		trace("a browser process failed", "kind", kind)
		if kind == browserExited || kind == pageExited {
			later(func() { p.gone(kind == browserExited) })
		}
	})
	p.controller.on(controllerOnKey, "keys", func(_, b uintptr) {
		const kind, key, info, handled, down = 3, 4, 5, 8, 0
		args := asObject(b)
		if args.num(key) != vkF11 {
			return
		}
		_ = args.call(handled, 1)
		if args.num(kind) == down && args.num(info)&(1<<30) == 0 {
			later(p.a.toggleFull)
		}
	})
	if v4, err := v.as("20D02D59-6DF2-42DC-BD06-F98A694B1302"); report("downloads", err) {
		v4.on(view4OnDownload, "downloads", func(_, b uintptr) { p.save(asObject(b), later) })
		v4.release()
	}
	if v11, err := v.as("0BE78E56-C193-4051-B943-23B460C08BDB"); err == nil {
		v11.on(view11OnContextMenu, "the context menu", func(_, b uintptr) { trimMenu(asObject(b)) })
		v11.release()
	}
}

func (p *page) received(words string, later func(func())) {
	var m told
	if json.Unmarshal([]byte(words), &m) != nil {
		return
	}
	switch m.Type {
	case "room":
		c := room{m.BG, m.Dark}
		if _, _, _, ok := c.rgb(); ok {
			p.a.memory.Room = c
			p.a.tone()
			p.a.remember()
		}
	case "player":
		p.player = m
		p.a.tone()
	case "badge":
		part := -1.0
		if m.Part != nil && *m.Part > 0 { // nothing yet looks better as a bar that only moves
			part = *m.Part
		}
		p.a.bar.show(max(m.N, 0), part)
	case "folder":
		later(func() { p.a.folder(m.Dir) })
	case "painted":
		trace("first paint")
		p.a.mark.end()
	case "left":
		if p.left != nil {
			later(func() {
				if p.left != nil {
					p.left()
				}
			})
		}
	default:
		if listener != nil {
			listener(words)
		}
	}
}

// wait makes a start slower. Only a build for tests sets it.
var wait time.Duration

// listener hears what only a build for tests understands.
var listener func(words string)

func openOutside(address string) {
	if l := strings.ToLower(address); strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") {
		go func() { report("opening a link", host.Open(address)) }()
	}
}

func trimMenu(args *com) {
	const slotItems, slotHandled = 3, 8
	const slotCount, slotAt, slotRemove = 3, 4, 5
	const slotName, slotKind, line = 3, 8, 3
	items, err := args.object(slotItems)
	if err != nil {
		return
	}
	defer items.release()
	var names []string
	for i := range items.num(slotCount) {
		name := ""
		var item *com
		if items.call(slotAt, uintptr(i), uintptr(unsafe.Pointer(&item))) == nil && item != nil {
			if name = item.str(slotName); item.num(slotKind) == line {
				name = "-"
			}
			item.release()
		}
		names = append(names, name)
	}
	stay := 0
	drops := menuDrops(names)
	for i := len(drops) - 1; i >= 0; i-- {
		if drops[i] {
			_ = items.call(slotRemove, uintptr(i))
		} else {
			stay++
		}
	}
	if stay == 0 {
		_ = args.call(slotHandled, 1) // no menu at all
	}
}

/* ---------- saved pictures ---------- */

func (p *page) save(args *com, later func(func())) {
	const slotOperation, slotCancel, slotPath, slotPutPath, slotHandled = 3, 5, 6, 7, 9
	const slotOnState, slotURI, slotState, slotReason = 7, 9, 16, 17
	const interrupted, completed = 1, 2
	cancel := func() { _ = args.call(slotCancel, 1) }
	_ = args.call(slotHandled, 1) // no browser window about it
	op, err := args.object(slotOperation)
	if !report("a download", err) {
		cancel()
		return
	}
	if from := op.str(slotURI); !p.isOurs(strings.TrimPrefix(from, "blob:")) {
		trace("not saved", "address", from)
		cancel()
		op.release()
		return
	}
	dir := pictures()
	err = os.MkdirAll(dir, 0o755)
	if err == nil {
		path := freeName(dir, filepath.Base(args.str(slotPath)))
		err = args.call(slotPutPath, uintptr(unsafe.Pointer(text(path))))
	}
	if !report("saving a picture", err) {
		cancel()
		op.release()
		later(func() { p.notSaved(dir) })
		return
	}
	done := false
	op.on(slotOnState, "a download", func(_, _ uintptr) {
		state := op.num(slotState)
		if done || state != interrupted && state != completed {
			return
		}
		done = true
		trace("picture", "state", state, "reason", op.num(slotReason))
		later(func() {
			op.release()
			if state == interrupted {
				p.notSaved(dir)
			}
		})
	})
}

func (p *page) notSaved(dir string) {
	if p.a.asking == nil && !p.a.leaving {
		p.a.ask("The picture couldn’t be saved.", "Look whether the disk is full, and whether Windows lets Serifu write to "+dir+".", 0, "OK")
	}
}
