//go:build windows

package conosta

import (
	"fmt"
	"log/slog"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"github.com/antgroup/hugescm/modules/conosta/vtinput"
	"github.com/antgroup/hugescm/modules/displaywidth"
	"github.com/antgroup/hugescm/modules/vt/console"
)

// Console-API dispatch: handleUserDefined parses CONSOLE_MSG_HEADER and routes to per-API handlers (= ApiSorter + ApiDispatchers).

// bodyPtr returns a typed pointer to the per-API body at body[headerSize], or ok=false when InputSize is too small.
func bodyPtr[T any](msg *ioMsg, size uintptr) (*T, bool) {
	need := uint32(headerSize) + uint32(size)
	if msg.descriptor.InputSize < need {
		return nil, false
	}
	return (*T)(unsafe.Pointer(&msg.body[headerSize])), true
}

// completeEmpty completes an API with no reply body: Write.Data=&body[8], Write.Size=0.
func completeEmpty(msg *ioMsg) {
	prepareCompletion(msg, statusSuccess, 0)
	msg.complete.Write.Data = uintptr(unsafe.Pointer(&msg.body[headerSize]))
	msg.complete.Write.Size = 0
}

// completeSized completes an API returning sz body bytes (= corehost ucomplete_sz).
func completeSized(msg *ioMsg, sz uintptr) {
	prepareCompletion(msg, statusSuccess, sz)
	msg.complete.Write.Data = uintptr(unsafe.Pointer(&msg.body[headerSize]))
	msg.complete.Write.Size = uint32(sz)
}

// completeFillOutput returns the fixed FillConsoleOutput descriptor with the filled count as Information.
func completeFillOutput(msg *ioMsg, filled int) {
	sz := uintptr(unsafe.Sizeof(consoleFillOutputMsg{}))
	prepareCompletion(msg, statusSuccess, uintptr(filled))
	msg.complete.Write.Data = uintptr(unsafe.Pointer(&msg.body[headerSize]))
	msg.complete.Write.Size = uint32(sz)
}

// requireInputHandle validates a nonzero input object against the open handle registry.
func (d *pipelessDriver) requireInputHandle(msg *ioMsg) bool {
	if msg.descriptor.Object != 0 && !d.state.isInputHandle(msg.descriptor.Object) {
		prepareCompletion(msg, statusInvalidHandle, 0)
		return false
	}
	return true
}

// requireOutputHandle validates a nonzero output object against the open handle registry.
func (d *pipelessDriver) requireOutputHandle(msg *ioMsg) bool {
	if msg.descriptor.Object != 0 && !d.state.isOutputHandle(msg.descriptor.Object) {
		prepareCompletion(msg, statusInvalidHandle, 0)
		return false
	}
	return true
}

// pageForHandle maps a console handle to its model page; zero and unknown handles address main.
func (d *pipelessDriver) pageForHandle(handle uintptr) console.Page {
	if d.state == nil {
		return console.PageMain
	}
	return d.state.pageFor(handle)
}

// activePage is the page the shell stream is currently painting.
func (d *pipelessDriver) activePage() console.Page {
	if d.reader != nil {
		return d.reader.ActivePage()
	}
	return console.PageMain
}

// pageActive reports whether page is visible.
func (d *pipelessDriver) pageActive(page console.Page) bool { return page == d.activePage() }

// bufferAttr is the target page's write attribute.
func (d *pipelessDriver) bufferAttr(page console.Page) uint16 {
	if d.reader != nil {
		return uint16(d.reader.BufferInfoFor(page).Attributes)
	}
	return d.state.currentAttr
}

// syncPen records the active page's pen after a buffer switch.
func (d *pipelessDriver) syncPen() {
	if d.reader != nil {
		d.state.currentAttr = uint16(d.reader.BufferInfo().Attributes)
	}
}

// emitPageRect repaints a rect from the model when the page is visible.
func (d *pipelessDriver) emitPageRect(page console.Page, rect console.Rect) {
	if !d.pageActive(page) || rect.Left > rect.Right || rect.Top > rect.Bottom {
		return
	}
	if seq := d.renderPage(page, rect); len(seq) > 0 {
		d.out.emitVT(seq)
	}
}

// markParked records that a hidden page changed and must be repainted on activation.
func (d *pipelessDriver) markParked(page console.Page) {
	if !d.pageActive(page) {
		d.parkedDirty = true
	}
}

// payloadOf returns the variable-length payload at offset; inputs over 4 KB fetch the tail via IOCTL_READ_INPUT.
func (d *pipelessDriver) payloadOf(msg *ioMsg, offset int) ([]byte, error) {
	total := int(msg.descriptor.InputSize)
	if offset >= total {
		return nil, nil
	}
	if total <= ioMsgBodySize {
		return msg.body[offset:total], nil
	}
	// Input longer than 4 KB: copy the in-body head, then fetch the remainder at offset ioMsgBodySize.
	buf := make([]byte, total-offset)
	copy(buf, msg.body[offset:ioMsgBodySize])
	tail := buf[ioMsgBodySize-offset:] // length = total-4096
	op := cdIOOperation{
		Identifier: msg.descriptor.Identifier,
		Buffer: cdIOBufferDescriptor{
			Data:   uintptr(unsafe.Pointer(&tail[0])),
			Size:   uint32(len(tail)),
			Offset: ioMsgBodySize,
		},
	}
	if err := d.comm.readInput(&op); err != nil {
		return nil, err
	}
	return buf, nil
}

// handleUserDefined parses the header and routes to the L1/L2 handler; an error means a payload fetch failed.
func (d *pipelessDriver) handleUserDefined(pending *parkedRead, msg *ioMsg) error {
	if msg.descriptor.InputSize < uint32(headerSize) {
		prepareCompletion(msg, statusIllegalFunction, 0)
		return nil
	}
	hdr := (*consoleMsgHeader)(unsafe.Pointer(&msg.body[0]))
	layer := hdr.APINumber >> 24
	api := hdr.APINumber & 0xFFFFFF

	// Trace throttle: log a USER_DEFINED dispatch only when the status is non-success or it parked.
	defer func() {
		if !d.verbose {
			return
		}
		st := msg.complete.IoStatus.Status
		if st != statusSuccess || pending.parked() {
			slog.Info("wcp.api", "layer", layer, "api", fmt.Sprintf("0x%x", api), "status", fmt.Sprintf("0x%x", st), "parked", pending.parked())
		}
	}()

	// The descriptor must fit in ioMsg.body and cover the header; per-handler bodyPtr rechecks the exact API size.
	if hdr.APIDescriptorSize > uint32(ioMsgBodySize) || hdr.APIDescriptorSize > msg.descriptor.InputSize-uint32(headerSize) {
		prepareCompletion(msg, statusIllegalFunction, 0)
		return nil
	}

	switch layer {
	case consoleLayer1:
		return d.dispatchL1(pending, msg, api)
	case consoleLayer2:
		return d.dispatchL2(msg, api)
	case consoleLayer3:
		return d.dispatchL3(msg, api)
	default:
		// Layers beyond L3 are unknown; reject.
		prepareCompletion(msg, statusIllegalFunction, 0)
		return nil
	}
}

func (d *pipelessDriver) dispatchL1(pending *parkedRead, msg *ioMsg, api uint32) error {
	switch api {
	case consoleL1GetCP:
		d.apiGetCP(msg)
	case consoleL1GetMode, consoleL1SetMode:
		if msg.descriptor.Object != 0 && !d.state.isInputHandle(msg.descriptor.Object) &&
			!d.state.isOutputHandle(msg.descriptor.Object) {
			prepareCompletion(msg, statusInvalidHandle, 0)
			return nil
		}
		inputHandle := !d.state.isOutputHandle(msg.descriptor.Object)
		if api == consoleL1GetMode {
			d.apiGetMode(msg, inputHandle)
		} else {
			d.apiSetMode(msg, inputHandle)
		}
	case consoleL1GetNumInputEvents:
		if d.requireInputHandle(msg) {
			d.apiGetNumInputEvents(msg)
		}
	case consoleL1WriteConsole:
		if d.requireOutputHandle(msg) {
			return d.apiWriteConsole(msg)
		}
	case consoleL1GetConsoleInput:
		if d.requireInputHandle(msg) {
			// ReadConsoleInput/Peek: service immediately if ready or NOWAIT, else park for the idle path.
			d.parkGetConsoleInput(pending, msg)
		}
	case consoleL1ReadConsole:
		if d.requireInputHandle(msg) {
			// Cooked/raw line read: park in pending; a too-small body completes BufferTooSmall and stays unparked.
			d.parkReadConsole(pending, msg)
		}
	case consoleL1GetLangID:
		d.apiGetLangID(msg)
	case consoleL1NotifyLastClose, consoleL1MapBitmap:
		prepareCompletion(msg, statusNotImplemented, 0)
	default:
		prepareCompletion(msg, statusIllegalFunction, 0)
	}
	return nil
}

// GetConsoleCP / GetConsoleOutputCP: Output != 0 selects the output code page (= ServerGetConsoleCP).
func (d *pipelessDriver) apiGetCP(msg *ioMsg) {
	r, ok := bodyPtr[consoleGetCPMsg](msg, unsafe.Sizeof(consoleGetCPMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	if r.Output != 0 {
		r.CodePage = d.state.outputCodePage
	} else {
		r.CodePage = d.state.inputCodePage
	}
	completeSized(msg, unsafe.Sizeof(consoleGetCPMsg{}))
}

// GetConsoleMode returns the input or output mode by calling handle kind (= ServerGetConsoleMode).
func (d *pipelessDriver) apiGetMode(msg *ioMsg, inputHandle bool) {
	r, ok := bodyPtr[consoleModeMsg](msg, unsafe.Sizeof(consoleModeMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	if inputHandle {
		r.Mode = d.state.inputMode | enableExtendedFlags | d.state.inputPrivateMode
	} else {
		r.Mode = d.state.outputModeFor(msg.descriptor.Object)
	}
	completeSized(msg, unsafe.Sizeof(consoleModeMsg{}))
}

// SetConsoleMode validates the mode; input mode applies the private-bit mask first. Output must be a subset of validOutputModes (= ServerSetConsoleMode).
func (d *pipelessDriver) apiSetMode(msg *ioMsg, inputHandle bool) {
	r, ok := bodyPtr[consoleModeMsg](msg, unsafe.Sizeof(consoleModeMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	if inputHandle {
		requested := r.Mode
		// Validate before mutating; reserved bits and ECHO without LINE are rejected.
		if requested&^(validInputModes|privateInputModes) != 0 ||
			(requested&enableEchoInput != 0 && requested&enableLineInput == 0) {
			prepareCompletion(msg, statusInvalidParameter, 0)
			return
		}
		oldInput := d.state.inputMode
		oldPrivate := d.state.inputPrivateMode
		before := oldInput & enableVirtualTerminalInput
		d.state.inputMode = requested &^ privateInputModes
		if requested&enableExtendedFlags != 0 {
			d.state.inputPrivateMode = requested & privateInputModes
		} else {
			d.state.inputPrivateMode |= requested & privateInputModes
		}
		after := d.state.inputMode & enableVirtualTerminalInput
		if before != after {
			d.input.parser.SetVTInput(after != 0)
		}
		oldMouse := oldInput&enableMouseInput != 0 && oldPrivate&enableQuickEditMode == 0
		newMouse := d.state.mouseInputActive()
		if oldMouse != newMouse {
			d.out.emitVT(console.MouseInputMode(newMouse))
		}
	} else {
		if r.Mode&^validOutputModes != 0 {
			prepareCompletion(msg, statusInvalidParameter, 0)
			return
		}
		before := d.state.outputModeFor(msg.descriptor.Object)
		d.state.setOutputModeFor(msg.descriptor.Object, r.Mode)
		if (before^r.Mode)&enableWrapAtEolOutput != 0 {
			on := r.Mode&enableWrapAtEolOutput != 0
			page := d.pageForHandle(msg.descriptor.Object)
			if d.pageActive(page) {
				d.out.emitVT(console.Autowrap(on))
			} else {
				d.writeHidden(page, console.Autowrap(on))
			}
		}
	}
	completeEmpty(msg)
}

// GetNumberOfConsoleInputEvents reports the pending event count (= ServerGetNumberOfInputEvents).
func (d *pipelessDriver) apiGetNumInputEvents(msg *ioMsg) {
	r, ok := bodyPtr[consoleGetNumInputEventsMsg](msg, unsafe.Sizeof(consoleGetNumInputEventsMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	r.ReadyEvents = uint32(d.input.count())
	completeSized(msg, unsafe.Sizeof(consoleGetNumInputEventsMsg{}))
}

// FlushConsoleInputBuffer (L2 #3) drops the queue and clears the event (= ServerFlushConsoleInputBuffer).
func (d *pipelessDriver) apiFlushInputBuffer(msg *ioMsg) {
	if !d.requireInputHandle(msg) {
		return
	}
	d.input.flush()
	completeEmpty(msg)
}

// WriteConsole decodes the trailing payload and forwards it to the terminal; the payload starts at headerSize+8 = 16.
func (d *pipelessDriver) apiWriteConsole(msg *ioMsg) error {
	if msg.descriptor.InputSize < uint32(headerSize)+uint32(unsafe.Sizeof(consoleWriteConsoleMsg{})) {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return nil
	}
	req := (*consoleWriteConsoleMsg)(unsafe.Pointer(&msg.body[headerSize]))
	payloadOff := headerSize + int(unsafe.Sizeof(consoleWriteConsoleMsg{}))
	data, err := d.payloadOf(msg, payloadOff)
	if err != nil {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return err
	}
	consumed := uint32(len(data))
	if req.Unicode != 0 {
		// Never count an odd trailing byte as consumed (corehost: sbytes - sbytes%2).
		consumed -= consumed % 2
	}
	var out []byte
	if req.Unicode != 0 {
		u16 := make([]uint16, 0, consumed/2)
		for i := uint32(0); i+1 < consumed; i += 2 {
			u16 = append(u16, uint16(data[i])|uint16(data[i+1])<<8)
		}
		out = []byte(string(utf16.Decode(u16)))
	} else {
		// WriteConsoleA bytes carry the console output code page, not UTF-8 (conhost converts with OutputCP).
		out = decodeOEM(d.state.outputCodePage, data)
	}
	if len(out) > 0 {
		text := d.consoleTextVT(msg.descriptor.Object, out, 0)
		page := d.pageForHandle(msg.descriptor.Object)
		if d.pageActive(page) {
			if err := d.out.writeOut(text); err != nil {
				req.NumBytes = 0 // nothing made it to the terminal.
				completeSized(msg, unsafe.Sizeof(consoleWriteConsoleMsg{}))
				return err
			}
		} else {
			d.writeHidden(page, text)
		}
	}
	req.NumBytes = consumed
	completeSized(msg, unsafe.Sizeof(consoleWriteConsoleMsg{}))
	return nil
}

// consoleTextVT applies conhost's WriteCharsLegacy/VT text semantics for the addressed buffer's output mode.
func (d *pipelessDriver) consoleTextVT(handle uintptr, b []byte, prev byte) []byte {
	mode := d.state.outputModeFor(handle)
	if mode&enableVirtualTerminalProcessing != 0 {
		if mode&disableNewlineAutoReturn != 0 {
			return b
		}
		return console.TranslateNewlines(b, prev)
	}
	return console.LegacyText(console.StripOSC9001(b), console.LegacyOptions{
		Processed:  mode&enableProcessedOutput != 0,
		AutoReturn: mode&disableNewlineAutoReturn == 0,
	}, prev)
}

func (d *pipelessDriver) dispatchL2(msg *ioMsg, api uint32) error {
	switch api {
	case consoleL2FlushInputBuffer, consoleL2WriteConsoleInput:
		if !d.requireInputHandle(msg) {
			return nil
		}
	case consoleL2GenerateCtrlEvent, consoleL2SetCP:
	default:
		if !d.requireOutputHandle(msg) {
			return nil
		}
	}
	switch api {
	case consoleL2FillOutput:
		d.apiFillOutput(msg)
	case consoleL2GetCursorInfo:
		d.apiGetCursorInfo(msg)
	case consoleL2SetCursorInfo:
		d.apiSetCursorInfo(msg)
	case consoleL2GetScreenBufferInfo:
		d.apiGetScreenBufferInfo(msg)
	case consoleL2SetScreenBufferInfo:
		d.apiSetScreenBufferInfo(msg)
	case consoleL2SetScreenBufferSize:
		d.apiSetScreenBufferSize(msg)
	case consoleL2SetCursorPosition:
		d.apiSetCursorPosition(msg)
	case consoleL2GetLargestWindowSize:
		d.apiGetLargestWindowSize(msg)
	case consoleL2SetTextAttribute:
		d.apiSetTextAttribute(msg)
	case consoleL2SetCP:
		d.apiSetCP(msg)
	case consoleL2FlushInputBuffer:
		d.apiFlushInputBuffer(msg)
	case consoleL2SetActiveScreenBuffer:
		d.apiSetActiveScreenBuffer(msg)
	case consoleL2GetTitle:
		d.apiGetTitle(msg)
	case consoleL2SetTitle:
		d.apiSetTitle(msg)
	case consoleL2GenerateCtrlEvent:
		d.apiGenerateCtrlEvent(msg)
	case consoleL2ScrollScreenBuffer:
		return d.apiScrollConsoleScreenBuffer(msg)
	case consoleL2SetWindowInfo:
		return d.apiSetWindowInfo(msg)
	case consoleL2WriteConsoleInput:
		return d.apiWriteConsoleInput(msg)
	case consoleL2ReadConsoleOutput:
		return d.apiReadConsoleOutput(msg)
	case consoleL2WriteConsoleOutput:
		return d.apiWriteConsoleOutput(msg)
	case consoleL2ReadConsoleOutputString:
		return d.apiReadConsoleOutputString(msg)
	case consoleL2WriteConsoleOutputString:
		return d.apiWriteConsoleOutputString(msg)
	default:
		prepareCompletion(msg, statusIllegalFunction, 0)
	}
	return nil
}

// apiGenerateCtrlEvent delivers CTRL_C_EVENT or CTRL_BREAK_EVENT to one process group (0 = every attached client); delivery is async.
func (d *pipelessDriver) apiGenerateCtrlEvent(msg *ioMsg) {
	r, ok := bodyPtr[consoleCtrlEventMsg](msg, unsafe.Sizeof(consoleCtrlEventMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	if r.CtrlEvent != ctrlCEvent && r.CtrlEvent != ctrlBreakEvent {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	if r.ProcessGroupID != 0 && !d.state.hasGroup(r.ProcessGroupID) {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	if d.ctrl != nil {
		d.ctrl.deliverAll(d.state.pidsInGroup(r.ProcessGroupID), r.CtrlEvent)
	}
	completeEmpty(msg)
}

// outputTailCap returns the client's reply-data capacity after the body (OutputSize - bodySize).
func outputTailCap(msg *ioMsg, bodySize int) int {
	if msg.descriptor.OutputSize > uint32(bodySize) {
		return int(msg.descriptor.OutputSize) - bodySize
	}
	return 0
}

// stageOutput puts a variable-length API reply after the fixed descriptor. Small tails stay in
// the ioMsg body; larger tails are written with IOCTL_CONDRV_WRITE_OUTPUT before completion,
// with the offset measured from the API descriptor start (condrv/OpenConsole WriteOffset).
func (d *pipelessDriver) stageOutput(msg *ioMsg, bodySize int, data []byte, status uint32) {
	if status != statusSuccess {
		prepareCompletion(msg, status, 0)
		return
	}
	if capTail := outputTailCap(msg, bodySize); len(data) > capTail {
		data = data[:capTail]
	}
	tailStart := headerSize + bodySize
	if len(data) <= ioMsgBodySize-tailStart {
		copy(msg.body[tailStart:], data)
		prepareCompletion(msg, status, uintptr(len(data)))
		msg.complete.Write.Data = uintptr(unsafe.Pointer(&msg.body[headerSize]))
		msg.complete.Write.Size = uint32(bodySize + len(data))
		return
	}
	op := cdIOOperation{Identifier: msg.descriptor.Identifier}
	op.Buffer = cdIOBufferDescriptor{
		Data:   uintptr(unsafe.Pointer(&data[0])),
		Size:   uint32(len(data)),
		Offset: uint32(bodySize),
	}
	_ = d.comm.writeOutput(&op)
	prepareCompletion(msg, status, uintptr(len(data)))
	msg.complete.Write.Data = uintptr(unsafe.Pointer(&msg.body[headerSize]))
	msg.complete.Write.Size = uint32(bodySize)
}

// deliverOutput stages a variable-length reply for the loop's next completion.
func (d *pipelessDriver) deliverOutput(msg *ioMsg, bodySize int, data []byte, status uint32) {
	d.stageOutput(msg, bodySize, data, status)
}

// ReadConsoleOutput reads a client region as CHAR_INFO cells; the reply carries the clipped region and the full requested buffer.
func (d *pipelessDriver) apiReadConsoleOutput(msg *ioMsg) error {
	r, ok := bodyPtr[consoleRegionMsg](msg, unsafe.Sizeof(consoleRegionMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return nil
	}
	orig := r.Region
	bodySize := int(unsafe.Sizeof(consoleRegionMsg{}))

	// Validation failures reply a zero region (conhost zeroRegion on every early exit).
	fail := func(status uint32) {
		r.Region = smallRect{}
		prepareCompletion(msg, status, 0)
	}
	area := rectArea(orig)
	if area == 0 {
		// An empty/inverted region is a legal no-op with no data.
		r.Region = smallRect{}
		prepareCompletion(msg, statusSuccess, 0)
		return nil
	}
	need := area * charInfoBytes
	if need > outputTailCap(msg, bodySize) {
		fail(statusInvalidParameter)
		return nil
	}
	final, ok := clampRect(orig, d.state.sizeFor(msg.descriptor.Object).X, d.state.sizeFor(msg.descriptor.Object).Y)
	if !ok {
		fail(statusInvalidParameter)
		return nil
	}

	packed := make([]byte, need)
	packProjectedRegion(packed, d.readCells(msg.descriptor.Object, final), final, orig)
	if r.Unicode == 0 {
		convertPackedCellInfoA(packed, final, orig, d.state.outputCodePage)
	}
	r.Region = final
	d.deliverOutput(msg, bodySize, packed, statusSuccess)
	return nil
}

// WriteConsoleOutput writes client CHAR_INFO cells into the grid (original-region stride, clipped); the reply carries the written region.
func (d *pipelessDriver) apiWriteConsoleOutput(msg *ioMsg) error {
	r, ok := bodyPtr[consoleRegionMsg](msg, unsafe.Sizeof(consoleRegionMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return nil
	}
	orig := r.Region
	bodySize := int(unsafe.Sizeof(consoleRegionMsg{}))
	fail := func(status uint32) {
		r.Region = smallRect{}
		prepareCompletion(msg, status, 0)
	}
	area := rectArea(orig)
	if area == 0 {
		r.Region = smallRect{}
		prepareCompletion(msg, statusSuccess, 0)
		return nil
	}
	recs, err := d.payloadOf(msg, headerSize+bodySize)
	if err != nil || len(recs) < area*charInfoBytes {
		fail(statusInvalidParameter)
		return nil
	}
	cells, _ := unpackCellInfo(recs, area)
	if r.Unicode == 0 {
		convertCellsAtoW(cells, rectWidth(orig), d.state.outputCodePage)
	}
	final, ok := clampRect(orig, d.state.sizeFor(msg.descriptor.Object).X, d.state.sizeFor(msg.descriptor.Object).Y)
	if !ok {
		fail(statusInvalidParameter)
		return nil
	}
	// Linear cells arrive at the original stride.
	rw := rectWidth(final)
	ow := rectWidth(orig)
	sel := make([]console.Cell, 0, rectArea(final))
	for ry := 0; ry < int(final.Bottom-final.Top+1); ry++ {
		src := int(final.Top) - int(orig.Top) + ry
		s0 := src*ow + int(final.Left) - int(orig.Left)
		sel = append(sel, cells[s0:s0+rw]...)
	}
	page := d.pageForHandle(msg.descriptor.Object)
	if d.controller != nil {
		rect := d.controller.WriteCells(page, console.Coord{X: int16(final.Left), Y: int16(final.Top)}, sel, rw)
		d.markParked(page)
		d.emitPageRect(page, rect)
	}
	r.Region = final
	prepareCompletion(msg, statusSuccess, uintptr(area*charInfoBytes))
	return nil
}

// stringUnit returns the wire bytes per unit for a StringType, or ok=false if unknown.
func stringUnit(stringType uint32) (unit int, ok bool) {
	switch stringType {
	case consoleASCII:
		return 1, true
	case consoleRealUnicode, consoleFalseUnicode, consoleAttribute:
		return 2, true
	}
	return 0, false
}

// ReadConsoleOutputString is a row-major cell walk from ReadCoord, one unit per StringType.
func (d *pipelessDriver) apiReadConsoleOutputString(msg *ioMsg) error {
	r, ok := bodyPtr[consoleStringMsg](msg, unsafe.Sizeof(consoleStringMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return nil
	}
	bodySize := int(unsafe.Sizeof(consoleStringMsg{}))
	unit, ok := stringUnit(r.StringType)
	if !ok {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return nil
	}
	var projected []console.Cell
	if d.reader != nil {
		page := d.pageForHandle(msg.descriptor.Object)
		info := d.reader.BufferInfoFor(page)
		w, h := int(info.Size.X), int(info.Size.Y)
		x, y := int(r.Coord.X), int(r.Coord.Y)
		if rest := linearRest(w, h, x, y); rest > 0 {
			space := outputTailCap(msg, bodySize) / unit
			if n := min(space, rest); n > 0 {
				// The linear walk crosses rows: first the partial row, then the full rows below.
				projected = d.reader.ReadCellsFrom(page, console.Rect{Left: int16(x), Top: int16(y), Right: int16(w - 1), Bottom: int16(y)})
				if y+1 < h && len(projected) < n {
					projected = append(projected, d.reader.ReadCellsFrom(page, console.Rect{Left: 0, Top: int16(y + 1), Right: int16(w - 1), Bottom: int16(h - 1)})...)
				}
				if len(projected) > n {
					projected = projected[:n]
				}
			}
		}
	}
	data := packProjectedString(r.StringType, projected)
	r.NumRecords = uint32(len(data) / unit)
	d.deliverOutput(msg, bodySize, data, statusSuccess)
	return nil
}

// WriteConsoleOutputString overwrites chars (or attributes) linearly from WriteCoord, leaving the other cell dimension.
func (d *pipelessDriver) apiWriteConsoleOutputString(msg *ioMsg) error {
	r, ok := bodyPtr[consoleStringMsg](msg, unsafe.Sizeof(consoleStringMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return nil
	}
	bodySize := int(unsafe.Sizeof(consoleStringMsg{}))
	unit, ok := stringUnit(r.StringType)
	if !ok {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return nil
	}
	recs, err := d.payloadOf(msg, headerSize+bodySize)
	if err != nil {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return err
	}
	written := 0
	if d.reader != nil {
		page := d.pageForHandle(msg.descriptor.Object)
		info := d.reader.BufferInfoFor(page)
		w, h := int(info.Size.X), int(info.Size.Y)
		x, y := int(r.Coord.X), int(r.Coord.Y)
		if rest := linearRest(w, h, x, y); rest > 0 {
			if r.StringType == consoleAttribute {
				n := min(len(recs)/unit, rest)
				for j, jx, jy := 0, x, y; j < n; {
					attr := console.Attr(get16At(recs[j*unit:]))
					start := jx
					for jx < w && j < n && console.Attr(get16At(recs[j*unit:])) == attr {
						jx++
						j++
					}
					rect := console.Rect{Left: int16(start), Top: int16(jy), Right: int16(jx - 1), Bottom: int16(jy)}
					touched := d.controller.SetAttrRect(page, rect, attr)
					d.emitPageRect(page, touched)
					if jx >= w {
						jx, jy = 0, jy+1
					}
				}
				written = n
			} else {
				// Character writes pair wide glyphs and decode A-variant bytes with OutputCP first.
				var units []uint16
				if r.StringType == consoleASCII {
					units = utf16.Encode([]rune(string(decodeOEM(d.state.outputCodePage, recs))))
				} else {
					for i := 0; i+1 < len(recs); i += 2 {
						units = append(units, get16At(recs[i:]))
					}
				}
				runes := make([]rune, len(units))
				widths := make([]uint8, len(units))
				for i, u := range units {
					runes[i] = rune(u)
					widths[i] = 1
					if u < 0xD800 && displaywidth.Rune(rune(u)) == 2 {
						widths[i] = 2
					}
				}
				touched, used := d.controller.WriteChars(page, console.Coord{X: int16(x), Y: int16(y)}, runes, widths)
				written = used
				if r.StringType == consoleASCII {
					written = len(encodeOEM(d.state.outputCodePage, units[:min(used, len(units))]))
				}
				d.emitPageRect(page, touched)
			}
			d.markParked(page)
			if d.verbose {
				slog.Debug("wcp.api.outstring", "type", r.StringType, "n", written)
			}
		}
	}
	r.NumRecords = uint32(written)
	prepareCompletion(msg, statusSuccess, uintptr(written*unit))
	return nil
}

// SetConsoleWindowInfo: relative rects add the viewport; in ConPTY mode the set resizes the buffer to the window dims (getset.cpp:845-905).
func (d *pipelessDriver) apiSetWindowInfo(msg *ioMsg) error {
	r, ok := bodyPtr[consoleSetWindowInfoMsg](msg, unsafe.Sizeof(consoleSetWindowInfoMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return nil
	}
	win := r.Window
	if r.Absolute == 0 {
		// Relative coords add the current viewport's matching edges.
		vp := d.state.windowSize
		cur := smallRect{Left: 0, Top: 0, Right: vp.X - 1, Bottom: vp.Y - 1}
		win = smallRect{
			Left:   win.Left + cur.Left,
			Top:    win.Top + cur.Top,
			Right:  win.Right + cur.Right,
			Bottom: win.Bottom + cur.Bottom,
		}
	}
	if win.Right < win.Left || win.Bottom < win.Top {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return nil
	}
	dims := COORD{X: int16(win.Right - win.Left + 1), Y: int16(win.Bottom - win.Top + 1)}
	// ConPTY VtIo semantics: the buffer resizes to the window rect and the viewport clamps to it, so the origin homes.
	d.state.setSizeFor(msg.descriptor.Object, dims)
	d.state.windowSize = dims
	d.state.viewportOrigin = COORD{}
	if d.controller != nil {
		d.controller.SetBufferSize(d.pageForHandle(msg.descriptor.Object), int(dims.X), int(dims.Y))
	}
	d.applyResize(&dims)
	if d.controller != nil {
		page := d.pageForHandle(msg.descriptor.Object)
		d.controller.SetWindowOrigin(page, 0)
		if d.reader != nil {
			d.state.viewportOrigin = consoleCoord(d.reader.BufferInfoFor(page).WindowOrigin)
		}
	}
	completeEmpty(msg)
	return nil
}

// ScrollConsoleScreenBuffer copies the source to its target through the clip; the cmd cls shim becomes Clear-Host (getset.cpp:944-1060).
func (d *pipelessDriver) apiScrollConsoleScreenBuffer(msg *ioMsg) error {
	r, ok := bodyPtr[consoleScrollMsg](msg, unsafe.Sizeof(consoleScrollMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return nil
	}
	src := r.ScrollRectangle
	dest := r.DestinationOrigin
	var clipPtr *smallRect
	if r.Clip != 0 {
		clip := r.ClipRectangle
		clipPtr = &clip
	}
	page := d.pageForHandle(msg.descriptor.Object)
	w, h := d.state.sizeFor(msg.descriptor.Object).X, d.state.sizeFor(msg.descriptor.Object).Y
	if rectArea(src) == 0 || (src.Left == dest.X && src.Top == dest.Y) {
		completeEmpty(msg) // conhost: no-op scroll is not an error
		return nil
	}
	attr := d.bufferAttr(page)
	fill := r.Fill
	if fill.Char == 0 && fill.Attr == 0 {
		// 0/0 fill means spaces in the current attributes (conhost fills buffer attributes).
		fill.Char = 0x20
		fill.Attr = attr
	}
	// A NUL fill char fills spaces (conhost SanitizeUCS2).
	if fill.Char == 0x0 {
		fill.Char = 0x20
	}

	// conhost's shim compares against the buffer's current attributes.
	if isCmdShimScroll(src, dest, r.Clip != 0, w, h, fill.Char, attr) {
		if d.pageActive(page) {
			// conhost's WriteClearScreen (\x1b[H\x1b[2J\x1b[3J) + cursor home.
			d.out.emitVT(writeClearScreen)
			d.state.cursorPos = COORD{}
		} else {
			d.writeHidden(page, writeClearScreen)
		}
		completeEmpty(msg)
		return nil
	}

	copySrc, copyDst, fillV, move := scrollPlan(src, dest, clipPtr, w, h)
	if move && rectArea(copySrc) > 0 && d.controller != nil {
		touched := d.controller.MoveRect(page, toConsoleRect(copySrc), toConsoleRect(copyDst), toConsoleRect(fillV),
			console.Cell{Rune: fill.Char, Attr: console.Attr(fill.Attr)})
		d.markParked(page)
		d.emitPageRect(page, touched)
	}
	completeEmpty(msg)
	return nil
}

// WriteConsoleInput adds client INPUT_RECORDs (Append=true appends, false prepends); the reply counts only KEY_EVENT round-trip records.
func (d *pipelessDriver) apiWriteConsoleInput(msg *ioMsg) error {
	if !d.requireInputHandle(msg) {
		return nil
	}
	r, ok := bodyPtr[consoleWriteConsoleInputMsg](msg, unsafe.Sizeof(consoleWriteConsoleInputMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return nil
	}
	recs, err := d.payloadOf(msg, headerSize+int(unsafe.Sizeof(consoleWriteConsoleInputMsg{})))
	if err != nil {
		prepareCompletion(msg, statusNotSupported, 0)
		return err
	}
	if r.Unicode == 0 {
		// WriteConsoleInputA: ASCII records are converted under the input code page.
		recs = convertWriteConsoleInputA(recs, d.state.inputCodePage, &d.writeLead)
	}
	n := len(recs) / inputRecordSize
	events := make([]vtinput.Event, 0, n)
	for i := range n {
		var rec [inputRecordSize]byte
		copy(rec[:], recs[i*inputRecordSize:(i+1)*inputRecordSize])
		if k, ok := vtinput.ParseRecord(rec); ok {
			events = append(events, vtinput.Event{Kind: vtinput.EventKey, KeyEvent: k})
		}
	}
	if r.Append != 0 {
		d.input.push(events)
	} else {
		d.input.prepend(events)
	}
	if d.verbose {
		slog.Debug("wcp.api.writeinput", "records", n, "written", len(events), "append", r.Append != 0)
	}
	r.NumRecords = uint32(len(events))
	completeSized(msg, unsafe.Sizeof(consoleWriteConsoleInputMsg{}))
	return nil
}

// L3 handlers: only the polling path cygwin-derived shells require is served.

// dispatchL3 routes L3 APIs; only GetConsoleWindow and GetConsoleProcessList are served, the rest stay statusIllegalFunction.
func (d *pipelessDriver) dispatchL3(msg *ioMsg, api uint32) error {
	switch api {
	case consoleL3GetConsoleWindow:
		d.apiGetConsoleWindow(msg)
	case consoleL3GetConsoleProcessList:
		d.apiGetConsoleProcessList(msg)
	case consoleL3GetConsoleMouse:
		d.apiGetConsoleMouse(msg)
	case consoleL3GetSelectionInfo:
		d.apiGetConsoleSelectionInfo(msg)
	case consoleL3GetFontSize:
		d.apiGetFontSize(msg)
	case consoleL3GetCurrentFont:
		d.apiGetCurrentFont(msg)
	case consoleL3SetCurrentFont:
		d.apiSetCurrentFont(msg)
	case consoleL3SetDisplayMode:
		d.apiSetDisplayMode(msg)
	case consoleL3GetDisplayMode:
		d.apiGetDisplayMode(msg)
	case consoleL3AddAlias:
		d.apiAddAlias(msg)
	case consoleL3GetAlias:
		d.apiGetAlias(msg)
	case consoleL3GetAliasesLength:
		d.apiGetAliasesLength(msg)
	case consoleL3GetAliasExesLength:
		d.apiGetAliasExesLength(msg)
	case consoleL3GetAliases:
		d.apiGetAliases(msg)
	case consoleL3GetAliasExes:
		d.apiGetAliasExes(msg)
	case consoleL3ExpungeCommandHistory:
		d.apiExpungeCommandHistory(msg)
	case consoleL3SetNumberOfCommands:
		d.apiSetNumberOfCommands(msg)
	case consoleL3GetCommandHistoryLength:
		d.apiGetCommandHistoryLength(msg)
	case consoleL3GetCommandHistory:
		d.apiGetCommandHistory(msg)
	case consoleL3GetHistory:
		d.apiGetHistoryInfo(msg)
	case consoleL3SetHistory:
		d.apiSetHistoryInfo(msg)
	case 0, 2, 5, 6, 7, 8, 9, 10, 11, 12, 14, 15, 16, 28, 29, 30, 32, 33, 34, 35, 36, 37, 38, 39:
		// Known-but-unserved L3 slots answer NOT_IMPLEMENTED like corehost.
		prepareCompletion(msg, statusNotImplemented, 0)
	default:
		prepareCompletion(msg, statusInvalidParameter, 0)
	}
	return nil
}

// GetNumberOfConsoleMouseButtons returns the system-wide SM_CMOUSEBUTTONS count.
func (d *pipelessDriver) apiGetConsoleMouse(msg *ioMsg) {
	r, ok := bodyPtr[consoleMouseMsg](msg, unsafe.Sizeof(consoleMouseMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	r.NumButtons = systemMouseButtons()
	completeSized(msg, unsafe.Sizeof(consoleMouseMsg{}))
}

// GetConsoleSelectionInfo zeroes the struct: the headless surface never holds a selection.
func (d *pipelessDriver) apiGetConsoleSelectionInfo(msg *ioMsg) {
	r, ok := bodyPtr[consoleSelectionInfoMsg](msg, unsafe.Sizeof(consoleSelectionInfoMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	*r = consoleSelectionInfoMsg{}
	completeSized(msg, unsafe.Sizeof(consoleSelectionInfoMsg{}))
}

// GetConsoleTitle / GetConsoleOriginalTitle: TitleLength is the required length (characters for Unicode, bytes for ANSI); the text trails the body.
func (d *pipelessDriver) apiGetTitle(msg *ioMsg) {
	r, ok := bodyPtr[consoleGetTitleMsg](msg, unsafe.Sizeof(consoleGetTitleMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	src := d.state.title
	if r.Original != 0 {
		src = d.state.originalTitle
	}
	const bodySize = int(unsafe.Sizeof(consoleGetTitleMsg{}))
	if msg.descriptor.OutputSize < uint32(bodySize) {
		r.TitleLength = 0
		completeSized(msg, unsafe.Sizeof(consoleGetTitleMsg{}))
		return
	}
	maxTail := outputTailCap(msg, bodySize)

	wantUnicode := r.Unicode != 0
	// Encode UTF-16LE for Unicode, else narrow to one byte per BMP char.
	var text []byte
	if wantUnicode {
		text = make([]byte, 2*len(src))
		for i, c := range src {
			text[2*i] = byte(c)
			text[2*i+1] = byte(c >> 8)
		}
	} else {
		// GetConsoleTitleA converts with the console output code page (getset.cpp:1531).
		text = encodeOEM(d.state.outputCodePage, src)
	}
	// Trim to the client's output payload; the NUL terminator (when room remains) is not counted.
	n := len(text)
	if n > maxTail {
		n = maxTail
	}
	if wantUnicode {
		n &^= 1
	}
	r.TitleLength = uint32(len(text))
	if wantUnicode {
		r.TitleLength = uint32(len(src))
	}
	if d.verbose {
		slog.Info("wcp.title.get", "in_unicode", r.Unicode, "in_original", r.Original, "src_chars", len(src), "out_titlelen", r.TitleLength, "out_written", n)
	}
	d.stageOutput(msg, bodySize, text[:n], statusSuccess)
}

// SetConsoleTitle stores the title so GetConsoleTitle round-trips; the first non-empty title is captured as originalTitle.
func (d *pipelessDriver) apiSetTitle(msg *ioMsg) {
	r, ok := bodyPtr[consoleSetTitleMsg](msg, unsafe.Sizeof(consoleSetTitleMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	const bodySize = int(unsafe.Sizeof(consoleSetTitleMsg{}))
	payload, err := d.payloadOf(msg, headerSize+bodySize)
	if err != nil {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	var title []uint16
	if r.Unicode != 0 {
		// UTF-16LE → uint16; an odd trailing byte is ignored.
		n := len(payload) / 2
		title = make([]uint16, n)
		for i := range n {
			title[i] = uint16(payload[2*i]) | uint16(payload[2*i+1])<<8
		}
	} else {
		// ANSI: decode with the input codepage → UTF-16.
		title = ansiBytesToUTF16(payload, d.state.inputCodePage)
	}
	// Strip trailing NUL(s) so TitleLength reflects the visible text.
	for len(title) > 0 && title[len(title)-1] == 0 {
		title = title[:len(title)-1]
	}
	if d.state.originalTitle == nil && len(title) > 0 {
		// Capture the first non-empty title as originalTitle (corehost).
		cp := make([]uint16, len(title))
		copy(cp, title)
		d.state.originalTitle = cp
	}
	d.state.title = title
	if d.out != nil {
		d.out.emitVT(console.Title(string(utf16.Decode(title))))
	}
	if d.verbose {
		slog.Info("wcp.title.set", "in_unicode", r.Unicode, "in_bytes", len(payload), "out_chars", len(title))
	}
	completeEmpty(msg)
}

// GetConsoleWindow returns the process-wide hidden pseudo-window HWND (pseudo_window_windows.go); non-NULL is required by cygwin bash.
func (d *pipelessDriver) apiGetConsoleWindow(msg *ioMsg) {
	r, ok := bodyPtr[consoleGetConsoleWindowMsg](msg, unsafe.Sizeof(consoleGetConsoleWindowMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	r.Hwnd = d.pseudoHWND
	completeSized(msg, unsafe.Sizeof(consoleGetConsoleWindowMsg{}))
}

// GetConsoleProcessList reports the attached pids newest-first (OpenConsole ProcessList.cpp:178-190); basco's pool is the shell's own pid.
func (d *pipelessDriver) apiGetConsoleProcessList(msg *ioMsg) {
	r, ok := bodyPtr[consoleGetConsoleProcessListMsg](msg, unsafe.Sizeof(consoleGetConsoleProcessListMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	const bodySize = int(unsafe.Sizeof(consoleGetConsoleProcessListMsg{}))
	list := d.state.pidList()
	r.Count = uint32(len(list))
	// A short client buffer reports the required count but writes no ids.
	if maxPids := outputTailCap(msg, bodySize) / 4; maxPids < len(list) {
		if d.verbose && r.Count != d.lastProcListTotal {
			d.lastProcListTotal = r.Count
			slog.Info("wcp.proclist", "total", r.Count, "written", 0, "pids", fmt.Sprintf("%v", list))
		}
		d.deliverOutput(msg, bodySize, nil, statusSuccess)
		return
	}
	data := make([]byte, 4*len(list))
	for i := range list {
		v := list[len(list)-1-i]
		data[i*4] = byte(v)
		data[i*4+1] = byte(v >> 8)
		data[i*4+2] = byte(v >> 16)
		data[i*4+3] = byte(v >> 24)
	}
	if d.verbose && r.Count != d.lastProcListTotal {
		d.lastProcListTotal = r.Count
		slog.Info("wcp.proclist", "total", r.Count, "written", len(data), "pids", fmt.Sprintf("%v", list))
	}
	d.deliverOutput(msg, bodySize, data, statusSuccess)
}

// GetConsoleLangId is intentionally unsupported (corehost get_language_id).
func (d *pipelessDriver) apiGetLangID(msg *ioMsg) {
	prepareCompletion(msg, statusNotSupported, 0)
}

// GetConsoleCursorInfo. CONSOLE_GETCURSORINFO_MSG {OUT CursorSize; OUT Visible}.
func (d *pipelessDriver) apiGetCursorInfo(msg *ioMsg) {
	r, ok := bodyPtr[consoleCursorInfoMsg](msg, unsafe.Sizeof(consoleCursorInfoMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	r.CursorSize = d.state.cursorSize
	if d.state.cursorVisible {
		r.Visible = 1
	} else {
		r.Visible = 0
	}
	completeSized(msg, unsafe.Sizeof(consoleCursorInfoMsg{}))
}

// SetConsoleCursorInfo. CONSOLE_SETCURSORINFO_MSG {IN CursorSize; IN Visible}.
func (d *pipelessDriver) apiSetCursorInfo(msg *ioMsg) {
	r, ok := bodyPtr[consoleCursorInfoMsg](msg, unsafe.Sizeof(consoleCursorInfoMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	d.state.cursorSize = r.CursorSize
	d.state.cursorVisible = r.Visible != 0
	// DECTCEM: show/hide the terminal cursor; shape sizing is out of scope.
	d.out.emitVT(console.CursorVisibility(d.state.cursorVisible))
	completeEmpty(msg)
}

// GetConsoleScreenBufferInfo fills the client struct (= corehost api_get_sb_info); ScrollPosition is {0,0} and FullscreenSupported FALSE.
func (d *pipelessDriver) apiGetScreenBufferInfo(msg *ioMsg) {
	r, ok := bodyPtr[consoleScreenBufferInfoMsg](msg, unsafe.Sizeof(consoleScreenBufferInfoMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	// memset 0 first (corehost does), then fill the addressed buffer's live fields.
	*r = consoleScreenBufferInfoMsg{}
	size := d.state.sizeFor(msg.descriptor.Object)
	r.Size = size
	r.CurrentWindowSize = d.state.windowSize
	// Headless consoles report the buffer itself as the maximum window (screenInfo.cpp GetMaxWindowSizeInCharacters).
	r.MaximumWindowSize = size
	r.PopupAttributes = d.state.popupAttributes
	r.FullscreenSupported = 0
	r.ColorTable = d.state.colorTable
	if d.reader != nil {
		info := d.readBufferInfo(msg.descriptor.Object)
		r.ScrollPosition = COORD{X: info.WindowOrigin.X, Y: info.WindowOrigin.Y}
		if d.pageActive(d.pageForHandle(msg.descriptor.Object)) {
			d.state.cursorPos = COORD{X: info.Cursor.X, Y: info.Cursor.Y}
		}
		r.CursorPosition = COORD{X: info.Cursor.X, Y: info.Cursor.Y}
		r.Attributes = uint16(info.Attributes)
	} else {
		r.ScrollPosition = d.state.viewportOrigin
		r.CursorPosition = d.state.cursorPos
		r.Attributes = d.state.currentAttr
	}
	completeSized(msg, unsafe.Sizeof(consoleScreenBufferInfoMsg{}))
}

// SetConsoleScreenBufferInfo updates size, attributes, popup, and color table (no terminal redraw).
func (d *pipelessDriver) apiSetScreenBufferInfo(msg *ioMsg) {
	r, ok := bodyPtr[consoleScreenBufferInfoMsg](msg, unsafe.Sizeof(consoleScreenBufferInfoMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	oldWindow := d.state.windowSize
	d.state.setSizeFor(msg.descriptor.Object, r.Size)
	if r.CurrentWindowSize.X > 0 && r.CurrentWindowSize.Y > 0 {
		d.state.windowSize = r.CurrentWindowSize
	}
	d.state.maxWindowSize = r.MaximumWindowSize
	d.state.viewportOrigin = COORD{}
	d.setCurrentAttr(msg.descriptor.Object, r.Attributes)
	if d.controller != nil {
		d.controller.SetBufferSize(d.pageForHandle(msg.descriptor.Object), int(r.Size.X), int(r.Size.Y))
	}
	if d.state.windowSize != oldWindow {
		d.applyResize(&d.state.windowSize)
	}
	if d.controller != nil && r.CurrentWindowSize.X > 0 && r.CurrentWindowSize.Y > 0 {
		page := d.pageForHandle(msg.descriptor.Object)
		d.controller.SetWindowOrigin(page, int(r.ScrollPosition.Y))
		if d.reader != nil {
			d.state.viewportOrigin = consoleCoord(d.reader.BufferInfoFor(page).WindowOrigin)
		}
	}
	d.state.popupAttributes = r.PopupAttributes
	d.state.colorTable = r.ColorTable
	completeEmpty(msg)
}

// SetConsoleScreenBufferSize. CONSOLE_SETSCREENBUFFERSIZE_MSG {IN Size}.
func (d *pipelessDriver) apiSetScreenBufferSize(msg *ioMsg) {
	r, ok := bodyPtr[consoleSetScreenBufferSizeMsg](msg, unsafe.Sizeof(consoleSetScreenBufferSizeMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	if r.Size.X < d.state.windowSize.X || r.Size.Y < d.state.windowSize.Y {
		prepareCompletion(msg, statusInvalidParameter, 0) // conhost rejects a buffer smaller than the viewport
		return
	}
	page := d.pageForHandle(msg.descriptor.Object)
	d.state.setSizeFor(msg.descriptor.Object, r.Size)
	// A taller buffer does not resize the terminal window; rows past it stay addressable in the model.
	if d.controller != nil {
		d.controller.SetBufferSize(page, int(r.Size.X), int(r.Size.Y))
	}
	completeEmpty(msg)
}

// SetConsoleCursorPosition. CONSOLE_SETCURSORPOSITION_MSG {IN CursorPosition}.
func (d *pipelessDriver) apiSetCursorPosition(msg *ioMsg) {
	r, ok := bodyPtr[consoleSetCursorPositionMsg](msg, unsafe.Sizeof(consoleSetCursorPositionMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	// Clamp to the screen buffer; a client that never queries may target past the last cell.
	pos := r.CursorPosition
	size := d.state.sizeFor(msg.descriptor.Object)
	pos.X = max(pos.X, 0)
	if size.X > 0 {
		pos.X = min(pos.X, size.X-1)
	}
	pos.Y = max(pos.Y, 0)
	if size.Y > 0 {
		pos.Y = min(pos.Y, size.Y-1)
	}
	page := d.pageForHandle(msg.descriptor.Object)
	info := console.Info{}
	origin := 0
	winRows := 0
	if d.reader != nil {
		info = d.reader.BufferInfoFor(page)
		winRows = int(info.WindowSize.Y)
		top := int(info.WindowOrigin.Y)
		next := top
		if int(pos.Y) < top {
			next = int(pos.Y)
		} else if int(pos.Y) >= top+winRows {
			next = int(pos.Y) - winRows + 1
		}
		if next != top && d.controller != nil {
			d.controller.SetWindowOrigin(page, next)
			info = d.reader.BufferInfoFor(page)
		}
		origin = int(info.WindowOrigin.Y)
	}
	viewRow := int(pos.Y) - origin
	cup := console.CUP(int(pos.X), viewRow)
	inView := d.reader == nil || (viewRow >= 0 && viewRow < winRows)
	if d.pageActive(page) {
		d.state.cursorPos = pos
		d.state.viewportOrigin = consoleCoord(info.WindowOrigin)
		if inView {
			d.out.emitVT(cup)
		}
	} else if inView {
		d.writeHidden(page, cup)
	}
	completeEmpty(msg)
}

// GetLargestConsoleWindowSize. CONSOLE_GETLARGESTWINDOWSIZE_MSG {OUT Size}.
func (d *pipelessDriver) apiGetLargestWindowSize(msg *ioMsg) {
	r, ok := bodyPtr[consoleGetLargestWindowSizeMsg](msg, unsafe.Sizeof(consoleGetLargestWindowSizeMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	// A headless console has no display limit; the buffer is the largest window (screenInfo.cpp:392-414).
	r.Size = d.state.sizeFor(msg.descriptor.Object)
	completeSized(msg, unsafe.Sizeof(consoleGetLargestWindowSizeMsg{}))
}

// SetConsoleTextAttribute. CONSOLE_SETTEXTATTRIBUTE_MSG {IN Attributes}.
func (d *pipelessDriver) apiSetTextAttribute(msg *ioMsg) {
	r, ok := bodyPtr[consoleSetTextAttributeMsg](msg, unsafe.Sizeof(consoleSetTextAttributeMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	// Emit SGR and keep the grid's write attribute in lockstep; cells equal to defaultAttributes render in the terminal's own theme (39/49/reset, not 30+k/40+k).
	d.setCurrentAttr(msg.descriptor.Object, r.Attributes)
	completeEmpty(msg)
}

// setCurrentAttr records the addressed buffer's write attribute and mirrors the active page to the VT stream.
func (d *pipelessDriver) setCurrentAttr(handle uintptr, attr uint16) {
	page := d.pageForHandle(handle)
	seq := console.SGR(console.Attr(attr), console.Attr(d.state.defaultAttributes))
	if !d.pageActive(page) {
		d.writeHidden(page, seq)
		return
	}
	d.state.currentAttr = attr
	if d.out != nil {
		d.out.emitVT(seq)
	}
}

// SetConsoleCP. CONSOLE_SETCP_MSG {IN CodePage; IN BOOLEAN Output}.
func (d *pipelessDriver) apiSetCP(msg *ioMsg) {
	r, ok := bodyPtr[consoleSetCPMsg](msg, unsafe.Sizeof(consoleSetCPMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	if r.Output != 0 {
		d.state.outputCodePage = r.CodePage
	} else {
		d.state.inputCodePage = r.CodePage
	}
	completeEmpty(msg)
}

// SetConsoleActiveScreenBuffer switches the visible model page; wire consumers see the same buffer
// through the alternate screen plus a full repaint.
func (d *pipelessDriver) apiSetActiveScreenBuffer(msg *ioMsg) {
	if !d.requireOutputHandle(msg) {
		return
	}
	target := d.pageForHandle(msg.descriptor.Object)
	d.switchActivePage(target, msg.descriptor.Object)
	prepareCompletion(msg, statusSuccess, 0)
}

// switchActivePage presents page and repaints it; handle 0 addresses main.
func (d *pipelessDriver) switchActivePage(page console.Page, handle uintptr) {
	if d.activePage() == page {
		d.state.altBufferActive = page != console.PageMain
		return
	}
	// Present a non-primary buffer as the alternate screen; returning to main leaves it.
	if asAlt := page != console.PageMain; asAlt != d.state.altBufferActive {
		d.out.emitConsumer(console.AltBuffer(asAlt))
	}
	if d.controller != nil {
		d.controller.ActivatePage(page)
	}
	// The model already holds the target page; consumers need its window painted.
	d.out.emitConsumer(d.renderPage(page, d.pageRectFor(page)))
	// conhost's screen-buffer switch drops non-key input before the new page takes over.
	if d.input != nil {
		d.input.flushAllButKeys()
	}
	d.state.altBufferActive = page != console.PageMain
	d.syncPen()
	if d.reader != nil {
		info := d.readBufferInfo(handle)
		d.state.viewportOrigin = COORD{X: info.WindowOrigin.X, Y: info.WindowOrigin.Y}
		d.state.cursorPos = COORD{X: info.Cursor.X, Y: info.Cursor.Y}
	}
	mode := d.state.outputModeFor(handle)
	d.out.emitVT(console.Autowrap(mode&enableWrapAtEolOutput != 0))
	d.out.emitVT(console.CursorVisibility(d.state.cursorVisible))
}

// foregroundRGB is the "wrote spaces" attribute (0x0007) the Clear-Host shim keys on (_output.cpp:406).
const foregroundRGB uint16 = 0x0007

// writeClearScreen is conhost's Clear-Host emission: CUP home + ED2 + ED3 (_stream.cpp:438).
var writeClearScreen = []byte("\x1b[H\x1b[2J\x1b[3J")

// FillConsoleOutput dispatch (L2 #0): ElementType picks char vs attribute fill; the whole-buffer space + 0x07 pair reproduces conhost's Clear-Host shim.
func (d *pipelessDriver) apiFillOutput(msg *ioMsg) {
	r, ok := bodyPtr[consoleFillOutputMsg](msg, unsafe.Sizeof(consoleFillOutputMsg{}))
	if !ok {
		prepareCompletion(msg, statusBufferTooSmall, 0)
		return
	}
	// Length is IN and OUT; capture and reset first so early returns report zero.
	origLength := r.Length
	r.Length = 0
	page := d.pageForHandle(msg.descriptor.Object)
	active := d.pageActive(page)
	switch r.ElementType {
	case consoleASCII, consoleRealUnicode, consoleFalseUnicode, consoleAttribute:
	default:
		prepareCompletion(msg, statusInvalidParameter, 0) // an unknown ElementType is INVALID_PARAMETER
		return
	}
	size := d.state.sizeFor(msg.descriptor.Object)
	width, height := int(size.X), int(size.Y)
	if r.WriteCoord.X < 0 || r.WriteCoord.Y < 0 {
		prepareCompletion(msg, statusInvalidParameter, 0)
		return
	}
	if width <= 0 || height <= 0 {
		completeFillOutput(msg, 0)
		return
	}
	x := min(int(r.WriteCoord.X), width-1)
	y := min(int(r.WriteCoord.Y), height-1)
	isChar := r.ElementType != consoleAttribute
	unit, fillText, wide, ok := d.fillGlyph(r, isChar)
	if !ok {
		completeFillOutput(msg, 0)
		return
	}
	n := fillCount(r, isChar, x, y, width, height, int(origLength))
	if n <= 0 {
		completeFillOutput(msg, 0)
		return
	}
	if d.fillClearHost(r, page, active, isChar, fillText, x, y, n, width, height) {
		filled := min(n, width*height)
		r.Length = uint32(filled)
		completeFillOutput(msg, filled)
		return
	}
	if isChar {
		d.fillChars(msg, r, page, x, y, n, unit, wide)
		return
	}
	d.fillAttrs(msg, r, page, x, y, n, width, height)
}

// fillGlyph resolves the fill unit; the A variants decode their byte with OutputCP first.
func (d *pipelessDriver) fillGlyph(r *consoleFillOutputMsg, isChar bool) (unit uint16, text []byte, wide, ok bool) {
	if !isChar {
		return 0, nil, false, true
	}
	unit = uint16(r.Element)
	if r.ElementType == consoleASCII {
		decoded := decodeOEM(d.state.outputCodePage, []byte{byte(r.Element)})
		if len(decoded) == 0 { // an undecodable lone lead byte fills nothing (conhost throws → 0)
			return 0, nil, false, false
		}
		ru, _ := utf8.DecodeRune(decoded)
		if ru > 0xFFFF {
			unit = 0xFFFD
		} else {
			unit = uint16(ru)
		}
	}
	text = utf16UnitToUTF8(unit)
	wide = unit < 0xD800 && displaywidth.Rune(rune(unit)) == 2
	return unit, text, wide, true
}

// fillCount is the fill length: characters count elements, attributes count buffer cells.
func fillCount(r *consoleFillOutputMsg, isChar bool, x, y, width, height, n int) int {
	if isChar {
		return max(n, 0)
	}
	avail := width*height - (y*width + x)
	return max(min(n, avail), 0)
}

// fillClearHost handles the whole-buffer Clear-Host shim; it reports whether the fill was consumed.
func (d *pipelessDriver) fillClearHost(r *consoleFillOutputMsg, page console.Page, active, isChar bool, fillText []byte, x, y, n, width, height int) bool {
	if x != 0 || y != 0 || n < width*height {
		return false
	}
	if isChar && len(fillText) == 1 && fillText[0] == ' ' {
		if active {
			d.out.emitVT(writeClearScreen)
			d.state.cursorPos = COORD{}
		} else {
			d.writeHidden(page, writeClearScreen)
		}
		return true
	}
	// The model is already blank; an SGR broadcast here is exactly the corruption to avoid.
	return !isChar && r.Element == foregroundRGB
}

// fillChars applies a character fill and repaints the touched rect.
func (d *pipelessDriver) fillChars(msg *ioMsg, r *consoleFillOutputMsg, page console.Page, x, y, n int, unit uint16, wide bool) {
	w := 1
	if wide {
		w = 2
	}
	var touched console.Rect
	used := n
	if d.controller != nil {
		touched, used = d.controller.FillChars(page, console.Coord{X: int16(x), Y: int16(y)}, rune(unit), w, n)
	}
	d.markParked(page)
	r.Length = uint32(used)
	d.emitPageRect(page, touched)
	completeFillOutput(msg, used)
}

// fillAttrs rewrites styles row by row and repaints each segment.
func (d *pipelessDriver) fillAttrs(msg *ioMsg, r *consoleFillOutputMsg, page console.Page, x, y, n, width, height int) {
	type fillSeg struct{ y, x, n int }
	segs := make([]fillSeg, 0, height)
	for rem, sx, sy := n, x, y; ; {
		segN := min(width-sx, rem)
		segs = append(segs, fillSeg{sy, sx, segN})
		rem -= segN
		if rem <= 0 {
			break
		}
		sy++
		sx = 0
	}
	r.Length = uint32(n)
	for _, s := range segs {
		rect := console.Rect{Left: int16(s.x), Top: int16(s.y), Right: int16(s.x + s.n - 1), Bottom: int16(s.y)}
		touched := rect
		if d.controller != nil {
			touched = d.controller.SetAttrRect(page, rect, console.Attr(r.Element))
		}
		d.emitPageRect(page, touched)
	}
	d.markParked(page)
	completeFillOutput(msg, n)
}
