package crosswords

import (
	"encoding/base64"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// TestApplyVTToParkedDropsGraphics pins the parked-page rule: console buffers carry cells only, so
// image lanes parse without touching the visible screen's graphics ledger.
func TestApplyVTToParkedDropsGraphics(t *testing.T) {
	term := New(4, 20, 10, CursorShapeBlock)
	payload := stateNGraphicPNG(t, 1, 1)
	seq := []byte("\x1b]1337;File=inline=1;width=1;height=1:" + base64.StdEncoding.EncodeToString(payload) + "\x1b\\")

	term.ApplyVTTo(grid.PageAlt, seq)
	if len(term.graphics) != 0 || len(term.inactiveGraphicsScreen.graphics) != 0 {
		t.Fatalf("parked graphics leaked: active=%d parked=%d", len(term.graphics), len(term.inactiveGraphicsScreen.graphics))
	}

	// The live stream still accepts the same sequence.
	feed(term, string(seq))
	if len(term.graphics) != 1 {
		t.Fatalf("live placements = %d, want 1", len(term.graphics))
	}
}

// TestAPIPageGraphicsIsolation pins that a visible console buffer accepts no graphics and that
// switching pages never leaks the VT screen's or another buffer's images.
func TestAPIPageGraphicsIsolation(t *testing.T) {
	term := New(4, 20, 10, CursorShapeBlock)
	payload := stateNGraphicPNG(t, 1, 1)
	seq := []byte("\x1b]1337;File=inline=1;width=1;height=1:" + base64.StdEncoding.EncodeToString(payload) + "\x1b\\")

	feed(term, string(seq))
	if len(term.graphics) != 1 {
		t.Fatalf("primary placements = %d, want 1", len(term.graphics))
	}
	page, ok := term.NewPage()
	if !ok {
		t.Fatal("NewPage refused")
	}
	if !term.ActivatePage(page) {
		t.Fatal("ActivatePage refused")
	}
	if len(term.graphics) != 0 {
		t.Fatalf("API page inherited %d placements", len(term.graphics))
	}
	feed(term, string(seq))
	if len(term.graphics) != 0 || len(term.kittyImages) != 0 {
		t.Fatalf("API page accepted graphics: placements=%d kitty=%d", len(term.graphics), len(term.kittyImages))
	}
	other, _ := term.NewPage()
	if !term.ActivatePage(other) {
		t.Fatal("ActivatePage refused")
	}
	if len(term.graphics) != 0 {
		t.Fatalf("second API page inherited %d placements", len(term.graphics))
	}
	if !term.ActivatePage(page) || !term.ActivatePage(grid.PageMain) {
		t.Fatal("page switch refused")
	}
	if len(term.graphics) != 1 {
		t.Fatalf("primary placements after switches = %d, want 1", len(term.graphics))
	}
}

// TestAPIPageRISStaysOnPage pins that RIS in a visible console buffer resets that buffer alone
// instead of switching back to the primary screen.
func TestAPIPageRISStaysOnPage(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "MAIN")
	page, ok := term.NewPage()
	if !ok || !term.ActivatePage(page) {
		t.Fatal("API page activation refused")
	}
	feed(term, "PAGE\x1bc")
	if term.ActivePage() != page {
		t.Fatalf("RIS moved the active page to %d, want %d", term.ActivePage(), page)
	}
	if c := term.Grid().Row(0).At(0); c.Char() != 0 && c.Char() != ' ' {
		t.Fatalf("API page row 0 after RIS = %q, want blank", c.Char())
	}
	if !term.ActivatePage(grid.PageMain) {
		t.Fatal("return to main refused")
	}
	assertRow(t, term, 0, "MAIN", "primary screen after API RIS")
}
