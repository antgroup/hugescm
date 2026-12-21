package vt

import (
	"strings"
	"testing"
)

// TestStateSnapshotAtGround pins the barrier attach uses: a dump is only offered between sequences, and
// replaying it into a fresh Surface reproduces the grid once the live remainder arrives.
func TestStateSnapshotAtGround(t *testing.T) {
	src := newTestSurface(t, 80, 24)
	src.Inject([]byte("hello\x1b[3"))
	if src.ParserAtGround() {
		t.Fatal("a split CSI must not report ground")
	}
	if _, _, _, ok := src.StateSnapshotAtGround(); ok {
		t.Fatal("state snapshot was offered mid-sequence")
	}

	src.Inject([]byte("1mX"))
	if !src.ParserAtGround() {
		t.Fatal("completed CSI must report ground")
	}
	blob, cols, rows, ok := src.StateSnapshotAtGround()
	if !ok {
		t.Fatal("state snapshot refused at ground")
	}
	if cols != 80 || rows != 24 {
		t.Fatalf("size=%dx%d want 80x24", cols, rows)
	}

	dst := newTestSurface(t, 80, 24)
	dst.Inject(blob)
	assertSameGrid(t, src, dst)
}

// TestStateSnapshotAtGroundIncludesSyncTail pins the ?2026 case: buffered-but-unparsed bytes are appended
// to the dump so the receiver resumes from the same byte stream.
func TestStateSnapshotAtGroundIncludesSyncTail(t *testing.T) {
	src := newTestSurface(t, 80, 24)
	src.Inject([]byte("\x1b[?2026h"))
	src.Inject([]byte("abc"))
	if !src.ParserAtGround() {
		t.Fatal("a buffered synchronized update still leaves the parser at ground")
	}
	blob, _, _, ok := src.StateSnapshotAtGround()
	if !ok {
		t.Fatal("state snapshot refused with a sync tail")
	}
	if !strings.HasSuffix(string(blob), "abc") {
		t.Fatalf("sync tail missing from dump: %q", blob)
	}

	dst := newTestSurface(t, 80, 24)
	dst.Inject(blob)
	src.Inject([]byte("\x1b[?2026l")) // flush the buffered frame on the source
	assertSameGrid(t, src, dst)
}

func assertSameGrid(t *testing.T, want, got *Surface) {
	t.Helper()
	wv, gv := want.NewRenderState(), got.NewRenderState()
	wv.Update()
	gv.Update()
	if wv.Columns() != gv.Columns() || wv.Lines() != gv.Lines() {
		t.Fatalf("size client=%dx%d server=%dx%d", gv.Columns(), gv.Lines(), wv.Columns(), wv.Lines())
	}
	for line := 0; line < wv.Lines(); line++ {
		for col := 0; col < wv.Columns(); col++ {
			a, b := wv.Cell(line, col), gv.Cell(line, col)
			if a.C != b.C || a.FG != b.FG || a.BG != b.BG ||
				a.UnderlineColor != b.UnderlineColor || a.Flags != b.Flags || a.Wide != b.Wide {
				t.Fatalf("cell %d,%d: client=%+v server=%+v", line, col, b, a)
			}
		}
	}
}
