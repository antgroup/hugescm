package serow

import (
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTabShelfLadder(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			if _, err := exec.LookPath("git"); err != nil {
				t.Skip("git not installed")
			}
			resetAppState()
			dir := dumpGitRepo(t)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tr := ui.NewTester(app.view, float32(1100), float32(720))
			if dark {
				tr.SetDark(true)
			}
			pump(tr, 8)
			tk := tokens(dark)
			sz := sizes()

			// Two tabs: the second lands active, the first rests inactive.
			app.openCodeTab(app.tab(), "main.go")
			pump(tr, 6)
			app.openCodeTab(app.tab(), "feature.go")
			pump(tr, 10)
			card := mustFind(t, tr, "reader pane")
			img := tr.Image()
			// The shelf's own ink, read past the chips (the below-air
			// rows are the band's pure slab — no chip, no arc): EXACT
			// tabBand, never the plane's ink.
			shelfX := int(card.X+card.W) - 60
			shelfY := int(card.Y) + int(sz.HairlineW) + int(sz.TabRowH/2) // mid-band, past the seats
			if got := bndHex(img.RGBAAt(shelfX, shelfY)); got != bndInkHex(tk.TabBand) {
				t.Errorf("%s: the shelf slab (%d,%d) reads %s, want the shelf ink %s — the band did not take its own tier",
					name, shelfX, shelfY, got, bndInkHex(tk.TabBand))
			}
			if tk.TabBand == tk.Surface {
				t.Fatalf("%s: the shelf ink equals the plane's — the derivation collapsed", name)
			}

			// The resting chip and the active chip, read inside the
			// left pad zone (chip-local (6,22): face-only, no label, no
			// arc blend, no ×'s neighborhood). Resting = the shelf
			// THROUGH the transparent chip; active = the plane's ink.
			chipRead := func(labeler string) string {
				r, ok := tr.Find(labeler)
				if !ok || r.H != sz.TabRowH {
					t.Fatalf("%s: chip %q not found or not a chip: %v", name, labeler, r)
				}
				return bndHex(img.RGBAAt(int(r.X)+4, int(r.Y)+35))
			}
			rest := chipRead("main.go")
			if got, want := rest, bndInkHex(tk.TabBand); got != want {
				t.Errorf("%s: the resting chip reads %s, want the shelf through it (%s)", name, got, want)
			}
			edit := chipRead("feature.go")
			if got, want := edit, bndInkHex(tk.Surface); got != want {
				t.Errorf("%s: the active chip reads %s, want the plane's ink %s", name, got, want)
			}

			// The active bracket spans the full band column.
			bR, _ := tr.Find("feature.go")
			if bR.H != sz.TabRowH {
				t.Fatalf("%s: bridge rect drift: %v", name, bR)
			}
			// The active face owns the 5px accent dot on its midline.
			// The measured seat can be fractional; the painter snaps the
			// dot's left edge to a whole pixel, so sample its center.
			dotX := int(math.Round(float64(bR.X+float32(8)))) + 2
			if got, want := bndHex(img.RGBAAt(dotX, int(bR.Y)+int(sz.TabRowH/2))), bndInkHex(tk.Accent); got != want {
				t.Errorf("%s: the active face's accent dot reads %s, want %s", name, got, want)
			}
			bx := int(bR.X + bR.W/2)
			for _, dy := range []int{int(sz.TabRowH) - 6, int(sz.TabRowH) - 2} {
				if got, want := bndHex(img.RGBAAt(bx, int(card.Y)+dy)), bndInkHex(tk.Surface); got != want {
					t.Errorf("%s: the bridge broke at dy=%d: %s, want the face's surface (the cut is back)", name, dy, got)
				}
			}
			if got, want := bndHex(img.RGBAAt(shelfX, shelfY)), bndInkHex(tk.TabBand); got != want {
				t.Errorf("%s: the shelf beside the bridge broke: %s, want %s", name, got, want)
			}

			// THE ASK, in pixels: the resting tab's background and the
			// editor face's background must differ — the ladder's whole
			// point (light 8/255 steps, dark 5, both ≥3).
			d := 0
			for _, pair := range [][2]uint8{
				{tk.TabBand.R, tk.Surface.R}, {tk.TabBand.G, tk.Surface.G}, {tk.TabBand.B, tk.Surface.B},
			} {
				v := int(pair[0]) - int(pair[1])
				if v < 0 {
					v = -v
				}
				if v > d {
					d = v
				}
			}
			if d < 3 {
				t.Fatalf("%s: shelf vs face delta %d — the resting tier collapsed onto the editor face", name, d)
			}

			// Hover escalates ONE grade past the shelf: sunken2, exact.
			r, ok := tr.Find("main.go")
			if !ok || r.H != sz.TabRowH {
				t.Fatalf("%s: hover target chip vanished", name)
			}
			tr.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)
			img = tr.Image()
			if got, want := bndHex(img.RGBAAt(int(r.X)+4, int(r.Y)+35)), bndInkHex(tk.Sunken2); got != want {
				t.Errorf("%s: hovered resting chip reads %s, want the escalation tier %s", name, got, want)
			}
			// And the wash retires with the pointer: back to the shelf.
			tr.MoveTo(ui.Point{X: 2, Y: 2})
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)
			img = tr.Image()
			if got, want := bndHex(img.RGBAAt(int(r.X)+4, int(r.Y)+35)), bndInkHex(tk.TabBand); got != want {
				t.Errorf("%s: unhovered chip reads %s, want the shelf back through it (%s)", name, got, want)
			}
		})
	}
}

func TestTabStripScrollReveal(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			resetAppState()
			dir := stripOverflowRepo(t)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tr := ui.NewTester(app.view, float32(1100), float32(720))
			if dark {
				tr.SetDark(true)
			}
			pump(tr, 8)
			sz := sizes()
			wt := app.tab()
			// The collapsed sidebar drops the list column — the fixture's
			// file names label BOTH tree rows and seats, so the probe
			// strips the duplicates (and 5×220+gaps = 1116 still overflows
			// the collapsed 1059 viewport).
			app.sidebarCollapsed = true
			app.invalidate()
			pump(tr, 4)

			// Five 220-ceiling seats exceed any sane band: open them all,
			// each activation landing on the freshly opened seat.
			labels := make([]string, 5)
			for i := range 5 {
				p := fmt.Sprintf(
					"a-very-long-overflow-seat-label-number-%02d-well-past-the-ceiling-chip.txt", i)
				app.openCodeTab(wt, p)
				pump(tr, 4)
				labels[i] = filepath.Base(p)
			}
			card := mustFind(t, tr, "reader pane")
			strip := ui.Rect{X: card.X, Y: card.Y + sz.HairlineW,
				W: card.W, H: sz.TabRowH}

			// The reveal fired on the last activation: the scrolled X
			// carries the strip's tail into view.
			if wt.stripSc.X() <= 0 {
				t.Fatalf("%s: the strip revealed nothing (X=%.1f) — the activation did not scroll", name, wt.stripSc.X())
			}

			// Pin A — no seat collapses: all five seats are real rects
			// with width. Find resolves each label's seat.
			seats := make([]ui.Rect, 5)
			for i, label := range labels {
				r, ok := tr.Find(label)
				if !ok || r.H != sz.TabRowH || r.W < sz.TabMin || r.W > sz.TabMax {
					t.Fatalf("%s: seat %d drifted: %v (want %0.f..%.0f wide, h %.0f)",
						name, i, r, sz.TabMin, sz.TabMax, sz.TabRowH)
				}
				seats[i] = r
			}

			// Pin B — the ACTIVE seat (the last opened) is fully inside
			// the strip's viewport: reveal's whole promise.
			act := seats[4]
			if _, ok := tr.Find(labels[4]); !ok {
				t.Fatalf("%s: the active seat vanished", name)
			}
			if act.X < strip.X-0.5 || act.X+act.W > strip.X+strip.W+0.5 {
				t.Errorf("%s: the active seat %v rides outside the strip viewport %v — the reveal did not land", name, act, strip)
			}

			// Pin C — switching back to the FIRST seat reveals it too:
			// the walk returns to the strip's head.
			app.activateFileTab(wt, 0)
			pump(tr, 6)
			first := waitLabel(t, tr, labels[0], sz.TabRowH)
			if first.X < strip.X-0.5 || first.X+first.W > strip.X+strip.W+0.5 {
				t.Errorf("%s: the revealed first seat %v rides outside the viewport %v", name, first, strip)
			}
			if wt.stripSc.X() < 0 {
				t.Errorf("%s: the reveal scrolled the strip negative (X=%.1f)", name, wt.stripSc.X())
			}

			// Pin D — the user's own scroll is not hijacked: after the
			// reveal settles, scrolling the strip to the head and
			// re-pumping WITHOUT an activation change keeps the manual X.
			wt.stripSc.ScrollTo(0, wt.stripSc.Y())
			pump(tr, 4)
			if wt.stripSc.X() > 1 {
				t.Errorf("%s: the strip scrolled itself back (X=%.1f) — the reveal is not a one-shot", name, wt.stripSc.X())
			}
		})
	}
}

// TestTabStripScrollRevealRestore checks the restore-lane reveal.
func TestTabStripScrollRevealRestore(t *testing.T) {
	const seats = 7
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			resetAppState()
			// The restore's frames arm the debounced session writer; the
			// reset standing down at test end stops it (a pending write
			// would land inside the next test's own session file).
			t.Cleanup(resetAppState)
			dir := restoreOverflowRepo(t, seats)
			seedRestoreSession(t, dir, seats)
			app.loadSession()
			wt := app.tab()
			if wt == nil {
				t.Fatalf("%s: no tab restored", name)
			}
			wt.mu.Lock()
			got := wt.activeFile
			wt.mu.Unlock()
			if got != seats-1 {
				t.Fatalf("%s: restored activeFile = %d, want %d", name, got, seats-1)
			}
			tr := ui.NewTester(app.view, float32(900), float32(720))
			if dark {
				tr.SetDark(true)
			}
			pump(tr, 12)

			sz := sizes()
			card := mustFind(t, tr, "reader pane")
			strip := ui.Rect{X: card.X, Y: card.Y + sz.HairlineW,
				W: card.W, H: sz.TabRowH}

			// The restored active seat sits whole inside the viewport.
			act, ok := tr.Find(restoreSeatLabel(seats - 1))
			if !ok || act.H != sz.TabRowH {
				t.Fatalf("%s: the restored active seat %q never showed (%v, want a tabRowH %.0f face)",
					name, restoreSeatLabel(seats-1), act, sz.TabRowH)
			}
			t.Logf("%s: strip viewport %v, active seat %v, booked X %.1f (MaxX %.1f)",
				name, strip, act, wt.stripSc.X(), wt.stripSc.MaxX())
			if act.X < strip.X-0.5 || act.X+act.W > strip.X+strip.W+0.5 {
				t.Errorf("%s: the restored active seat %v rides outside the strip viewport %v (X=%.1f MaxX=%.1f)",
					name, act, strip, wt.stripSc.X(), wt.stripSc.MaxX())
			}

			// The bookkeeping's side: the reveal centers the seat, and the
			// container pins the overshoot at the content's end — the
			// booked X lands at actRight − viewport (the right-flush
			// clamp), never short of it. actOff + actW from the walk's own
			// arithmetic: seven 220-ceiling chips at one tabMax+xs stride.
			stride := sz.TabMax + sz.XS
			actRight := float32(seats-1)*stride + sz.TabMax
			if edge := actRight - strip.W - 2; wt.stripSc.X() < edge || wt.stripSc.X() > wt.stripSc.MaxX()+1 {
				t.Errorf("%s: the reveal's booked X = %.1f (MaxX %.1f) misses the tail clamp %.1f..%.1f",
					name, wt.stripSc.X(), wt.stripSc.MaxX(), edge, wt.stripSc.MaxX()+1)
			}

			// The one-shot holds on restore too: after the reveal
			// settles, a manual scroll stands without an activation
			// change (the user's own scroll is not hijacked).
			wt.stripSc.ScrollTo(0, wt.stripSc.Y())
			pump(tr, 4)
			if wt.stripSc.X() > 1 {
				t.Errorf("%s: the strip scrolled itself back after restore (X=%.1f) — the reveal is not a one-shot", name, wt.stripSc.X())
			}
		})
	}
}
