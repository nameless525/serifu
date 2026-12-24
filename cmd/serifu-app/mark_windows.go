package main

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

// mark is a window inside ours, over the web view. The view below it is not hidden for the browser,
// so it paints as usual, and the page is all there when the mark goes.
type mark struct {
	a     *app
	on    bool // the page is waited for
	round int
	first bool // the browser part has never run here, and that takes longest

	class bool // registered
	hwnd  uintptr
	shown time.Time
	words string
	lined time.Time // since when the words are there
}

const markClassName = "SerifuMark"

// begin waits for the page. What is quick enough shows nothing at all.
func (m *mark) begin() {
	if m.on {
		return
	}
	m.on = true
	m.round++
	round := m.round
	_, err := os.Stat(m.a.s.profile())
	m.first = errors.Is(err, fs.ErrNotExist)
	later := func(d time.Duration, f func()) {
		m.a.w.after(d, func() {
			if m.on && m.round == round && !m.a.leaving {
				f()
			}
		})
	}
	later(markAfter, m.show)
	later(lineAfter, func() {
		if m.words = "Getting ready."; m.first {
			m.words = "Getting ready. The first time takes a moment."
		}
		m.lined = time.Now()
		trace("still waiting for the page")
		m.fade()
	})
}

func (m *mark) end() {
	m.on, m.words = false, ""
	if m.hwnd != 0 {
		showWindow.Call(m.hwnd, swHide)
		destroyWindow.Call(m.hwnd)
		m.hwnd = 0
	}
}

func (m *mark) show() {
	parent := m.a.w.hwnd
	instance, _, _ := getModuleHandle.Call(0)
	if !m.class {
		m.class = true
		cursor, _, _ := loadCursor.Call(0, 32512)
		class := windowClass{Proc: syscall.NewCallback(m.proc), Instance: instance, Cursor: cursor, ClassName: text(markClassName)}
		class.Size = uint32(unsafe.Sizeof(class))
		if r, _, err := registerClassEx.Call(uintptr(unsafe.Pointer(&class))); r == 0 {
			report("the class of the mark", err)
		}
	}
	m.shown = time.Now()
	r := clientRect(parent)
	var err error
	// Without WS_VISIBLE, because it must have its colour before it is seen.
	m.hwnd, _, err = createWindowEx.Call(0, uintptr(unsafe.Pointer(text(markClassName))), 0, wsChild|wsClipSiblings,
		0, 0, uintptr(r.w()), uintptr(r.h()), parent, 0, instance, 0)
	if m.hwnd == 0 {
		report("the mark", err)
		return
	}
	trace("mark shown")
	setWindowPos.Call(m.hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpShowWindow)
	m.fade()
}

// raise puts it over the web view, which comes later and lands on top.
func (m *mark) raise() {
	if m.hwnd != 0 {
		setWindowPos.Call(m.hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	}
}

func (m *mark) fit() {
	if m.hwnd != 0 {
		r := clientRect(m.a.w.hwnd)
		setWindowPos.Call(m.hwnd, 0, 0, 0, uintptr(r.w()), uintptr(r.h()), swpNoMove|swpNoZOrder|swpNoActivate)
		m.draw()
	}
}

func (m *mark) draw() {
	if m.hwnd != 0 {
		invalidateRect.Call(m.hwnd, 0, 0)
		updateWindow.Call(m.hwnd)
	}
}

// fade draws until everything has its full colour.
func (m *mark) fade() {
	m.draw()
	if m.hwnd != 0 && (time.Since(m.shown) < markFade || m.words != "" && time.Since(m.lined) < markFade) {
		round := m.round
		m.a.w.after(16*time.Millisecond, func() {
			if m.round == round {
				m.fade()
			}
		})
	}
}

func (m *mark) proc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch uint32(msg) {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var p paintStruct
		if dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&p))); dc != 0 {
			m.paint(dc, clientRect(hwnd), dpiOf(hwnd))
		}
		endPaint.Call(hwnd, uintptr(unsafe.Pointer(&p)))
		return 0
	}
	r, _, _ := defWindowProc.Call(hwnd, msg, wParam, lParam)
	return r
}

// paint draws beside the screen first, so that nothing flickers.
func (m *mark) paint(screen uintptr, all rect, dpi int32) {
	dc, _, _ := createCompatibleDC.Call(screen)
	defer deleteDC.Call(dc)
	bitmap, _, _ := createCompatibleBitmap.Call(screen, uintptr(all.w()), uintptr(all.h()))
	defer deleteObject.Call(bitmap)
	before, _, _ := selectObject.Call(dc, bitmap)
	defer selectObject.Call(dc, before)

	bg := m.a.w.room
	ink, lineInk := bg.inks()
	fill := func(r rect, color uint32) {
		brush, _, _ := createSolidBrush.Call(uintptr(color))
		fillRect.Call(dc, uintptr(unsafe.Pointer(&r)), brush)
		deleteObject.Call(brush)
	}
	fill(all, mix(bg, bg, 0))
	bars := markIn(all, dpi)
	for _, r := range bars {
		fill(r, mix(bg, ink, part(m.shown)))
	}
	if m.words != "" {
		const normal, anyCharset, clearType = 400, 1, 5
		const center, oneLine, noPrefix, transparent = 0x1, 0x20, 0x800, 1
		font, _, _ := createFont.Call(uintptr(-scale(14, dpi)), 0, 0, 0, normal, 0, 0, 0, anyCharset, 0, 0, clearType, 0, uintptr(unsafe.Pointer(text("Segoe UI"))))
		old, _, _ := selectObject.Call(dc, font)
		setBkMode.Call(dc, transparent)
		setTextColor.Call(dc, uintptr(mix(bg, lineInk, part(m.lined))))
		under := rect{all.Left, bars[2].Bottom + scale(28, dpi), all.Right, all.Bottom}
		drawText.Call(dc, uintptr(unsafe.Pointer(text(m.words))), ^uintptr(0), uintptr(unsafe.Pointer(&under)), center|oneLine|noPrefix)
		selectObject.Call(dc, old)
		deleteObject.Call(font)
	}
	const copyAll = 0x00CC0020
	bitBlt.Call(screen, 0, 0, uintptr(all.w()), uintptr(all.h()), dc, 0, 0, copyAll)
}

func part(since time.Time) float64 { return float64(time.Since(since)) / float64(markFade) }

// systemRoom is the page's colour in the theme of Windows, which the page follows until told otherwise.
func systemRoom() room {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		if light, _, err := k.GetIntegerValue("AppsUseLightTheme"); err == nil && light == 0 {
			return night
		}
	}
	return day
}
