package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// question is what a message shows. It is kept while it is open, for the installer and the tests.
type question struct {
	Title, Text string
	Buttons     []string
	usual       int // the one that Enter presses
}

const folderTitle = "folder" // what is open is the window for a folder

const firstButton = 100 // the number of the first button of a question

// ask shows a message with these buttons and answers with the place of the one that was pressed, or
// -1 when it was closed otherwise. Enter presses the usual one.
func (a *app) ask(title, words string, usual int, buttons ...string) int {
	q := question{title, words, buttons, usual}
	trace("message", "title", title, "text", words)
	var hwnd uintptr
	if a.w.hwnd != 0 && a.w.visible() {
		hwnd = a.w.hwnd
	}
	answer := -1
	a.modal(&q, func() {
		var err error
		if answer, err = taskDialog(hwnd, q); !report("the task dialog", err) {
			answer = plainDialog(hwnd, q)
		}
	})
	trace("answered", "button", answer)
	return answer
}

// modal runs something that has a message loop of its own.
func (a *app) modal(q *question, f func()) {
	before := a.asking
	a.asking = q
	f()
	a.asking = before
	if before == nil && a.closeAfter {
		a.closeAfter = false
		a.w.post(func() { a.close(false) })
	}
}

// taskDialog needs version 6 of the common controls, which the manifest asks for.
func taskDialog(hwnd uintptr, q question) (int, error) {
	if err := taskDialogIndirect.Find(); err != nil {
		return -1, err
	}
	var pin runtime.Pinner // the system reads all this while messages arrive and our stack moves
	defer pin.Unpin()
	at := func(s string) uint64 {
		p := text(s)
		pin.Pin(p)
		return uint64(uintptr(unsafe.Pointer(p)))
	}
	le := binary.LittleEndian
	// Both structures are packed, so they are written by hand.
	buttons := make([]byte, 12*len(q.Buttons))
	for i, b := range q.Buttons {
		le.PutUint32(buttons[12*i:], uint32(firstButton+i))
		le.PutUint64(buttons[12*i+4:], at(b))
	}
	pin.Pin(&buttons[0])
	const mayCancel, overWindow, fitText = 0x8, 0x1000, 0x1000000
	c := make([]byte, 160)
	le.PutUint32(c[0:], uint32(len(c)))
	le.PutUint64(c[4:], uint64(hwnd))
	le.PutUint32(c[20:], mayCancel|overWindow|fitText)
	le.PutUint64(c[28:], at("Serifu"))
	le.PutUint64(c[44:], at(q.Title))
	le.PutUint64(c[52:], at(q.Text))
	le.PutUint32(c[60:], uint32(len(q.Buttons)))
	le.PutUint64(c[64:], uint64(uintptr(unsafe.Pointer(&buttons[0]))))
	le.PutUint32(c[72:], uint32(firstButton+q.usual))
	pin.Pin(&c[0])
	pressed := new(int32)
	pin.Pin(pressed)
	hr, _, _ := taskDialogIndirect.Call(uintptr(unsafe.Pointer(&c[0])), uintptr(unsafe.Pointer(pressed)), 0, 0)
	if err := failed(hr); err != nil {
		return -1, err
	}
	if n := int(*pressed) - firstButton; n >= 0 && n < len(q.Buttons) {
		return n, nil
	}
	return -1, nil
}

// plainDialog says the same in a box that every Windows has. Its buttons can't be named.
func plainDialog(hwnd uintptr, q question) int {
	const okCancel, yesNoCancel, warning = 0x1, 0x3, 0x30
	words, kind, answers := q.Title+"\n\n"+q.Text, uintptr(warning), map[uintptr]int{1: 0}
	var names []string
	switch len(q.Buttons) {
	case 2:
		names, kind, answers = []string{"OK", "Cancel"}, okCancel|warning, map[uintptr]int{1: 0, 2: 1}
	case 3:
		names, kind, answers = []string{"Yes", "No", "Cancel"}, yesNoCancel|warning, map[uintptr]int{6: 0, 7: 1, 2: 2}
	}
	for i, n := range names {
		if i == 0 {
			words += "\n"
		}
		words += "\n" + n + ": " + q.Buttons[i]
	}
	kind |= uintptr(q.usual) << 8
	r, _, _ := messageBox.Call(hwnd, uintptr(unsafe.Pointer(text(words))), uintptr(unsafe.Pointer(text("Serifu"))), kind)
	if n, ok := answers[r]; ok {
		return n
	}
	return -1
}

// popup is the message or folder window that is open over ours.
func (a *app) popup() uintptr {
	const enabledPopup = 6
	h, _, _ := getWindow.Call(a.w.hwnd, enabledPopup)
	if h == a.w.hwnd {
		return 0
	}
	return h
}

// dismiss presses a button of the open question, or closes what is open when button is below 0.
func (a *app) dismiss(button int) bool {
	h := a.popup()
	if h == 0 {
		return false
	}
	if button >= 0 {
		postMessage.Call(h, tdmClickButton, uintptr(firstButton+button), 0)
	} else {
		postMessage.Call(h, wmClose, 0, 0)
	}
	return true
}

// chooseFolder asks for a folder, starting at dir. It answers "" when they changed their mind.
func (a *app) chooseFolder(dir string) (string, error) {
	dialog, err := createObject("DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7", "D57C7288-D4AD-4768-BE02-9D969532D960")
	if err != nil {
		return "", err
	}
	defer dialog.release()
	const slotShow, slotSetOptions, slotGetOptions, slotSetFolder, slotSetTitle, slotSetOK, slotResult = 3, 9, 10, 12, 17, 18, 20
	const pickFolders, onlyFiles, mustExist = 0x20, 0x40, 0x800
	options := uint32(dialog.num(slotGetOptions)) | pickFolders | onlyFiles | mustExist
	if err = dialog.call(slotSetOptions, uintptr(options)); err != nil {
		return "", err
	}
	_ = dialog.call(slotSetTitle, uintptr(unsafe.Pointer(text("Choose where downloads go"))))
	_ = dialog.call(slotSetOK, uintptr(unsafe.Pointer(text("Choose"))))
	start := nearestFolder(dir)
	if start != "" {
		item := guid("43826D1E-E718-42EE-BC55-A1E261C37BFE")
		var folder *com
		hr, _, _ := shCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(text(start))), 0, uintptr(unsafe.Pointer(&item)), uintptr(unsafe.Pointer(&folder)))
		if failed(hr) == nil && folder != nil {
			_ = dialog.call(slotSetFolder, uintptr(unsafe.Pointer(folder)))
			folder.release()
		}
	}
	a.modal(&question{Title: folderTitle, Text: start}, func() { err = dialog.call(slotShow, a.w.hwnd) })
	if err != nil {
		if cancelled := syscall.Errno(0x800704C7); err == cancelled {
			err = nil
		}
		return "", err
	}
	chosen, err := dialog.object(slotResult)
	if err != nil {
		return "", err
	}
	defer chosen.release()
	const slotName, filePath = 5, 0x80058000
	var p *uint16
	if err = chosen.call(slotName, filePath, uintptr(unsafe.Pointer(&p))); err != nil {
		return "", err
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(p))
	return windows.UTF16PtrToString(p), nil
}

// nearestFolder is dir or the first one above it that is there. The first download makes its folder.
func nearestFolder(dir string) string {
	for filepath.IsAbs(dir) {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	return ""
}
