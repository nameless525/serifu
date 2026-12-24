package main

import (
	"errors"
	"fmt"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const windowClassName = "Serifu" // the installer looks for it

// window is the one window, with the system's own title bar in the page's colour. Everything but
// post belongs to the thread that made it.
type window struct {
	hwnd  uintptr
	brush uintptr
	room  room

	full   bool
	style  uintptr // this and the placement are from before full screen
	before placement

	mu    sync.Mutex
	queue []func()

	// What happens to it, for the app.
	onSize    func(minimized bool)
	onMove    func()
	onFocus   func()
	onClose   func(ask bool)
	onEnd     func() // the system shuts down, or the person logs off
	onForward func()
	onF11     func()
	onOther   func(msg uint32)
}

// open puts the window on the screen: at once, in the last colour, without anything in it.
func (w *window) open(m memory, id uintptr) error {
	instance, _, _ := getModuleHandle.Call(0)
	proc := syscall.NewCallback(func(hwnd, msg, wParam, lParam uintptr) uintptr { return w.proc(hwnd, uint32(msg), wParam, lParam) })
	cursor, _, _ := loadCursor.Call(0, 32512) // the arrow
	class := windowClass{Proc: proc, Instance: instance, Cursor: cursor, ClassName: text(windowClassName),
		Icon: icon(instance, 32), SmallIcon: icon(instance, 16)}
	class.Size = uint32(unsafe.Sizeof(class))
	if r, _, err := registerClassEx.Call(uintptr(unsafe.Pointer(&class))); r == 0 {
		return fmt.Errorf("the window class: %w", err)
	}

	p := whereToOpen(m.Place)
	w.setBrush(m.Room)
	hwnd, _, err := createWindowEx.Call(0, uintptr(unsafe.Pointer(class.ClassName)), uintptr(unsafe.Pointer(text("Serifu"))),
		wsOverlappedWindow|wsClipChildren, uintptr(p.X), uintptr(p.Y), uintptr(p.W), uintptr(p.H), 0, 0, instance, 0)
	if hwnd == 0 {
		return fmt.Errorf("the window: %w", err)
	}
	w.mu.Lock()
	w.hwnd = hwnd
	w.mu.Unlock()
	setProp.Call(hwnd, uintptr(unsafe.Pointer(text(libraryProp))), id)
	w.paint(m.Room)

	// Unseen until it has its colour, because the system shows a new window white for a moment.
	const cloak = 13
	_ = dwmSet(hwnd, cloak, 1)
	how := uintptr(swNormal)
	if p.Max {
		how = swMaximize
	}
	showWindow.Call(hwnd, how)
	if !w.visible() { // the first call may follow the wish of whoever started us instead
		showWindow.Call(hwnd, how)
	}
	updateWindow.Call(hwnd)
	_ = dwmSet(hwnd, cloak, 0)
	setForegroundWindow.Call(hwnd)
	postMessage.Call(hwnd, wmPosted, 0, 0) // for what was posted before there was a window
	return nil
}

// icon is ours from the resources, or the system's plain one in a build without them.
func icon(instance uintptr, size int32) uintptr {
	const imageIcon, primary, shared = 1, 1, 0x8000
	monitor, _, _ := monitorFromWindow.Call(0, primary)
	size = scale(size, dpiOfMonitor(monitor))
	if h, _, _ := loadImage.Call(instance, 1, imageIcon, uintptr(size), uintptr(size), 0); h != 0 {
		return h
	}
	h, _, _ := loadImage.Call(0, 32512, imageIcon, 0, 0, shared)
	return h
}

func whereToOpen(p place) place {
	const orNone, orPrimary = 0, 1
	r := rect{p.X, p.Y, p.X + p.W, p.Y + p.H}
	monitor, _, _ := monitorFromRect.Call(uintptr(unsafe.Pointer(&r)), orNone)
	seen := monitor != 0
	if !seen {
		monitor, _, _ = monitorFromRect.Call(uintptr(unsafe.Pointer(&r)), orPrimary)
	}
	return p.on(infoOf(monitor).Work, dpiOfMonitor(monitor), seen)
}

func (w *window) placement() placement {
	p := placement{Length: uint32(unsafe.Sizeof(placement{}))}
	getWindowPlacement.Call(w.hwnd, uintptr(unsafe.Pointer(&p)))
	return p
}

// place is where the window is when it neither fills the screen nor is minimised.
func (w *window) place() place {
	p := w.placement()
	if w.full {
		p = w.before
	}
	monitor, _, _ := monitorFromWindow.Call(w.hwnd, 2)
	// This frame is counted from the free area of the screen, not from its corner.
	m, r := infoOf(monitor), p.Normal
	dx, dy := m.Work.Left-m.Area.Left, m.Work.Top-m.Area.Top
	const showMinimized, backToMax = 2, 2
	return place{X: r.Left + dx, Y: r.Top + dy, W: r.w(), H: r.h(), DPI: dpiOf(w.hwnd),
		Max: p.ShowCmd == swMaximize || p.ShowCmd == showMinimized && p.Flags&backToMax != 0}
}

func (w *window) visible() bool {
	r, _, _ := isWindowVisible.Call(w.hwnd)
	return r != 0
}

func (w *window) minimized() bool {
	r, _, _ := isIconic.Call(w.hwnd)
	return r != 0
}

func (w *window) setBrush(c room) {
	r, g, b, ok := c.rgb()
	if !ok {
		return
	}
	old := w.brush
	w.room = c
	w.brush, _, _ = createSolidBrush.Call(uintptr(colorRef(r, g, b)))
	if old != 0 {
		deleteObject.Call(old)
	}
}

// paint gives the frame and what is behind the page the colour of the room.
func (w *window) paint(c room) {
	r, g, b, ok := c.rgb()
	if !ok {
		return
	}
	w.setBrush(c)
	const darkMode, darkModeEarly, border, caption = 20, 19, 34, 35
	if dwmSet(w.hwnd, darkMode, uint32(number(c.Dark))) != nil {
		_ = dwmSet(w.hwnd, darkModeEarly, uint32(number(c.Dark)))
	}
	// Windows 11 only. Before that the title bar is black or white.
	if dwmSet(w.hwnd, caption, colorRef(r, g, b)) != nil && w.visible() {
		// Windows 10 changes the bar only when the window becomes active or stops being it.
		front, _, _ := getForegroundWindow.Call()
		sendMessage.Call(w.hwnd, wmNCActivate, number(front != w.hwnd), 0)
		sendMessage.Call(w.hwnd, wmNCActivate, number(front == w.hwnd), 0)
	}
	_ = dwmSet(w.hwnd, border, colorRef(r, g, b))
	invalidateRect.Call(w.hwnd, 0, 1)
}

func (w *window) title(s string) {
	if s == "" {
		s = "Serifu"
	}
	setWindowText.Call(w.hwnd, uintptr(unsafe.Pointer(text(s))))
}

func (w *window) comeForward() {
	if w.minimized() {
		showWindow.Call(w.hwnd, swRestore)
	}
	setForegroundWindow.Call(w.hwnd)
}

// fillScreen covers the screen the window is on, or puts everything back.
func (w *window) fillScreen(on bool) {
	if on == w.full {
		return
	}
	if on {
		w.before = w.placement()
		style, _, _ := getWindowLongPtr.Call(w.hwnd, gwlStyle)
		// Not even maximised, or the taskbar stays in front. The placement brings that back.
		w.style = style &^ wsMaximize
		w.full = true
		setWindowLongPtr.Call(w.hwnd, gwlStyle, w.style&^wsOverlappedWindow)
		w.coverScreen()
		return
	}
	w.full = false
	setWindowLongPtr.Call(w.hwnd, gwlStyle, w.style)
	setWindowPlacement.Call(w.hwnd, uintptr(unsafe.Pointer(&w.before)))
	setWindowPos.Call(w.hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoOwnerZ|swpFrameChanged)
}

func (w *window) coverScreen() {
	monitor, _, _ := monitorFromWindow.Call(w.hwnd, 2) // the nearest
	a := infoOf(monitor).Area
	setWindowPos.Call(w.hwnd, 0, uintptr(a.Left), uintptr(a.Top), uintptr(a.w()), uintptr(a.h()), swpNoOwnerZ|swpFrameChanged)
}

// post runs f on the window's thread, also while a question or a menu is open there.
func (w *window) post(f func()) {
	w.mu.Lock()
	w.queue = append(w.queue, f)
	hwnd := w.hwnd
	w.mu.Unlock()
	if hwnd != 0 {
		postMessage.Call(hwnd, wmPosted, 0, 0)
	}
}

func (w *window) after(d time.Duration, f func()) { time.AfterFunc(d, func() { w.post(f) }) }

func (w *window) run() {
	for {
		w.mu.Lock()
		if len(w.queue) == 0 {
			w.mu.Unlock()
			return
		}
		f := w.queue[0]
		w.queue = w.queue[1:]
		w.mu.Unlock()
		f()
	}
}

func (w *window) proc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch {
	case msg == wmGetMinMaxInfo:
		dpi := dpiOf(hwnd)
		r := rect{0, 0, scale(leastW, dpi), scale(leastH, dpi)}
		adjustWindowRectExForDpi.Call(uintptr(unsafe.Pointer(&r)), wsOverlappedWindow, 0, 0, uintptr(dpi))
		(*(**minMaxInfo)(unsafe.Pointer(&lParam))).MinTrack = point{r.w(), r.h()}
		return 0
	case w.hwnd == 0: // it is just being made
	case w.handled(hwnd, msg, wParam, lParam):
		return 0
	case msg == wmEraseBkgnd:
		r := clientRect(hwnd)
		fillRect.Call(wParam, uintptr(unsafe.Pointer(&r)), w.brush)
		return 1
	case msg == wmQueryEndSession:
		return 1
	case msg >= 0xC000: // names that programs give each other
		w.onOther(msg)
	}
	r, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

// handled does what is ours to do, and says whether that was all.
func (w *window) handled(hwnd uintptr, msg uint32, wParam, lParam uintptr) bool {
	switch msg {
	case wmPosted:
		w.run()
	case wmComeForward:
		w.onForward()
	case wmSize:
		w.onSize(wParam == sizeMinimized)
	case wmMove:
		w.onMove()
	case wmSetFocus:
		w.onFocus()
	case wmDpiChanged:
		if w.full {
			w.coverScreen()
			break
		}
		r := *(**rect)(unsafe.Pointer(&lParam))
		setWindowPos.Call(hwnd, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.w()), uintptr(r.h()), swpNoZOrder|swpNoActivate)
	case wmDisplayChange:
		if !w.full {
			return false
		}
		w.coverScreen()
	case wmKeyDown: // only when the page does not have the keys
		if wParam != vkF11 || lParam&(1<<30) != 0 {
			return false
		}
		w.onF11()
	case wmClose:
		w.onClose(wParam != closeWithoutAsking)
	case wmEndSession:
		if wParam != 0 {
			w.onEnd()
		}
	default:
		return false
	}
	return true
}

func dispatch(m *message) {
	translateMessage.Call(uintptr(unsafe.Pointer(m)))
	dispatchMessage.Call(uintptr(unsafe.Pointer(m)))
}

// loop hands out messages until the window is gone.
func loop() {
	m := new(message)
	for {
		r, _, err := getMessage.Call(uintptr(unsafe.Pointer(m)), 0, 0, 0)
		if int32(r) == -1 {
			report("the message loop", err)
			return
		}
		if r == 0 {
			return
		}
		dispatch(m)
	}
}

// pump hands out messages until done says so, or the time is up. For the end of a session, when we
// may not go back to the loop.
func pump(done func() bool, most time.Duration) {
	m := new(message)
	for end := time.Now().Add(most); !done() && time.Now().Before(end); {
		const allInput, remove = 0x04FF, 1
		msgWaitForMultipleObjects.Call(0, 0, 0, 20, allInput)
		for {
			if r, _, _ := peekMessage.Call(uintptr(unsafe.Pointer(m)), 0, 0, 0, remove); r == 0 || m.Message == wmQuit {
				break
			}
			dispatch(m)
		}
	}
}

// libraryProp marks a window with the library it shows, so that test copies and the real one don't
// take each other for a second start.
const libraryProp = "Serifu library"

var errAlreadyOpen = errors.New("another window has this library")

// claim makes this copy the only one with a window on this library. If there is one it comes
// forward, and the answer is errAlreadyOpen. One that is just closing is waited for.
func claim(id uintptr) error {
	mutex, err := windows.CreateMutex(nil, true, text(fmt.Sprintf(`Local\Serifu-%x`, id))) // ours until the process ends
	if mutex == 0 {
		return fmt.Errorf("the mutex: %w", err)
	}
	if err == nil {
		return nil
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); {
		if hwnd := findWindow(id); hwnd != 0 {
			var pid uint32
			getWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
			allowSetForegroundWindow.Call(uintptr(pid)) // only the program that was just started may give this away
			postMessage.Call(hwnd, wmComeForward, 0, 0)
			return errAlreadyOpen
		}
		switch r, _ := windows.WaitForSingleObject(mutex, 50); r {
		case windows.WAIT_OBJECT_0, windows.WAIT_ABANDONED:
			return nil
		}
	}
	return nil // it hangs without a window. The lock on the library decides
}

func findWindow(id uintptr) uintptr {
	class, prop := text(windowClassName), text(libraryProp)
	var hwnd uintptr
	for {
		hwnd, _, _ = findWindowEx.Call(0, hwnd, uintptr(unsafe.Pointer(class)), 0)
		if hwnd == 0 {
			return 0
		}
		has, _, _ := getProp.Call(hwnd, uintptr(unsafe.Pointer(prop)))
		if shown, _, _ := isWindowVisible.Call(hwnd); has == id && shown != 0 {
			return hwnd
		}
	}
}
