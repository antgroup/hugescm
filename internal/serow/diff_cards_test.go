package serow

import (
	"testing"
)

// TestCommitCardBlockFace pins the picked card's face to the plate in
// both appearances: the card's own texts still lead (subject, author,
// hash verb, the changeset's count row), and the plate's anatomy is the
// block radius — two in and two down sits outside the 12px circle,
// three in and twelve down sits inside it (the same pins
// blockshell_test rides), the bottom pair rounds too, and the top edge
// is not the bare face (the hairlineStrong edge beside the one cast).
func TestCommitCardBlockFace(t *testing.T) {
	for _, dark := range []bool{true, false} {
		tk := tokens(dark)
		tr := openCommitCardProbe(t, dark)
		p := pickCardTip(t, tr)
		if !tr.HasText("merge feature/lane into main") {
			t.Errorf("dark=%v: the card missed the subject: %v", dark, tr.Texts())
		}
		if !tr.HasText("Charlie") {
			t.Errorf("dark=%v: the card missed the author: %v", dark, tr.Texts())
		}
		if !tr.HasText("Copy hash") {
			t.Errorf("dark=%v: the card missed the hash verb: %v", dark, tr.Texts())
		}
		if !tr.HasText("changed") {
			t.Errorf("dark=%v: the card missed the changeset's count row: %v", dark, tr.Texts())
		}
		x0, y0 := int(p.X), int(p.Y)
		y1 := int(p.Y + p.H)
		img := tr.Image()
		if got := img.RGBAAt(x0+2, y0+2); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the corner at (2,2) reads the face — the blockRadius cut is not rounding", dark)
		}
		if got := img.RGBAAt(x0+3, y0+12); !pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: (3,12) misses the face (%v) — the plate's corner is not the float tier's 12", dark, got)
		}
		if got := img.RGBAAt(x0+2, y1-2); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the bottom corner reads the face — the plate's rounding cuts one pair only", dark)
		}
		if got := img.RGBAAt(x0+int(p.W)/2, y0); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the top edge reads the bare face — the hairlineStrong edge is not riding the plate", dark)
		}
	}
}

// TestCommitCardBlockPNGCaptures writes the picked card's light/dark
// pair into /tmp/diagnostics-png (22/23) for the lead's pixel read — the
// long-body round clip (the Scroll's Radius over a scrolling body) and
// the float read's seam+corner+cast are for the human eye, the test
// only asserts the face's texts landed and the capture is real.
func TestCommitCardBlockPNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "22-commit-card-light.png"
		if dark {
			name = "23-commit-card-dark.png"
		}
		tr := openCommitCardProbe(t, dark)
		pickCardTip(t, tr)
		if !tr.HasText("Charlie") || !tr.HasText("Copy hash") {
			t.Fatalf("dark=%v: the card's face never landed: %v", dark, tr.Texts())
		}
		diagnosticsPNG(t, tr, name)
	}
}

// TestHistoryCardSeamBreathes pins the history card's seams.
func TestHistoryCardSeamBreathes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tr := openCommitCardProbe(t, dark)
		p := pickCardTip(t, tr)
		f, ok := tr.Find("history card floor")
		if !ok {
			t.Fatalf("dark=%v: the floor wrapper never mounted: %v", dark, tr.Texts())
		}
		assertSeamBreathes(t, f, p, "history card")
		// The caller wrapper carries the margin; the plate keeps its seat.
		sz := sizes()
		gap := (app.paneLeftRim(sz) + sz.WindowRim) / 2
		if mid := ((f.W - p.W) / 2); mid < gap-1 || mid > gap+1 {
			t.Errorf("dark=%v: the plate eats %.1fpx of side breathing — the wrapper owns exactly the ledger seat (want %.1f±1)", dark, mid, gap)
		}
	}
}

// TestCommitPatchCardSeamBreathes pins the patch card's seams.
func TestCommitPatchCardSeamBreathes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tk := tokens(dark)
		tr, _, card := openPatchCardProbe(t, dark)
		if !tr.HasText("Back to detail") {
			t.Errorf("dark=%v: the patch level's own head went missing under the seam: %v", dark, tr.Texts())
		}
		f, ok := tr.Find("commit patch floor")
		if !ok {
			t.Fatalf("dark=%v: the patch floor never mounted: %v", dark, tr.Texts())
		}
		assertSeamBreathes(t, f, card, "commit patch card")
		// The plate's own anatomy rides where its rect says (the seam's
		// margin lives on the wrapper, the corner stays the plate's):
		// two in and two down sits outside the blockRadius circle, three
		// in and twelve down sits inside it, and the top edge is not the
		// bare face — the hairlineStrong edge beside the one cast.
		x0, y0 := int(card.X), int(card.Y)
		img := tr.Image()
		if got := img.RGBAAt(x0+2, y0+2); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the corner at (2,2) reads the face — the blockRadius cut is not rounding", dark)
		}
		if got := img.RGBAAt(x0+3, y0+12); !pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: (3,12) misses the face (%v) — the plate's corner is not the float tier's 12", dark, got)
		}
		if got := img.RGBAAt(x0+int(card.W)/2, y0); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the top edge reads the bare face — the hairlineStrong edge is not riding the plate", dark)
		}
		// The header's in-card separator (B1c's drawn-hairline idiom):
		// a hairline ink row under the hash ≙ path band — the retired
		// BorderWidth seam's successor on the paint.
		if !sepRowIs(img, card, dark) {
			t.Errorf("dark=%v: no drawn hairline under the card's header — the in-card separator went missing", dark)
		}
	}
}

// TestCommitPatchCardPNGCaptures writes the patch card's light/dark
// pair into /tmp/diagnostics-png (38/39) for the lead's pixel read — the
// float read's seam+corner+cast and the drawn separator under the hash
// ≙ path row are for the human eye, the test only asserts the face's
// texts landed and the capture is real.
func TestCommitPatchCardPNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "38-patch-card-light.png"
		if dark {
			name = "39-patch-card-dark.png"
		}
		tr, tab, _ := openPatchCardProbe(t, dark)
		if tab.commitPatchSnapshot() == nil || !tr.HasText("Back to detail") {
			t.Fatalf("dark=%v: the patch card's face never landed: %v", dark, tr.Texts())
		}
		diagnosticsPNG(t, tr, name)
	}
}

// TestStashCardSeamBreathes pins the stash card's seams.
func TestStashCardSeamBreathes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tk := tokens(dark)
		tr := openStashCardProbe(t, dark)
		tab := app.tab()
		tab.mu.Lock()
		picked := tab.selStash
		tab.mu.Unlock()
		if picked != 0 {
			t.Errorf("dark=%v: the pick's scalar moved off the row's write: %d", dark, picked)
		}
		card, ok := tr.Find("stash card")
		if !ok {
			t.Fatalf("dark=%v: the stash card never mounted: %v", dark, tr.Texts())
		}
		f, ok := tr.Find("stash card floor")
		if !ok {
			t.Fatalf("dark=%v: the stash floor never mounted: %v", dark, tr.Texts())
		}
		assertSeamBreathes(t, f, card, "stash card")
		// The plate's own anatomy rides where its rect says: the corner
		// pins of B1b, and the hairlineStrong edge beside the one cast.
		x0, y0 := int(card.X), int(card.Y)
		img := tr.Image()
		if got := img.RGBAAt(x0+2, y0+2); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the corner at (2,2) reads the face — the blockRadius cut is not rounding", dark)
		}
		if got := img.RGBAAt(x0+3, y0+12); !pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: (3,12) misses the face (%v) — the plate's corner is not the float tier's 12", dark, got)
		}
		if got := img.RGBAAt(x0+int(card.W)/2, y0); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the top edge reads the bare face — the hairlineStrong edge is not riding the plate", dark)
		}
		// The title row's in-card separator (B1c's drawn-hairline idiom,
		// B2a's verdict): a hairline ink row under the stash@{0} band —
		// the retired BorderWidth seam's successor on the paint.
		if !sepRowIs(img, card, dark) {
			t.Errorf("dark=%v: no drawn hairline under the card's title row — the in-card separator went missing", dark)
		}
	}
}

// TestStashCardPNGCaptures writes the stash card's light/dark pair into
// /tmp/diagnostics-png (40/41) for the lead's pixel read — the float read's
// seam+corner+cast, the title row's drawn separator and the scroll's
// round clip are for the human eye, the test only asserts the face's
// texts landed and the capture is real.
func TestStashCardPNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "40-stash-card-light.png"
		if dark {
			name = "41-stash-card-dark.png"
		}
		tr := openStashCardProbe(t, dark)
		card, ok := tr.Find("stash card")
		if !ok {
			t.Fatalf("dark=%v: the stash card never mounted: %v", dark, tr.Texts())
		}
		if card.W <= 0 || card.H <= 0 {
			t.Fatalf("dark=%v: the stash card's capture box is empty", dark)
		}
		diagnosticsPNG(t, tr, name)
	}
}

// TestHistoryCardSeamPNGCaptures writes the seamed History face's
// light/dark pair into /tmp/diagnostics-png (34/35) for the lead's pixel
// read — the seam+floor tier and the unbreathed flat sunken note below
// the back are the human eye's, the test only asserts the face's texts
// landed and the capture is real. SetDark rides the probe (the W3
// capture's miss was the lesson), so each theme reads its own ink.
func TestHistoryCardSeamPNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "34-history-card-seam-light.png"
		if dark {
			name = "35-history-card-seam-dark.png"
		}
		tr := openCommitCardProbe(t, dark)
		pickCardTip(t, tr)
		if !tr.HasText("Copy hash") {
			t.Fatalf("dark=%v: the card's face never landed: %v", dark, tr.Texts())
		}
		diagnosticsPNG(t, tr, name)
	}
}
