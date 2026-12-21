package serow

import (
	"image/color"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

// inkPixels counts the pixels inside r that differ visibly from the
// region's dominant color, telling a painted glyph or wash from the bare
// paper it sits on.
func inkPixels(tr *ui.Tester, r ui.Rect) int {
	img := tr.Image()
	x0, y0 := int(math.Round(float64(r.X))), int(math.Round(float64(r.Y)))
	w, h := int(math.Round(float64(r.W))), int(math.Round(float64(r.H)))
	counts := map[color.RGBA]int{}
	for y := y0; y < y0+h; y++ {
		for x := x0; x < x0+w; x++ {
			if x < 0 || y < 0 || x >= img.Bounds().Dx() || y >= img.Bounds().Dy() {
				continue
			}
			counts[img.RGBAAt(x, y)]++
		}
	}
	var base color.RGBA
	best := -1
	for c, n := range counts {
		if n > best {
			base, best = c, n
		}
	}
	ink := 0
	for c, n := range counts {
		if c == base {
			continue
		}
		d := abs(int(c.R)-int(base.R)) + abs(int(c.G)-int(base.G)) + abs(int(c.B)-int(base.B))
		if d > 6 {
			ink += n
		}
	}
	return ink
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// TestTerminalPaneActionsReveal pins the pane-head verbs' reveal law:
// the focused pane shows them, an unfocused pane hides them until the
// pointer enters it or one of its verbs takes the keyboard focus.
func TestTerminalPaneActionsReveal(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 10)
	leaves := termLeaves(app.termRoot)
	if len(leaves) != 2 {
		t.Fatalf("leaves = %d, want 2", len(leaves))
	}
	left, right := leaves[0].tv.LastRect, leaves[1].tv.LastRect
	// The close button is the head's last seat; Find names the left
	// pane's, and the right pane's sits at the same offset from its
	// canvas.
	lc, ok := tr.Find("Close terminal pane")
	if !ok {
		t.Fatalf("no pane close verb: %v", tr.Texts())
	}
	rc := ui.Rect{X: right.X + (lc.X - left.X), Y: right.Y + (lc.Y - left.Y), W: lc.W, H: lc.H}
	// Park the pointer outside the panes so neither is hovered.
	tr.MoveTo(ui.Point{X: 500, Y: 2})
	pump(tr, 6)
	if n := inkPixels(tr, lc); n > 8 {
		t.Errorf("the unfocused pane's verbs show at rest: %d ink pixels", n)
	}
	if n := inkPixels(tr, rc); n == 0 {
		t.Errorf("the focused pane's verbs are hidden at rest")
	}

	// Hovering the left pane reveals its verbs; leaving hides them.
	tr.MoveTo(ui.Point{X: left.X + left.W/2, Y: left.Y + left.H/2})
	pump(tr, 6)
	if n := inkPixels(tr, lc); n == 0 {
		t.Errorf("hovering the pane did not reveal its verbs")
	}
	tr.MoveTo(ui.Point{X: 500, Y: 2})
	pump(tr, 6)
	if n := inkPixels(tr, lc); n > 8 {
		t.Errorf("leaving the pane kept its verbs shown: %d ink pixels", n)
	}

	// A verb that takes the keyboard focus reveals its pane too.
	if err := tr.Focus("Split pane right"); err != nil {
		t.Fatalf("focus split verb: %v", err)
	}
	pump(tr, 6)
	if n := inkPixels(tr, lc); n == 0 {
		t.Errorf("a focused pane verb left its pane's actions hidden")
	}
}

// TestTerminalPaneVerbTooltipsAndPlates pins the tooltips' chord suffix
// and the latched accent disc on the floating verb.
func TestTerminalPaneVerbTooltipsAndPlates(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 10)
	for _, tc := range []struct {
		label, action string
	}{
		{"Split pane right", "split_right"},
		{"Split pane down", "split_down"},
		{"Float Pane", "float_pane"},
		{"Maximize Pane", "zoom_pane"},
		{"Find in this pane", "terminal_search"},
		{"Close terminal pane", "close_pane"},
	} {
		want := tc.label + " " + app.keyLabel(tc.action)
		info, ok := tr.AccessNamed(tc.label)
		if !ok {
			t.Fatalf("no accessible %q: %v", tc.label, tr.Texts())
		}
		if info.Description != want {
			t.Errorf("%s tooltip = %q, want %q", tc.label, info.Description, want)
		}
	}

	// Float the focused pane: its Dock Pane verb latches on and takes the
	// accent disc, while Maximize Pane stays quiet; hovering Maximize
	// paints its gray disc.
	app.floatFocusedPane()
	pump(tr, 10)
	dock, ok := tr.Find("Dock Pane")
	if !ok {
		t.Fatalf("no Dock Pane verb: %v", tr.Texts())
	}
	maxBtn, ok := tr.Find("Maximize Pane")
	if !ok {
		t.Fatalf("no Maximize Pane verb: %v", tr.Texts())
	}
	if info, ok := tr.AccessNamed("Minimize Pane"); !ok || info.Description != "Minimize Pane" {
		t.Errorf("float minimize verb = %+v (ok %v), want tooltip Minimize Pane", info, ok)
	}
	// Sample just outside the 16px glyph but inside the 22px round seat.
	probe := func(r ui.Rect) color.RGBA {
		img := tr.Image()
		return img.RGBAAt(int(math.Round(float64(r.X+r.W/2+9))), int(math.Round(float64(r.Y+r.H/2))))
	}
	active, quiet := probe(dock), probe(maxBtn)
	if active == quiet {
		t.Errorf("the latched float verb has no accent disc: both read %v", active)
	}
	tr.MoveTo(ui.Point{X: maxBtn.X + maxBtn.W/2, Y: maxBtn.Y + maxBtn.H/2})
	pump(tr, 6)
	if hovered := probe(maxBtn); hovered == quiet {
		t.Errorf("hovering Maximize Pane left its seat bare: %v", hovered)
	}
}
