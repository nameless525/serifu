//go:build rig

// A build with -tags rig takes orders, so that tests can press, look and break things in the real window.
//
// SERIFU_RIG=1 takes them on standard input and answers on standard output (give it pipes: a windowed
// program has no console). SERIFU_RIG=4700 takes them on 127.0.0.1:4700 instead, one caller at a time.
// SERIFU_RIG_PORT=9333 opens WebView2's debugging port there as well.
// SERIFU_RIG_SLOW=8000 makes a start take that many milliseconds longer, half of them before the web view is
// made and half before it loads the page, for a look at what stands there meanwhile.
//
// One order a line, and one line back for each, before the next order is read. What fails begins with
// "error". Orders work while a question is open. When standard input ends, the window closes.
//
//	js BODY            runs the body of an async function in the page; "return 1+1" answers 2. No line breaks
//	key NAME           presses a key as the keyboard does: f, shift+n, ctrl+k, f11, esc, alt+left, space
//	post NAME          the same straight to the page's window, for when ours can't come to the front
//	type WORDS         writes words with the keyboard
//	click X Y [TIMES]  with the real mouse, counted as the page counts
//	shot FILE          a picture of the page alone, png
//	frame FILE         a picture of the window with its frame, as it is on the screen
//	print FILE         the same, drawn by the window itself, for when something is in front of it
//	desktop FILE       a picture of the whole screen
//	state              what the window, the page and the server are doing, as JSON. "mark" is what stands
//	                   there until the page does: "", "mark" or "line"
//	bar                the colour that the title bar and the border should have, and the ones they have
//	windows            all windows of this process
//	front              brings the window to the front, and says whether it is
//	size W H           of the page, as the page counts
//	place X Y          the corner of the window, in pixels
//	min, max, restore  the buttons of the title bar
//	full               what F11 does
//	sheet              the question that is open: title | text | [button] ...
//	answer BUTTON      presses that button of it, by its name. In the window for a folder: Choose or Cancel
//	close              the close button. quit is the same without the question, as the installer does it
//	endsession         what Windows says when it shuts down
//	cdp METHOD JSON    a call of the DevTools protocol. "cdp Page.crash {}" ends the page's process,
//	                   "cdp Browser.crash {}" the whole browser
//
// Pictures need a screen: on a machine without one, or with it locked, frame and desktop are black.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const forTests = true

func init() {
	if port := os.Getenv("SERIFU_RIG_PORT"); port != "" {
		browserArgs = append(browserArgs, "--remote-debugging-address=127.0.0.1", "--remote-debugging-port="+port)
	}
	if ms, _ := strconv.Atoi(os.Getenv("SERIFU_RIG_SLOW")); ms > 0 {
		wait = time.Duration(ms) * time.Millisecond / 2
	}
}

var (
	shlwapi = windows.NewLazySystemDLL("shlwapi.dll")

	clientToScreen         = user32.NewProc("ClientToScreen")
	dwmGetWindowAttribute  = dwmapi.NewProc("DwmGetWindowAttribute")
	getClassName           = user32.NewProc("GetClassNameW")
	getDC                  = user32.NewProc("GetDC")
	getDIBits              = gdi32.NewProc("GetDIBits")
	getSystemMetrics       = user32.NewProc("GetSystemMetrics")
	getWindowRect          = user32.NewProc("GetWindowRect")
	getWindowText          = user32.NewProc("GetWindowTextW")
	mapVirtualKey          = user32.NewProc("MapVirtualKeyW")
	printWindow            = user32.NewProc("PrintWindow")
	releaseDC              = user32.NewProc("ReleaseDC")
	sendInput              = user32.NewProc("SendInput")
	setCursorPos           = user32.NewProc("SetCursorPos")
	shCreateStreamOnFileEx = shlwapi.NewProc("SHCreateStreamOnFileEx")
	systemParametersInfo   = user32.NewProc("SystemParametersInfoW")
)

type rig struct {
	a      *app
	answer chan string
	script int // the number of the script that is waited for
}

func startTests(a *app) {
	how := os.Getenv("SERIFU_RIG")
	if how == "" {
		return
	}
	r := &rig{a: a}
	listener = r.heard
	const setForegroundLockTimeout = 0x2001 // or Windows keeps us behind the program that runs the test
	systemParametersInfo.Call(setForegroundLockTimeout, 0, 0, 0)
	if port, _ := strconv.Atoi(how); port > 1 {
		ln, err := net.Listen("tcp4", "127.0.0.1:"+how)
		if !report("the port for orders", err) {
			return
		}
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				r.serve(c, c)
				c.Close()
			}
		}()
		return
	}
	go func() {
		r.serve(os.Stdin, os.Stdout)
		a.w.post(func() { a.close(false) }) // the test is gone
	}()
}

func (r *rig) serve(in io.Reader, out io.Writer) {
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		order, rest, _ := strings.Cut(strings.TrimSpace(lines.Text()), " ")
		if order == "" {
			continue
		}
		answer := make(chan string, 4)
		r.a.w.post(func() {
			r.answer = answer
			r.obey(order, rest)
		})
		words := "error no answer in 20 seconds"
		select {
		case words = <-answer:
		case <-time.After(20 * time.Second):
		}
		fmt.Fprintln(out, strings.NewReplacer("\r", "", "\n", `\n`).Replace(words))
	}
}

func (r *rig) say(v any) {
	select {
	case r.answer <- fmt.Sprint(v):
	default:
	}
}

func (r *rig) sayError(err error) {
	if err != nil {
		r.say("error " + err.Error())
	} else {
		r.say("ok")
	}
}

func (r *rig) obey(order, rest string) {
	a, hwnd := r.a, r.a.w.hwnd
	words := strings.Fields(rest)
	num := func(i int) int32 {
		if i >= len(words) {
			return 0
		}
		f, _ := strconv.ParseFloat(words[i], 64)
		return int32(f)
	}
	switch order {
	case "js":
		if !a.page.alive {
			r.say("error no page")
			return
		}
		r.script++
		a.page.eval(fmt.Sprintf(`(async () => { %s })().then((v) => typeof v === "string" ? v : JSON.stringify(v) ?? "undefined", (e) => "error " + e)
			.then((v) => chrome.webview.postMessage({ type: "rig", n: %d, v }))`, rest, r.script))
	case "key":
		r.sayError(r.press(rest))
	case "post":
		r.sayError(r.postKey(rest))
	case "type":
		var in []input
		for _, u := range windows.StringToUTF16(rest) {
			if u != 0 {
				in = append(in, keyInput(0, u, 4), keyInput(0, u, 4|2)) // as a character, down and up
			}
		}
		r.sayError(r.send(in))
	case "click":
		p := point{scale(num(0), dpiOf(hwnd)), scale(num(1), dpiOf(hwnd))}
		clientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&p)))
		setCursorPos.Call(uintptr(p.X), uintptr(p.Y))
		var in []input
		for range max(num(2), 1) {
			in = append(in, mouseInput(2), mouseInput(4))
		}
		r.sayError(r.send(in))
	case "shot":
		r.shot(rest)
	case "frame", "desktop", "print":
		img, err := r.picture(order)
		if err == nil {
			err = writePNG(rest, img)
		}
		r.sayError(err)
	case "state":
		r.state()
	case "bar":
		r.bar()
	case "windows":
		r.say(strings.Join(ourWindows(), "; "))
	case "front":
		a.w.comeForward()
		r.say(inFront(hwnd))
	case "size":
		dpi := dpiOf(hwnd)
		b := rect{0, 0, scale(num(0), dpi), scale(num(1), dpi)}
		adjustWindowRectExForDpi.Call(uintptr(unsafe.Pointer(&b)), wsOverlappedWindow, 0, 0, uintptr(dpi))
		setWindowPos.Call(hwnd, 0, 0, 0, uintptr(b.w()), uintptr(b.h()), swpNoMove|swpNoZOrder|swpNoActivate)
		c := clientRect(hwnd)
		r.say(fmt.Sprintf("%dx%d", c.w(), c.h()))
	case "place":
		setWindowPos.Call(hwnd, 0, uintptr(num(0)), uintptr(num(1)), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
		r.say(windowRect(hwnd))
	case "min":
		const minimize = 6
		showWindow.Call(hwnd, minimize)
		r.say("ok")
	case "max":
		showWindow.Call(hwnd, swMaximize)
		r.say("ok")
	case "restore":
		showWindow.Call(hwnd, swRestore)
		r.say("ok")
	case "full":
		a.toggleFull()
		r.say("ok")
	case "sheet":
		if a.asking == nil {
			r.say("none")
			return
		}
		words := []string{a.asking.Title, a.asking.Text}
		for _, b := range a.asking.Buttons {
			words = append(words, "["+b+"]")
		}
		r.say(strings.Join(words, " | "))
	case "answer":
		r.sayError(r.pressButton(rest))
	case "close":
		postMessage.Call(hwnd, wmClose, 0, 0)
		r.say("ok")
	case "quit":
		postMessage.Call(hwnd, wmClose, closeWithoutAsking, 0)
		r.say("ok")
	case "endsession":
		r.say("ok")
		time.Sleep(100 * time.Millisecond) // for the answer to get out
		if yes, _, _ := sendMessage.Call(hwnd, wmQueryEndSession, 0, 0); yes != 0 {
			sendMessage.Call(hwnd, wmEndSession, 1, 0)
		}
	case "cdp":
		method, params, _ := strings.Cut(rest, " ")
		if params == "" {
			params = "{}"
		}
		answer := r.answer
		h := handle(func(hr, result uintptr) {
			if err := failed(hr); err != nil {
				answer <- "error " + err.Error()
			} else {
				answer <- textAt(result)
			}
		})
		defer h.drop()
		const viewDevTools = 36
		if err := a.page.view.call(viewDevTools, uintptr(unsafe.Pointer(text(method))), uintptr(unsafe.Pointer(text(params))), uintptr(unsafe.Pointer(h))); err != nil {
			r.sayError(err)
		} else if strings.HasSuffix(method, ".crash") {
			r.say("ok") // nobody is left to answer
		}
	default:
		r.say("error unknown order")
	}
}

// heard gets what a script of "js" gave back.
func (r *rig) heard(words string) {
	var m struct {
		Type, V string
		N       int
	}
	if json.Unmarshal([]byte(words), &m) == nil && m.Type == "rig" && m.N == r.script {
		r.say(m.V)
	}
}

func (r *rig) state() {
	a := r.a
	var url string
	if a.page.view != nil {
		url = a.page.view.str(viewSource)
	}
	title := make([]uint16, 300)
	getWindowText.Call(a.w.hwnd, uintptr(unsafe.Pointer(&title[0])), 300)
	mark := ""
	if a.mark.hwnd != 0 {
		if mark = "mark"; a.mark.words != "" {
			mark = "line"
		}
	}
	s := map[string]any{"mark": mark, "url": url, "title": windows.UTF16ToString(title), "alive": a.page.alive, "visible": a.w.visible(), "minimized": a.w.minimized(),
		"front": inFront(a.w.hwnd), "full": a.w.full, "pageFull": a.page.full, "dpi": dpiOf(a.w.hwnd), "frame": fmt.Sprint(windowRect(a.w.hwnd)), "place": a.w.place(),
		"player": map[string]bool{"open": a.page.player.Open, "playing": a.page.player.Playing, "controls": a.page.player.Controls},
		"badge":  a.bar.n, "part": a.bar.part, "room": a.w.room, "asking": a.asking != nil, "crashes": len(a.page.crashes), "version": version}
	if a.server != nil {
		s["server"], s["joined"], s["downloading"], s["viewers"] = a.server.URL(), a.server.Joined(), a.server.Downloading(), a.server.Viewers()
	}
	data, _ := json.Marshal(s)
	r.say(string(data))
}

func (r *rig) bar() {
	img, err := r.picture("frame")
	if err != nil {
		r.sayError(err)
		return
	}
	hex := func(x, y int) string {
		c := img.RGBAAt(x, y)
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	b, dpi := img.Bounds(), dpiOf(r.a.w.hwnd)
	r.say(fmt.Sprintf("want %s dark %v, bar %s, border %s", r.a.w.room.BG, r.a.w.room.Dark, hex(b.Dx()/2, int(scale(6, dpi))), hex(b.Dx()/2, b.Dy()-1)))
}

func (r *rig) pressButton(button string) error {
	q := r.a.asking
	if q == nil {
		return fmt.Errorf("no question is open")
	}
	if q.Title == folderTitle {
		const ok = 1
		if h := r.a.popup(); h != 0 && button == "Choose" {
			postMessage.Call(h, wmCommand, ok, 0)
			return nil
		}
		if r.a.dismiss(-1) {
			return nil
		}
	} else if i := slices.Index(q.Buttons, button); i < 0 {
		return fmt.Errorf("there is no such button")
	} else if r.a.dismiss(i) {
		return nil
	}
	return fmt.Errorf("its window was not found")
}

/* ---------- keys and mouse ---------- */

// input is the system's INPUT, with room for its largest kind.
type input struct {
	kind uint32
	_    uint32
	data [32]byte
}

func keyInput(vk, scan uint16, flags uint32) input {
	in := input{kind: 1}
	*(*[2]uint16)(unsafe.Pointer(&in.data[0])) = [2]uint16{vk, scan}
	*(*uint32)(unsafe.Pointer(&in.data[4])) = flags
	return in
}

func mouseInput(flags uint32) input {
	in := input{}
	*(*uint32)(unsafe.Pointer(&in.data[12])) = flags
	return in
}

func (r *rig) send(in []input) error {
	if !inFront(r.a.w.hwnd) && r.a.asking == nil {
		if r.a.w.comeForward(); !inFront(r.a.w.hwnd) {
			return fmt.Errorf("the window is not in front")
		}
	}
	if len(in) == 0 {
		return nil
	}
	if n, _, err := sendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0])); int(n) != len(in) {
		return fmt.Errorf("%d of %d keys were taken: %w", n, len(in), err)
	}
	return nil
}

var keyNames = map[string]uint16{"ctrl": 0x11, "shift": 0x10, "alt": 0x12, "win": 0x5B, "space": 0x20, "return": 0x0D, "enter": 0x0D, "esc": 0x1B, "tab": 0x09, "backspace": 0x08,
	"left": 0x25, "up": 0x26, "right": 0x27, "down": 0x28, "home": 0x24, "end": 0x23, "delete": 0x2E, ",": 0xBC, ".": 0xBE, "/": 0xBF, "[": 0xDB, "]": 0xDD, "-": 0xBD, "+": 0xBB,
	"playpause": 0xB3, "nexttrack": 0xB0, "previoustrack": 0xB1}

func keyCode(name string) (uint16, error) {
	name = strings.ToLower(name)
	if vk, ok := keyNames[name]; ok {
		return vk, nil
	}
	if len(name) == 1 && (name[0] >= 'a' && name[0] <= 'z' || name[0] >= '0' && name[0] <= '9') {
		return uint16(strings.ToUpper(name)[0]), nil
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(name, "f")); err == nil && n >= 1 && n <= 24 {
		return uint16(0x70 + n - 1), nil
	}
	return 0, fmt.Errorf("no key is called %q", name)
}

func scanCode(vk uint16) uint16 {
	s, _, _ := mapVirtualKey.Call(uintptr(vk), 0)
	return uint16(s)
}

func (r *rig) press(what string) error {
	var down, up []input
	for _, name := range strings.Split(what, "+") {
		vk, err := keyCode(name)
		if err != nil {
			return err
		}
		flags := uint32(0)
		if vk >= 0x21 && vk <= 0x2E || vk >= 0xA6 && vk <= 0xB7 {
			flags = 1 // the extended half of the keyboard
		}
		down = append(down, keyInput(vk, scanCode(vk), flags))
		up = append([]input{keyInput(vk, scanCode(vk), flags|2)}, up...)
	}
	return r.send(append(down, up...))
}

// postKey leaves the state of Ctrl and Shift as it is, so it is only for single keys.
func (r *rig) postKey(name string) error {
	vk, err := keyCode(name)
	if err != nil {
		return err
	}
	to := r.a.w.hwnd
	for h, class := to, text("Chrome_WidgetWin_0"); h != 0; class = nil { // down to the innermost
		next, _, _ := findWindowEx.Call(h, 0, uintptr(unsafe.Pointer(class)), 0)
		if next != 0 {
			to = next
		}
		h = next
	}
	info := uintptr(1) | uintptr(scanCode(vk))<<16
	const wmKeyUp = 0x0101
	postMessage.Call(to, wmKeyDown, uintptr(vk), info)
	postMessage.Call(to, wmKeyUp, uintptr(vk), info|3<<30)
	return nil
}

/* ---------- looking ---------- */

func inFront(hwnd uintptr) bool {
	h, _, _ := getForegroundWindow.Call()
	return h == hwnd
}

func windowRect(hwnd uintptr) (r rect) {
	getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return
}

func ourWindows() (out []string) {
	for h := uintptr(0); ; {
		h, _, _ = findWindowEx.Call(0, h, 0, 0)
		if h == 0 {
			return
		}
		var pid uint32
		getWindowThreadProcessID.Call(h, uintptr(unsafe.Pointer(&pid)))
		if pid != windows.GetCurrentProcessId() {
			continue
		}
		class, title := make([]uint16, 100), make([]uint16, 300)
		getClassName.Call(h, uintptr(unsafe.Pointer(&class[0])), 100)
		getWindowText.Call(h, uintptr(unsafe.Pointer(&title[0])), 300)
		shown, _, _ := isWindowVisible.Call(h)
		out = append(out, fmt.Sprintf("%s %q visible %v %v", windows.UTF16ToString(class), windows.UTF16ToString(title), shown != 0, windowRect(h)))
	}
}

// shot is the page as WebView2 draws it.
func (r *rig) shot(path string) {
	if !r.a.page.alive {
		r.say("error no page")
		return
	}
	const write, create = 0x1, 0x1000
	var stream *com
	hr, _, _ := shCreateStreamOnFileEx.Call(uintptr(unsafe.Pointer(text(path))), write|create, 0x80, 1, 0, uintptr(unsafe.Pointer(&stream)))
	if err := failed(hr); err != nil {
		r.sayError(err)
		return
	}
	answer := r.answer
	h := handle(func(hr, _ uintptr) {
		stream.release()
		if err := failed(hr); err != nil {
			answer <- "error " + err.Error()
		} else {
			answer <- "ok"
		}
	})
	defer h.drop()
	const viewCapture, asPNG = 30, 0
	if err := r.a.page.view.call(viewCapture, asPNG, uintptr(unsafe.Pointer(stream)), uintptr(unsafe.Pointer(h))); err != nil {
		r.sayError(err)
	}
}

func (r *rig) picture(of string) (*image.RGBA, error) {
	hwnd := r.a.w.hwnd
	var b rect
	switch of {
	case "desktop":
		at := func(n uintptr) int32 { v, _, _ := getSystemMetrics.Call(n); return int32(v) }
		b = rect{at(76), at(77), at(76) + at(78), at(77) + at(79)} // all screens together
	case "frame":
		const frameBounds = 9 // without the shadow
		if hr, _, _ := dwmGetWindowAttribute.Call(hwnd, frameBounds, uintptr(unsafe.Pointer(&b)), unsafe.Sizeof(b)); failed(hr) != nil {
			b = windowRect(hwnd)
		}
	default:
		b = windowRect(hwnd)
	}
	w, h := b.w(), b.h()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("nothing to see: %v", b)
	}
	screen, _, _ := getDC.Call(0)
	defer releaseDC.Call(0, screen)
	dc, _, _ := createCompatibleDC.Call(screen)
	defer deleteDC.Call(dc)
	bitmap, _, _ := createCompatibleBitmap.Call(screen, uintptr(w), uintptr(h))
	defer deleteObject.Call(bitmap)
	old, _, _ := selectObject.Call(dc, bitmap)
	var ok uintptr
	if of == "print" {
		const fullContent = 2
		ok, _, _ = printWindow.Call(hwnd, dc, fullContent)
	} else {
		const copyAll = 0x00CC0020 | 0x40000000
		ok, _, _ = bitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), screen, uintptr(b.Left), uintptr(b.Top), copyAll)
	}
	selectObject.Call(dc, old)
	if ok == 0 {
		return nil, fmt.Errorf("the screen can't be read")
	}
	head := struct {
		size                  uint32
		w, h                  int32
		planes, bits          uint16
		compression, sizeData uint32
		x, y                  int32
		used, important       uint32
		_                     uint32
	}{size: 40, w: w, h: -h, planes: 1, bits: 32}
	data := make([]byte, int(w)*int(h)*4)
	if n, _, err := getDIBits.Call(dc, bitmap, 0, uintptr(h), uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&head)), 0); n == 0 {
		return nil, fmt.Errorf("the picture can't be read: %w", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	for i := 0; i < len(data); i += 4 {
		img.SetRGBA(i/4%int(w), i/4/int(w), color.RGBA{data[i+2], data[i+1], data[i], 255})
	}
	return img, nil
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err = png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
