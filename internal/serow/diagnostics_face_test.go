package serow

import (
	"testing"
)

// TestDiagnosticBlockCards checks both cards' shells and the seam outside.
func TestDiagnosticBlockCards(t *testing.T) {
	for _, dark := range []bool{true, false} {
		tr, tab, _ := openDiagnosticsFlowSize(t, 1200, 800, diagnosticsMapReport(), nil, nil)
		tr.SetDark(dark)
		waitDiagnostics(t, tab)
		pump(tr, 6)

		stage, ok := tr.Find("Diagnostics stage card")
		if !ok {
			t.Fatalf("dark=%v: the stage's block card is missing: %v", dark, tr.Texts())
		}
		panel, ok := tr.Find("Diagnostics panel card")
		if !ok {
			t.Fatalf("dark=%v: the panel's block card is missing: %v", dark, tr.Texts())
		}
		canvas, ok := tr.Find("Repository map")
		if !ok {
			t.Fatalf("dark=%v: the stage card lost the map canvas: %v", dark, tr.Texts())
		}
		// The carded faces kept their tenants: the breadcrumb grows the
		// map fixture's root, the panel keeps the rerun verb and the tab
		// row (ui.Segmented's semantics untouched).
		if !tr.HasText("zeta-fixture") {
			t.Errorf("dark=%v: the stage card lost the breadcrumb's root: %v", dark, tr.Texts())
		}
		if !tr.HasText("Re-run check") || !tr.HasText("Largest") {
			t.Errorf("dark=%v: the panel card lost the dual-tab face: %v", dark, tr.Texts())
		}

		// The canvas sits in the card behind the plate's own 1px edge on
		// every side — the stage's blockGap margins live OUTSIDE the
		// plate, so the canvas must NOT read an 8px inset inside it (a
		// two-pixel slack buys the rounding).
		const slack = 2.0
		if d := canvas.X - stage.X; d < 0 || d > slack {
			t.Errorf("dark=%v: the canvas sits %.1f left of the stage card — an inset crept inside the plate", dark, d)
		}
		if d := stage.X + stage.W - (canvas.X + canvas.W); d < 0 || d > slack {
			t.Errorf("dark=%v: the canvas clears the stage card's right edge by %.1f — an inset crept inside the plate", dark, d)
		}
		// At the root the crumb is unmounted; the canvas tops the plate.
		if d := canvas.Y - stage.Y; d < 0 || d > slack {
			t.Errorf("dark=%v: the canvas sits %.1f under the plate's top — the root crumb came back", dark, d)
		}
		// And the crumb really is retired at the root: no ghost hit.
		if _, ok := tr.Find("Map focus "); ok {
			t.Errorf("dark=%v: the root crumb still mounts (the duplicate title's other face): %v", dark, tr.Texts())
		}
		// Bottom flush: no INSET — the canvas fills the card down to its
		// edge; the rim is the card's own margin against the window (the
		// G4 breathing, below).
		if d := stage.Y + stage.H - (canvas.Y + canvas.H); d < 0 || d > slack {
			t.Errorf("dark=%v: the canvas clears the stage card's bottom by %.1f — the bottom must stay flush", dark, d)
		}
		// The two cards' top margins ride level: both panes opened the
		// tab row's seam with the same margin, so their tops agree.
		if d := panel.Y - stage.Y; d < -slack || d > slack {
			t.Errorf("dark=%v: the panel card's top %.1f rides beside the stage's %.1f — the top seams disagree", dark, panel.Y, stage.Y)
		}
		// The two cards stand apart, never overlapping (the cards grew,
		// the split's panes still own them).
		if stage.X+stage.W > panel.X+slack {
			t.Errorf("dark=%v: the stage card (%.1f..%.1f) crosses the panel card at %.1f", dark, stage.X, stage.X+stage.W, panel.X)
		}
		// The panel and both cards seat on the window edges.
		sz := sizes()
		w32 := tr.Image().Bounds().Dx()
		t.Logf("diagnostics rects: stage %.1f..%.1f, panel %.1f..%.1f of w %d", stage.X, stage.X+stage.W, panel.X, panel.X+panel.W, w32)
		wantRight := sz.Pad + sz.HairlineW
		if d := float32(w32) - (panel.X + panel.W); d < wantRight-1 || d > wantRight+slack {
			t.Errorf("dark=%v: the panel card's right rim %.1f, want pad+border %.v +slack", dark, d, wantRight)
		}
		h32 := tr.Image().Bounds().Dy()
		wantBot := float32(h32) - sz.StatusH
		bottomRim := sz.Pad + sz.ChromeEdge + sz.HairlineW
		if d := wantBot - (stage.Y + stage.H); d < bottomRim-1 || d > bottomRim+slack {
			t.Errorf("dark=%v: the stage card's bottom rim %.1f, want %.v above the status bar", dark, d, bottomRim)
		}
		if d := wantBot - (panel.Y + panel.H); d < bottomRim-1 || d > bottomRim+slack {
			t.Errorf("dark=%v: the panel card's bottom rim %.1f, want %.v above the status bar", dark, d, bottomRim)
		}

		// The seam left of the stage card bares the shell floor: the
		// pixel two in from the plate's edge is the sunken tier (with at
		// most the block shadow's breath over it), never the card's
		// surface face — the float read's seam is the pixel test.
		tk := tokens(dark)
		img := tr.Image()
		x := int(stage.X) - 2
		y := int(stage.Y) + int(stage.H)/2
		if got := img.RGBAAt(x, y); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the seam at (%d,%d) reads the surface face — the blockGap margin went missing", dark, x, y)
		}
	}
}

// TestDiagnosticBlockPNGCaptures writes the light/dark pair into
// /tmp/diagnostics-png (32/33) for the lead's pixel read — the float read's
// seam + corner + cast on BOTH cards, and the sunken canvas plate
// riding the stage card without a shadow of its own, are the human's
// call; the test only asserts the texted face landed and the capture
// is real (diagnosticsPNG's own byte-size floor).
func TestDiagnosticBlockPNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "32-diagnostics-stage-light.png"
		if dark {
			name = "33-diagnostics-stage-dark.png"
		}
		tr, tab, _ := openDiagnosticsFlowSize(t, 1200, 800, diagnosticsMapReport(), nil, nil)
		tr.SetDark(dark)
		waitDiagnostics(t, tab)
		pump(tr, 6)
		if !tr.HasText("zeta-fixture") || !tr.HasText("Re-run check") {
			t.Fatalf("dark=%v: the diagnostics face never landed: %v", dark, tr.Texts())
		}
		if _, ok := tr.Find("Diagnostics stage card"); !ok {
			t.Fatalf("dark=%v: the stage card's shell never showed", dark)
		}
		if _, ok := tr.Find("Diagnostics panel card"); !ok {
			t.Fatalf("dark=%v: the panel card's shell never showed", dark)
		}
		diagnosticsPNG(t, tr, name)
	}
}

func TestDiagnosticFallbackRightInset(t *testing.T) {
	tr, tab, _ := openDiagnosticsFlow(t, diagnosticsWarnReport(), nil, nil)
	waitDiagnostics(t, tab)
	pump(tr, 4)
	rr, ok := tr.Find("Re-run the health checks")
	if !ok {
		t.Fatalf("the fallback's rerun never showed: %v", tr.Texts())
	}
	card, ok := tr.Find("list column card")
	if !ok {
		t.Fatalf("the fallback's card never showed")
	}
	sz := sizes()
	// The card ends inside the diagnostics band's own pad; the rerun, inside
	// the top row's own pad. One DIP of slack for AA.
	if right := card.X + card.W; right > float32(tr.Image().Bounds().Dx())-sz.Pad+1 {
		t.Errorf("the fallback card laid past the band's pad: right %.1f of %d",
			right, tr.Image().Bounds().Dx())
	}
	if rr.X+rr.W > card.X+card.W-sz.Pad+1 {
		t.Errorf("the rerun clipped at the card's rim: %.1f..%.1f of card %.1f..%.1f",
			rr.X, rr.X+rr.W, card.X, card.X+card.W)
	}
	_ = tab
}

// TestDiagnosticUIObjectMapReal retired with the strip map.

// ---- the panel column ----
