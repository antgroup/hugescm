//go:build windows

package conosta

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/antgroup/hugescm/modules/conosta/condrv"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/console"
)

// errConsoleClosed is returned by Read/Write after teardown rang the doorbell (translated to io.EOF / a write error).
var errConsoleClosed = errors.New("conosta: console closed")

// pipelessSession is the in-process Windows ConPTY façade (io.ReadWriteCloser) driving a pipelessDriver over channels; it owns only the chanTransport + handles.
type pipelessSession struct {
	// ConDrv server / kernel32 handles the driver and spawn need (no OS pipes; bytes flow on transport).
	server       windows.Handle // \Device\ConDrv\Server (the loop's idle-wait anchor)
	reference    windows.Handle // \Reference (kept open so the in-process engine's ConDrv pairing stays attached)
	inputEvent   windows.Handle // InputAvailableEvent, manual-reset (registered with ConDrv by the driver)
	hProcess     windows.Handle // shell process handle; its wait closes shellDone (there is no conhost process)
	job          *sessionJob    // watch job owning the shell tree (process events; never kills)
	pid          uint32         // shell child pid (CreateProcess procInfo.ProcessId), for PID()
	clientInput  windows.Handle // ConDrv \Input client handle from CONNECT (kept open for the session)
	clientOutput windows.Handle // ConDrv \Output client handle from CONNECT (kept open for the session)

	// In-process transport: three Go channels replace the three pipes.
	transport    *chanTransport
	readLeftover []byte // tail of an oversized out-frame a partial Read stashed (one frame max)

	driver *pipelessDriver // in-process conhost engine (the io-loop goroutine runs Run)
	state  *consoleState   // owned by the io-loop; signal events mutate it there
	model  console.Model   // singleton console model (host-injected or internal)
	ctrl   *ctrlQueue      // console-control delivery worker (user32!ConsoleControl can block)

	// WT-reported size: stashed by Resize, read atomically by callers.
	sizeCols atomic.Uint32
	sizeRows atomic.Uint32

	verbose bool // Options.Verbose → wcp.* slog traces (Write path + spawn)

	ioDone    chan struct{} // closed when the I/O loop goroutine exits
	shellDone chan struct{} // closed when the child process exits
	exitCodeW atomic.Uint32 // the shell's reaped exit code

	closeOnce sync.Once
	closed    atomic.Bool
}

// shellDoneCh lets the driver's parked-read idle path notice the shell dying mid-ReadConsole.
func (s *pipelessSession) shellDoneCh() <-chan struct{} { return s.shellDone }

// newPipelessSession starts the io-loop, spawns the shell, and returns the Session (ConsoleCreateIoThread, srvinit.cpp:318).
func newPipelessSession(cfg *Options) (Session, error) {
	_, disableEvent := os.LookupEnv("WINCONPTY_DISABLE_INPUT_EVENT")
	state := newConsoleState()
	state.applyHostDefaults(hostVirtualTerminalDefault())
	s := &pipelessSession{
		ioDone:    make(chan struct{}),
		shellDone: make(chan struct{}),
		state:     state,
		verbose:   cfg.Verbose,
	}
	// The shell joins a watch job at spawn; events accelerate foreground detection, and Close leaves background children running (WT semantics).
	if job, jerr := newSessionJob(); jerr != nil {
		slog.Warn("conosta: create job failed; foreground events fall back to polling", "err", jerr)
	} else {
		s.job = job
	}
	if err := s.openConDrv(cfg.Verbose); err != nil {
		return nil, err
	}
	driver, err := s.buildDriver(cfg, disableEvent)
	if err != nil {
		return nil, err
	}
	if err := s.startEngine(cfg, driver); err != nil {
		return nil, err
	}
	return s, nil
}

// openConDrv opens \Server + \Reference and the manual-reset InputAvailableEvent.
func (s *pipelessSession) openConDrv(verbose bool) error {
	// Non-inheritable, GENERIC_READ|WRITE|SYNCHRONIZE + FILE_SYNCHRONOUS_IO_NONALERT (libconpty.hpp:150, minus OBJ_INHERIT).
	server, err := condrv.OpenServer()
	if err != nil {
		if verbose {
			slog.Info("wcp.open.server", "call", "NtOpenFile", "access", fmt.Sprintf("0x%x", windows.GENERIC_READ|windows.GENERIC_WRITE|windows.SYNCHRONIZE), "name", `\Device\ConDrv\Server`, "err", err)
		}
		return fmt.Errorf("conosta: open \\Server: %w", err)
	}
	s.server = server
	if verbose {
		// ValidateServerHandle (conhost exemain.cpp:55): query the device type; want FILE_DEVICE_CONSOLE = 0x50.
		dt, qerr := condrv.QueryDeviceType(server)
		slog.Info("wcp.open.server", "call", "NtQueryVolumeInformationFile", "deviceType", fmt.Sprintf("0x%x", dt), "want", "0x50", "err", qerr)
	}
	reference, err := condrv.OpenReference(server)
	if err != nil {
		if verbose {
			slog.Info("wcp.open.ref", "call", "NtOpenFile", "name", `\Reference`, "err", err)
		}
		s.cleanupHandles()
		return fmt.Errorf("conosta: open \\Reference: %w", err)
	}
	s.reference = reference
	// InputAvailableEvent is MANUAL-reset (srvinit.cpp:335); an auto-reset event desyncs ConDrv's wait bookkeeping and corrupts readIO delivery.
	availableEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		s.cleanupHandles()
		return fmt.Errorf("conosta: CreateEventW: %w", err)
	}
	s.inputEvent = availableEvent
	if verbose {
		slog.Info("wcp.open", "call", "NtOpenFile", "server", fmt.Sprintf("0x%x", s.server), "ref", fmt.Sprintf("0x%x", s.reference), "event", fmt.Sprintf("0x%x", availableEvent))
	}
	return nil
}

// buildDriver wires the transport, input queue, output sink, model, and io-loop driver.
func (s *pipelessSession) buildDriver(cfg *Options, disableEvent bool) (*pipelessDriver, error) {
	// The transport's output/input/signal channels replace the three pipes; stop is the teardown doorbell.
	s.transport = newChanTransport()
	// Build inputQueue, outputSink, and driver before the loops start (Run derefs d.input/d.out).
	in := newInputQueue(
		func() {
			if !disableEvent && s.inputEvent != windows.InvalidHandle {
				_ = windows.SetEvent(s.inputEvent) // Win32 call is best-effort here
			}
		},
		func() {
			if !disableEvent && s.inputEvent != 0 {
				_ = windows.ResetEvent(s.inputEvent) // Win32 call is best-effort here
			}
		},
	)
	out := newOutputSink(s.transport.output, s.transport.stop, cfg.Verbose)
	out.modes = newOutputModeScanner(&s.state.modes)
	model := cfg.Model
	if model == nil {
		// Headless hosts (probe, cmd paths that do not share a Surface yet) still get one model: the io-loop owns it.
		surf, merr := vt.NewEngine(nil).CreateSurface(&vt.SurfaceDesc{Cols: cfg.Cols, Rows: cfg.Rows, Scrollback: defaultHistoryLines})
		if merr != nil {
			s.cleanupHandles()
			return nil, fmt.Errorf("conosta: create model: %w", merr)
		}
		model = surf
	}
	s.model = model
	driver := newPipelessDriver(driverConfig{
		server:     s.server,
		host:       s,
		state:      s.state,
		transport:  s.transport,
		input:      in,
		output:     out,
		model:      model,
		inputEvent: s.inputEvent,
		verbose:    cfg.Verbose,
	})
	s.driver = driver
	s.ctrl = newCtrlQueue(deliverConsoleControl)
	driver.ctrl = s.ctrl
	return driver, nil
}

// startEngine runs the io-loop, spawns the shell, and seeds the session state.
func (s *pipelessSession) startEngine(cfg *Options, driver *pipelessDriver) error {
	// Start the conhost goroutines before spawning: CONNECT and the first RAW_WRITE must find the io-loop running.
	go func() { defer close(s.ioDone); _ = driver.Run() }()
	// Spawn the shell; on failure tear the running goroutines down without waiting on shellDone.
	if err := s.spawn(cfg); err != nil {
		s.teardown(false)
		return fmt.Errorf("conosta: spawn %q: %w", cfg.Command, err)
	}
	s.seedSession(cfg, driver)
	go s.watchShell()
	return nil
}

// seedSession aligns console state with the grid and seeds pid list and title.
func (s *pipelessSession) seedSession(cfg *Options, driver *pipelessDriver) {
	s.stashSize(cfg.Cols, cfg.Rows)
	// Align consoleState's screen buffer/window sizes with the grid; otherwise GetConsoleScreenBufferInfo reports the 120×30 default.
	s.state.screenBufferSize = COORD{X: int16(cfg.Cols), Y: int16(cfg.Rows)}
	s.state.windowSize = COORD{X: int16(cfg.Cols), Y: int16(cfg.Rows)}
	s.state.maxWindowSize = COORD{X: int16(cfg.Cols), Y: int16(cfg.Rows)}
	if driver.controller != nil {
		driver.controller.SetBufferSize(console.PageMain, int(cfg.Cols), int(cfg.Rows))
	}
	seedTransportModes(driver.out.emitVT, s.state)
	// Wire the pseudo-console window HWND so L3 GetConsoleWindow returns non-NULL; MSYS/Git-bash fails on 0 (lazily created once per process).
	driver.pseudoHWND = pseudoConsoleWindow()
	// Pre-seed the attached-pid list with the shell's pid so GetConsoleProcessList works before the first CONNECT (corehost io_state.hpp::add_process).
	driver.state.seedProcess(uint32(s.pid))
	// Seed the console + original title with the shell's basename; an empty title makes cmd read stale GetLastError (8) and print a bogus "not enough memory" banner.
	base := cfg.Command
	if i := strings.LastIndexAny(base, `\/`); i >= 0 {
		base = base[i+1:]
	}
	seedTitle := utf16.Encode([]rune(base))
	driver.state.title = seedTitle
	driver.state.originalTitle = append([]uint16(nil), seedTitle...)
}

// seedTransportModes emits the clear/home and host transport input modes ConPTY starts with.
func seedTransportModes(emit func([]byte), state *consoleState) {
	emit([]byte("\x1b[2J\x1b[1;1H"))
	emit(console.FocusTracking(true))
	emit(console.Win32Input(true))
	emit(console.MouseInputMode(state.mouseInputActive()))
}

// watchShell waits for the shell and reaps its exit code before closing shellDone.
func (s *pipelessSession) watchShell() {
	defer close(s.shellDone)
	_, _ = windows.WaitForSingleObject(s.hProcess, windows.INFINITE)
	// Reap the real exit code before teardown terminates the shell (otherwise ExitCode always sees 0).
	var code uint32
	if err := windows.GetExitCodeProcess(s.hProcess, &code); err == nil {
		s.exitCodeW.Store(code)
	}
}

// spawn attaches the shell via PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE pointing at a transient PseudoConsole shard (= conhost _CreatePseudoConsole, conosta.cpp:119; no conhost, ConPtyProcess=0).
func (s *pipelessSession) spawn(cfg *Options) error {
	cmdLine, err := windows.UTF16FromString(condrv.MakeArgvP(cfg.Command, cfg.Args))
	if err != nil {
		return err
	}
	appName, err := windows.UTF16FromString(cfg.Command)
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

	// Stage the HPCON ABI kernel32 reads during PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE; ConPtyProcess stays 0 (no conhost), Signal + Reference are valid.
	console := &condrv.PseudoConsole{
		Signal:    s.inputEvent,
		Reference: s.reference,
	}

	attrList, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return err
	}
	defer attrList.Delete()
	if err := attrList.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, unsafe.Pointer(console), unsafe.Sizeof(console)); err != nil {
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
	if s.verbose {
		slog.Info("wcp.spawn.pre", "cmd", cfg.Command, "cwd", cfg.Dir, "envN", len(cfg.Env))
	}
	if err := windows.CreateProcess(&appName[0], &cmdLine[0], nil, nil, false, flags, &envBlock[0], workDir, &startup.StartupInfo, &procInfo); err != nil {
		return err
	}
	assigned, err := assignToJob(s.job, &procInfo, cfg.Command)
	if err != nil {
		_ = windows.TerminateProcess(procInfo.Process, 1) // Win32 call is best-effort here
		procCloseHandle0(procInfo.Process, procInfo.Thread)
		return fmt.Errorf("conosta: resume shell: %w", err)
	}
	if !assigned && s.job != nil {
		// Let procosta install its fallback watch job for this session.
		s.job.close()
		s.job = nil
	}
	if s.verbose {
		slog.Info("wcp.spawn", "proc", fmt.Sprintf("0x%x", procInfo.Process), "thread", fmt.Sprintf("0x%x", procInfo.Thread), "hpc", fmt.Sprintf("0x%x", uintptr(unsafe.Pointer(console))))
	}
	procCloseHandle0(procInfo.Thread)
	s.hProcess = procInfo.Process
	s.pid = procInfo.ProcessId
	return nil
}

// Read pulls shell-output VT bytes from the out channel, splitting an oversized frame across calls.
func (s *pipelessSession) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	// Drain any stashed tail from a prior oversized frame first.
	if len(s.readLeftover) > 0 {
		n := copy(p, s.readLeftover)
		s.readLeftover = s.readLeftover[n:]
		return n, nil
	}
	select {
	case b, ok := <-s.transport.output:
		if !ok {
			return 0, io.EOF
		}
		return s.takeFrame(p, b), nil
	case <-s.transport.stop:
		return 0, io.EOF
	case <-s.ioDone:
		// The io loop is gone; take one last queued frame (its final flush lands just before exit), then EOF.
		select {
		case b := <-s.transport.output:
			return s.takeFrame(p, b), nil
		default:
			return 0, io.EOF
		}
	}
}

// takeFrame copies b into p, stashing any tail in readLeftover (one frame max); b returns to the sink's batch pool.
func (s *pipelessSession) takeFrame(p, b []byte) int {
	n := copy(p, b)
	if n < len(b) {
		s.readLeftover = append(s.readLeftover, b[n:]...)
	}
	if s.driver != nil && s.driver.out != nil {
		s.driver.out.releaseBatch(b)
	}
	return n
}

// Write copies p onto the in channel (the caller may reuse p) and returns errConsoleClosed on teardown.
func (s *pipelessSession) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	b := append([]byte(nil), p...)
	select {
	case s.transport.input <- b:
		if s.verbose {
			preview := p
			if len(preview) > 8 {
				preview = preview[:8]
			}
			slog.Info("wcp.write", "n", len(p), "preview", fmt.Sprintf("%q", string(preview)))
		}
		return len(p), nil
	case <-s.transport.stop:
		return 0, errConsoleClosed
	}
}

// Done is closed when the child shell process exits.
func (s *pipelessSession) Done() <-chan struct{} { return s.shellDone }

// ProcessEvents reports shell-tree changes; nil means no watch job and consumers poll.
func (s *pipelessSession) ProcessEvents() <-chan struct{} {
	if s.job == nil {
		return nil
	}
	return s.job.events
}

// PID returns the shell pid captured at CreateProcess (0 if spawn failed).
func (s *pipelessSession) PID() int { return int(s.pid) }

// ExitCode returns the shell's reaped exit code after Done closes (0 before).
func (s *pipelessSession) ExitCode() int { return int(s.exitCodeW.Load()) }

// History returns a snapshot of the model's scrollback, oldest line first.
func (s *pipelessSession) History() []HistoryLine {
	if s == nil || s.model == nil || s.state == nil {
		return nil
	}
	rows := s.model.Reader(console.Attr(s.state.defaultAttributes)).HistoryRows(defaultHistoryLines)
	out := make([]HistoryLine, len(rows))
	for i, row := range rows {
		out[i] = HistoryLine{Cells: row.Cells, Flags: row.Flags, ExitCode: row.ExitCode}
	}
	return out
}

// HistoryLen returns the model's current scrollback line count.
func (s *pipelessSession) HistoryLen() int {
	if s == nil || s.model == nil || s.state == nil {
		return 0
	}
	return s.model.Reader(console.Attr(s.state.defaultAttributes)).HistorySize()
}

// Size returns the last size reported by Resize or a WT ResizeWindow signal.
func (s *pipelessSession) Size() (cols, rows uint16) {
	return uint16(s.sizeCols.Load()), uint16(s.sizeRows.Load())
}

// OutputStats reports the engine's byte accounting; safe to poll while the session runs.
func (s *pipelessSession) OutputStats() OutputStats {
	if s.driver == nil || s.driver.out == nil {
		return OutputStats{}
	}
	return s.driver.out.stats.snapshot()
}

// Resize stashes the size and sends a signalResize event to the io-loop.
func (s *pipelessSession) Resize(cols, rows uint16) error {
	s.stashSize(cols, rows)
	s.transport.sendSignal(signalEvent{kind: signalResize, cols: cols, rows: rows})
	return nil
}

// Clear sends a signalClear event to the io-loop; ClearKeepCursorRow keeps the cursor column (both end at row 0).
func (s *pipelessSession) Clear(mode ClearMode) error {
	s.transport.sendSignal(signalEvent{kind: signalClear, keepCursor: mode == ClearKeepCursorRow})
	return nil
}

// Close rings the doorbell, terminates the shell, detaches ConDrv, waits for the goroutines, then closes every handle; idempotent.
func (s *pipelessSession) Close() error {
	s.teardown(true)
	return nil
}

// deliverCloseEvents posts CTRL_CLOSE_EVENT to every attached client; teardown terminates at once instead of waiting out their handlers.
func (s *pipelessSession) deliverCloseEvents() {
	if s.ctrl == nil || s.driver == nil || s.driver.state == nil {
		return
	}
	s.ctrl.deliverAll(s.driver.state.pidList(), ctrlCloseEvent)
}

// teardown is Close's core; waitProcDone=false is used on the spawn-failure path.
func (s *pipelessSession) teardown(waitProcDone bool) {
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		// Ring the doorbell first so every sender bails via select-on-stop instead of panicking when the chans close.
		close(s.transport.stop)
		// conhost semantics: give attached clients CTRL_CLOSE_EVENT and a bounded chance to clean up before termination.
		phase := time.Now()
		s.deliverCloseEvents()
		if s.verbose {
			slog.Info("wcp.close", "phase", "ctrlClose", "dur", time.Since(phase))
		}
		// Close kills the shell and console-attached clients; other descendants keep running (WT tab-close semantics).
		phase = time.Now()
		_ = windows.TerminateProcess(s.hProcess, 1) // wake the process-wait goroutine
		// Reap forked console-attached descendants before waiting on ioDone so their DISCONNECT wave lands cleanly; skip pc.hProcess.
		s.reapProcessList()
		if s.verbose {
			slog.Info("wcp.close", "phase", "terminate", "dur", time.Since(phase))
		}
		phase = time.Now()
		s.closeIf(&s.reference) // detach ConDrv → I/O loop disconnect
		<-s.ioDone
		if s.verbose {
			slog.Info("wcp.close", "phase", "ioDone", "dur", time.Since(phase))
		}
		// The io-loop already drained transport.input and exited; close it for resource cleanup.
		close(s.transport.input)
		close(s.transport.signals)
		if s.ctrl != nil {
			s.ctrl.shutdown()
		}
		if waitProcDone {
			phase = time.Now()
			<-s.shellDone
			if s.verbose {
				slog.Info("wcp.close", "phase", "shellDone", "dur", time.Since(phase))
			}
		}
		close(s.transport.output)
		s.closeIf(&s.inputEvent)
		s.closeIf(&s.clientInput)
		s.closeIf(&s.clientOutput)
		s.closeIf(&s.server)
		if s.job != nil {
			s.job.close() // watch only: members keep running
		}
		s.closeIf(&s.hProcess)
	})
}

// reapProcessList terminates driver-recorded console descendants (best-effort, PROCESS_TERMINATE), skipping the shell's own pid and unopenable pids.
func (s *pipelessSession) reapProcessList() {
	if s.driver == nil {
		return
	}
	pids := s.driver.state.pidList()
	for _, pid := range pids {
		if pid == 0 || pid == s.pid {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
		if err != nil {
			continue
		}
		_ = windows.TerminateProcess(h, 1) // Win32 call is best-effort here
		_ = windows.CloseHandle(h)         // best-effort close
	}
}

// stashSize records the terminal size atomically (signal-goroutine writes, Size reads, Resize also calls it).
func (s *pipelessSession) stashSize(cols, rows uint16) {
	s.sizeCols.Store(uint32(cols))
	s.sizeRows.Store(uint32(rows))
}

// setClient stores the ConDrv \Input/\Output handles from a CONNECT, closing a stale pair first; io-loop goroutine only.
func (s *pipelessSession) setClient(input, output windows.Handle) {
	if s.clientInput != 0 {
		_ = windows.CloseHandle(s.clientInput) // best-effort close
	}
	if s.clientOutput != 0 {
		_ = windows.CloseHandle(s.clientOutput) // best-effort close
	}
	s.clientInput = input
	s.clientOutput = output
}

// cleanupHandles frees the pre-goroutine handles on a setup error (post-goroutine teardown uses teardown).
func (s *pipelessSession) cleanupHandles() {
	s.closeIf(&s.reference)
	s.closeIf(&s.inputEvent)
	s.closeIf(&s.server)
	s.closeIf(&s.clientInput)
	s.closeIf(&s.clientOutput)
	if s.job != nil {
		s.job.close()
	}
}

// closeIf closes a non-zero handle and clears the slot.
func (s *pipelessSession) closeIf(p *windows.Handle) {
	if h := *p; h != windows.InvalidHandle && h != 0 {
		_ = windows.CloseHandle(*p) // best-effort close
		*p = windows.InvalidHandle
	}
}

// procCloseHandle0 closes any number of handles, ignoring errors.
func procCloseHandle0(handles ...windows.Handle) {
	for _, h := range handles {
		if h != windows.InvalidHandle && h != 0 {
			_ = windows.CloseHandle(h) // best-effort close
		}
	}
}
