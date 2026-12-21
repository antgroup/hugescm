//go:build windows

package conosta

import (
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/antgroup/hugescm/modules/conosta/condrv"
)

// sidecarSession is a Windows ConPTY where basco spawns conhost itself (winconpty.cpp:119-278); basco keeps only pipe/signal/reference ends.
type sidecarSession struct {
	outR, inW windows.Handle // caller reads shell OUTPUT (outR) / writes shell INPUT (inW)
	// console is the kernel32 PseudoConsole ABI shard; \Reference stays open so ConDrv + conhost stay attached.
	console *condrv.PseudoConsole
	// hProcess is the shell child; its wait goroutine closes shellDone (Done) and stores exitCode, separate from the conhost handle.
	hProcess    windows.Handle
	job         *sessionJob // watch job owning conhost + the shell tree (events; never kills)
	pid         uint32      // shell child pid (CreateProcess procInfo.ProcessId), for PID()
	exitCode    atomic.Uint32
	conhostExit atomic.Uint32 // conhost exit code — nonzero ⇒ spawn-then-die (logged as Error)
	conhostDone chan struct{} // closed when conhost exits
	shellDone   chan struct{} // closed when the shell exits
	verbose     bool          // Options.Verbose → wcp.* slog traces
	closeOnce   sync.Once
	closed      atomic.Bool
	handlesOnce sync.Once // closeHandles is exactly-once: a double Close (host Ctrl+W × ioLoop race) must not re-close OS handles that may already be reused by other objects (oha handle-value recycles)
	rundownDone chan struct{}
	// rundownWindow is the flush window between signal close and reference close on shell exit; 0 = immediate teardown.
	rundownWindow time.Duration
}

// ExitCode returns the shell's reaped exit code; settled once Done closes (reading earlier yields 0).
func (s *sidecarSession) ExitCode() int { return int(s.exitCode.Load()) }

// conhostFlushWindow is the default shell-exit rundown flush window.
const conhostFlushWindow = 2 * time.Second

// conhostRundownBound caps the reference-close wait so a rundown cannot stall Close.
const conhostRundownBound = 5 * time.Second

// newSidecarSession opens ConDrv, builds the pipes + signal pipe, spawns conhost, then the shell attached to it (winconpty.cpp:119-278); empty shell falls back to COMSPEC → pwsh → powershell.
func newSidecarSession(cfg *Options) (Session, error) {
	verbose := cfg.Verbose
	s := &sidecarSession{
		conhostDone:   make(chan struct{}),
		shellDone:     make(chan struct{}),
		rundownDone:   make(chan struct{}),
		rundownWindow: conhostFlushWindow,
		verbose:       verbose,
	}

	// Both ends inheritable; conhost's ends are whitelisted inside OpenHost via HANDLE_LIST, so caller-side ends are not inherited.
	inR, inW, err := createPipe(true)
	if err != nil {
		return nil, fmt.Errorf("conosta: create stdin pipe: %w", err)
	}
	outR, outW, err := createPipe(true)
	if err != nil {
		procCloseHandle0(inR, inW)
		return nil, fmt.Errorf("conosta: create stdout pipe: %w", err)
	}

	// conhost and the shell join a watch job: events accelerate foreground detection, and Close leaves background children running.
	if job, jerr := newSessionJob(); jerr != nil {
		slog.Warn("conosta: create job failed; foreground events fall back to polling", "err", jerr)
	} else {
		s.job = job
	}

	// OpenHost opens ConDrv, creates the signal pipe, spawns conhost (stdin/stdout = inR/outW), and returns the HPCON shard.
	coord := COORD{X: int16(cfg.Cols), Y: int16(cfg.Rows)}
	var jobHandle windows.Handle
	if s.job != nil {
		jobHandle = s.job.handle
	}
	console, _, err := condrv.OpenHost(coord, inR, outW, jobHandle)
	if err != nil {
		procCloseHandle0(inR, inW, outR, outW)
		if s.job != nil {
			s.job.close()
		}
		return nil, err
	}
	if verbose {
		slog.Info("wcp.spawn", "proc", fmt.Sprintf("0x%x", uintptr(unsafe.Pointer(console))))
	}
	s.console = console
	s.inW = inW   // caller writes shell input
	s.outR = outR // caller reads shell output
	// conhost inherited inR/outW; close the parent copies so Read sees EOF when conhost exits.
	procCloseHandle0(inR, outW)

	if err := s.spawn(cfg); err != nil {
		// Sever the reference + signal pipe, terminate conhost, drop all handles.
		procCloseHandle0(s.console.Reference)
		_ = windows.TerminateProcess(s.console.ConPtyProcess, 1) // Win32 call is best-effort here
		s.closeHandles()
		return nil, err
	}

	// conhostDone fires when conhost exits; shellDone when the shell exits (= Done).
	go func() {
		defer close(s.conhostDone)
		_, _ = windows.WaitForSingleObject(s.console.ConPtyProcess, windows.INFINITE)
		// Abnormal only if conhost died on its own (closed still false); fast-fail commonly shows 0xC0000409 STATUS_STACK_BUFFER_OVERRUN.
		var code uint32
		_ = windows.GetExitCodeProcess(s.console.ConPtyProcess, &code) // Win32 call is best-effort here
		s.conhostExit.Store(code)
		if !s.closed.Load() && code != 0 {
			slog.Error("wcp.sidecar.conhost.exit", "code", code, "hex", fmt.Sprintf("0x%x", code))
		} else if s.verbose {
			slog.Info("wcp.sidecar.conhost.exit", "code", code)
		}
	}()
	go func() {
		_, _ = windows.WaitForSingleObject(s.hProcess, windows.INFINITE)
		var code uint32
		_ = windows.GetExitCodeProcess(s.hProcess, &code) // Win32 call is best-effort here
		s.exitCode.Store(code)
		if s.verbose {
			slog.Info("wcp.sidecar.shell.exit", "code", code)
		}
		// Signal Done before the rundown so consumers learn immediately; starting it here keeps Remove from racing a still-flushing conhost.
		close(s.shellDone)
		s.startRundown(s.rundownWindow)
	}()

	if s.verbose {
		slog.Info("wcp.sidecar.open", "cols", cfg.Cols, "rows", cfg.Rows, "shell", cfg.Command)
	}
	return s, nil
}

// spawn attaches the shell via PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE pointing at the HPCON shard.
func (s *sidecarSession) spawn(cfg *Options) error {
	cmdLine, err := windows.UTF16PtrFromString(condrv.MakeArgvP(cfg.Command, cfg.Args))
	if err != nil {
		return err
	}
	appName, err := windows.UTF16PtrFromString(cfg.Command)
	if err != nil {
		return err
	}
	var workDir *uint16
	if cfg.Dir != "" {
		if workDir, err = windows.UTF16PtrFromString(cfg.Dir); err != nil {
			return err
		}
	}
	envBlock, err := createEnvBlock(cfg.Env)
	if err != nil {
		return err
	}

	attrList, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return err
	}
	defer attrList.Delete()
	if err := attrList.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, unsafe.Pointer(s.console), unsafe.Sizeof(s.console)); err != nil {
		return err
	}
	startup := windows.StartupInfoEx{
		ProcThreadAttributeList: attrList.List(),
	}
	// Empty std handles: a console-attached host must not leak its own terminal into the shell.
	startup.Flags = windows.STARTF_USESTDHANDLES
	startup.Cb = uint32(unsafe.Sizeof(startup))
	var procInfo windows.ProcessInformation
	// CREATE_SUSPENDED lets the shell join the watch job before its first instruction.
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	// inheritHandles=FALSE: the PSEUDOCONSOLE attribute list is the only inheritance channel the shell needs (MS ConptyConnection.cpp:166-177).
	if err := windows.CreateProcess(appName, cmdLine, nil, nil, false, flags, &envBlock[0], workDir, &startup.StartupInfo, &procInfo); err != nil {
		if s.verbose {
			slog.Info("wcp.sidecar.spawn.fail", "shell", windows.UTF16PtrToString(appName), "args", cfg.Args, "err", err)
		}
		return err
	}
	assigned, err := assignToJob(s.job, &procInfo, cfg.Command)
	if err != nil {
		_ = windows.TerminateProcess(procInfo.Process, 1) // Win32 call is best-effort here
		procCloseHandle0(procInfo.Process, procInfo.Thread)
		return fmt.Errorf("conosta: resume sidecar shell: %w", err)
	}
	if !assigned && s.job != nil {
		// Let procosta install its fallback watch job for this session.
		s.job.close()
		s.job = nil
	}
	// Keep the shell's process handle for the exit-code wait goroutine; the thread handle is dead weight.
	slog.Info("wcp.spawn", "processId", procInfo.ProcessId)
	s.hProcess = procInfo.Process
	s.pid = procInfo.ProcessId
	procCloseHandle0(procInfo.Thread)
	return nil
}

// Read pulls shell-output bytes from the output pipe.
func (s *sidecarSession) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	var n uint32
	err := windows.ReadFile(s.outR, p, &n, nil)
	if s.verbose && n > 0 {
		preview := p[:min(n, 16)]
		slog.Info("wcp.sidecar.read", "n", n, "preview", fmt.Sprintf("%q", string(preview)))
	}
	return int(n), err
}

// Write feeds caller bytes into the input pipe.
func (s *sidecarSession) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	var n uint32
	err := windows.WriteFile(s.inW, p, &n, nil)
	if s.verbose && n > 0 {
		preview := p[:min(n, 8)]
		slog.Info("wcp.sidecar.write", "n", n, "preview", fmt.Sprintf("%q", string(preview)))
	}
	return int(n), err
}

// Done is closed when the SHELL exits (not the conhost, which can linger); on shell exit basco starts the rundown so final output still flushes.
func (s *sidecarSession) Done() <-chan struct{} { return s.shellDone }

// ProcessEvents reports shell-tree changes; nil means no watch job and consumers poll.
func (s *sidecarSession) ProcessEvents() <-chan struct{} {
	if s.job == nil {
		return nil
	}
	return s.job.events
}

// PID returns the shell pid captured at CreateProcess (0 if spawn failed).
func (s *sidecarSession) PID() int { return int(s.pid) }

// Resize writes a 6-byte PTY_SIGNAL_RESIZE_WINDOW packet (unsigned short[3], LE) to the signal pipe (winconpty.cpp:288-303).
func (s *sidecarSession) Resize(cols, rows uint16) error {
	pkt := condrv.EncodeResizePacket(cols, rows)
	if s.verbose {
		slog.Info("wcp.sidecar.resize", "cols", pkt[1], "rows", pkt[2])
	}
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&pkt)), 6)
	var n uint32
	if err := windows.WriteFile(s.console.Signal, buf, &n, nil); err != nil {
		return fmt.Errorf("conosta: resize signal: %w", err)
	}
	return nil
}

// Clear writes a 4-byte PTY_SIGNAL_CLEAR_WINDOW packet (unsigned short[2], LE) to the signal pipe (winconpty.cpp:_ClearPseudoConsole).
func (s *sidecarSession) Clear(mode ClearMode) error {
	keepCursorRow := mode == ClearKeepCursorRow
	pkt := condrv.EncodeClearPacket(keepCursorRow)
	if s.verbose {
		slog.Info("wcp.sidecar.clear", "keepCursorRow", keepCursorRow)
	}
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&pkt)), 4)
	var n uint32
	if err := windows.WriteFile(s.console.Signal, buf, &n, nil); err != nil {
		return fmt.Errorf("conosta: clear signal: %w", err)
	}
	return nil
}

// startRundown closes signal, waits an optional flush window, then closes the reference (ConDrv rundown); exactly-once and bounded by conhostRundownBound.
func (s *sidecarSession) startRundown(flush time.Duration) {
	s.closeOnce.Do(func() {
		defer close(s.rundownDone)
		s.closed.Store(true)
		// Signal close first: conhost's signal read returns and the shell's stdin is severed.
		signal := s.console.Signal
		s.console.Signal = 0 // closeHandles must not close it again
		procCloseHandle0(signal)
		// Flush window: closing the reference first would rundown the io-loop before the last VT bytes leave (ConptyConnection.cpp:674-697).
		if flush > 0 {
			time.Sleep(flush)
		}
		// Reference close rundowns conhost; it should exit on its own, so terminate only past the bound.
		reference := s.console.Reference
		s.console.Reference = 0
		procCloseHandle0(reference)
		select {
		case <-s.conhostDone:
		case <-time.After(conhostRundownBound):
			_ = windows.TerminateProcess(s.console.ConPtyProcess, 1) // Win32 call is best-effort here
		}
		_ = windows.TerminateProcess(s.hProcess, 1) // best-effort; may be gone
	})
}

// Close orders the handle close behind any rundown in flight (kill path uses a 0 flush window), waits for both wait goroutines, then drops handles; idempotent.
func (s *sidecarSession) Close() error {
	if s.verbose {
		slog.Info("wcp.sidecar.close")
	}
	s.startRundown(0)
	<-s.rundownDone
	<-s.conhostDone
	<-s.shellDone // wait for the shell-wait goroutine to leave WaitForSingleObject before CloseHandle
	s.closeHandles()
	return nil
}

// closeHandles drops the OS handles exactly once.
func (s *sidecarSession) closeHandles() {
	s.handlesOnce.Do(func() {
		inW, outR, conPty, hProc, sig := s.inW, s.outR, s.console.ConPtyProcess, s.hProcess, s.console.Signal
		s.inW, s.outR, s.hProcess = 0, 0, 0
		s.console.ConPtyProcess, s.console.Signal = 0, 0
		procCloseHandle0(inW, outR, conPty, hProc, sig)
		if s.job != nil {
			s.job.close() // watch only: members keep running
			s.job = nil
		}
	})
}
