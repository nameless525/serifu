package main

import "unsafe"

// taskbar shows running downloads on our button there.
type taskbar struct {
	list    *com
	hwnd    uintptr
	created uint32 // the message that says that the button is there, or there again
	n       int
	part    float64
}

func newTaskbar(hwnd uintptr) *taskbar {
	name, _, _ := registerWindowMessage.Call(uintptr(unsafe.Pointer(text("TaskbarButtonCreated"))))
	return &taskbar{hwnd: hwnd, created: uint32(name)}
}

// show says how many downloads run and how much of them is there, from 0 to 1. Below 0 it is not known.
func (t *taskbar) show(n int, part float64) {
	t.n, t.part = n, part
	if t.list == nil {
		if n == 0 {
			return
		}
		list, err := createObject("56FDF344-FD6D-11D0-958A-006097C9A090", "EA1AFB91-9E28-4B86-90E9-9E9F8A5EEFAF")
		if !report("the taskbar", err) {
			return
		}
		const slotInit = 3
		if !report("the taskbar", list.call(slotInit)) {
			list.release()
			return
		}
		t.list = list
	}
	const slotValue, slotState = 9, 10
	const none, unknown, normal = 0, 1, 2
	switch {
	case n == 0:
		_ = t.list.call(slotState, t.hwnd, none)
	case part < 0:
		_ = t.list.call(slotState, t.hwnd, unknown)
	default:
		_ = t.list.call(slotState, t.hwnd, normal)
		_ = t.list.call(slotValue, t.hwnd, uintptr(min(part, 1)*1000), 1000)
	}
}
