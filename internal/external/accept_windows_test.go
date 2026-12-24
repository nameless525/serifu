package external

import (
	"io"
	"os"
	"syscall"
	"unsafe"
)

// accept makes the pipe the way mpv does, and waits for someone to open it.
func accept(name string) (io.ReadWriteCloser, error) {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	const bothWays, bytes, one, size = 3, 0, 1, 4096
	h, _, err := kernel32.NewProc("CreateNamedPipeW").Call(uintptr(unsafe.Pointer(p)), bothWays, bytes, one, size, size, 0, 0)
	if syscall.Handle(h) == syscall.InvalidHandle {
		return nil, err
	}
	const already = syscall.Errno(535)
	if ok, _, err := kernel32.NewProc("ConnectNamedPipe").Call(h, 0); ok == 0 && err != already {
		return nil, err
	}
	return os.NewFile(h, name), nil
}
