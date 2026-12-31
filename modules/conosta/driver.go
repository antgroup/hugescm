//go:build windows

package conosta

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/antgroup/hugescm/modules/conosta/condrv"
	"github.com/antgroup/hugescm/modules/conosta/vtinput"
	"github.com/antgroup/hugescm/modules/vt/console"
)

// traceInputBytes gates the per-chunk wcp.in trace (WINCONPTY_TRACE_IN=1 enables it); keystroke
// chunks are small, so the trace quotes the bytes verbatim.
var traceInputBytes = func() bool {
	v := os.Getenv("WINCONPTY_TRACE_IN")
	return v != "" && v != "0"
}()

// host is the pipelessDriver's seam to its owning Session: shell-exit signal, client handles, and reported size.
type host interface {
	// shellDoneCh closes when the child shell exits; the parked-read select watches it.
	shellDoneCh() <-chan struct{}
	// setClient stores the \Input/\Output client handles a CONNECT opened; a reconnect supersedes them.
	setClient(input, output windows.Handle)
	// stashSize records a terminal resize for Size after the io-loop applied it.
	stashSize(cols, rows uint16)
}

// pipelessDriver is the in-process ConDrv server host (= ConsoleIoThread + IoSorter + IoDispatchers), one per PTY session.
type pipelessDriver struct {
	comm        deviceComm     // = &conDrvComm{server}; the ConDrv IOCTL transport
	host        host           // = the owning Session (shell exit + setClient + stashSize)
	state       *consoleState  // query/mode state (CONSOLE_INFORMATION subset + CREATE_OBJECT ids)
	input       *inputQueue    // InputBuffer + vt parser + InputAvailableEvent; Run feeds it from transport.input
	out         *outputSink    // terminal-bound output + grid mirror
	hostModel   console.Model  // singleton console model (nil only in unit tests)
	reader      console.Reader // projection over the model
	parkedDirty bool           // a hidden page changed since the last alt exit

	controller        console.Controller // structural seam over the host model
	verbose           bool               // Options.Verbose → wcp.* slog traces
	seenFunc          map[uint32]bool    // logs each FXN once (wcp.func.first); io-loop goroutine only
	lastFunction      uint32             // the previously-dispatched Function code — wcp.fx logs only on change
	lastProcListTotal uint32             // previous GetConsoleProcessList total — wcp.proclist logs only on change
	server            windows.Handle     // \Device\ConDrv\Server (the reader reads it)
	inputEvent        windows.Handle     // InputAvailableEvent — set by q.push and registered with ConDrv
	// everConnected gates the ERROR_PIPE_NOT_CONNECTED exit: 233 before any CONNECT is a startup blip, after it the teardown signal (srvinit.cpp:983).
	everConnected bool
	transport     *chanTransport // input/signal channels the io-loop selects on

	// ctrlCAlert is set when processed-input Ctrl+C was delivered; Run alerts a parked cooked read.
	ctrlCAlert atomic.Bool

	// writeLead carries a WriteConsoleInputA DBCS lead record between calls.
	writeLead inputLead

	// hasLastWin32VKey/lastWin32VKey track repeated Win32 key records for DECARM filtering.
	hasLastWin32VKey bool
	lastWin32VKey    uint16

	// ctrl serializes console-control delivery off the io-loop (close events wait on acks).
	ctrl *ctrlQueue

	// pseudoHWND is the process-wide hidden pseudo-console window returned by L3 GetConsoleWindow; non-NULL is required (getset.cpp:1266-1274).
	pseudoHWND uintptr
}

// driverConfig bundles the dependencies newPipelessDriver wires together.
type driverConfig struct {
	server     windows.Handle
	host       host
	state      *consoleState
	transport  *chanTransport
	input      *inputQueue
	output     *outputSink
	model      console.Model
	inputEvent windows.Handle
	verbose    bool
}

// newPipelessDriver builds the driver around an open server and registers the InputAvailableEvent (srvinit.cpp:335-339); registration is best-effort.
func newPipelessDriver(cfg driverConfig) *pipelessDriver {
	d := &pipelessDriver{
		comm:       newConDrvComm(cfg.server),
		host:       cfg.host,
		state:      cfg.state,
		transport:  cfg.transport,
		input:      cfg.input,
		out:        cfg.output,
		verbose:    cfg.verbose,
		seenFunc:   map[uint32]bool{},
		server:     cfg.server,
		inputEvent: cfg.inputEvent,
	}
	// The console title follows the shell's OSC 0/2 stream; the model's delegate serves display.
	cfg.output.onTitle = func(title string) {
		cfg.state.title = utf16.Encode([]rune(title))
		if len(cfg.state.originalTitle) == 0 && len(cfg.state.title) > 0 {
			cfg.state.originalTitle = append([]uint16(nil), cfg.state.title...)
		}
	}
	// A host model is the singleton: the io-loop writes it from the first byte, and the read face projects it.
	if cfg.model != nil {
		d.hostModel = cfg.model
		d.reader = cfg.model.Reader(console.Attr(cfg.state.defaultAttributes))
		d.controller = cfg.model.Controller(console.Attr(cfg.state.defaultAttributes))
		cfg.output.host = d
	}
	// Register the InputAvailableEvent; the inbox driver may reject SET_SERVER, which is not fatal.
	if e := d.comm.setServerInfo(&cdIOServerInformation{InputAvailableEvent: cfg.inputEvent}); e != nil {
		if cfg.verbose {
			slog.Info("wcp.setserver", "call", "DeviceIoControl", "ioctl", fmt.Sprintf("0x%x", ioctlSetServer), "server", fmt.Sprintf("0x%x", d.server), "want", "ok=true errno=0", "ok", false, "errno", errnoNumber(e), "err", e)
		}
	} else if cfg.verbose {
		slog.Info("wcp.setserver", "call", "DeviceIoControl", "ioctl", fmt.Sprintf("0x%x", ioctlSetServer), "server", fmt.Sprintf("0x%x", d.server), "want", "ok=true errno=0", "ok", true)
	}
	return d
}

// ioLoopRetryDelay throttles a persistent readIO error (~5 retries/sec) while the server reaches a usable state.
const ioLoopRetryDelay = 200 * time.Millisecond

// prepareCompletion fills the common fields of msg.complete (= IoSorter write + corehost prepare_completion).
func prepareCompletion(msg *ioMsg, status uint32, information uintptr) {
	msg.complete.Identifier = msg.descriptor.Identifier
	msg.complete.IoStatus.Status = status
	msg.complete.IoStatus.Information = information
	msg.complete.Write.Data = 0
	msg.complete.Write.Size = 0
	msg.complete.Write.Offset = 0
}

// functionName names a ConDrv Function code for traces.
func functionName(f uint32) string {
	switch f {
	case consoleIOConnect:
		return "connect"
	case consoleIODisconnect:
		return "disconnect"
	case consoleIOCreateObject:
		return "createObject"
	case consoleIOCloseObject:
		return "closeObject"
	case consoleIORawWrite:
		return "rawWrite"
	case consoleIORawRead:
		return "rawRead"
	case consoleIOUserDefined:
		return "userDefined"
	case consoleIORawFlush:
		return "rawFlush"
	default:
		return "next"
	}
}

// consoleServerMsgPrefix is the fixed head of CONSOLE_SERVER_MSG (conmsgl1.h); ProcessGroupId sits at offset 28.
type consoleServerMsgPrefix struct {
	IconID           uint32
	HotKey           uint32
	StartupFlags     uint32
	FillAttribute    uint16
	ShowWindow       uint16
	ScreenBufferSize COORD
	WindowSize       COORD
	WindowOrigin     COORD
	ProcessGroupID   uint32
}

// connectProcessGroup returns CONSOLE_SERVER_MSG.ProcessGroupId when the CONNECT body carries it, else pid.
func connectProcessGroup(msg *ioMsg, pid uint32) uint32 {
	if msg.descriptor.InputSize < uint32(unsafe.Sizeof(consoleServerMsgPrefix{})) {
		return pid
	}
	info := (*consoleServerMsgPrefix)(unsafe.Pointer(&msg.body[0]))
	if info.ProcessGroupID == 0 {
		return pid
	}
	return info.ProcessGroupID
}

// handleConnect opens the \Input/\Output client objects, stages CD_CONNECTION_INFORMATION in msg.body, and returns the handles.
func (d *pipelessDriver) handleConnect(msg *ioMsg) (input, output windows.Handle, err error) {
	// \Input/\Output are client handles opened with GENERIC_R|W|SYNCHRONIZE + FILE_SYNCHRONOUS_IO_NONALERT — SYNCHRONIZE is required.
	input, err = condrv.OpenClient(d.server, `\Input`)
	if d.verbose {
		slog.Info("wcp.connect", "step", "open\\Input", "handle", fmt.Sprintf("0x%x", input), "want", "!=0", "errno", errnoNumber(err), "err", err)
	}
	if err != nil {
		return 0, 0, err
	}
	output, err = condrv.OpenClient(d.server, `\Output`)
	if d.verbose {
		slog.Info("wcp.connect", "step", "open\\Output", "handle", fmt.Sprintf("0x%x", output), "want", "!=0", "errno", errnoNumber(err), "err", err)
	}
	if err != nil {
		procCloseHandle0(input)
		return 0, 0, err
	}
	// Record the connecting client by real pid (query face) and granted Process value (routing face ConDrv echoes) = corehost add_process.
	pid := uint32(msg.descriptor.Process)
	group := connectProcessGroup(msg, pid)
	d.state.addProcessEntry(uintptr(input), pid, group)
	d.state.registerInputHandle(uintptr(input), uintptr(input))
	d.state.registerOutputHandle(uintptr(output), uintptr(input))
	if d.verbose {
		slog.Info("wcp.connect", "step", "addProcess", "pid", pid, "group", group, "granted", fmt.Sprintf("0x%x", uintptr(input)), "count", d.state.clientCount())
	}
	// Stage the connection info in msg.body so its address outlives this method; the loop's submit completes it.
	c := (*cdConnectionInformation)(unsafe.Pointer(&msg.body[headerSize]))
	*c = cdConnectionInformation{Process: input, Input: input, Output: output}
	prepareCompletion(msg, statusSuccess, unsafe.Sizeof(cdConnectionInformation{}))
	msg.complete.Write.Data = uintptr(unsafe.Pointer(c))
	msg.complete.Write.Size = uint32(unsafe.Sizeof(cdConnectionInformation{}))
	return input, output, nil
}

// completeRawRead builds an explicit COMPLETE_IO for a serviced RAW_READ; METHOD_NEITHER derefs Write.Data during the synchronous call.
func (d *pipelessDriver) completeRawRead(id luid, data []byte) error {
	comp := cdIOComplete{
		Identifier: id,
		IoStatus:   ioStatusBlock{Status: statusSuccess, Information: uintptr(len(data))},
		Write:      cdIOBufferDescriptor{Size: uint32(len(data))},
	}
	if len(data) > 0 {
		comp.Write.Data = uintptr(unsafe.Pointer(&data[0]))
	}
	return d.comm.completeIO(&comp)
}

// serviceParkedRaw satisfies a parked RAW_READ / raw ReadConsole from queued key entries (structured replies included); focus/mouse produce no raw bytes.
func (d *pipelessDriver) serviceParkedRaw(pending *parkedRead, msg *ioMsg) {
	limit := int(pending.rawLimit)
	if pending.kind == parkReadConsoleRaw {
		limit = int(pending.textCap)
	}
	if limit <= 0 {
		switch pending.kind {
		case parkRawRead:
			_ = d.completeRawRead(pending.id, nil) // best-effort; a failure surfaces as the next readIO error
		case parkReadConsoleRaw:
			d.completeReadConsoleReply(msg, nil)
		}
		pending.reset()
		return
	}

	var buf []byte
	if n := d.input.countKeys(); n > 0 {
		peeked := d.input.peekAll()
		downs := make([]uint16, 0, len(peeked))
		for _, ev := range peeked {
			if ev.Kind == vtinput.EventKey && ev.Down {
				downs = append(downs, ev.Char)
			}
		}
		if out, consumedDowns := rawKeytext(downs, pending.unicode, d.state.inputCodePage, limit); consumedDowns > 0 {
			// Drain every event up to the last consumed down (its up and any focus/mouse before it included).
			drain, seen := 0, 0
			for i, ev := range peeked {
				if ev.Kind == vtinput.EventKey {
					if ev.Down {
						if seen >= consumedDowns {
							break
						}
						seen++
					}
					drain = i + 1
					continue
				}
				drain = i + 1
			}
			d.input.read(drain)
			buf = out
		}
	}

	switch pending.kind {
	case parkRawRead:
		if controlZEOF(buf, d.state.inputMode&enableProcessedInput != 0) {
			buf = nil
		}
		_ = d.completeRawRead(pending.id, buf) // best-effort; a failure surfaces as the next readIO error
	case parkReadConsoleRaw:
		d.completeReadConsoleReply(msg, buf)
	}
	pending.reset()
}

// CREATE_OBJECT / CLOSE_OBJECT carry their body raw in msg.body (no CONSOLE_MSG_HEADER) (IoDispatchers.cpp:36 / :116).

// handleCreateObject opens the requested \Input/\Output client handle and releases the handle to ConDrv via Information (= ConsoleCreateObject).
func (d *pipelessDriver) handleCreateObject(msg *ioMsg) {
	if msg.descriptor.InputSize < uint32(unsafe.Sizeof(cdCreateObjectInformation{})) {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	req := (*cdCreateObjectInformation)(unsafe.Pointer(&msg.body[0]))
	kind := req.ObjectType
	if kind == cdObjectTypeGeneric {
		switch req.DesiredAccess & (windows.GENERIC_READ | windows.GENERIC_WRITE) {
		case windows.GENERIC_READ:
			kind = cdObjectTypeCurrentInput
		case windows.GENERIC_WRITE:
			kind = cdObjectTypeCurrentOutput
		default:
			prepareCompletion(msg, statusInvalidParameter, 0)
			return
		}
	}
	var name string
	switch kind {
	case cdObjectTypeCurrentInput:
		name = `\Input`
	case cdObjectTypeCurrentOutput, cdObjectTypeNewOutput:
		name = `\Output`
	default:
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	h, err := condrv.OpenClient(d.server, name)
	if err != nil {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	// Release to ConDrv: do NOT close; register the value for kind/ownership routing.
	owner := msg.descriptor.Process
	switch kind {
	case cdObjectTypeCurrentInput:
		d.state.inputID = uintptr(h)
		d.state.registerInputHandle(uintptr(h), owner)
	case cdObjectTypeCurrentOutput:
		d.state.outputID = uintptr(h)
		d.state.registerOutputHandle(uintptr(h), owner)
	case cdObjectTypeNewOutput:
		page, ok := console.PageMain, false
		if d.controller != nil {
			page, ok = d.controller.CreatePage()
		}
		if !ok {
			prepareCompletion(msg, statusInvalidParameter, 0)
			return
		}
		d.state.addBuffer(uintptr(h), page, d.state.windowSize)
		d.state.registerOutputHandle(uintptr(h), owner)
		d.initPage(page)
		if d.controller != nil {
			d.controller.SetBufferSize(page, int(d.state.windowSize.X), int(d.state.windowSize.Y))
		}
	}
	prepareCompletion(msg, statusSuccess, uintptr(h))
}

// initPage seeds a console screen buffer: blank page, the active buffer's attributes, zero cursor.
func (d *pipelessDriver) initPage(page console.Page) {
	if d.hostModel == nil {
		return
	}
	seq := []byte{0x1b, 'c'}
	seq = append(seq, console.SGR(console.Attr(d.state.currentAttr), console.Attr(d.state.defaultAttributes))...)
	d.hostModel.ApplyVTTo(page, seq)
}

// handleCloseObject removes one client handle; unknown ids still complete successfully (= ConsoleCloseObject).
func (d *pipelessDriver) handleCloseObject(msg *ioMsg) {
	d.closeObjectHandle(msg.descriptor.Object)
	prepareCompletion(msg, statusSuccess, 0)
}

// closeObjectHandle drops a handle registry entry and frees an API screen buffer if it owns one.
func (d *pipelessDriver) closeObjectHandle(id uintptr) {
	if id == 0 {
		return
	}
	if b, ok := d.state.buffers[id]; ok {
		// conhost returns to the original screen buffer before the active buffer can be freed.
		if d.pageActive(b.page) {
			d.switchActivePage(console.PageMain, d.state.outputID)
		}
		if d.controller != nil {
			d.controller.ClosePage(b.page)
		}
		d.state.removeBuffer(id)
	}
	d.state.removeHandle(id)
}

// closeProcessHandles removes every handle owned by a disconnecting Process token/pid.
func (d *pipelessDriver) closeProcessHandles(owner uintptr) {
	if owner == 0 {
		return
	}
	for _, id := range d.state.handlesOwnedBy(owner) {
		d.closeObjectHandle(id)
	}
}

// writeHidden applies console output or a synthesized sequence to a page the terminal is not showing.
func (d *pipelessDriver) writeHidden(page console.Page, b []byte) {
	if d.hostModel == nil || len(b) == 0 || d.pageActive(page) {
		return
	}
	d.hostModel.ApplyVTTo(page, b)
	d.parkedDirty = true
}

// writePageChunk routes one console chunk to the visible terminal or a hidden page.
func (d *pipelessDriver) writePageChunk(page console.Page, chunk []byte, hidden bool) error {
	if hidden {
		d.writeHidden(page, chunk)
		return nil
	}
	return d.out.writeOut(chunk)
}

// handleRawWrite forwards console output to the terminal via out.writeOut and fetches any body overflow via IOCTL_READ_INPUT.
func (d *pipelessDriver) handleRawWrite(msg *ioMsg, overflow *[]byte) error {
	inputSize := msg.descriptor.InputSize
	bodyLen := min(inputSize, uint32(ioMsgBodySize))
	page := d.pageForHandle(msg.descriptor.Object)
	hidden := !d.pageActive(page)
	var prev byte // last byte of the first chunk, carried into the overflow (one WriteConsole = one CRLF scope).
	if bodyLen > 0 {
		chunk := d.consoleTextVT(msg.descriptor.Object, msg.body[:bodyLen], 0)
		if err := d.writePageChunk(page, chunk, hidden); err != nil {
			return err
		}
		if len(chunk) > 0 {
			prev = chunk[len(chunk)-1]
		}
	}
	if inputSize > ioMsgBodySize {
		rest := inputSize - ioMsgBodySize
		if uint32(cap(*overflow)) < rest {
			*overflow = make([]byte, rest)
		}
		buf := (*overflow)[:rest]
		op := cdIOOperation{
			Identifier: msg.descriptor.Identifier,
			Buffer: cdIOBufferDescriptor{
				Data:   uintptr(unsafe.Pointer(&buf[0])),
				Size:   rest,
				Offset: ioMsgBodySize,
			},
		}
		if err := d.comm.readInput(&op); err != nil {
			return err
		}
		chunk := d.consoleTextVT(msg.descriptor.Object, buf, prev)
		if err := d.writePageChunk(page, chunk, hidden); err != nil {
			return err
		}
	}
	prepareCompletion(msg, statusSuccess, uintptr(inputSize))
	return nil
}

// Run is the ConDrv I/O loop: ioReader owns the blocking READ_IO while this loop selects over message outcomes, input, signals, and teardown.
func (d *pipelessDriver) Run() error {
	reader := newIOReader(d.comm)
	defer reader.close()

	current, spare := new(ioMsg), new(ioMsg)
	var (
		overflowBuf []byte
		pending     parkedRead
		pendingComp *cdIOComplete // reply to piggy-back with the next read
		inFlight    *cdIOComplete // reply handed to the outstanding read
		requested   bool          // a read is outstanding on the reader
		retryCh     <-chan time.Time
	)
	inputCh, signalCh := d.transport.input, d.transport.signals
	submit := func() { pendingComp = &current.complete }

	for {
		d.out.flush()
		// Ctrl-C delivered to a parked cooked read ends it with STATUS_ALERTED; drop the typeahead so it cannot leak into the next line.
		if d.ctrlCAlert.Swap(false) && pending.parked() && pending.kind == parkReadConsoleCooked {
			d.input.flush()
			d.state.ResetHistoryBrowse()
			d.completeReadConsoleAlerted(current)
			pending.reset()
		}
		if pending.parked() && d.parkedReady(&pending) {
			d.serviceParked(&pending, current)
		}
		if !requested && !pending.parked() && retryCh == nil {
			prev := pendingComp
			pendingComp = nil
			inFlight = prev
			requested = reader.issue(prev, spare)
		}

		var procCh <-chan struct{}
		if pending.parked() {
			procCh = d.host.shellDoneCh()
		}
		select {
		case result := <-reader.out:
			requested = false
			prev := inFlight
			inFlight = nil
			if d.verbose && result.result != readGotMessage {
				slog.Info("wcp.rio", "call", "DeviceIoControl", "ioctl", fmt.Sprintf("0x%x", ioctlReadIO), "server", fmt.Sprintf("0x%x", d.server), "want", "r=0 errno=0", "r", int(result.result), "fn", functionName(result.buf.descriptor.Function), "errno", errnoNumber(result.err), "err", result.err)
			}
			switch result.result {
			case readDisconnected:
				if !d.everConnected {
					// Before the first CONNECT this is a startup blip (srvinit.cpp:983).
					retryCh = time.After(ioLoopRetryDelay)
					continue
				}
				d.shutdown(&pending, current)
				return nil
			case readRetry:
				// A rejected read consumed no reply; deliver it explicitly, then retry with nil.
				if prev != nil {
					_ = d.comm.completeIO(prev) // best-effort; a failure surfaces as the next readIO error
				}
				if d.verbose {
					slog.Info("wcp.retry", "errno", errnoNumber(result.err), "err", result.err, "count", d.state.clientCount())
				}
				retryCh = time.After(ioLoopRetryDelay)
				continue
			}
			// The message landed in the issued buffer; the old one is free.
			current, spare = result.buf, current
			exit, err := d.dispatch(current, &pending, &overflowBuf, submit)
			if err != nil {
				return err
			}
			if exit {
				return nil
			}
		case ev := <-signalCh:
			d.handleSignal(ev)
		case b, ok := <-inputCh:
			if !ok {
				inputCh = nil
				d.pushInputEvents(d.input.parser.FlushEvents())
				continue
			}
			d.handleInputChunk(b)
		case <-procCh:
			d.shutdown(&pending, current)
			return nil
		case <-retryCh:
			retryCh = nil
			select {
			case <-d.host.shellDoneCh():
			case <-d.transport.stop:
			default:
				continue
			}
			d.shutdown(&pending, current)
			return nil
		case <-d.transport.stop:
			d.shutdown(&pending, current)
			return nil
		}
	}
}

// handleInputChunk traces and feeds one input chunk into the parser.
func (d *pipelessDriver) handleInputChunk(b []byte) {
	if len(b) == 0 {
		return
	}
	if traceInputBytes {
		data := b
		if len(data) > 256 {
			data = data[:256]
		}
		slog.Info("wcp.in", "n", len(b), "data", strconv.Quote(string(data)))
	}
	events := d.input.parser.FeedEvents(b)
	if traceInputBytes {
		text := make([]rune, 0, len(events))
		for _, ev := range events {
			if ev.Kind == vtinput.EventKey && ev.KeyEvent.Down && ev.KeyEvent.Char != 0 {
				text = append(text, rune(ev.KeyEvent.Char))
			}
		}
		slog.Info("wcp.in.events", "n", len(events), "text", strconv.Quote(string(text)))
	}
	d.pushInputEvents(events)
}

// shutdown flushes the sink and completes the parked read on loop teardown.
func (d *pipelessDriver) shutdown(pending *parkedRead, current *ioMsg) {
	d.out.flush()
	d.finishPendingEOF(pending, current)
}

// parkedReady reports whether the parked read can be serviced now.
func (d *pipelessDriver) parkedReady(pending *parkedRead) bool {
	switch pending.kind {
	case parkRawRead, parkReadConsoleRaw, parkReadConsoleCooked:
		return d.input.countKeys() > 0
	case parkGetConsoleInput:
		return d.input.count() > 0
	}
	return false
}

// serviceParked services one ready parked read; each service function submits its reply explicitly.
func (d *pipelessDriver) serviceParked(pending *parkedRead, msg *ioMsg) {
	switch pending.kind {
	case parkRawRead, parkReadConsoleRaw:
		d.serviceParkedRaw(pending, msg)
	case parkGetConsoleInput:
		d.serviceParkedGetConsoleInput(pending, msg)
	case parkReadConsoleCooked:
		d.serviceParkedCooked(pending, msg)
	}
}

// dispatch routes one ConDrv message; exit reports the session is over and submit queues the reply for the next read's piggy-back.
func (d *pipelessDriver) dispatch(msg *ioMsg, pending *parkedRead, overflow *[]byte, submit func()) (exit bool, err error) {
	if d.verbose && !d.seenFunc[msg.descriptor.Function] {
		d.seenFunc[msg.descriptor.Function] = true
		slog.Info("wcp.func.first", "fn", functionName(msg.descriptor.Function))
	}
	if d.verbose && msg.descriptor.Function != 0 {
		// Log a per-FXN line only when the Function changes.
		if d.lastFunction != msg.descriptor.Function {
			slog.Info("wcp.fx", "fn", functionName(msg.descriptor.Function), "inSize", msg.descriptor.InputSize, "outSize", msg.descriptor.OutputSize, "process", msg.descriptor.Process)
		}
		d.lastFunction = msg.descriptor.Function
	}

	switch msg.descriptor.Function {
	case 0:
		return false, nil // empty descriptor — idle
	case consoleIOConnect:
		in, out, e := d.handleConnect(msg)
		if e != nil {
			if d.verbose {
				slog.Info("wcp.connect", "step", "handleConnect", "want", "ok", "errno", errnoNumber(e), "err", e)
			}
			return false, e
		}
		d.everConnected = true
		d.host.setClient(in, out)
		submit()
		if d.verbose {
			slog.Info("wcp.connect", "step", "done", "input", fmt.Sprintf("0x%x", in), "output", fmt.Sprintf("0x%x", out))
		}
	case consoleIOCreateObject:
		d.handleCreateObject(msg)
		submit()
	case consoleIOCloseObject:
		d.handleCloseObject(msg)
		submit()
	case consoleIORawWrite:
		if e := d.handleRawWrite(msg, overflow); e != nil {
			return false, e
		}
		if d.verbose {
			// Capture the bytes bash writes via WriteFile (the cygwin/MSYS raw-write path).
			n := uint32(msg.descriptor.InputSize)
			preview := min(n, 32)
			slog.Info("wcp.rawwrite", "n", n, "preview", fmt.Sprintf("%q", string(msg.body[:preview])))
		}
		submit()
	case consoleIORawRead:
		// The shell wants raw input; park it until keys arrive.
		pending.id = msg.descriptor.Identifier
		pending.rawLimit = msg.descriptor.InputSize
		pending.kind = parkRawRead
	case consoleIORawFlush:
		// IoSorter RAW_FLUSH → ServerFlushConsoleInputBuffer (inputBuffer.cpp:333-336).
		d.input.flush()
		prepareCompletion(msg, statusSuccess, 0)
		submit()
	case consoleIOUserDefined:
		// L1/L2 console API dispatch; ReadConsole parks into pending instead of completing.
		if e := d.handleUserDefined(pending, msg); e != nil {
			return false, e
		}
		if !pending.parked() {
			submit()
		}
	case consoleIODisconnect:
		// A client detached: remove it and keep the loop running; descriptor.Process is the granted value from CONNECT, not the pid.
		granted := uintptr(msg.descriptor.Process)
		pid, _ := d.state.removeProcessByGranted(granted)
		d.closeProcessHandles(granted)
		if pid != 0 {
			d.closeProcessHandles(uintptr(pid))
		}
		if d.verbose {
			slog.Info("wcp.disconnect", "granted", fmt.Sprintf("0x%x", granted), "count", d.state.clientCount())
		}
		prepareCompletion(msg, statusSuccess, 0)
		submit()
		if d.state.clientCount() == 0 {
			d.out.flush()
			d.finishPendingEOF(pending, msg)
			return true, nil
		}
	default:
		prepareCompletion(msg, statusNotImplemented, 0)
		submit()
	}
	return false, nil
}

// pageRect returns the viewport as a console rect in buffer coordinates.
func (d *pipelessDriver) pageRect() console.Rect { return d.pageRectFor(d.activePage()) }

// pageRectFor returns a page's window as a console rect in buffer coordinates.
func (d *pipelessDriver) pageRectFor(page console.Page) console.Rect {
	origin := d.state.viewportOrigin
	if d.reader != nil {
		info := d.reader.BufferInfoFor(page)
		origin = COORD{X: info.WindowOrigin.X, Y: info.WindowOrigin.Y}
	}
	return console.Rect{Left: int16(origin.X), Top: int16(origin.Y), Right: int16(origin.X + d.state.windowSize.X - 1), Bottom: int16(origin.Y + d.state.windowSize.Y - 1)}
}

// renderPage serializes a page rect from the model for the wire.
func (d *pipelessDriver) renderPage(page console.Page, rect console.Rect) []byte {
	if d.hostModel == nil || rect.Left > rect.Right || rect.Top > rect.Bottom {
		return nil
	}
	return d.hostModel.RenderVT(page, rect, console.Attr(d.state.defaultAttributes))
}

var _ sinkHost = (*pipelessDriver)(nil)

// applyVT feeds sink bytes into the shared model.
func (d *pipelessDriver) applyVT(b []byte) { d.hostModel.ApplyVT(b) }

// atGround reports whether the stream parser is between sequences.
func (d *pipelessDriver) atGround() bool { return d.hostModel.ParserAtGround() }

// altActive reports whether the model shows its alternate page.
func (d *pipelessDriver) altActive() bool { return d.reader != nil && d.reader.AltActive() }

// altExit returns whether a hidden page changed and clears the mark.
func (d *pipelessDriver) altExit() bool {
	dirty := d.parkedDirty
	d.parkedDirty = false
	return dirty
}

// renderActive serializes the visible page for the sink's deferred repaint.
func (d *pipelessDriver) renderActive() []byte { return d.renderPage(d.activePage(), d.pageRect()) }

// readCells returns the model projection for the addressed buffer.
func (d *pipelessDriver) readCells(handle uintptr, final smallRect) []console.Cell {
	if d.reader == nil {
		return nil
	}
	return d.reader.ReadCellsFrom(d.pageForHandle(handle), console.Rect{Left: final.Left, Top: final.Top, Right: final.Right, Bottom: final.Bottom})
}

// readBufferInfo returns the model buffer info for the addressed buffer; the caller checks d.reader.
func (d *pipelessDriver) readBufferInfo(handle uintptr) console.Info {
	return d.reader.BufferInfoFor(d.pageForHandle(handle))
}

// applyResize resizes the model to c on the io-loop; handleSignal already updated the state sizes.
func (d *pipelessDriver) applyResize(c *COORD) {
	if d.controller != nil {
		d.controller.ResizeWindow(int(c.X), int(c.Y))
	}
	if d.reader == nil {
		return
	}
	info := d.reader.BufferInfo()
	origin := COORD{X: info.WindowOrigin.X, Y: info.WindowOrigin.Y}
	d.state.viewportOrigin = origin
	d.state.cursorPos = COORD{X: info.Cursor.X, Y: info.Cursor.Y}
	if d.reader.AltActive() {
		// Alt belongs to the running app; keep the caret on its cursor and let the app repaint.
		d.out.emitVT(console.CUP(int(info.Cursor.X), int(info.Cursor.Y-origin.Y)))
		return
	}
	// The consumer reflows independently; repaint the visible page from the model so content and caret agree.
	page := d.activePage()
	d.out.requestRender(func() []byte { return d.renderPage(page, d.pageRect()) })
}

// applyClear performs a pending PTY_SIGNAL_CLEAR on the driver goroutine; the state cursor follows conhost's end position.
func (d *pipelessDriver) applyClear(r *clearRequest) {
	current := d.state.cursorPos
	seq := clearVT(r.keepCursor, current.X)
	d.out.emitVT(seq)
	d.state.cursorPos = COORD{X: curXAfter(r.keepCursor, current.X), Y: 0}
}
