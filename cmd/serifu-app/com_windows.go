package main

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// com is an object of the system or of WebView2: a pointer to a table of functions. The module has
// types for these, but some of its tables are wrong (they forget what an interface inherits), and it
// ends the process on errors. So calls go by the number of the function, counted as in WebView2.idl.
type com struct{ table *[256]uintptr }

const (
	slotQuery   = 0
	slotAddRef  = 1
	slotRelease = 2
)

// call runs a function of the object. A pointer has to become a uintptr in the call itself, so that
// what it points to stays where it is.
//
//go:uintptrescapes
func (c *com) call(slot int, args ...uintptr) error {
	if c == nil {
		return fmt.Errorf("no object for call %d", slot)
	}
	hr, _, _ := syscall.SyscallN(c.table[slot], append([]uintptr{uintptr(unsafe.Pointer(c))}, args...)...)
	return failed(hr)
}

func (c *com) addRef() {
	if c != nil {
		syscall.SyscallN(c.table[slotAddRef], uintptr(unsafe.Pointer(c)))
	}
}

func (c *com) release() {
	if c != nil {
		syscall.SyscallN(c.table[slotRelease], uintptr(unsafe.Pointer(c)))
	}
}

// as asks for another interface of the object. Older runtimes don't have the newer ones.
func (c *com) as(id string) (*com, error) {
	g := guid(id)
	var out *com
	if err := c.call(slotQuery, uintptr(unsafe.Pointer(&g)), uintptr(unsafe.Pointer(&out))); err != nil {
		return nil, err
	}
	return out, nil
}

// object calls a function that gives back another object.
func (c *com) object(slot int) (*com, error) {
	var out *com
	if err := c.call(slot, uintptr(unsafe.Pointer(&out))); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, fmt.Errorf("call %d gave nothing", slot)
	}
	return out, nil
}

func (c *com) str(slot int) string {
	var p *uint16
	if c.call(slot, uintptr(unsafe.Pointer(&p))) != nil || p == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(p))
	return windows.UTF16PtrToString(p)
}

func (c *com) num(slot int) int32 {
	var n int32
	_ = c.call(slot, uintptr(unsafe.Pointer(&n)))
	return n
}

func guid(s string) windows.GUID {
	g, err := windows.GUIDFromString("{" + s + "}")
	if err != nil {
		panic(err) // a typing mistake of ours
	}
	return g
}

// asObject reads an argument of a callback.
func asObject(p uintptr) *com { return *(**com)(unsafe.Pointer(&p)) }

func createObject(class, id string) (*com, error) {
	c, i := guid(class), guid(id)
	var out *com
	const inProcess = 1
	hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&c)), 0, inProcess, uintptr(unsafe.Pointer(&i)), uintptr(unsafe.Pointer(&out)))
	return out, failed(hr)
}

// handler is an object of ours that WebView2 calls. All its handlers have one function of their own
// with at most two arguments, so one kind is enough for them all.
type handler struct {
	table *[4]uintptr
	refs  int32
	f     func(a, b uintptr)
}

var (
	handlerTable = [4]uintptr{
		windows.NewCallback(handlerQuery),
		windows.NewCallback(handlerAddRef),
		windows.NewCallback(handlerRelease),
		windows.NewCallback(handlerInvoke),
	}
	unknownID = guid("00000000-0000-0000-C000-000000000046")

	// What WebView2 holds must not be thrown away, and Go does not see that it is held.
	held   = map[*handler]bool{}
	heldMu sync.Mutex
)

// handle makes an object that runs f. drop it when it has been handed over.
func handle(f func(a, b uintptr)) *handler {
	h := &handler{table: &handlerTable, f: f}
	handlerAddRef(h)
	return h
}

func (h *handler) drop() { handlerRelease(h) }

func handlerQuery(h *handler, id *windows.GUID, out **handler) uintptr {
	if out == nil {
		return 0x80004003 // E_POINTER
	}
	if id == nil || *id != unknownID {
		*out = nil
		return 0x80004002 // E_NOINTERFACE
	}
	handlerAddRef(h)
	*out = h
	return 0
}

func handlerAddRef(h *handler) uintptr {
	heldMu.Lock()
	defer heldMu.Unlock()
	h.refs++
	held[h] = true
	return uintptr(h.refs)
}

func handlerRelease(h *handler) uintptr {
	heldMu.Lock()
	defer heldMu.Unlock()
	h.refs--
	if h.refs <= 0 {
		delete(held, h)
	}
	return uintptr(max(h.refs, 0))
}

func handlerInvoke(h *handler, a, b uintptr) uintptr {
	h.f(a, b)
	return 0
}

// on listens to an event for as long as the object lives.
func (c *com) on(slot int, what string, f func(a, b uintptr)) {
	h := handle(f)
	defer h.drop()
	var token int64
	report("listening to "+what, c.call(slot, uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(&token))))
}
