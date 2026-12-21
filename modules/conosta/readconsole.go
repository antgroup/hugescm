//go:build windows

package conosta

import (
	"log/slog"
	"unsafe"

	"github.com/antgroup/hugescm/modules/conosta/cookevent"
	"github.com/antgroup/hugescm/modules/conosta/vtedit"
	"github.com/antgroup/hugescm/modules/conosta/vtinput"
)

// parkKind classifies a ConDrv read parked in the driver until input arrives; ConDrv serializes one server read per session.
type parkKind uint8

const (
	parkNone              parkKind = iota
	parkRawRead                    // Function 6: plain bytes, no msg prefix (completeRawRead)
	parkReadConsoleRaw             // Function 7 #5, ENABLE_LINE_INPUT off: [READCONSOLE_MSG][bytes]
	parkReadConsoleCooked          // Function 7 #5, ENABLE_LINE_INPUT on:  [READCONSOLE_MSG][edited line + CRLF]
	parkGetConsoleInput            // L1 #4 ReadConsoleInput (event-buffer read), parked when queue empty + wait
)

// parkedRead tracks a parked ConDrv read; the io-loop goroutine owns it, and its ioMsg stays live for the whole park.
type parkedRead struct {
	kind       parkKind
	id         luid           // the parked read's Identifier
	unicode    bool           // reply encoding: UTF-16 vs ANSI
	echo       bool           // ENABLE_ECHO_INPUT on → mirror typed chars to vtOut
	textCap    uint32         // ReadConsole: max text bytes the client reply may hold
	rawLimit   uint32         // RAW_READ: max bytes the driver asked for
	editor     *vtedit.Editor // parkReadConsoleCooked: the cooked line editor
	peek       bool           // parkGetConsoleInput: CONSOLE_READ_NOREMOVE
	maxRecords uint32         // parkGetConsoleInput: max INPUT_RECORDs the reply may carry
}

func (p *parkedRead) parked() bool { return p.kind != parkNone }

// reset clears a completed read after its request is submitted.
func (p *parkedRead) reset() { *p = parkedRead{} }

func kindName(k parkKind) string {
	switch k {
	case parkNone:
		return "none"
	case parkRawRead:
		return "rawRead"
	case parkReadConsoleRaw:
		return "consoleRaw"
	case parkReadConsoleCooked:
		return "consoleCooked"
	case parkGetConsoleInput:
		return "getConsoleInput"
	default:
		return "other"
	}
}

// fillGetConsoleInput stages a GetConsoleInput reply [NumRecords][records×20] at body[headerSize]; Write.Size=sizeof(msg)+len.
func fillGetConsoleInput(msg *ioMsg, records []byte, returned uint32) {
	const msgSize = int(unsafe.Sizeof(consoleGetConsoleInputMsg{}))
	req := (*consoleGetConsoleInputMsg)(unsafe.Pointer(&msg.body[headerSize]))
	req.NumRecords = returned
	req.Flags = 0 // IN on the request, unused on the reply.
	if len(records) > 0 {
		copy(msg.body[headerSize+msgSize:], records)
	}
	sz := msgSize + len(records)
	prepareCompletion(msg, statusSuccess, uintptr(sz))
	msg.complete.Write.Data = uintptr(unsafe.Pointer(&msg.body[headerSize]))
	msg.complete.Write.Size = uint32(sz)
}

// maxGetConsoleInputRecords caps the reply at (OutputSize-msg)/20, clamped to the in-body capacity.
func maxGetConsoleInputRecords(msg *ioMsg) uint32 {
	const descriptorSize = uint32(unsafe.Sizeof(consoleGetConsoleInputMsg{})) // 8
	localCap := (uint32(ioMsgBodySize) - uint32(headerSize) - descriptorSize) / 20
	if msg.descriptor.OutputSize <= descriptorSize {
		return 0
	}
	clientCap := (msg.descriptor.OutputSize - descriptorSize) / 20
	if clientCap < localCap {
		return clientCap
	}
	return localCap
}

// parkGetConsoleInput services ReadConsoleInput/PeekConsoleInput: reply ready records, reply 0 on nowait-empty, or park.
func (d *pipelessDriver) parkGetConsoleInput(pending *parkedRead, msg *ioMsg) {
	req, ok := bodyPtr[consoleGetConsoleInputMsg](msg, unsafe.Sizeof(consoleGetConsoleInputMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	recordCap := maxGetConsoleInputRecords(msg)
	if recordCap == 0 {
		// Client buffer holds fewer than one record — a degenerate reply.
		req.NumRecords = 0
		fillGetConsoleInput(msg, nil, 0)
		return
	}
	ready := min(uint32(d.input.count()), recordCap)
	if ready > 0 {
		peek := req.Flags&consoleReadNoRemove != 0
		var records []byte
		if peek {
			records = d.input.peekRecords(int(ready))
		} else {
			records = d.input.readRecords(int(ready)) // readRecords resets the event if drained
		}
		fillGetConsoleInput(msg, records, ready)
		return // not parked — loop submit()s
	}
	if req.Flags&consoleReadNoWait != 0 {
		// NOWAIT (PeekConsoleInput-style): return 0 immediately, do not block.
		req.NumRecords = 0
		fillGetConsoleInput(msg, nil, 0)
		return
	}
	// Park for the idle path, which drains vtIn then services this request.
	pending.kind = parkGetConsoleInput
	pending.id = msg.descriptor.Identifier
	pending.peek = req.Flags&consoleReadNoRemove != 0
	pending.unicode = req.Unicode != 0
	pending.maxRecords = recordCap
	if d.verbose {
		slog.Info("wcp.park", "kind", kindName(pending.kind), "cap", pending.maxRecords, "unicode", pending.unicode, "peek", pending.peek)
	}
	// Caller MUST NOT submit while parked.
}

// serviceParkedCooked applies queued key events through cookevent/vtedit, echoes per ENABLE_ECHO_INPUT, and consumes only up to the line-finishing key.
func (d *pipelessDriver) serviceParkedCooked(pending *parkedRead, msg *ioMsg) {
	if d.input.countKeys() == 0 {
		return // nothing to apply; the loop throttles until vtIn delivers more
	}
	peeked := d.input.peekAll() // non-destructive
	consumed := 0
	var leftover *vtinput.Event
	for i, ev := range peeked {
		consumed = i + 1
		if ev.Kind != vtinput.EventKey {
			continue // focus/mouse are consumed but do not feed the line editor
		}
		// A repeat count > 1 applies the key repeatedly; a line-finishing repeat leaves the remainder for the next read.
		repeats := max(int(ev.Repeat), 1)
		used := 0
		for used < repeats {
			for _, parsed := range cookevent.Events(ev.KeyEvent) {
				pending.editor.Apply(parsed)
			}
			used++
			if pending.editor.Finished() {
				break
			}
		}
		if pending.editor.Finished() {
			if used < repeats {
				rem := ev
				rem.Repeat = uint16(repeats - used)
				leftover = &rem
			}
			break
		}
	}
	if consumed > 0 {
		d.input.read(consumed) // discard the applied prefix; the remainder stays at head
	}
	if leftover != nil {
		d.input.prepend([]vtinput.Event{*leftover})
	}
	if d.verbose {
		slog.Info("wcp.feed", "n", consumed, "finished", pending.editor.Finished(), "done", pending.editor.Done(), "overtype", pending.editor.Overtype())
	}
	echo := pending.editor.Echo()      // always drain; echo-off reads must not accumulate redraw bytes
	if pending.echo && len(echo) > 0 { // ENABLE_ECHO_INPUT on → mirror each edit to the terminal and the model
		d.out.emitVT(echo)
	}
	if pending.editor.Interrupted() { // Ctrl-C under ENABLE_PROCESSED_INPUT (STATUS_ALERTED)
		d.completeReadConsoleAlerted(msg)
		pending.reset()
		return
	}
	if !pending.editor.Finished() {
		return // more input needed; pending stays parked
	}
	var text []byte
	if pending.editor.Done() {
		// Alias expansion and command history happen at line finalization, like conhost's cooked read.
		line := d.state.expandAlias(string(pending.editor.Line()))
		d.state.addCommand(line)
		text = encodeReadConsoleLine([]byte(line), pending.unicode, d.state.inputCodePage, pending.textCap)
	}
	d.completeReadConsoleReply(msg, text)
	pending.reset()
}

// completeReadConsoleAlerted ends a parked cooked read with STATUS_ALERTED after Ctrl-C, matching conhost.
func (d *pipelessDriver) completeReadConsoleAlerted(msg *ioMsg) {
	req := (*consoleReadConsoleMsg)(unsafe.Pointer(&msg.body[headerSize]))
	req.ControlKeyState = 0
	req.NumBytes = 0
	prepareCompletion(msg, statusAlerted, 0)
	_ = d.comm.completeIO(&msg.complete) // best-effort; a failure surfaces as the next readIO error
}

// serviceParkedGetConsoleInput drains ready INPUT_RECORDs into the parked reply; NOREMOVE peeks.
func (d *pipelessDriver) serviceParkedGetConsoleInput(pending *parkedRead, msg *ioMsg) {
	ready := uint32(d.input.count())
	if ready == 0 {
		return
	}
	if ready > pending.maxRecords {
		ready = pending.maxRecords
	}
	var records []byte
	if pending.peek {
		records = d.input.peekRecords(int(ready))
	} else {
		records = d.input.readRecords(int(ready)) // resets the event if drained
	}
	fillGetConsoleInput(msg, records, ready)
	_ = d.comm.completeIO(&msg.complete) // best-effort; a failure surfaces as the next readIO error
	pending.reset()
}

// parkReadConsole stages a ReadConsole as pending (cooked via vtedit + echo, or raw); a too-small body falls back to BufferTooSmall and stays unparked.
func (d *pipelessDriver) parkReadConsole(pending *parkedRead, msg *ioMsg) {
	req, ok := bodyPtr[consoleReadConsoleMsg](msg, unsafe.Sizeof(consoleReadConsoleMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	pending.id = msg.descriptor.Identifier
	pending.unicode = req.Unicode != 0
	pending.echo = d.state.inputMode&enableEchoInput != 0
	pending.textCap = consoleReadDataCapacity(msg.descriptor.OutputSize)
	if d.state.inputMode&enableLineInput != 0 {
		pending.kind = parkReadConsoleCooked
		x, y, w := 0, 0, 0
		if d.reader != nil {
			info := d.reader.BufferInfo()
			x, y, w = int(info.Cursor.X), int(info.Cursor.Y), int(info.Size.X)
		}
		d.state.ResetHistoryBrowse()
		pending.editor = vtedit.NewAt(x, y, w)
		pending.editor.SetHistory(d.state)
		pending.editor.SetOptions(vtedit.Options{
			ProcessedInput:  d.state.inputMode&enableProcessedInput != 0,
			ProcessControlZ: req.ProcessControlZ != 0,
			WakeupMask:      req.CtrlWakeupMask,
		})
	} else {
		pending.kind = parkReadConsoleRaw
	}
	if d.verbose {
		slog.Info("wcp.park", "kind", kindName(pending.kind), "cap", pending.textCap, "unicode", pending.unicode, "echo", pending.echo)
	}
}

// finishPendingEOF completes a parked read with an empty payload (shell died mid-read or vtIn broke).
func (d *pipelessDriver) finishPendingEOF(pending *parkedRead, msg *ioMsg) {
	switch pending.kind {
	case parkRawRead:
		_ = d.completeRawRead(pending.id, nil) // best-effort; a failure surfaces as the next readIO error
	case parkReadConsoleRaw, parkReadConsoleCooked:
		d.completeReadConsoleReply(msg, nil)
	case parkGetConsoleInput:
		fillGetConsoleInput(msg, nil, 0)
		_ = d.comm.completeIO(&msg.complete) // best-effort; a failure surfaces as the next readIO error
	}
	pending.reset()
}

// completeReadConsoleReply stages a ReadConsole reply and submits IOCTL_COMPLETE_IO; METHOD_NEITHER, so Write.Data points into ioMsg.body for the synchronous completeIO.
func (d *pipelessDriver) completeReadConsoleReply(msg *ioMsg, text []byte) {
	if d.verbose {
		slog.Info("wcp.reply", "nbytes", len(text))
	}
	const msgSize = int(unsafe.Sizeof(consoleReadConsoleMsg{}))
	req := (*consoleReadConsoleMsg)(unsafe.Pointer(&msg.body[headerSize]))
	req.ControlKeyState = 0
	req.NumBytes = uint32(len(text))
	if len(text) > 0 {
		copy(msg.body[headerSize+msgSize:], text)
	}
	sz := msgSize + len(text)
	prepareCompletion(msg, statusSuccess, uintptr(sz))
	msg.complete.Write.Data = uintptr(unsafe.Pointer(&msg.body[headerSize]))
	msg.complete.Write.Size = uint32(sz)
	_ = d.comm.completeIO(&msg.complete) // best-effort; a failure surfaces as the next readIO error
}
