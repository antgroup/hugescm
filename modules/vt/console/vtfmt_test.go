package console

import (
	"bytes"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// TestRenderRectEmitsHyperlink pins OSC 8 in the model→wire repaint: linked runs open before the
// glyph, close over a plain cell, reopen for the next link, and close at the end of the rect.
func TestRenderRectEmitsHyperlink(t *testing.T) {
	g := grid.New(2, 4, 0)
	hl := grid.NewHyperlink(nil, "https://example.com")
	hl2 := grid.NewHyperlink(nil, "https://example.org")
	id := g.ExtrasAlloc(grid.CellExtra{Hyperlink: &hl})
	id2 := g.ExtrasAlloc(grid.CellExtra{Hyperlink: &hl2})
	g.Row(0).Put(0, grid.MakeCell('a', 0, id, grid.FlagHyperlink, grid.WideNarrow))
	g.Row(0).Put(1, grid.MakeCell('b', 0, 0, 0, grid.WideNarrow))
	g.Row(0).Put(2, grid.MakeCell('c', 0, id2, grid.FlagHyperlink, grid.WideNarrow))

	seq := RenderRect(g, Rect{Left: 0, Top: 0, Right: 3, Bottom: 1}, Attr(0x07))
	open := "\x1b]8;id=" + hl.ID() + ";https://example.com\x1b\\"
	open2 := "\x1b]8;id=" + hl2.ID() + ";https://example.org\x1b\\"
	closeLink := "\x1b]8;;\x1b\\"
	for _, want := range []string{open, open2} {
		if !bytes.Contains(seq, []byte(want)) {
			t.Fatalf("repaint missing %q: %q", want, seq)
		}
	}
	if n := bytes.Count(seq, []byte(closeLink)); n != 2 {
		t.Fatalf("repaint close count = %d, want 2 (one per link): %q", n, seq)
	}
	if bytes.Index(seq, []byte(open)) > bytes.Index(seq, []byte(open2)) {
		t.Fatalf("links emitted out of order: %q", seq)
	}
	if last, lastOpen := bytes.LastIndex(seq, []byte(closeLink)), bytes.LastIndex(seq, []byte(open2)); last < lastOpen {
		t.Fatalf("repaint left the last hyperlink open: %q", seq)
	}
}
