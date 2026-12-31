package vt

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

func rowRunes(row []grid.RenderCell) string {
	out := make([]rune, 0, len(row))
	for _, c := range row {
		if c.C != 0 {
			out = append(out, c.C)
		}
	}
	return string(out)
}

func TestRenderStateAboveRow(t *testing.T) {
	s := newTestSurface(t, 20, 4)
	fillScrollback(t, s, 20)
	hist := s.HistorySize()
	if hist < 2 {
		t.Fatalf("history = %d, want >= 2", hist)
	}
	rs := s.NewRenderState()
	s.ScrollToOffset(2)
	rs.Update()
	aboveTwo := rowRunes(rs.AboveRow())
	if aboveTwo == "" || aboveTwo == rowRunes(rs.Row(0)) {
		t.Fatalf("offset 2 above row = %q (row0 %q)", aboveTwo, rowRunes(rs.Row(0)))
	}
	s.ScrollToOffset(3)
	rs.Update()
	if got := rowRunes(rs.Row(0)); got != aboveTwo {
		t.Fatalf("offset 3 row0 = %q, want offset 2 above row %q", got, aboveTwo)
	}
	s.ScrollToOffset(hist)
	rs.Update()
	if rs.AboveRow() != nil {
		t.Fatal("top offset must have no above row")
	}
	// Alt screen has no scrollback pull.
	s.Inject([]byte("\x1b[?1049h"))
	rs.Update()
	if rs.AboveRow() != nil {
		t.Fatal("alt screen must have no above row")
	}
}
