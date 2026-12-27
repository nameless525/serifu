package host

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	Exe     = ".exe"
	MaxPath = syscall.MAX_PATH - 1
)

// Only administrators and developers may make them here.
const Symlinks = false

var usualDirs []string

const (
	createNoWindow  = 0x08000000
	createSuspended = 0x00000004
	detachedProcess = 0x00000008
	stillActive     = 259

	errAccessDenied     = syscall.Errno(5)
	errSharingViolation = syscall.Errno(32)
	errLockViolation    = syscall.Errno(33)
	errIOPending        = syscall.Errno(997)
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	ntdll    = syscall.NewLazyDLL("ntdll.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")

	createJobObject          = kernel32.NewProc("CreateJobObjectW")
	setInformationJobObject  = kernel32.NewProc("SetInformationJobObject")
	assignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	terminateJobObject       = kernel32.NewProc("TerminateJobObject")
	getDiskFreeSpaceEx       = kernel32.NewProc("GetDiskFreeSpaceExW")
	lockFileEx               = kernel32.NewProc("LockFileEx")
	setThreadExecutionState  = kernel32.NewProc("SetThreadExecutionState")
	ntResumeProcess          = ntdll.NewProc("NtResumeProcess")
	shellExecute             = shell32.NewProc("ShellExecuteW")
	getKnownFolderPath       = shell32.NewProc("SHGetKnownFolderPath")
	coTaskMemFree            = ole32.NewProc("CoTaskMemFree")
	coInitializeEx           = ole32.NewProc("CoInitializeEx")
	coUninitialize           = ole32.NewProc("CoUninitialize")
)

func attr(cmd *exec.Cmd) *syscall.SysProcAttr {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	return cmd.SysProcAttr
}

func Quiet(cmd *exec.Cmd) { attr(cmd).CreationFlags |= createNoWindow }

// Detach needs little here: nothing dies with the program that started it, unless it is in a job.
func Detach(cmd *exec.Cmd) {
	attr(cmd).CreationFlags |= detachedProcess | syscall.CREATE_NEW_PROCESS_GROUP
}

// ---- jobs. Everything a process in a job starts is in the job too, and closing the last handle of
// ours stops them all, so even a Serifu that crashes takes them along.

var jobs sync.Map // *exec.Cmd → syscall.Handle

func newJob() (syscall.Handle, error) {
	h, _, err := createJobObject.Call(0, 0)
	if h == 0 {
		return 0, err
	}
	// JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	var limits struct {
		processTime, jobTime         int64
		flags                        uint32
		minWorkingSet, maxWorkingSet uintptr
		processes                    uint32
		affinity                     uintptr
		priority, scheduling         uint32
		io                           [6]uint64
		memory                       [4]uintptr
	}
	const killOnClose, extendedLimits = 0x2000, 9
	limits.flags = killOnClose
	ok, _, err := setInformationJobObject.Call(h, extendedLimits, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits))
	if ok == 0 {
		syscall.CloseHandle(syscall.Handle(h))
		return 0, err
	}
	return syscall.Handle(h), nil
}

func Group(cmd *exec.Cmd) {
	Quiet(cmd)
	cmd.Cancel = func() error {
		if job, ok := jobs.Load(cmd); ok {
			terminateJobObject.Call(uintptr(job.(syscall.Handle)), 1)
		}
		// Denied is what it says of one that is just ending.
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, errAccessDenied) {
			return err
		}
		return nil
	}
}

// Start holds the program back until it is in its job, or its first child could end up outside.
func Start(cmd *exec.Cmd) error {
	job, err := newJob()
	if err != nil {
		return err
	}
	jobs.Store(cmd, job)
	attr(cmd).CreationFlags |= createSuspended
	if err := cmd.Start(); err != nil {
		EndGroup(cmd)
		return err
	}
	stuck := false
	err = cmd.Process.WithHandle(func(h uintptr) {
		in, _, _ := assignProcessToJobObject.Call(uintptr(job), h)
		status, _, _ := ntResumeProcess.Call(h)
		stuck = in == 0 || int32(status) < 0
	})
	if err != nil || stuck { // it was stopped already, or it would wait for ever
		_ = cmd.Process.Kill()
	}
	return nil
}

func EndGroup(cmd *exec.Cmd) {
	if job, ok := jobs.LoadAndDelete(cmd); ok {
		terminateJobObject.Call(uintptr(job.(syscall.Handle)), 1)
		syscall.CloseHandle(job.(syscall.Handle))
	}
}

// Become has to stay, for there is no turning into another program here. Whoever stops us stops the
// other too, because it is in the same job.
func Become(program string, argv, env []string) (code int, err error) {
	cmd := &exec.Cmd{Path: program, Args: argv, Env: env, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}
	Quiet(cmd)
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return Exit(exit), nil
	}
	if err != nil {
		return 126, err
	}
	return 0, nil
}

func Exit(e *exec.ExitError) int { return e.ExitCode() }

func Alive(pid int) bool {
	h, err := syscall.OpenProcess(syscall.PROCESS_QUERY_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	return syscall.GetExitCodeProcess(h, &code) == nil && code == stillActive
}

func Running(program string) bool {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(snap)
	e := syscall.ProcessEntry32{}
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		if strings.EqualFold(Name(syscall.UTF16ToString(e.ExeFile[:])), program) {
			return true
		}
	}
	return false
}

// Socket is a pipe with the name of the directory, which nobody can guess.
func Socket(dir string) string { return `\\.\pipe\` + filepath.Base(dir) }

// Dial opens the pipe. It can't be written to while something waits to read from it.
func Dial(socket string) (io.ReadWriteCloser, error) {
	f, err := os.OpenFile(socket, os.O_RDWR, 0)
	if err != nil {
		return nil, err // and not f, which as an interface would not be nil
	}
	return f, nil
}

// ---- files

func Free(dir string) (int64, error) {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free uint64
	if ok, _, err := getDiskFreeSpaceEx.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), 0, 0); ok == 0 {
		return 0, err
	}
	return int64(free), nil
}

// Lock locks a byte far behind the end: nobody else can read what is locked here, and the file says
// something to those who don't get it.
func Lock(f *os.File) (got bool, err error) {
	const exclusive, atOnce = 2, 1
	where := syscall.Overlapped{OffsetHigh: 1 << 30}
	ok, _, err := lockFileEx.Call(f.Fd(), exclusive|atOnce, 0, 1, 0, uintptr(unsafe.Pointer(&where)))
	switch {
	case ok != 0:
		return true, nil
	case err == errLockViolation || err == errIOPending:
		return false, nil
	}
	return false, err
}

// Replace waits a moment when either file is open, which virus scanners do with every new one.
func Replace(from, to string) error {
	for wait := time.Millisecond; ; wait *= 2 {
		err := os.Rename(from, to)
		if err == nil || wait > 600*time.Millisecond || !errors.Is(err, errAccessDenied) && !errors.Is(err, errSharingViolation) {
			return err
		}
		time.Sleep(wait)
	}
}

func IsProgram(path string) bool {
	i, err := os.Stat(path)
	return err == nil && i.Mode().IsRegular() && strings.EqualFold(filepath.Ext(path), Exe)
}

// Links copies the program once and gives that copy the other names too. The names can't be links to the
// program itself: while it runs, none of its names can be deleted or written over.
func Links(program, dir string, names []string) error {
	first := ""
	for _, n := range names {
		to := filepath.Join(dir, n+Exe)
		if first != "" && os.Link(first, to) == nil {
			continue
		}
		if err := copyFile(program, to); err != nil { // the first, or a disk without links
			return err
		}
		first = to
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// Shell is the busybox that comes with Serifu. SERIFU_BUSYBOX names another one.
func Shell() []string {
	p := cmp.Or(os.Getenv("SERIFU_BUSYBOX"), Tool("busybox"))
	if p == "" {
		return nil
	}
	return []string{p, "sh"}
}

// ---- the desktop

func open(target string) error {
	if !strings.Contains(target, "://") {
		target = strings.TrimRight(target, `\/`) + `\` // without it, "Serifu" may also mean a Serifu.exe beside it
	}
	verb, _ := syscall.UTF16PtrFromString("open")
	what, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const apartment, noDDE, show = 2, 4, 1
	if hr, _, _ := coInitializeEx.Call(0, apartment|noDDE); int32(hr) >= 0 {
		defer coUninitialize.Call()
	}
	if r, _, err := shellExecute.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(what)), 0, 0, show); r <= 32 {
		return err
	}
	return nil
}

func reveal(file string) error {
	if len(file) >= syscall.MAX_PATH { // explorer would show the documents instead
		return open(filepath.Dir(file))
	}
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"))
	attr(cmd).CmdLine = selecting(cmd.Path, file)
	return away(cmd) // it always ends with 1, so nobody asks
}

// Std finds the standard files of a program without a console that a C program started. Windows only
// hands them on to programs with one, but the C library also writes them down for its own kind: how
// many there are, a byte for each, then the handles.
func Std() {
	files := []**os.File{&os.Stdin, &os.Stdout, &os.Stderr}
	missing := false
	for _, f := range files {
		h := syscall.Handle((*f).Fd())
		kind, _ := syscall.GetFileType(h)
		missing = missing || h == 0 || h == syscall.InvalidHandle || kind == syscall.FILE_TYPE_UNKNOWN
	}
	var si struct { // STARTUPINFOW, where syscall's leaves out the names of two fields
		size    uint32
		_       [3]*uint16
		_       [8]uint32
		_       uint16
		more    uint16
		data    *byte
		handles [3]syscall.Handle
	}
	if !missing || syscall.GetStartupInfo((*syscall.StartupInfo)(unsafe.Pointer(&si))) != nil || si.data == nil {
		return
	}
	for i, h := range inherited(unsafe.Slice(si.data, si.more)) {
		if h != 0 && h != uint64(syscall.InvalidHandle) {
			*files[i] = os.NewFile(uintptr(h), (*files[i]).Name())
		}
	}
}

// Chooser is nil: the window asks for folders itself.
func Chooser() func(ctx context.Context, dir string) (string, error) { return nil }

// toldDir asks where the folder has gone, because OneDrive likes to take them.
func toldDir(d userDir, _ string) string {
	id, err := hex.DecodeString(d.windows)
	if err != nil || len(id) != 16 {
		return ""
	}
	binary.LittleEndian.PutUint32(id, binary.BigEndian.Uint32(id)) // as in a GUID, where the first three numbers are turned round
	binary.LittleEndian.PutUint16(id[4:], binary.BigEndian.Uint16(id[4:]))
	binary.LittleEndian.PutUint16(id[6:], binary.BigEndian.Uint16(id[6:]))
	var p *uint16
	hr, _, _ := getKnownFolderPath.Call(uintptr(unsafe.Pointer(&id[0])), 0, 0, uintptr(unsafe.Pointer(&p)))
	defer coTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	if int32(hr) < 0 || p == nil {
		return ""
	}
	return syscall.UTF16ToString(unsafe.Slice(p, length(p)))
}

func length(p *uint16) (n int) {
	for *(*uint16)(unsafe.Add(unsafe.Pointer(p), 2*n)) != 0 {
		n++
	}
	return n
}

func localName() string    { return "" }
func friendlyName() string { return "" }

// KeepAwake keeps the computer from going to sleep by itself until release is called. Windows ties that to
// a thread, so one waits here for the end of it.
func KeepAwake() (release func()) {
	const continuous, system = 0x80000000, 0x1
	done, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		setThreadExecutionState.Call(continuous | system)
		<-done
		setThreadExecutionState.Call(continuous)
	}()
	return func() { close(done); <-ended }
}
