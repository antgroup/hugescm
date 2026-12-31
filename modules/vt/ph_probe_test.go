package vt

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// TestPlaceholderCellModel pins the vt-side model the kitty U=1 virtual placement decoder consumes: a placeholder run cell is ONE column carrying U+10EEEE itself, its combining marks (row/col/id encoding) land as zerowidth extras, SGR 58 rides UnderlineColor, and the composition's SGR lands on Fg — while text after the run stays a plain styled cell.
func TestPlaceholderCellModel(t *testing.T) {
	s := newTestSurface(t, 12, 4)
	rs := s.NewRenderState()
	payload := "\x1b[38:2::0:1:2m\x1b[58:2::0:0:5m\x1b[4m" +
		"\U0010EEEÈ̍҃" +
		"\U0010EEEE̅̀" +
		"XY"
	s.Inject([]byte(payload))
	rs.Update()

	// The two placeholder cells: U+10EEEE + its marks as zerowidth extras, SGR 58's color on UnderlineColor, and the cursor template's fg/bg riding through so the decoder can read the encoded coordinates.
	for _, col := range []int{0, 1} {
		c := rs.Cell(0, col)
		if c.C != 0x10EEEE {
			t.Fatalf("cell(0,%d) C=%U want U+10EEEE", col, c.C)
		}
		if c.Extra == nil || len([]rune(c.Extra.ZeroWidth)) == 0 {
			t.Fatalf("cell(0,%d) lost its zerowidth marks (Extra=%v)", col, c.Extra)
		}
		if c.UnderlineColor.Kind() == 0 {
			t.Fatalf("cell(0,%d) UnderlineColor unresolved (want the SGR 58 RGB)", col)
		}
		if c.FG.Kind() == 0 {
			t.Fatalf("cell(0,%d) FG unresolved (want the SGR 38 RGB)", col)
		}
		if c.Flags&grid.FlagUnderline == 0 {
			t.Fatalf("cell(0,%d) lost SGR 4 (underline flag)", col)
		}
	}
	// Placeholder run cells are single-width — the run-joiner widens nothing.
	if w := rs.Cell(0, 0).Wide; w != 0 {
		t.Fatalf("placeholder cell wide=%d, want narrow (0)", w)
	}
	// The trailing text: 2 columns (X at 2, Y at 3), plain zerowidth-free.
	if c := rs.Cell(0, 2); c.C != 'X' || c.Extra != nil {
		t.Fatalf("cell(0,2) C=%q extra=%v want plain X", c.C, c.Extra)
	}
	if c := rs.Cell(0, 3); c.C != 'Y' {
		t.Fatalf("cell(0,3) C=%q want Y", c.C)
	}
	// After the run the SGR state must not reach undeclared cells.
	if c := rs.Cell(0, 4); c.C != 0 || c.FG.Kind() != 0 {
		t.Fatalf("cell(0,4) C=%U fg-kind=%d, want untouched default", c.C, c.FG.Kind())
	}
}
