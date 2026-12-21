package vt

import (
	"bytes"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/console"
)

// TestSurfaceConsoleController pins the structural seam: window resize, history scroll, and the
// buffer>viewport origin derived from the buffer height.
func TestSurfaceConsoleController(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 8, Rows: 3, Scrollback: 10})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	reader := surf.Reader(def)
	ctl := surf.Controller(def)
	ctl.ResizeWindow(6, 4)
	ctl.SetBufferSize(console.PageMain, 6, 10)
	if cols, rows := surf.Dims(); cols != 6 || rows != 4 {
		t.Fatalf("dims = %dx%d, want 6x4", cols, rows)
	}
	surf.ApplyVT([]byte(strings.Repeat("l\r\n", 10)))
	if _, screen := surf.ViewportStripe(); screen != 4 {
		t.Fatalf("screen lines = %d, want 4", screen)
	}
	history := surf.HistorySize()
	if history == 0 {
		t.Fatal("no history after ten lines")
	}

	ctl.SetDisplayOffset(3)
	if off, _ := surf.ViewportStripe(); off != 3 {
		t.Fatalf("display offset = %d, want 3", off)
	}
	ctl.SetDisplayOffset(1000)
	if off, _ := surf.ViewportStripe(); off != history {
		t.Fatalf("clamped offset = %d, want %d", off, history)
	}
	ctl.SetDisplayOffset(0)

	// A buffer taller than the window reports the buffer size and derives the window origin.
	info := reader.BufferInfo()
	if info.Size.Y != 10 || info.WindowSize.Y != 4 {
		t.Fatalf("info size %d window %d, want buffer 10 window 4", info.Size.Y, info.WindowSize.Y)
	}
	wantOrigin := min(history, 6)
	if int(info.WindowOrigin.Y) != wantOrigin {
		t.Fatalf("window origin = %d, want %d", info.WindowOrigin.Y, wantOrigin)
	}
	if wantOrigin > 0 {
		cells := reader.ReadCells(console.Rect{Left: 0, Top: 0, Right: 0, Bottom: 0})
		if len(cells) != 1 || cells[0].Rune != 'l' {
			t.Fatalf("buffer row 0 = %+v, want the history row above the window", cells)
		}
	}
}

// TestSurfaceControllerBelowViewport pins writes below the window and their promotion on scroll.
func TestSurfaceControllerBelowViewport(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 6, Rows: 3})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	reader := surf.Reader(def)
	ctl := surf.Controller(def)
	ctl.SetBufferSize(console.PageMain, 6, 6)
	ctl.FillChars(console.PageMain, console.Coord{X: 0, Y: 4}, 'x', 1, 1)
	if cells := reader.ReadCells(console.Rect{Left: 0, Top: 4, Right: 0, Bottom: 4}); len(cells) != 1 || cells[0].Rune != 'x' {
		t.Fatalf("below cell = %+v, want x", cells)
	}
	surf.ApplyVT([]byte(strings.Repeat("\r\n", 4)))
	info := reader.BufferInfo()
	if info.WindowOrigin.Y != 2 {
		t.Fatalf("origin after 2 scrolls = %d, want 2", info.WindowOrigin.Y)
	}
	if cells := reader.ReadCells(console.Rect{Left: 0, Top: 4, Right: 0, Bottom: 4}); len(cells) != 1 || cells[0].Rune != 'x' {
		t.Fatalf("promoted below cell = %+v, want x", cells)
	}
}

// TestSurfaceControllerMoveRect pins the lossless move and fill on active and parked pages.
func TestSurfaceControllerMoveRect(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 6, Rows: 2})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	reader := surf.Reader(def)
	ctl := surf.Controller(def)

	surf.ApplyVT([]byte("abc"))
	fill := console.Cell{Rune: ' ', Attr: 0x04}
	ctl.MoveRect(console.PageMain, console.Rect{Left: 0, Top: 0, Right: 1, Bottom: 0}, console.Rect{Left: 3, Top: 0, Right: 4, Bottom: 0}, console.Rect{Left: 0, Top: 0, Right: 1, Bottom: 0}, fill)
	row := reader.ReadCells(console.Rect{Left: 0, Top: 0, Right: 5, Bottom: 0})
	if row[3].Rune != 'a' || row[4].Rune != 'b' {
		t.Fatalf("moved cells = %+v / %+v, want a/b", row[3], row[4])
	}
	if row[0].Rune != ' ' || row[0].Attr != 0x04 || row[1].Attr != 0x04 {
		t.Fatalf("fill cells = %+v / %+v", row[0], row[1])
	}

	// A parked move leaves the visible page alone.
	surf.ApplyVTTo(console.PageAlt, []byte("xy"))
	ctl.MoveRect(console.PageAlt, console.Rect{Left: 0, Top: 1, Right: 1, Bottom: 1}, console.Rect{Left: 0, Top: 1, Right: 1, Bottom: 1}, console.Rect{}, console.Cell{})
	if visible := reader.ReadCells(console.Rect{Left: 0, Top: 0, Right: 1, Bottom: 0}); visible[0].Rune != ' ' {
		t.Fatalf("visible page changed by a parked move: %+v", visible)
	}
}

// TestSurfaceControllerSetAttrRect pins the attribute fill: glyphs including clusters survive.
func TestSurfaceControllerSetAttrRect(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 6, Rows: 2})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	reader := surf.Reader(def)
	ctl := surf.Controller(def)

	surf.ApplyVT([]byte("é中"))
	ctl.SetAttrRect(console.PageMain, console.Rect{Left: 0, Top: 0, Right: 2, Bottom: 0}, 0x0C)
	cells := reader.ReadCells(console.Rect{Left: 0, Top: 0, Right: 2, Bottom: 0})
	if cells[0].Rune != 0xFFFD || cells[0].Attr != 0x0C {
		t.Fatalf("cluster cell = %+v, want U+FFFD with attr 0x0C", cells[0])
	}
	if cells[1].Rune != '中' || cells[1].Attr&console.CommonLvbLeadingByte == 0 {
		t.Fatalf("wide lead = %+v, want the leading marker", cells[1])
	}
	if cells[2].Rune != '中' || cells[2].Attr&console.CommonLvbTrailingByte == 0 {
		t.Fatalf("wide tail = %+v, want the trailing marker", cells[2])
	}
}

// TestSurfaceControllerWriteChars pins the linear char write: destination styles survive, old clusters clear.
func TestSurfaceControllerWriteChars(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 6, Rows: 2})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	reader := surf.Reader(def)
	ctl := surf.Controller(def)

	surf.ApplyVT([]byte("\x1b[31mab\x1b[0m é"))
	if _, n := ctl.WriteChars(console.PageMain, console.Coord{X: 0, Y: 0}, []rune{'X', 'Y', 'Z', 'W', 'Q'}, []uint8{1, 1, 1, 1, 1}); n != 5 {
		t.Fatalf("written = %d, want 5", n)
	}
	cells := reader.ReadCells(console.Rect{Left: 0, Top: 0, Right: 5, Bottom: 0})
	if cells[0].Rune != 'X' || cells[0].Attr != 0x04 {
		t.Fatalf("cell 0 = %+v, want X with the red style", cells[0])
	}
	if cells[3].Rune != 'W' || cells[3].Attr != def {
		t.Fatalf("cell 3 = %+v, want W with the default style", cells[3])
	}
	if cells[4].Rune != 'Q' {
		t.Fatalf("cell 4 = %+v, want Q (cluster cleared)", cells[4])
	}
}

// TestSurfaceControllerPages pins console buffer allocation, page-addressed writes, and activation.
func TestSurfaceControllerPages(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 6, Rows: 3})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	reader := surf.Reader(def)
	ctl := surf.Controller(def)
	surf.ApplyVT([]byte("main"))

	page, ok := ctl.CreatePage()
	if !ok {
		t.Fatal("CreatePage refused")
	}
	ctl.SetBufferSize(page, 6, 3)
	ctl.FillChars(page, console.Coord{X: 0, Y: 1}, 'p', 1, 1)
	if cells := reader.ReadCellsFrom(page, console.Rect{Left: 0, Top: 1, Right: 0, Bottom: 1}); len(cells) != 1 || cells[0].Rune != 'p' {
		t.Fatalf("API page cell = %+v, want p", cells)
	}
	if cells := reader.ReadCells(console.Rect{Left: 0, Top: 0, Right: 0, Bottom: 0}); len(cells) != 1 || cells[0].Rune != 'm' {
		t.Fatalf("visible cell changed by a parked write: %+v", cells)
	}
	if !ctl.ActivatePage(page) {
		t.Fatal("ActivatePage refused")
	}
	if cells := reader.ReadCells(console.Rect{Left: 0, Top: 1, Right: 0, Bottom: 1}); len(cells) != 1 || cells[0].Rune != 'p' {
		t.Fatalf("activated page cell = %+v, want p", cells)
	}
	if !ctl.ActivatePage(console.PageMain) {
		t.Fatal("return to main refused")
	}
	if !ctl.ClosePage(page) {
		t.Fatal("ClosePage refused a parked page")
	}
}

// TestSurfaceControllerTouchedRects pins the affected-rect returns used for minimal repaints.
func TestSurfaceControllerTouchedRects(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 6, Rows: 3})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	ctl := surf.Controller(def)

	if r, n := ctl.FillChars(console.PageMain, console.Coord{X: 2, Y: 0}, 'x', 1, 2); n != 2 || r != (console.Rect{Left: 2, Top: 0, Right: 3, Bottom: 0}) {
		t.Fatalf("FillChars rect=%+v n=%d", r, n)
	}
	if r, n := ctl.WriteChars(console.PageMain, console.Coord{X: 5, Y: 0}, []rune("ab"), []uint8{1, 1}); n != 2 || r != (console.Rect{Left: 0, Top: 0, Right: 5, Bottom: 1}) {
		t.Fatalf("WriteChars rect=%+v n=%d", r, n)
	}
	if r := ctl.SetAttrRect(console.PageMain, console.Rect{Left: 4, Top: 0, Right: 9, Bottom: 0}, 0x0C); r != (console.Rect{Left: 4, Top: 0, Right: 5, Bottom: 0}) {
		t.Fatalf("SetAttrRect rect=%+v", r)
	}
	fill := console.Rect{Left: 4, Top: 1, Right: 9, Bottom: 1}
	if r := ctl.MoveRect(console.PageMain, console.Rect{Left: 0, Top: 0, Right: 0, Bottom: 0}, console.Rect{Left: 4, Top: 1, Right: 5, Bottom: 1}, fill, console.Cell{Rune: 'z', Attr: def}); r != (console.Rect{Left: 4, Top: 1, Right: 5, Bottom: 1}) {
		t.Fatalf("MoveRect rect=%+v", r)
	}
}

// TestSurfaceControllerWindowOrigin pins ScrollPosition: the window can sit above the live bottom
// by way of displayOffset, reads stay in buffer coordinates, and RenderVT paints the window.
func TestSurfaceControllerWindowOrigin(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 6, Rows: 3, Scrollback: 10})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	reader := surf.Reader(def)
	ctl := surf.Controller(def)
	ctl.SetBufferSize(console.PageMain, 6, 6)
	surf.ApplyVT([]byte("1\r\n2\r\n3\r\n4\r\n5\r\n6\r\n"))

	info := reader.BufferInfo()
	if info.WindowOrigin.Y == 0 {
		t.Fatalf("window origin = 0 after the buffer filled, want the live origin")
	}
	live := int(info.WindowOrigin.Y)

	ctl.SetWindowOrigin(console.PageMain, 0)
	if info := reader.BufferInfo(); info.WindowOrigin.Y != 0 {
		t.Fatalf("window origin = %d, want 0", info.WindowOrigin.Y)
	}
	cells := reader.ReadCells(console.Rect{Left: 0, Top: 0, Right: 0, Bottom: 0})
	if len(cells) != 1 || cells[0].Rune == 0 || cells[0].Rune == ' ' {
		t.Fatalf("buffer row 0 = %+v, want content from history", cells)
	}
	seq := surf.RenderVT(console.PageMain, console.Rect{Left: 0, Top: 0, Right: 5, Bottom: 0}, def)
	if !bytes.Contains(seq, []byte(string(rune(cells[0].Rune)))) {
		t.Fatalf("RenderVT window row 0 missing %q: %q", string(rune(cells[0].Rune)), seq)
	}

	ctl.SetWindowOrigin(console.PageMain, 100)
	if info := reader.BufferInfo(); int(info.WindowOrigin.Y) != live {
		t.Fatalf("clamped window origin = %d, want %d", info.WindowOrigin.Y, live)
	}
}

// TestSurfaceControllerWideBuffer pins a console buffer wider than the window: writes beyond the
// window stay readable by buffer coordinates and the reported size carries the buffer width.
func TestSurfaceControllerWideBuffer(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 6, Rows: 3})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	reader := surf.Reader(def)
	ctl := surf.Controller(def)
	ctl.SetBufferSize(console.PageMain, 9, 3)
	if info := reader.BufferInfo(); info.Size.X != 9 || info.WindowSize.X != 6 {
		t.Fatalf("size %d window %d, want buffer 9 window 6", info.Size.X, info.WindowSize.X)
	}
	rect, n := ctl.FillChars(console.PageMain, console.Coord{X: 7, Y: 1}, 'q', 1, 1)
	if n != 1 || rect != (console.Rect{Left: 7, Top: 1, Right: 7, Bottom: 1}) {
		t.Fatalf("fill rect=%+v n=%d", rect, n)
	}
	if cells := reader.ReadCells(console.Rect{Left: 7, Top: 1, Right: 7, Bottom: 1}); len(cells) != 1 || cells[0].Rune != 'q' {
		t.Fatalf("right cell = %+v, want q", cells)
	}
	if cells := reader.ReadCells(console.Rect{Left: 0, Top: 0, Right: 0, Bottom: 0}); len(cells) != 1 || cells[0].Rune == 'q' {
		t.Fatalf("viewport cell = %+v, want blank", cells)
	}
}

// TestSurfaceControllerWindowColumnChangeKeepsOverflow pins that growing the window surfaces
// buffer columns parked beyond it, and shrinking parks them again.
func TestSurfaceControllerWindowColumnChangeKeepsOverflow(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 6, Rows: 3})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	reader := surf.Reader(def)
	ctl := surf.Controller(def)
	ctl.SetBufferSize(console.PageMain, 9, 3)
	ctl.FillChars(console.PageMain, console.Coord{X: 7, Y: 1}, 'q', 1, 1)

	ctl.ResizeWindow(8, 3)
	rs := NewRenderState(surf)
	rs.Update()
	if rs.Columns() != 8 {
		t.Fatalf("render columns = %d, want 8", rs.Columns())
	}
	if c := rs.Cell(1, 7); c.C != 'q' {
		t.Fatalf("grow did not surface the parked column: %+v", c)
	}
	if cells := reader.ReadCells(console.Rect{Left: 7, Top: 1, Right: 7, Bottom: 1}); len(cells) != 1 || cells[0].Rune != 'q' {
		t.Fatalf("readback after grow = %+v, want q", cells)
	}

	ctl.ResizeWindow(5, 3)
	if cells := reader.ReadCells(console.Rect{Left: 7, Top: 1, Right: 7, Bottom: 1}); len(cells) != 1 || cells[0].Rune != 'q' {
		t.Fatalf("readback after shrink = %+v, want q", cells)
	}
}

// TestSurfaceControllerWindowGrowPastBufferKeepsOverflow pins that growing the window beyond the
// console buffer width still surfaces parked columns instead of reflowing them away.
func TestSurfaceControllerWindowGrowPastBufferKeepsOverflow(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 6, Rows: 3})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	reader := surf.Reader(def)
	ctl := surf.Controller(def)
	ctl.SetBufferSize(console.PageMain, 9, 3)
	ctl.FillChars(console.PageMain, console.Coord{X: 7, Y: 1}, 'q', 1, 1)

	ctl.ResizeWindow(10, 3)
	rs := NewRenderState(surf)
	rs.Update()
	if c := rs.Cell(1, 7); c.C != 'q' {
		t.Fatalf("grow past the buffer dropped the parked column: %+v", c)
	}
	if cells := reader.ReadCells(console.Rect{Left: 7, Top: 1, Right: 7, Bottom: 1}); len(cells) != 1 || cells[0].Rune != 'q' {
		t.Fatalf("readback after grow = %+v, want q", cells)
	}
}

// TestSurfaceControllerRightColumnsFollowScroll pins that sparse right columns keep their buffer
// coordinates when the window scrolls into the buffer.
func TestSurfaceControllerRightColumnsFollowScroll(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 6, Rows: 3, Scrollback: 10})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	reader := surf.Reader(def)
	ctl := surf.Controller(def)
	ctl.SetBufferSize(console.PageMain, 9, 8)
	ctl.FillChars(console.PageMain, console.Coord{X: 7, Y: 1}, 'q', 1, 1)
	ctl.FillChars(console.PageMain, console.Coord{X: 7, Y: 5}, 'r', 1, 1)

	ctl.SetWindowOrigin(console.PageMain, 2)
	for y, want := range map[int]uint16{1: 'q', 5: 'r'} {
		if cells := reader.ReadCells(console.Rect{Left: 7, Top: int16(y), Right: 7, Bottom: int16(y)}); len(cells) != 1 || cells[0].Rune != want {
			t.Fatalf("buffer row %d after scroll = %+v, want %c", y, cells, want)
		}
	}

	// A deeper scroll parks the first cell in history and brings the second to the viewport top.
	ctl.SetWindowOrigin(console.PageMain, 5)
	for y, want := range map[int]uint16{1: 'q', 5: 'r'} {
		if cells := reader.ReadCells(console.Rect{Left: 7, Top: int16(y), Right: 7, Bottom: int16(y)}); len(cells) != 1 || cells[0].Rune != want {
			t.Fatalf("buffer row %d after deep scroll = %+v, want %c", y, cells, want)
		}
	}
}

// TestSurfaceControllerWriteCells pins CHAR_INFO block writes and wide pairing in buffer coords.
func TestSurfaceControllerWriteCells(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 6, Rows: 3})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	reader := surf.Reader(def)
	ctl := surf.Controller(def)
	ctl.SetBufferSize(console.PageMain, 8, 6)

	cells := []console.Cell{
		{Rune: 'a', Attr: def},
		{Rune: '中', Attr: def | console.CommonLvbLeadingByte},
		{Rune: '中', Attr: def | console.CommonLvbTrailingByte},
		{Rune: 'z', Attr: 0x0A},
	}
	if r := ctl.WriteCells(console.PageMain, console.Coord{X: 0, Y: 4}, cells, 4); r != (console.Rect{Left: 0, Top: 4, Right: 3, Bottom: 4}) {
		t.Fatalf("WriteCells rect = %+v", r)
	}
	got := reader.ReadCells(console.Rect{Left: 0, Top: 4, Right: 3, Bottom: 4})
	if len(got) != 4 {
		t.Fatalf("cells = %d, want 4", len(got))
	}
	if got[0].Rune != 'a' || got[3].Rune != 'z' || got[3].Attr != 0x0A {
		t.Fatalf("cells = %+v", got)
	}
	if got[1].Rune != '中' || got[1].Attr&console.CommonLvbLeadingByte == 0 {
		t.Fatalf("wide lead = %+v", got[1])
	}
	if got[2].Rune != '中' || got[2].Attr&console.CommonLvbTrailingByte == 0 {
		t.Fatalf("wide tail = %+v", got[2])
	}
}

// TestSurfaceControllerWindowOriginChunkedScroll pins large ScrollPosition moves: the window
// walks down in viewport-sized chunks so archived buffer rows are not cleared.
func TestSurfaceControllerWindowOriginChunkedScroll(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 6, Rows: 3, Scrollback: 20})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	reader := surf.Reader(def)
	ctl := surf.Controller(def)
	ctl.SetBufferSize(console.PageMain, 6, 20)
	cells := make([]console.Cell, 20)
	for i := range cells {
		cells[i] = console.Cell{Rune: uint16('a' + i), Attr: def}
	}
	ctl.WriteCells(console.PageMain, console.Coord{X: 0, Y: 0}, cells, 1)

	ctl.SetWindowOrigin(console.PageMain, 15)
	if info := reader.BufferInfo(); info.WindowOrigin.Y != 15 {
		t.Fatalf("window origin = %d, want 15", info.WindowOrigin.Y)
	}
	for y := range 15 {
		got := reader.ReadCells(console.Rect{Left: 0, Top: int16(y), Right: 0, Bottom: int16(y)})
		if len(got) != 1 || got[0].Rune != uint16('a'+y) {
			t.Fatalf("buffer row %d = %+v, want %q", y, got, string(rune('a'+y)))
		}
	}
}
