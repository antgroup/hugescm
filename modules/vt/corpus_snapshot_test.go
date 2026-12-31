package vt

import "testing"

// corpus_snapshot_test.go — every committed corpus vector must survive the
// exact binary state snapshot and rebuild the same screen, history, modes and
// cursor. The VT replay blob (StateSnapshot) is intentionally not used here:
// it is a visual replay and drops row flags such as soft wrap.

func TestCorpusStateSnapshotRoundTrip(t *testing.T) {
	for _, v := range corpusVectors(t) {
		t.Run(v.file, func(t *testing.T) {
			source := stateSurface(t, corpusCols, corpusRows, corpusScrollback)
			source.Inject(v.bytes)
			blob, ok := source.StateSnapshotBinary()
			if !ok {
				t.Fatal("binary state unavailable")
			}
			cols, rows := source.Dims()
			dest := stateSurface(t, cols, rows, corpusScrollback)
			if err := dest.ApplyStateBinary(blob); err != nil {
				t.Fatalf("apply binary state: %v", err)
			}
			if source.ModeBits() != dest.ModeBits() {
				t.Fatalf("modes want=%#x got=%#x", source.ModeBits(), dest.ModeBits())
			}
			if source.HistorySize() != dest.HistorySize() {
				t.Fatalf("history want=%d got=%d", source.HistorySize(), dest.HistorySize())
			}
			offsets := []int{0}
			if history := source.HistorySize(); history > 0 {
				offsets = append(offsets, 1, history/2, history)
			}
			for _, offset := range offsets {
				compareCorpusView(t, source, dest, offset)
			}
		})
	}
}

// compareCorpusView compares the rebuilt surface with the source. A blank
// cell's foreground is not part of the visual contract (it paints a space), and
// the binary snapshot drops it; written cells compare every attribute.
func compareCorpusView(t *testing.T, want, got *Surface, offset int) {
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
			if a.C != b.C || a.BG != b.BG || a.UnderlineColor != b.UnderlineColor ||
				a.Flags != b.Flags || a.Wide != b.Wide {
				t.Fatalf("offset %d cell %d,%d want=%+v got=%+v", offset, line, col, a, b)
			}
			if a.C != 0 && a.FG != b.FG {
				t.Fatalf("offset %d cell %d,%d fg want=%+v got=%+v", offset, line, col, a.FG, b.FG)
			}
		}
	}
	if wantView.CursorVisible() != gotView.CursorVisible() || wantView.CursorShape() != gotView.CursorShape() {
		t.Fatalf("offset %d cursor visible/shape want=%v/%v got=%v/%v", offset, wantView.CursorVisible(), gotView.CursorShape(), gotView.CursorVisible(), gotView.CursorShape())
	}
	wantLine, wantCol := wantView.Cursor()
	gotLine, gotCol := gotView.Cursor()
	if offset == 0 && (wantLine != gotLine || wantCol != gotCol) {
		t.Fatalf("cursor want=%d,%d got=%d,%d", wantLine, wantCol, gotLine, gotCol)
	}
}
