package vt

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/console"
)

// TestSurfaceConsoleReader pins the Win32 read face over the terminal model: cells, cursor, pen, alt.
func TestSurfaceConsoleReader(t *testing.T) {
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 6, Rows: 3})
	if err != nil {
		t.Fatal(err)
	}
	const def = console.Attr(0x07)
	reader := surf.Reader(def)
	if reader.AltActive() {
		t.Fatal("fresh surface reports alt")
	}

	surf.ApplyVT([]byte("ab\x1b[31m中\x1b[0m\r\nxy"))
	cells := reader.ReadCells(console.Rect{Left: 0, Top: 0, Right: 5, Bottom: 2})
	if len(cells) != 18 {
		t.Fatalf("cells = %d, want 18", len(cells))
	}
	want := []console.Cell{
		{Rune: 'a', Attr: def},
		{Rune: 'b', Attr: def},
		{Rune: '中', Attr: 0x0104},
		{Rune: '中', Attr: 0x0204},
		{Rune: 0, Attr: def},
		{Rune: 0, Attr: def},
		{Rune: 'x', Attr: def},
		{Rune: 'y', Attr: def},
	}
	for i, w := range want {
		if cells[i] != w {
			t.Fatalf("cell %d = %+v, want %+v", i, cells[i], w)
		}
	}

	info := reader.BufferInfo()
	if info.Size != (console.Coord{X: 6, Y: 3}) || info.WindowSize != info.Size {
		t.Fatalf("info size = %+v window = %+v", info.Size, info.WindowSize)
	}
	if info.Cursor != (console.Coord{X: 2, Y: 1}) {
		t.Fatalf("cursor = %+v, want (2,1)", info.Cursor)
	}
	if info.Attributes != def {
		t.Fatalf("attributes = %#04x, want %#04x", info.Attributes, def)
	}
	if info.Alt {
		t.Fatal("info reports alt on the main page")
	}

	surf.ApplyVT([]byte("\x1b[?1049h"))
	if !reader.AltActive() || !reader.BufferInfo().Alt {
		t.Fatal("alt entry not reflected in the read face")
	}
	if got := reader.ReadCells(console.Rect{Left: 0, Top: 0, Right: 0, Bottom: 0}); got[0].Rune != 0 {
		t.Fatalf("alt page cell = %+v, want blank", got[0])
	}

	// Parked writes land on the addressed page only.
	surf.ApplyVTTo(console.PageMain, []byte("\x1b[1;1Hhidden"))
	main := reader.ReadCellsFrom(console.PageMain, console.Rect{Left: 0, Top: 0, Right: 5, Bottom: 0})
	if main[0].Rune != 'h' || main[5].Rune != 'n' {
		t.Fatalf("parked main row = %+v, want \"hidden\"", main)
	}
	visible := reader.ReadCells(console.Rect{Left: 0, Top: 0, Right: 5, Bottom: 0})
	if visible[0].Rune != 0 {
		t.Fatalf("visible alt changed by a parked write: %+v", visible)
	}
	if info := reader.BufferInfoFor(console.PageAlt); !info.Alt {
		t.Fatal("BufferInfoFor(PageAlt) lost the alt flag")
	}

	// The active page takes the normal path.
	surf.ApplyVTTo(console.PageAlt, []byte("\x1b[2;1Hlive"))
	if got := reader.ReadCells(console.Rect{Left: 0, Top: 1, Right: 3, Bottom: 1}); got[0].Rune != 'l' {
		t.Fatalf("active alt row = %+v, want live", got)
	}
}
