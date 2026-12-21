//go:build amd64 || arm64

package procosta

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/antgroup/hugescm/modules/conosta"
	"github.com/antgroup/hugescm/modules/conosta/condrv"

	"golang.org/x/sys/windows"
)

// conhostFlushWindow is the shell-exit rundown flush window: how long conhost gets to push its last bytes while a consumer reads.
const conhostFlushWindow = 2 * time.Second

// conhostRundownBound caps the wait for conhost to exit so a rundown can never stall Close indefinitely.
const conhostRundownBound = 5 * time.Second

var procPeekNamedPipe = windows.NewLazySystemDLL("kernel32.dll").NewProc("PeekNamedPipe")

// closeHandles closes Win32 handles, ignoring failures and zero values.
func closeHandles(handles ...windows.Handle) {
	for _, h := range handles {
		if h != 0 {
			windows.CloseHandle(h)
		}
	}
}

type terminal struct {
	hpc     *condrv.PseudoConsole // handle fields are zeroed under mu as they close
	conPid  uint32
	in, out *os.File // overlapped pipe ends this process reads/writes
	job     windows.Handle
	process windows.Handle
	id      uint32

	mu sync.Mutex // guards the pseudo-console handles

	done    chan struct{} // closed once status and waitErr are set
	status  ExitStatus
	waitErr error

	procDone    chan struct{} // conhost exit, internal bookkeeping
	rundownDone chan struct{}
	rundownOnce sync.Once
	closeOnce   sync.Once
	closeErr    error
	closeHup    time.Duration

	events     chan ProcEvent // job completion-port events, coalesced
	eventsDone chan struct{}
	port       windows.Handle
}

func start(c Command, o options) (_ *terminal, err error) {
	// CreateProcess runs batch files through cmd.exe, whose parsing makes args impossible to quote safely.
	if c.CommandLine == "" {
		switch strings.ToLower(filepath.Ext(strings.TrimRight(c.Path, ". "))) {
		case ".bat", ".cmd":
			return nil, &StartError{Stage: StageConfig, Path: c.Path,
				Err: errors.New("batch files must be run through cmd.exe with CommandLine")}
		}
	}
	if c.Cgroup != "" {
		return nil, &StartError{Stage: StageConfig, Path: c.Cgroup, Err: errors.ErrUnsupported}
	}

	t := &terminal{
		done:        make(chan struct{}),
		procDone:    make(chan struct{}),
		rundownDone: make(chan struct{}),
		events:      make(chan ProcEvent, 64),
		eventsDone:  make(chan struct{}),
	}
	defer func() {
		if err != nil {
			t.release()
		}
	}()

	if t.job, err = newJob(); err != nil {
		return nil, &StartError{Stage: StageTerminal, Err: err}
	}
	// associate the completion port before anything joins, so even conhost's spawn shows up
	if err = t.startEvents(); err != nil {
		return nil, &StartError{Stage: StageTerminal, Err: err}
	}

	var conIn, conOut windows.Handle
	if t.in, conIn, err = newPipe(false); err != nil {
		return nil, &StartError{Stage: StageTerminal, Err: err}
	}
	if t.out, conOut, err = newPipe(true); err != nil {
		closeHandles(conIn)
		return nil, &StartError{Stage: StageTerminal, Err: err}
	}

	if t.hpc, t.conPid, err = condrv.OpenHost(condrv.COORD{X: int16(c.Size.Cols), Y: int16(c.Size.Rows)}, conIn, conOut, t.job); err != nil {
		closeHandles(conIn, conOut)
		return nil, err
	}
	// conhost inherited copies of the client ends; close ours so Read gets EOF when conhost exits
	closeHandles(conIn, conOut)

	if err = t.startProcess(c); err != nil {
		if se, ok := err.(*StartError); ok {
			return nil, se
		}
		return nil, &StartError{Stage: StageProcess, Path: c.Path, Err: err}
	}
	// conhost exit watch: the rundown and final handle release wait for it
	go func() {
		defer close(t.procDone)
		_, _ = windows.WaitForSingleObject(t.hpc.ConPtyProcess, windows.INFINITE)
	}()
	t.closeHup = o.closeHup

	go t.watch()
	return t, nil
}

// startProcess spawns the shell attached to the pseudoconsole, suspended so it is in the job before creating any other process.
func (t *terminal) startProcess(c Command) error {
	attrList, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return err
	}
	defer attrList.Delete()
	// the attribute value is the HPCON itself, not a pointer to it
	hpc := t.hpc
	if err := attrList.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, unsafe.Pointer(hpc), unsafe.Sizeof(hpc)); err != nil {
		return err
	}
	si := windows.StartupInfoEx{
		// without this the program would get this process's redirected standard handles
		Flags:                   windows.STARTF_USESTDHANDLES,
		ProcThreadAttributeList: attrList.List(),
	}
	si.Cb = uint32(unsafe.Sizeof(si))

	cmdline := c.CommandLine
	if cmdline == "" {
		cmdline = condrv.MakeArgvP(c.Path, c.Args)
	}
	path, err := windows.UTF16PtrFromString(c.Path)
	if err != nil {
		return err
	}
	line, err := windows.UTF16PtrFromString(cmdline)
	if err != nil {
		return err
	}
	var dir *uint16
	if c.Dir != "" {
		if dir, err = windows.UTF16PtrFromString(c.Dir); err != nil {
			return err
		}
	}
	env := envBlock(c.Env)
	// inheritHandles=FALSE: the PSEUDOCONSOLE attribute is the only inheritance channel (TRUE would leak the whole handle table)
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(path, line, nil, nil, false, flags, &env[0], dir, &si.StartupInfo, &pi); err != nil {
		return err
	}
	t.process, t.id = pi.Process, pi.ProcessId
	if link, ok := conosta.AppExecLink(c.Path); ok {
		// MSIX aliases already sit in the app-model job; Windows refuses the nesting, so watch-only events fall back to polling.
		slog.Info("pty: app-execution-alias shell; process events fall back to polling",
			"path", c.Path, "package", link.PackageFamily, "entry", link.EntryPoint)
	} else if aerr := windows.AssignProcessToJobObject(t.job, pi.Process); aerr != nil {
		// Watch-only: losing process events must not fail the spawn.
		slog.Warn("pty: job assign failed; process events fall back to polling", "pid", pi.ProcessId, "err", aerr)
	}
	_, err = windows.ResumeThread(pi.Thread)
	if err != nil {
		windows.TerminateProcess(pi.Process, 1)
	}
	closeHandles(pi.Thread)
	return err
}

// newJob creates the per-terminal watch job: its completion port reports events and it never kills (WT semantics).
func newJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

// envBlock encodes env for CreateProcess, adding SystemRoot first so programs that need it still start.
func envBlock(env []string) []uint16 {
	if root, ok := os.LookupEnv("SystemRoot"); ok {
		env = append([]string{"SystemRoot=" + root}, env...)
	}
	return utf16Block(envSorted(dedupEnv(env, true)))
}

// utf16Block encodes key=value entries as CreateProcess wants: NUL-terminated, one trailing NUL (four when empty).
func utf16Block(envv []string) []uint16 {
	var b []uint16
	for _, kv := range envv {
		for _, c := range kv {
			b = utf16.AppendRune(b, c)
		}
		b = utf16.AppendRune(b, 0)
	}
	if len(b) == 0 {
		b = append(b, 0)
	}
	return append(b, 0)
}

func envSorted(envv []string) []string {
	if len(envv) < 2 {
		return envv
	}
	lowerKey := func(kv string) []byte {
		k, _, _ := strings.Cut(kv, "=")
		v := []byte(strings.ToUpper(k))
		return v
	}
	if !slices.IsSortedFunc(envv, func(a, b string) int { return bytes.Compare(lowerKey(a), lowerKey(b)) }) {
		envv = slices.Clone(envv)
		slices.SortFunc(envv, func(a, b string) int { return bytes.Compare(lowerKey(a), lowerKey(b)) })
	}
	return envv
}

// newPipe creates a named pipe whose only instance is connected and openable only by this user; the returned end supports deadlines.
func newPipe(inbound bool) (*os.File, windows.Handle, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, 0, err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return nil, 0, err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	name, err := windows.UTF16PtrFromString(`\\.\pipe\LOCAL\pty-` + rand.Text())
	if err != nil {
		return nil, 0, err
	}
	access := uint32(windows.GENERIC_READ)
	if inbound {
		access = windows.GENERIC_WRITE
	}
	const bufSize = 64 << 10
	// PIPE_ACCESS_DUPLEX gives the server read-attribute access so os.NewFile sees FILE_FLAG_OVERLAPPED and registers with the poller.
	server, err := windows.CreateNamedPipe(name,
		windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_TYPE_BYTE|windows.PIPE_REJECT_REMOTE_CLIENTS, 1, bufSize, bufSize, 0, sa)
	if err != nil {
		return nil, 0, fmt.Errorf("create pipe: %w", err)
	}
	client, err := windows.CreateFile(name, access, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		windows.CloseHandle(server)
		return nil, 0, fmt.Errorf("open pipe: %w", err)
	}
	f := os.NewFile(uintptr(server), "pty")
	if err := f.SetDeadline(time.Time{}); err != nil {
		f.Close()
		windows.CloseHandle(client)
		return nil, 0, fmt.Errorf("pipe is not pollable: %w", err)
	}
	return f, client, nil
}

// watch records how the shell ended, signals Done, and starts the drain-first rundown so conhost's last bytes flush through the output pipe.
func (t *terminal) watch() {
	defer close(t.done)
	if _, err := windows.WaitForSingleObject(t.process, windows.INFINITE); err != nil {
		t.waitErr = fmt.Errorf("pty: wait: %w", err)
		return
	}
	var code uint32
	if err := windows.GetExitCodeProcess(t.process, &code); err != nil {
		t.waitErr = fmt.Errorf("pty: wait: %w", err)
		return
	}
	t.status = ExitStatus{Code: int(code)}
	t.startRundown(conhostFlushWindow)
}

func (t *terminal) pid() int { return int(t.id) }

func (t *terminal) read(p []byte) (int, error) {
	n, err := t.out.Read(p)
	return n, readError(err)
}

func (t *terminal) write(p []byte) (int, error) { return t.in.Write(p) }

func (t *terminal) setReadDeadline(d time.Time) error  { return t.out.SetReadDeadline(d) }
func (t *terminal) setWriteDeadline(d time.Time) error { return t.in.SetWriteDeadline(d) }

// readError maps the pipe-broken error to io.EOF; callers keep reading until no host has the pipe open.
func readError(err error) error {
	if errors.Is(err, windows.ERROR_BROKEN_PIPE) {
		return io.EOF
	}
	return err
}

func (t *terminal) readAvailable(p []byte) (int, error) {
	rc, err := t.out.SyscallConn()
	if err != nil {
		return 0, err
	}
	var avail uint32
	var perr error
	if rc.Control(func(fd uintptr) {
		if len(p) == 0 {
			return
		}
		r, _, e := procPeekNamedPipe.Call(fd, 0, 0, 0, uintptr(unsafe.Pointer(&avail)), 0)
		if r == 0 {
			perr = e
		}
	}) != nil {
		return 0, os.ErrClosed // the only way Control fails
	}
	if len(p) == 0 || perr == nil && avail == 0 {
		return 0, nil
	}
	if perr != nil {
		if errors.Is(perr, windows.ERROR_BROKEN_PIPE) {
			return 0, io.EOF
		}
		return 0, &os.PathError{Op: "read", Path: t.out.Name(), Err: perr}
	}
	if int(avail) < len(p) {
		p = p[:avail]
	}
	p = p[:min(len(p), 64<<10)]
	var n int
	var rerr error
	if rc.Control(func(fd uintptr) { n, rerr = readOverlapped(windows.Handle(fd), p) }) != nil {
		return 0, os.ErrClosed
	}
	return n, readError(rerr)
}

// readOverlapped reads data already in the pipe, ignoring deadlines; if another reader took it first it returns 0.
func readOverlapped(h windows.Handle, p []byte) (int, error) {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)
	// the system may write to these until the operation ends, so they must not move
	buf := make([]byte, len(p))
	o := new(windows.Overlapped)
	var pin runtime.Pinner
	defer pin.Unpin()
	pin.Pin(&buf[0])
	pin.Pin(o)
	// the low bit keeps the completion off the runtime's port, which did not start this operation
	o.HEvent = ev | 1
	var n uint32
	// the count comes from GetOverlappedResult, but done must not be nil in race builds
	var done uint32
	err = windows.ReadFile(h, buf, &done, o)
	if err == nil || err == windows.ERROR_IO_PENDING {
		err = windows.GetOverlappedResult(h, o, &n, false)
		if err == windows.ERROR_IO_INCOMPLETE {
			windows.CancelIoEx(h, o)
			err = windows.GetOverlappedResult(h, o, &n, true)
		}
	}
	switch err {
	case nil:
		return copy(p, buf[:n]), nil
	case windows.ERROR_OPERATION_ABORTED:
		return 0, nil
	case windows.ERROR_BROKEN_PIPE:
		return 0, io.EOF
	}
	return 0, &os.PathError{Op: "read", Path: "pty", Err: err}
}

func (t *terminal) resize(s Size) error {
	t.mu.Lock()
	sig := t.hpc.Signal
	t.mu.Unlock()
	if sig == 0 {
		return os.ErrClosed
	}
	if err := condrv.ResizePseudoConsole(t.hpc, s.Cols, s.Rows); err != nil {
		// a rundown in flight has closed the signal pipe
		if err == windows.ERROR_NO_DATA || err == windows.ERROR_BROKEN_PIPE {
			return os.ErrClosed
		}
		return err
	}
	return nil
}

func (t *terminal) size() (Size, error)             { return Size{}, errors.ErrUnsupported }
func (t *terminal) pgid() (int, error)              { return 0, errors.ErrUnsupported }
func (t *terminal) processEvents() <-chan ProcEvent { return t.events }

// reap is a no-op: conosta reaps its own shell and the exit code rides ExitCode.
func (t *terminal) reap() {}

func (t *terminal) close() error {
	t.closeOnce.Do(func() { t.closeErr = t.doClose() })
	return t.closeErr
}

func (t *terminal) doClose() error {
	// graceful exit: close the console first (conhost broadcasts the disconnect), wait the window, then terminate
	if t.closeHup > 0 && !t.exited() {
		t.startRundown(0)
		deadline := time.Now().Add(t.closeHup)
		for !t.exited() && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
	}
	// terminate only the shell and conhost; detached GUI apps and daemons keep running (WT tab-close semantics)
	_ = windows.TerminateProcess(t.process, 1)
	t.startRundown(0)
	<-t.rundownDone
	<-t.procDone
	inErr := t.in.Close()
	outErr := t.out.Close()
	<-t.done
	t.release()
	return errors.Join(inErr, outErr)
}

// startRundown tears conhost down drain-first: signal close, optional flush window, reference close; exactly-once and bounded.
func (t *terminal) startRundown(flush time.Duration) {
	t.rundownOnce.Do(func() {
		defer close(t.rundownDone)

		// 1) close the signal first so conhost's signal read returns
		if sig := t.takePseudoHandle(&t.hpc.Signal); sig != 0 {
			windows.CloseHandle(sig)
		}
		if flush > 0 {
			time.Sleep(flush)
		}
		// 2) close the reference; hard-terminating here would kill unread buffered bytes
		if ref := t.takePseudoHandle(&t.hpc.Reference); ref != 0 {
			windows.CloseHandle(ref)
		}
		select {
		case <-t.procDone:
		case <-time.After(conhostRundownBound):
			if proc := t.takePseudoHandle(&t.hpc.ConPtyProcess); proc != 0 {
				windows.TerminateProcess(proc, 1)
				windows.CloseHandle(proc)
			}
		}
	})
}

func (t *terminal) takePseudoHandle(p *windows.Handle) windows.Handle {
	t.mu.Lock()
	defer t.mu.Unlock()
	h := *p
	*p = 0
	return h
}

func (t *terminal) exited() bool {
	select {
	case <-t.done:
		return true
	default:
		return false
	}
}

// release drops whatever was opened, with all watch goroutines done (or not yet started).
func (t *terminal) release() {
	t.stopEvents()
	if t.in != nil {
		t.in.Close()
		t.in = nil
	}
	if t.out != nil {
		t.out.Close()
		t.out = nil
	}
	if t.hpc != nil {
		closeHandles(t.hpc.Signal, t.hpc.Reference, t.hpc.ConPtyProcess)
		t.hpc = nil
	}
	if t.process != 0 {
		closeHandles(t.process)
		t.process = 0
	}
	if t.job != 0 {
		// detach the port so surviving descendants do not keep it alive
		var zero jobAssociateCompletionPort
		_, _ = windows.SetInformationJobObject(t.job, windows.JobObjectAssociateCompletionPortInformation,
			uintptr(unsafe.Pointer(&zero)), uint32(unsafe.Sizeof(zero)))
		windows.CloseHandle(t.job)
		t.job = 0
	}
}
