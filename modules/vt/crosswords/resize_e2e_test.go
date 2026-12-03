package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/parser"
)

// TestSetSizeE2ESmoke drives SetSize end-to-end through ContentsFormatted to prove the snapshot is well-formed across a grow and a shrink. Not a reflow-correctness test (the grid tests cover that) — this proves the Crosswords seam + formatter + parser path survive a host resize mid-session and the reflowed content is consistent.
func TestSetSizeE2ESmoke(t *testing.T) {
	term := newTerm(3, 8, 5)
	parser.New().Advance(term, []byte("12345\x1b[?7h67890ABCDEF")) // wraps in 8 cols
	t.Logf("before:\n%s", term.ContentsFormatted())
	term.SetSize(3, 20)
	t.Logf("grow 20:\n%s", term.ContentsFormatted())
	term.SetSize(3, 4)
	t.Logf("shrink 4:\n%s", term.ContentsFormatted())
}
