package vt

import (
	"fmt"
	"testing"
)

func stateSurface(t *testing.T, cols, rows, scrollback int) *Surface {
	t.Helper()
	surface, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: uint16(cols), Rows: uint16(rows), Scrollback: scrollback})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	return surface
}

func stateCorpus() string {
	var b []byte
	for i := 1; i <= 70; i++ {
		b = append(b, fmt.Sprintf("line-%02d 中 é\r\n", i)...)
	}
	b = append(b, "\x1b[31mred\x1b[0m \x1b[1;44mbold-blue\x1b[0m\r\n"...)
	b = append(b, "\x1b[3g\x1b[1;5H\x1bH\x1b[1;1Ha\tb\r\n"...)
	b = append(b, "\x1b(0qm\x1b(B\r\n"...)
	b = append(b, "\x1b]4;1;rgb:11/22/33\x1b\\"...)
	b = append(b, "\x1b[?1000h\x1b[?1006h\x1b[?2004h\x1b[?1004h\x1b[?7l"...)
	b = append(b, "\x1b[5;10r\x1b[?6h\x1b[2;3Hregion\x1b[?6l"...)
	b = append(b, "\x1b[5 q\x1b[?25h"...)
	b = append(b, "\x1b[?1049hALT\r\nSCREEN\x1b[?1049l"...)
	b = append(b, "\x1b[3;7Htail"...)
	return string(b)
}

func compareView(t *testing.T, want, got *Surface, offset int) {
	t.Helper()
	want.ScrollToOffset(offset)
	got.ScrollToOffset(offset)
	wantView := want.NewRenderState()
	gotView := got.NewRenderState()
	wantView.Update()
	gotView.Update()
	if wantView.Columns() != gotView.Columns() || wantView.Lines() != gotView.Lines() {
		t.Fatalf("offset %d size want=%dx%d got=%dx%d", offset, wantView.Columns(), wantView.Lines(), gotView.Columns(), gotView.Lines())
	}
	for line := 0; line < wantView.Lines(); line++ {
		for col := 0; col < wantView.Columns(); col++ {
			a := wantView.Cell(line, col)
			b := gotView.Cell(line, col)
			if a.C != b.C || a.FG != b.FG || a.BG != b.BG || a.UnderlineColor != b.UnderlineColor ||
				a.Flags != b.Flags || a.Wide != b.Wide {
				t.Fatalf("offset %d cell %d,%d want=%+v got=%+v", offset, line, col, a, b)
			}
		}
	}
	if wantView.CursorVisible() != gotView.CursorVisible() || wantView.CursorShape() != gotView.CursorShape() {
		t.Fatalf("offset %d cursor visible/shape want=%v/%v got=%v/%v", offset, wantView.CursorVisible(), wantView.CursorShape(), gotView.CursorVisible(), gotView.CursorShape())
	}
	wantLine, wantCol := wantView.Cursor()
	gotLine, gotCol := gotView.Cursor()
	if offset == 0 && (wantLine != gotLine || wantCol != gotCol) {
		t.Fatalf("cursor want=%d,%d got=%d,%d", wantLine, wantCol, gotLine, gotCol)
	}
}

func assertStateRoundTrip(t *testing.T, source *Surface) {
	t.Helper()
	blob := source.StateSnapshot()
	if len(blob) == 0 {
		t.Fatal("empty state snapshot")
	}
	cols, rows := source.Dims()
	dest := stateSurface(t, cols, rows, 10000)
	dest.Inject(blob)
	if source.ModeBits() != dest.ModeBits() {
		t.Fatalf("modes want=%#x got=%#x", source.ModeBits(), dest.ModeBits())
	}
	if source.HistorySize() != dest.HistorySize() {
		t.Fatalf("history want=%d got=%d", source.HistorySize(), dest.HistorySize())
	}
	history := source.HistorySize()
	offsets := []int{0}
	for _, offset := range []int{1, 5, history / 2, history} {
		if offset > 0 && offset <= history {
			offsets = append(offsets, offset)
		}
	}
	for _, offset := range offsets {
		compareView(t, source, dest, offset)
	}
}

func TestStateSnapshotRoundTrip(t *testing.T) {
	source := stateSurface(t, 100, 30, 1000)
	source.Inject([]byte(stateCorpus()))
	assertStateRoundTrip(t, source)
}

func TestStateSnapshotAltActive(t *testing.T) {
	source := stateSurface(t, 80, 24, 1000)
	source.Inject([]byte("main-1\r\nmain-2\r\n"))
	source.Inject([]byte("\x1b[?1049hALT-A\r\nALT-B\x1b[5;6H"))
	assertStateRoundTrip(t, source)
}

func TestStateSnapshotMinimal(t *testing.T) {
	source := stateSurface(t, 20, 5, 100)
	source.Inject([]byte("hi"))
	assertStateRoundTrip(t, source)
}
