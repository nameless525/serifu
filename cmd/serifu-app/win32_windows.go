package main

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	shcore   = windows.NewLazySystemDLL("shcore.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	comctl32 = windows.NewLazySystemDLL("comctl32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	beginPaint                    = user32.NewProc("BeginPaint")
	drawText                      = user32.NewProc("DrawTextW")
	endPaint                      = user32.NewProc("EndPaint")
	adjustWindowRectExForDpi      = user32.NewProc("AdjustWindowRectExForDpi")
	allowSetForegroundWindow      = user32.NewProc("AllowSetForegroundWindow")
	createWindowEx                = user32.NewProc("CreateWindowExW")
	defWindowProc                 = user32.NewProc("DefWindowProcW")
	destroyWindow                 = user32.NewProc("DestroyWindow")
	dispatchMessage               = user32.NewProc("DispatchMessageW")
	fillRect                      = user32.NewProc("FillRect")
	findWindowEx                  = user32.NewProc("FindWindowExW")
	getClientRect                 = user32.NewProc("GetClientRect")
	getDpiForWindow               = user32.NewProc("GetDpiForWindow")
	getForegroundWindow           = user32.NewProc("GetForegroundWindow")
	getMessage                    = user32.NewProc("GetMessageW")
	getMonitorInfo                = user32.NewProc("GetMonitorInfoW")
	getProp                       = user32.NewProc("GetPropW")
	getWindow                     = user32.NewProc("GetWindow")
	getWindowLongPtr              = user32.NewProc("GetWindowLongPtrW")
	getWindowPlacement            = user32.NewProc("GetWindowPlacement")
	getWindowThreadProcessID      = user32.NewProc("GetWindowThreadProcessId")
	invalidateRect                = user32.NewProc("InvalidateRect")
	isIconic                      = user32.NewProc("IsIconic")
	isWindowVisible               = user32.NewProc("IsWindowVisible")
	loadCursor                    = user32.NewProc("LoadCursorW")
	loadImage                     = user32.NewProc("LoadImageW")
	messageBox                    = user32.NewProc("MessageBoxW")
	monitorFromRect               = user32.NewProc("MonitorFromRect")
	monitorFromWindow             = user32.NewProc("MonitorFromWindow")
	msgWaitForMultipleObjects     = user32.NewProc("MsgWaitForMultipleObjects")
	peekMessage                   = user32.NewProc("PeekMessageW")
	postMessage                   = user32.NewProc("PostMessageW")
	postQuitMessage               = user32.NewProc("PostQuitMessage")
	registerClassEx               = user32.NewProc("RegisterClassExW")
	registerWindowMessage         = user32.NewProc("RegisterWindowMessageW")
	sendMessage                   = user32.NewProc("SendMessageW")
	setForegroundWindow           = user32.NewProc("SetForegroundWindow")
	setProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	setProp                       = user32.NewProc("SetPropW")
	setWindowLongPtr              = user32.NewProc("SetWindowLongPtrW")
	setWindowPlacement            = user32.NewProc("SetWindowPlacement")
	setWindowPos                  = user32.NewProc("SetWindowPos")
	setWindowText                 = user32.NewProc("SetWindowTextW")
	showWindow                    = user32.NewProc("ShowWindow")
	translateMessage              = user32.NewProc("TranslateMessage")
	updateWindow                  = user32.NewProc("UpdateWindow")

	bitBlt                      = gdi32.NewProc("BitBlt")
	createCompatibleBitmap      = gdi32.NewProc("CreateCompatibleBitmap")
	createCompatibleDC          = gdi32.NewProc("CreateCompatibleDC")
	createFont                  = gdi32.NewProc("CreateFontW")
	deleteDC                    = gdi32.NewProc("DeleteDC")
	selectObject                = gdi32.NewProc("SelectObject")
	setBkMode                   = gdi32.NewProc("SetBkMode")
	setTextColor                = gdi32.NewProc("SetTextColor")
	createSolidBrush            = gdi32.NewProc("CreateSolidBrush")
	deleteObject                = gdi32.NewProc("DeleteObject")
	dwmSetWindowAttribute       = dwmapi.NewProc("DwmSetWindowAttribute")
	getDpiForMonitor            = shcore.NewProc("GetDpiForMonitor")
	setAppUserModelID           = shell32.NewProc("SetCurrentProcessExplicitAppUserModelID")
	shCreateItemFromParsingName = shell32.NewProc("SHCreateItemFromParsingName")
	coCreateInstance            = ole32.NewProc("CoCreateInstance")
	oleInitialize               = ole32.NewProc("OleInitialize")
	taskDialogIndirect          = comctl32.NewProc("TaskDialogIndirect")
	getModuleHandle             = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmMove            = 0x0003
	wmSize            = 0x0005
	wmSetFocus        = 0x0007
	wmPaint           = 0x000F
	wmClose           = 0x0010
	wmQueryEndSession = 0x0011
	wmQuit            = 0x0012
	wmEraseBkgnd      = 0x0014
	wmEndSession      = 0x0016
	wmGetMinMaxInfo   = 0x0024
	wmDisplayChange   = 0x007E
	wmNCActivate      = 0x0086
	wmKeyDown         = 0x0100
	wmCommand         = 0x0111
	wmDpiChanged      = 0x02E0
	wmApp             = 0x8000
	wmPosted          = wmApp + 1 // there are functions to run
	wmComeForward     = wmApp + 2 // somebody started a second copy
	tdmClickButton    = 0x0466

	closeWithoutAsking = 0x5E1F // the wParam that the installer sends with wmClose

	wsOverlappedWindow = 0x00CF0000
	wsChild            = 0x40000000
	wsClipSiblings     = 0x04000000
	wsClipChildren     = 0x02000000
	wsMaximize         = 0x01000000

	swHide        = 0
	swNormal      = 1
	swMaximize    = 3
	swShow        = 5
	swRestore     = 9
	sizeMinimized = 1

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpShowWindow   = 0x0040
	swpFrameChanged = 0x0020
	swpNoOwnerZ     = 0x0200

	vkF11 = 0x7A
)

// Negative handles and indexes, as the system counts them.
const (
	gwlStyle          = ^uintptr(15) // -16
	perMonitorAwareV2 = ^uintptr(3)  // -4
)

type point struct{ X, Y int32 }

type message struct {
	Window  uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	At      point
	_       uint32
}

type windowClass struct {
	Size, Style         uint32
	Proc                uintptr
	ClsExtra, WndExtra  int32
	Instance, Icon      uintptr
	Cursor, Background  uintptr
	MenuName, ClassName *uint16
	SmallIcon           uintptr
}

type paintStruct struct {
	DC      uintptr
	Erase   int32
	Area    rect
	Restore int32
	Update  int32
	_       [32]byte
}

type placement struct {
	Length, Flags, ShowCmd uint32
	Min, Max               point
	Normal                 rect
}

type monitorInfo struct {
	Size       uint32
	Area, Work rect
	Flags      uint32
}

type minMaxInfo struct{ Reserved, MaxSize, MaxPosition, MinTrack, MaxTrack point }

// text is a string as the system wants it. One with a zero inside becomes empty.
func text(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		p = new(uint16)
	}
	return p
}

func textAt(p uintptr) string {
	if p == 0 {
		return ""
	}
	return windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&p)))
}

func colorRef(r, g, b uint8) uint32 { return uint32(r) | uint32(g)<<8 | uint32(b)<<16 }

func number(on bool) uintptr {
	if on {
		return 1
	}
	return 0
}

// failed makes an error of an HRESULT that says so.
func failed(hr uintptr) error {
	if int32(hr) < 0 {
		return syscall.Errno(uint32(hr))
	}
	return nil
}

func clientRect(hwnd uintptr) (r rect) {
	getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return
}

func dpiOf(hwnd uintptr) int32 {
	if d, _, _ := getDpiForWindow.Call(hwnd); d > 0 {
		return int32(d)
	}
	return 96
}

func infoOf(monitor uintptr) monitorInfo {
	m := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&m)))
	return m
}

func dpiOfMonitor(monitor uintptr) int32 {
	var x, y uint32
	if hr, _, _ := getDpiForMonitor.Call(monitor, 0, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y))); hr != 0 || x == 0 {
		return 96
	}
	return int32(x)
}

func dwmSet(hwnd uintptr, attribute, value uint32) error {
	hr, _, _ := dwmSetWindowAttribute.Call(hwnd, uintptr(attribute), uintptr(unsafe.Pointer(&value)), 4)
	return failed(hr)
}
