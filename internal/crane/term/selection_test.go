package term

// selection_test.go pins the glyph-atomic selection span and the
// selection wash radius rule.

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt"
)

// TestSelSpanForGlyphAtomic checks the glyph-atomic selection edges.
func TestSelSpanForGlyphAtomic(t *testing.T) {
	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 40, Rows: 4, Scrollback: 50})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	// Row 0: 香(col 0 wide lead, col 1 spacer) 香(col 2, 3) X(col 4).
	surf.Inject([]byte("香香X\r\n"))
	rs := surf.NewRenderState()
	rs.Update()
	if c := rs.Cell(0, 0); !c.IsWide() || !rs.Cell(0, 1).IsSpacer() {
		t.Fatalf("fixture: row0 is not the wide/wide/X shape (wide=%v spacer=%v)", c.IsWide(), rs.Cell(0, 1).IsSpacer())
	}

	// An edge landing mid-glyph snaps outward onto the pair: the left
	// edge on the col-1 spacer pulls in the lead, the right edge on the
	// col-2 lead pulls in its spacer → the wash covers [0,3] whole.
	lo, hi := SelSpanFor(rs, 0, rs.Columns(), &vt.ViewportSelection{StartLine: 0, StartCol: 1, EndLine: 0, EndCol: 2})
	if lo != 0 || hi != 3 {
		t.Errorf("mid-glyph edges = [%d,%d], want [0,3] (glyph-atomic)", lo, hi)
	}

	// Edges already on cell boundaries ride untouched.
	lo, hi = SelSpanFor(rs, 0, rs.Columns(), &vt.ViewportSelection{StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 4})
	if lo != 0 || hi != 4 {
		t.Errorf("clean edges = [%d,%d], want [0,4]", lo, hi)
	}

	// Block keeps the column bounds every row; out-of-range lines and a
	// nil selection are none.
	lo, hi = SelSpanFor(rs, 1, rs.Columns(), &vt.ViewportSelection{StartLine: 0, StartCol: 2, EndLine: 2, EndCol: 2, IsBlock: true})
	if lo != 2 || hi != 2 {
		t.Errorf("block row 1 = [%d,%d], want [2,2]", lo, hi)
	}
	if lo, hi := SelSpanFor(rs, 3, rs.Columns(), &vt.ViewportSelection{StartLine: 0, StartCol: 0, EndLine: 0, EndCol: 4}); lo >= 0 {
		t.Errorf("out-of-range line returned [%d,%d], want none", lo, hi)
	}
	if lo, hi := SelSpanFor(rs, 0, rs.Columns(), nil); lo >= 0 {
		t.Errorf("nil selection returned [%d,%d], want none", lo, hi)
	}
}

// TestSelRowRadiiCraneRule rounds only genuinely exposed corners.
func TestSelRowRadiiCraneRule(t *testing.T) {
	const rr = 4.5
	// Interior row of a straight run: all four corners pinned square.
	if got := SelRowRadii(0, 39, 0, 39, 0, 39, rr); got != [4]float32{} {
		t.Errorf("interior row = %v, want all square", got)
	}
	// The run's first row: rounded top, square bottom (continues down).
	if got := SelRowRadii(-1, -1, 0, 39, 0, 39, rr); got != [4]float32{rr, rr, 0, 0} {
		t.Errorf("first row = %v, want [rr, rr, 0, 0]", got)
	}
	// The run's last row: rounded bottom, square top.
	if got := SelRowRadii(0, 39, 0, 39, -1, -1, rr); got != [4]float32{0, 0, rr, rr} {
		t.Errorf("last row = %v, want [0, 0, rr, rr]", got)
	}
	// A one-row selection: all four exposed.
	if got := SelRowRadii(-1, -1, 3, 9, -1, -1, rr); got != [4]float32{rr, rr, rr, rr} {
		t.Errorf("single row = %v, want all rounded", got)
	}
	// A width step rounds only the exposed side.
	if got := SelRowRadii(0, 10, 5, 39, 0, 39, rr); got != [4]float32{0, rr, 0, 0} {
		t.Errorf("width-step row = %v, want [0, rr (top-right exposed), 0, 0]", got)
	}
}
