//go:build windows

package conosta

import (
	"strings"
	"testing"
	"unsafe"

	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/console"
)

// api_buffer_windows_test.go drives the L2 handlers directly against a real *vt.Surface model:
// no ConDrv server, no shell. These are the true-machine gates for buffer/viewport and screen
// buffer identity.

type apiHarness struct {
	d     *pipelessDriver
	surf  *vt.Surface
	model *vt.Surface
	out   *outputSink
	wire  chan []byte
}

func newAPIHarness(t *testing.T, cols, rows uint16) *apiHarness {
	t.Helper()
	surf, err := vt.NewEngine(nil).CreateSurface(&vt.SurfaceDesc{Cols: cols, Rows: rows, Scrollback: 1000})
	if err != nil {
		t.Fatal(err)
	}
	model := surf
	state := newConsoleState()
	state.screenBufferSize = COORD{X: int16(cols), Y: int16(rows)}
	state.windowSize = COORD{X: int16(cols), Y: int16(rows)}
	state.maxWindowSize = state.windowSize
	wire := make(chan []byte, 64)
	stop := make(chan struct{})
	out := newOutputSink(wire, stop, false)
	attr := console.Attr(state.defaultAttributes)
	d := &pipelessDriver{state: state, hostModel: model, reader: model.Reader(attr), controller: model.Controller(attr), out: out}
	out.host = d
	d.controller.SetBufferSize(console.PageMain, int(cols), int(rows))
	t.Cleanup(func() { close(stop) })
	return &apiHarness{d: d, surf: surf, model: model, out: out, wire: wire}
}

// msg builds an ioMsg with body T at the header offset.
func apiMsg[T any](id uint32, body T) (*ioMsg, *T) {
	size := int(unsafe.Sizeof(body))
	m := &ioMsg{}
	m.descriptor.Identifier = luid{LowPart: id}
	m.descriptor.InputSize = uint32(headerSize + size)
	// A real client always names its reply buffer; read APIs reject a zero OutputSize. This harness models the full in-body reply.
	m.descriptor.OutputSize = ioMsgBodySize
	p := (*T)(unsafe.Pointer(&m.body[headerSize]))
	*p = body
	return m, p
}

// msgTail extends an ioMsg's input with n payload bytes after bodySize and returns the slice.
func msgTail(m *ioMsg, bodySize, n int) []byte {
	m.descriptor.InputSize = uint32(headerSize + bodySize + n)
	return unsafe.Slice(&m.body[headerSize+bodySize], n)
}

func (h *apiHarness) drain() string {
	h.out.flush()
	var b strings.Builder
	for {
		select {
		case chunk := <-h.wire:
			b.Write(chunk)
		default:
			return b.String()
		}
	}
}

func (h *apiHarness) setBufferSize(t *testing.T, cols, rows int16) {
	t.Helper()
	m, _ := apiMsg(1, consoleSetScreenBufferSizeMsg{Size: COORD{X: cols, Y: rows}})
	h.d.apiSetScreenBufferSize(m)
	if m.complete.IoStatus.Status != statusSuccess {
		t.Fatalf("SetScreenBufferSize status = %#x", m.complete.IoStatus.Status)
	}
}

func TestAPIBufferSizeKeepsWindow(t *testing.T) {
	h := newAPIHarness(t, 80, 25)
	h.setBufferSize(t, 80, 100)

	if got := h.d.state.sizeFor(0); got.Y != 100 {
		t.Fatalf("buffer height = %d, want 100", got.Y)
	}
	if got := h.d.state.windowSize.Y; got != 25 {
		t.Fatalf("window height = %d, want 25", got)
	}
	info := h.d.reader.BufferInfo()
	if info.Size.Y != 100 || info.WindowSize.Y != 25 {
		t.Fatalf("model size=%d window=%d, want 100/25", info.Size.Y, info.WindowSize.Y)
	}
	// Output scrolls the window down within the tall buffer; the origin follows.
	h.model.ApplyVT([]byte(strings.Repeat("\r\n", 30)))
	if got := h.d.reader.BufferInfo().WindowOrigin.Y; got != 6 {
		t.Fatalf("window origin = %d, want 6", got)
	}
}

func TestAPIBufferCoordinatesRoundTrip(t *testing.T) {
	h := newAPIHarness(t, 80, 25)
	h.setBufferSize(t, 80, 100)

	// Fill below the window, then read it back in buffer coordinates.
	fill, _ := apiMsg(2, consoleFillOutputMsg{
		WriteCoord:  COORD{X: 0, Y: 90},
		ElementType: consoleRealUnicode,
		Element:     'X',
		Length:      1,
	})
	h.d.apiFillOutput(fill)
	if fill.complete.IoStatus.Status != statusSuccess || fill.complete.Write.Size != uint32(unsafe.Sizeof(consoleFillOutputMsg{})) {
		t.Fatalf("fill status=%#x size=%d", fill.complete.IoStatus.Status, fill.complete.Write.Size)
	}
	read, _ := apiMsg(3, consoleRegionMsg{
		Region:  smallRect{Left: 0, Top: 90, Right: 0, Bottom: 90},
		Unicode: 1,
	})
	if err := h.d.apiReadConsoleOutput(read); err != nil {
		t.Fatal(err)
	}
	if read.complete.IoStatus.Status != statusSuccess {
		t.Fatalf("read status = %#x", read.complete.IoStatus.Status)
	}
	bodySize := int(unsafe.Sizeof(consoleRegionMsg{}))
	tailLen := int(read.complete.Write.Size) - bodySize
	if tailLen != charInfoBytes {
		t.Fatalf("read tail = %d bytes, want %d", tailLen, charInfoBytes)
	}
	reply := (*consoleRegionMsg)(unsafe.Pointer(&read.body[headerSize]))
	if reply.Region.Top != 90 {
		t.Fatalf("reply region top = %d, want 90", reply.Region.Top)
	}
	cells := unsafe.Slice(&read.body[headerSize+bodySize], tailLen)
	if got := get16At(cells); got != 'X' {
		t.Fatalf("read rune = %#x, want X", got)
	}
}

func TestAPIWriteConsoleOutputBelowWindow(t *testing.T) {
	h := newAPIHarness(t, 80, 25)
	h.setBufferSize(t, 80, 100)

	write, _ := apiMsg(4, consoleRegionMsg{
		Region:  smallRect{Left: 2, Top: 95, Right: 2, Bottom: 95},
		Unicode: 1,
	})
	bodySize := int(unsafe.Sizeof(consoleRegionMsg{}))
	rec := msgTail(write, bodySize, charInfoBytes)
	put16At(rec, 'Z')
	put16At(rec[2:], 0x0A)

	if err := h.d.apiWriteConsoleOutput(write); err != nil {
		t.Fatal(err)
	}
	if write.complete.IoStatus.Status != statusSuccess {
		t.Fatalf("write status = %#x", write.complete.IoStatus.Status)
	}
	if cells := h.d.reader.ReadCells(console.Rect{Left: 2, Top: 95, Right: 2, Bottom: 95}); len(cells) != 1 || cells[0].Rune != 'Z' || cells[0].Attr != 0x0A {
		t.Fatalf("written cell = %+v, want Z/0x0A", cells)
	}
}

func TestAPIWideBufferRightColumns(t *testing.T) {
	h := newAPIHarness(t, 80, 25)
	h.setBufferSize(t, 100, 25)

	fill, _ := apiMsg(5, consoleFillOutputMsg{
		WriteCoord:  COORD{X: 90, Y: 0},
		ElementType: consoleRealUnicode,
		Element:     'R',
		Length:      1,
	})
	h.d.apiFillOutput(fill)
	if cells := h.d.reader.ReadCells(console.Rect{Left: 90, Top: 0, Right: 90, Bottom: 0}); len(cells) != 1 || cells[0].Rune != 'R' {
		t.Fatalf("right cell = %+v, want R", cells)
	}
	if info := h.d.reader.BufferInfo(); info.Size.X != 100 || info.WindowSize.X != 80 {
		t.Fatalf("size=%d window=%d, want 100/80", info.Size.X, info.WindowSize.X)
	}
}

func TestAPIWindowInfoHomesOrigin(t *testing.T) {
	h := newAPIHarness(t, 80, 25)
	h.setBufferSize(t, 80, 100)
	h.model.ApplyVT([]byte(strings.Repeat("\r\n", 30)))

	win, _ := apiMsg(6, consoleSetWindowInfoMsg{
		Absolute: 1,
		Window:   smallRect{Left: 0, Top: 0, Right: 79, Bottom: 29},
	})
	if err := h.d.apiSetWindowInfo(win); err != nil {
		t.Fatal(err)
	}
	if win.complete.IoStatus.Status != statusSuccess {
		t.Fatalf("status = %#x", win.complete.IoStatus.Status)
	}
	if got := h.d.state.sizeFor(0); got.X != 80 || got.Y != 30 {
		t.Fatalf("buffer = %dx%d, want 80x30", got.X, got.Y)
	}
	info := h.d.reader.BufferInfo()
	if info.WindowSize.Y != 30 || info.WindowOrigin.Y != 0 {
		t.Fatalf("window=%d origin=%d, want 30/0", info.WindowSize.Y, info.WindowOrigin.Y)
	}
}

func TestAPICursorAutoScrollsWindow(t *testing.T) {
	h := newAPIHarness(t, 80, 25)
	h.setBufferSize(t, 80, 100)

	cur, _ := apiMsg(7, consoleSetCursorPositionMsg{CursorPosition: COORD{X: 5, Y: 60}})
	h.d.apiSetCursorPosition(cur)
	if cur.complete.IoStatus.Status != statusSuccess {
		t.Fatalf("status = %#x", cur.complete.IoStatus.Status)
	}
	info := h.d.reader.BufferInfo()
	if info.WindowOrigin.Y != 36 {
		t.Fatalf("window origin = %d, want 36", info.WindowOrigin.Y)
	}
	if info.Cursor.Y != 60 {
		t.Fatalf("cursor = %d, want 60", info.Cursor.Y)
	}
	if wire := h.drain(); !strings.Contains(wire, "\x1b[25;6H") {
		t.Fatalf("wire missing the viewport CUP: %q", wire)
	}
}

func TestAPIGetScreenBufferInfoBufferCoords(t *testing.T) {
	h := newAPIHarness(t, 80, 25)
	h.setBufferSize(t, 80, 100)

	cur, _ := apiMsg(8, consoleSetCursorPositionMsg{CursorPosition: COORD{X: 5, Y: 60}})
	h.d.apiSetCursorPosition(cur)
	info, _ := apiMsg(9, consoleScreenBufferInfoMsg{})
	h.d.apiGetScreenBufferInfo(info)
	if info.complete.IoStatus.Status != statusSuccess {
		t.Fatalf("status = %#x", info.complete.IoStatus.Status)
	}
	reply := (*consoleScreenBufferInfoMsg)(unsafe.Pointer(&info.body[headerSize]))
	if reply.Size.X != 80 || reply.Size.Y != 100 {
		t.Fatalf("size = %dx%d, want 80x100", reply.Size.X, reply.Size.Y)
	}
	if reply.CurrentWindowSize.Y != 25 {
		t.Fatalf("window = %d, want 25", reply.CurrentWindowSize.Y)
	}
	if reply.CursorPosition.Y != 60 {
		t.Fatalf("cursor = %d, want 60", reply.CursorPosition.Y)
	}
	if reply.ScrollPosition.Y != 36 {
		t.Fatalf("scroll position = %d, want 36", reply.ScrollPosition.Y)
	}
}

func TestAPIScrollBufferCoordinates(t *testing.T) {
	h := newAPIHarness(t, 80, 25)
	h.setBufferSize(t, 80, 100)
	h.d.controller.FillChars(console.PageMain, console.Coord{X: 0, Y: 10}, 'A', 1, 1)

	scroll, _ := apiMsg(10, consoleScrollMsg{
		ScrollRectangle:   smallRect{Left: 0, Top: 10, Right: 79, Bottom: 10},
		DestinationOrigin: COORD{X: 0, Y: 11},
		Fill:              charInfoMsg{Char: ' ', Attr: 0x07},
	})
	if err := h.d.apiScrollConsoleScreenBuffer(scroll); err != nil {
		t.Fatal(err)
	}
	if scroll.complete.IoStatus.Status != statusSuccess {
		t.Fatalf("status = %#x", scroll.complete.IoStatus.Status)
	}
	if cells := h.d.reader.ReadCells(console.Rect{Left: 0, Top: 11, Right: 0, Bottom: 11}); len(cells) != 1 || cells[0].Rune != 'A' {
		t.Fatalf("destination = %+v, want A", cells)
	}
	if cells := h.d.reader.ReadCells(console.Rect{Left: 0, Top: 10, Right: 0, Bottom: 10}); len(cells) != 1 || cells[0].Rune == 'A' {
		t.Fatalf("source not filled: %+v", cells)
	}
}

func TestAPIActiveScreenBufferPages(t *testing.T) {
	h := newAPIHarness(t, 80, 25)
	p1, ok := h.d.controller.CreatePage()
	if !ok {
		t.Fatal("CreatePage refused")
	}
	p2, ok := h.d.controller.CreatePage()
	if !ok {
		t.Fatal("CreatePage refused")
	}
	h.d.state.addBuffer(0x2001, p1, COORD{X: 80, Y: 25})
	h.d.state.addBuffer(0x2002, p2, COORD{X: 80, Y: 25})
	for _, page := range []console.Page{p1, p2} {
		h.d.controller.SetBufferSize(page, 80, 25)
	}
	h.d.controller.FillChars(p1, console.Coord{X: 0, Y: 0}, 'a', 1, 3)
	h.d.controller.FillChars(p2, console.Coord{X: 0, Y: 0}, 'b', 1, 3)

	activate := func(object uintptr) *ioMsg {
		m := &ioMsg{}
		m.descriptor.Identifier = luid{LowPart: 11}
		m.descriptor.Object = object
		h.d.apiSetActiveScreenBuffer(m)
		if m.complete.IoStatus.Status != statusSuccess {
			t.Fatalf("activate %#x status = %#x", object, m.complete.IoStatus.Status)
		}
		return m
	}
	activate(0x2001)
	if got := h.d.reader.ActivePage(); got != p1 {
		t.Fatalf("active page = %d, want %d", got, p1)
	}
	if wire := h.drain(); !strings.Contains(wire, "?1049h") || !strings.Contains(wire, "aaa") {
		t.Fatalf("first activation wire = %q", wire)
	}
	activate(0x2002)
	if got := h.d.reader.ActivePage(); got != p2 {
		t.Fatalf("active page = %d, want %d", got, p2)
	}
	if wire := h.drain(); strings.Contains(wire, "aaa") || !strings.Contains(wire, "bbb") {
		t.Fatalf("second activation wire = %q", wire)
	}
	activate(0)
	if got := h.d.reader.ActivePage(); got != console.PageMain {
		t.Fatalf("active page = %d, want main", got)
	}
	if wire := h.drain(); !strings.Contains(wire, "?1049l") {
		t.Fatalf("return wire = %q", wire)
	}
	if cells := h.d.reader.ReadCellsFrom(p1, console.Rect{Left: 0, Top: 0, Right: 0, Bottom: 0}); len(cells) != 1 || cells[0].Rune != 'a' {
		t.Fatalf("page 1 content lost: %+v", cells)
	}
}

func TestAPICloseBufferDropsPage(t *testing.T) {
	h := newAPIHarness(t, 80, 25)
	page, ok := h.d.controller.CreatePage()
	if !ok {
		t.Fatal("CreatePage refused")
	}
	h.d.state.addBuffer(0x3001, page, COORD{X: 80, Y: 25})

	closeMsg := &ioMsg{}
	closeMsg.descriptor.Identifier = luid{LowPart: 12}
	closeMsg.descriptor.Object = 0x3001
	h.d.handleCloseObject(closeMsg)
	if closeMsg.complete.IoStatus.Status != statusSuccess {
		t.Fatalf("status = %#x", closeMsg.complete.IoStatus.Status)
	}
	if _, ok := h.d.state.buffers[0x3001]; ok {
		t.Fatal("handle still maps after close")
	}
	if got := h.d.reader.ActivePage(); got != console.PageMain {
		t.Fatalf("active page = %d, want main", got)
	}
}

// TestAPICloseActiveBufferReturnsToMain pins conhost's close-active rule: the console returns to
// the original buffer first, then the closed page is freed.
func TestAPICloseActiveBufferReturnsToMain(t *testing.T) {
	h := newAPIHarness(t, 80, 25)
	page, ok := h.d.controller.CreatePage()
	if !ok {
		t.Fatal("CreatePage refused")
	}
	h.d.state.addBuffer(0x3002, page, COORD{X: 80, Y: 25})
	h.d.controller.SetBufferSize(page, 80, 25)
	h.d.controller.FillChars(page, console.Coord{X: 0, Y: 0}, 'p', 1, 3)

	activate := &ioMsg{}
	activate.descriptor.Identifier = luid{LowPart: 13}
	activate.descriptor.Object = 0x3002
	h.d.apiSetActiveScreenBuffer(activate)
	if got := h.d.reader.ActivePage(); got != page {
		t.Fatalf("active page = %d, want %d", got, page)
	}
	h.drain()

	closeMsg := &ioMsg{}
	closeMsg.descriptor.Identifier = luid{LowPart: 14}
	closeMsg.descriptor.Object = 0x3002
	h.d.handleCloseObject(closeMsg)
	if closeMsg.complete.IoStatus.Status != statusSuccess {
		t.Fatalf("status = %#x", closeMsg.complete.IoStatus.Status)
	}
	if got := h.d.reader.ActivePage(); got != console.PageMain {
		t.Fatalf("active page = %d, want main", got)
	}
	if h.d.state.altBufferActive {
		t.Fatal("alt buffer still marked active after close")
	}
	if wire := h.drain(); !strings.Contains(wire, "?1049l") {
		t.Fatalf("close wire missing the alternate-screen exit: %q", wire)
	}
	if h.d.controller.ClosePage(page) {
		t.Fatal("closed page still closable")
	}
}
