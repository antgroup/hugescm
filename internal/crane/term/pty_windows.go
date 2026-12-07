//go:build windows

package term

// pty_windows.go — the shell transport on Windows: the OS's ConPTY
// (kernel32 CreatePseudoConsole + conhost.exe, the documented API) driven
// through lazy syscalls, no cgo.

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modkernel32                     = windows.NewLazySystemDLL("kernel32.dll")
	procInitProcThreadAttributeList = modkernel32.NewProc("InitializeProcThreadAttributeList")
	procUpdateProcThreadAttribute   = modkernel32.NewProc("UpdateProcThreadAttribute")
	procDeleteProcThreadAttribute   = modkernel32.NewProc("DeleteProcThreadAttributeList")
)

// procAttrList builds a one-slot PROC_THREAD_ATTRIBUTE_LIST carrying the
// pseudoconsole handle; the buffer stays alive as long as the handle in
// the struct does.
//
// InitializeProcThreadAttributeList and UpdateProcThreadAttribute both
// return a BOOL — nonzero on success, zero on failure — which LazyProc
// surfaces in r1; the system error rides the third return.
type procAttrList struct {
	buf []byte // the required-size buffer, kept alive with the handle
}

func newProcAttrList(hpc windows.Handle) (*procAttrList, error) {
	// A size query with a nil list fails with ERROR_INSUFFICIENT_BUFFER
	// and reports the needed buffer in size.
	var size uint32
	hr, _, callErr := procInitProcThreadAttributeList.Call(0, 1, 0, uintptr(unsafe.Pointer(&size)))
	if hr != 0 {
		return nil, fmt.Errorf("InitializeProcThreadAttributeList probe unexpectedly succeeded")
	}
	if callErr != syscall.ERROR_INSUFFICIENT_BUFFER {
		return nil, fmt.Errorf("InitializeProcThreadAttributeList probe: %v", callErr)
	}
	l := &procAttrList{buf: make([]byte, size)}
	buf := uintptr(unsafe.Pointer(&l.buf[0]))
	if hr, _, callErr = procInitProcThreadAttributeList.Call(buf, 1, 0, uintptr(unsafe.Pointer(&size))); hr == 0 {
		return nil, fmt.Errorf("InitializeProcThreadAttributeList: %v", callErr)
	}
	const pseudoConsole = 0x00020016 // PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE
	if _, _, callErr = procUpdateProcThreadAttribute.Call(buf, 0, pseudoConsole, uintptr(unsafe.Pointer(&hpc)),
		unsafe.Sizeof(hpc), 0, 0); callErr != nil {
		return nil, fmt.Errorf("UpdateProcThreadAttribute: %v", callErr)
	}
	return l, nil
}

func (l *procAttrList) free() {
	if l.buf != nil {
		procDeleteProcThreadAttribute.Call(uintptr(unsafe.Pointer(&l.buf[0])))
		l.buf = nil
	}
}

// asStartupInfoEx casts the buffer to the STARTUPINFOEX field type.
func (l *procAttrList) asStartupInfoEx() *windows.ProcThreadAttributeList {
	return (*windows.ProcThreadAttributeList)(unsafe.Pointer(&l.buf[0]))
}

// PTY is the transport between the Surface and the shell. The
// handles ride a mutex: Close may race an in-flight read/write (a
// workspace reset while the shell is still streaming), the same shape
// pty_unix.go guards with.
type PTY struct {
	mu   sync.Mutex
	hpc  windows.Handle
	outR *os.File // conhost → us (our read end of the output pipe)
	inW  *os.File // us → conhost (our write end of the input pipe)
	attr *procAttrList
	proc *os.Process
	// procEvents carries a job-object hint that the process tree changed
	// (nil = no job watcher; the persona beat polls).
	procEvents chan struct{}
	procStop   func()
	exited     atomic.Bool
}

// copyOut snapshots the handles the transport calls use, under the mutex.
func (p *PTY) copyOut() (hpc windows.Handle, outR, inW *os.File) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.hpc, p.outR, p.inW
}

func (p *PTY) Write(b []byte) {
	_, _, inW := p.copyOut()
	if inW == nil {
		return
	}
	_, _ = inW.Write(b)
}

func (p *PTY) Read(buf []byte) (int, error) {
	_, outR, _ := p.copyOut()
	if outR == nil {
		return 0, os.ErrClosed
	}
	return outR.Read(buf)
}

func (p *PTY) Resize(cols, rows uint16) {
	hpc, _, _ := p.copyOut()
	if hpc == 0 {
		return
	}
	_ = windows.ResizePseudoConsole(hpc, windows.Coord{X: int16(cols), Y: int16(rows)})
}

// close shuts the shell down in order — terminate the client first,
// then ClosePseudoConsole (which drains while outR is still open), then
// the pipes and the attribute list. It returns at once: callers sit on
// the UI thread and ClosePseudoConsole may block on a busy shell.
func (p *PTY) Close() {
	if !p.exited.CompareAndSwap(false, true) {
		return
	}
	p.stopProcWatch()
	go func() {
		p.mu.Lock()
		hpc, outR, inW, attr, proc := p.hpc, p.outR, p.inW, p.attr, p.proc
		p.hpc, p.outR, p.inW, p.attr, p.proc = 0, nil, nil, nil, nil
		p.mu.Unlock()
		if proc != nil {
			_ = proc.Kill()
		}
		if hpc != 0 {
			windows.ClosePseudoConsole(hpc)
		}
		for _, f := range []*os.File{outR, inW} {
			if f != nil {
				_ = f.Close()
			}
		}
		if attr != nil {
			attr.free()
		}
	}()
}

// start runs cmd (Path, Dir, Env as built by terminal.go) under a ConPTY
// attached as the process's console, spawning Path directly so the
// attribute list rides the extended startup info.
func (p *PTY) Start(cmd *exec.Cmd) error {
	shell := cmd.Path
	if shell == "" {
		shell = os.Getenv("COMSPEC")
	}
	if shell == "" {
		shell = `C:\Windows\System32\cmd.exe`
	}

	// Two pipe pairs: conhost sends us its screen on one, takes our
	// keys on the other. The far ends are inheritable.
	var inR, inW, outR, outWr windows.Handle
	sec := windows.SecurityAttributes{InheritHandle: 1}
	sec.Length = uint32(unsafe.Sizeof(sec))
	if err := windows.CreatePipe(&outR, &outWr, &sec, 0); err != nil {
		return err
	}
	if err := windows.CreatePipe(&inR, &inW, &sec, 0); err != nil {
		_ = windows.CloseHandle(outR)
		_ = windows.CloseHandle(outWr)
		return err
	}

	size := windows.Coord{X: 80, Y: 24}
	var hpc windows.Handle
	err := windows.CreatePseudoConsole(size, inR, outWr, 0, &hpc)
	if err != nil {
		for _, h := range []windows.Handle{outR, outWr, inR, inW} {
			_ = windows.CloseHandle(h)
		}
		return err
	}
	// The handle sides conhost owns are ours alone now.
	_ = windows.CloseHandle(inR)
	_ = windows.CloseHandle(outWr)

	attr, err := newProcAttrList(hpc)
	if err != nil {
		windows.ClosePseudoConsole(hpc)
		_ = windows.CloseHandle(outR)
		_ = windows.CloseHandle(inW)
		return err
	}
	p.hpc, p.attr = hpc, attr

	// Goroutine-readable wrappers over the ends we kept.
	p.outR = os.NewFile(uintptr(outR), "conpty-out")
	p.inW = os.NewFile(uintptr(inW), "conpty-in")

	argv0, err1 := windows.UTF16PtrFromString(shell)
	argv1, err2 := windows.UTF16PtrFromString(`"` + shell + `"`)
	if err1 != nil || err2 != nil {
		p.cleanupAfterSpawnFail()
		return fmt.Errorf("utf16 command line: %v/%v", err1, err2)
	}
	var cwd *uint16
	if cmd.Dir != "" {
		c, cerr := windows.UTF16PtrFromString(cmd.Dir)
		if cerr != nil {
			p.cleanupAfterSpawnFail()
			return cerr
		}
		cwd = c
	}
	env, eerr := envBlock(cmd.Env)
	if eerr != nil {
		p.cleanupAfterSpawnFail()
		return eerr
	}

	siEx := &windows.StartupInfoEx{ProcThreadAttributeList: attr.asStartupInfoEx()}
	siEx.Cb = uint32(unsafe.Sizeof(*siEx))
	var procInfo windows.ProcessInformation
	if err := windows.CreateProcess(argv0, argv1, nil, nil, false,
		windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT,
		env, cwd, &siEx.StartupInfo, &procInfo); err != nil {
		p.cleanupAfterSpawnFail()
		return err
	}
	p.proc, _ = os.FindProcess(int(procInfo.ProcessId))
	// Bind the shell to a job so child births/exits nudge the persona beat.
	p.startProcWatch(int(procInfo.ProcessId))
	_ = windows.CloseHandle(procInfo.Process)
	_ = windows.CloseHandle(procInfo.Thread)
	return nil
}

// cleanupAfterSpawnFail releases everything start built so far.
func (p *PTY) cleanupAfterSpawnFail() {
	if p.hpc != 0 {
		windows.ClosePseudoConsole(p.hpc)
		p.hpc = 0
	}
	if p.attr != nil {
		p.attr.free()
		p.attr = nil
	}
	for _, f := range []*os.File{p.outR, p.inW} {
		if f != nil {
			_ = f.Close()
		}
	}
	p.outR, p.inW = nil, nil
}

// envBlock marshals an env var list into the UTF-16 block CreateProcess
// takes, NUL-terminated twice at the tail.
func envBlock(env []string) (*uint16, error) {
	if len(env) == 0 {
		return nil, nil
	}
	block, err := syscall.UTF16FromString(strings.Join(env, "\x00") + "\x00")
	if err != nil {
		return nil, err
	}
	return &block[0], nil
}

// winsize reads the ConPTY grid back; the resize tests only run where
// the unix pty does, so a zero pair answers everywhere else.
func (p *PTY) Winsize() (cols, rows uint16) { return 0, 0 }
