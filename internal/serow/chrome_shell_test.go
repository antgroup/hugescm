package serow

import (
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/egoist/mygo/ui"
)

// TestShellFloorPNGProbe writes the shell floor PNG pair.
func TestShellFloorPNGProbe(t *testing.T) {
	if err := os.MkdirAll("/tmp/diagnostics-png", 0o755); err != nil {
		t.Fatal(err)
	}
	shellFloorPNG(t, true, "/tmp/diagnostics-png/47-shell-floor-dark.png") // probe 先 SetDark
	shellFloorPNG(t, false, "/tmp/diagnostics-png/46-shell-floor-light.png")
}

// TestListPanePNGProbe writes the list pane PNG pair.
func TestListPanePNGProbe(t *testing.T) {
	if err := os.MkdirAll("/tmp/diagnostics-png", 0o755); err != nil {
		t.Fatal(err)
	}
	listPanePNG(t, true, "/tmp/diagnostics-png/49-list-pane-dark.png") // probe 先 SetDark
	listPanePNG(t, false, "/tmp/diagnostics-png/48-list-pane-light.png")
}

// TestPlateFullPNGProbe writes the full plate PNG pair.
func TestPlateFullPNGProbe(t *testing.T) {
	if err := os.MkdirAll("/tmp/diagnostics-png", 0o755); err != nil {
		t.Fatal(err)
	}
	plateFullPNG(t, true, "/tmp/diagnostics-png/51-plate-full-dark.png") // probe 先 SetDark
	plateFullPNG(t, false, "/tmp/diagnostics-png/50-plate-full-light.png")
}

// TestStrip32AlignPNGProbe writes the strip alignment PNG pair.
func TestStrip32AlignPNGProbe(t *testing.T) {
	if err := os.MkdirAll("/tmp/diagnostics-png", 0o755); err != nil {
		t.Fatal(err)
	}
	strip32AlignPNG(t, true, "/tmp/diagnostics-png/53-strip32-align-dark.png") // probe 先 SetDark
	strip32AlignPNG(t, false, "/tmp/diagnostics-png/52-strip32-align-light.png")
}

// TestBlockShellTokens pins the sheet's resident-card tokens.
func TestBlockShellTokens(t *testing.T) {
	sz := sizes()
	if sz.BlockRadius != 12 || sz.BlockRadius != sz.RadiusL {
		t.Errorf("blockRadius = %v, want 12 riding the radiusL tier", sz.BlockRadius)
	}
	if sz.ChromeEdge != 8 {
		t.Errorf("chromeEdge = %v, want 8", sz.ChromeEdge)
	}
	if sz.WindowRim != 0 {
		t.Errorf("windowRim = %v, want flush 0", sz.WindowRim)
	}
	if sz.SeamTop != 0 {
		t.Errorf("seamTop = %v, want flush 0", sz.SeamTop)
	}
}

// TestBlockShellAnatomy pins the plate's face, corner and edge.
func TestBlockShellAnatomy(t *testing.T) {
	for _, dark := range []bool{true, false} {
		tr := ui.NewTester(func() { blockStage(dark, "Probe block") }, float32(400), float32(300))
		tr.SetDark(dark)
		pump(tr, 6)
		p, ok := tr.Find("Probe block")
		if !ok {
			t.Fatalf("dark=%v: the block shell never showed: %v", dark, tr.Texts())
		}
		img := tr.Image()
		tk := tokens(dark)
		x0, y0 := int(p.X), int(p.Y)
		if got := img.RGBAAt(x0+20, y0+20); !pxIs(got, tk.Surface) {
			t.Fatalf("dark=%v: the face at (20,20) = %v, want the surface tier — the block card's face must not sink", dark, got)
		}
		if got := img.RGBAAt(x0+3, y0+3); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the corner at (3,3) reads the face — the blockRadius cut is not rounding", dark)
		}
		if got := img.RGBAAt(x0+3, y0+12); !pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: (3,12) misses the face (%v) — blockRadius is not the float tier's 12", dark, got)
		}
		if got := img.RGBAAt(x0+int(p.W)/2, y0); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the top edge reads the bare face — the paper edge is not riding the plate", dark)
		}
		// the light paper edge is opaque; the dark edge is a relational lift
		if !dark {
			if got := img.RGBAAt(x0+int(p.W)/2, y0); !pxIs(got, tk.BlockEdge) {
				t.Errorf("light: the top edge reads %v, want the paper edge %v — the card boundary must be the toward-floor blend, not the hairline family", got, tk.BlockEdge)
			}
		}
	}
}

// TestBlockShellShadowCast pins that a resident card casts no shadow.
func TestBlockShellShadowCast(t *testing.T) {
	for _, dark := range []bool{true, false} {
		tr := ui.NewTester(func() { blockStage(dark, "Probe block") }, float32(400), float32(300))
		tr.SetDark(dark)
		pump(tr, 6)
		p, ok := tr.Find("Probe block")
		if !ok {
			t.Fatalf("dark=%v: the probe block never showed", dark)
		}
		img := tr.Image()
		x0, y0, y1 := int(p.X)-3, int(p.Y)+12, int(p.Y+p.H)-12
		near := blockLum(img, x0, y0, y1)
		far := blockLum(img, x0-20, y0, y1)
		if d := near - far; d < -1.5 || d > 1.5 {
			t.Errorf("dark=%v: the field beside the card reads %.2f, further out %.2f — a static card must not cast (v4 §2.1)", dark, near, far)
		}
		cx := int(p.X + p.W/2)
		bnear := blockLum(img, cx, int(p.Y+p.H)+4, int(p.Y+p.H)+10)
		bfield := blockLum(img, cx, int(p.Y)-10, int(p.Y)-4)
		if d := bnear - bfield; d < -1.5 || d > 1.5 {
			t.Errorf("dark=%v: under the card reads %.2f, above %.2f — the ambient drop must be gone with the cast", dark, bnear, bfield)
		}
	}
}

// TestBlockShellPNGCaptures writes the light/dark PNG pair.
func TestBlockShellPNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "20-block-shell-light.png"
		if dark {
			name = "21-block-shell-dark.png"
		}
		tr := ui.NewTester(func() { blockProbeBody(dark) }, float32(640), float32(440))
		tr.SetDark(dark)
		pump(tr, 6)
		if !tr.HasText("The commit message card") {
			t.Fatalf("dark=%v: the probe's card face never showed: %v", dark, tr.Texts())
		}
		diagnosticsPNG(t, tr, name)
	}
}

func TestPaneLeftRimAlignment(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	sz := sizes()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	app.openCodeTab(app.tab(), "main.go")
	app.termOpen = true
	app.invalidate()
	pump(tr, 10)

	// The rail slot anchors the collapsed derivation below: with the
	// rim retired the cards sit flush at the rail's end (the seamSide
	// 停案's retirement). Expanded the left neighbor is the list card,
	// so the derivation is relational there — the seats' x equality.
	rail := mustFind(t, tr, "Changes view")
	workcard := mustFind(t, tr, "reader pane")
	term := mustFind(t, tr, "Terminal card")
	t.Logf("expanded card: rail=%s workcard=%s termcard=%s", pr(rail), pr(workcard), pr(term))
	// Seating 1 — expanded card: the terminal tracks the working card's
	// left rim exactly (both spoke chromeEdge before; one ledger now).
	if term.X != workcard.X {
		t.Fatalf("pane rim: expanded term.X=%.1f != workcard.X=%.1f (delta %.1f)",
			term.X, workcard.X, term.X-workcard.X)
	}
	// The right rims both book windowRim, so the cards also share their
	// right edge (the collapsed state's split once shrank the terminal
	// card a chromeEdge short of its neighbor's span).
	if term.X+term.W != workcard.X+workcard.W {
		t.Fatalf("pane rim: expanded right edges differ: term %.1f vs work %.1f",
			term.X+term.W, workcard.X+workcard.W)
	}

	// Seating 2 — collapsed card (S3's red-box pole): with the rim
	// retired, all three seats close onto the rail itself, x identical.
	app.sidebarCollapsed = true
	app.invalidate()
	pump(tr, 10)
	rail = mustFind(t, tr, "Changes view")
	workcard = mustFind(t, tr, "reader pane")
	term = mustFind(t, tr, "Terminal card")
	t.Logf("collapsed card: rail=%s workcard=%s termcard=%s", pr(rail), pr(workcard), pr(term))
	// v4: the rail is a card; its right neighbor keeps the 8px gutter
	// in both sidebar states (the flush-seat 停案 retired with the card).
	if workcard.X != rail.X+rail.W+sz.ChromeEdge {
		t.Fatalf("pane rim: collapsed workcard.X=%.1f, want the rail card's end + gutter %.1f",
			workcard.X, rail.X+rail.W+sz.ChromeEdge)
	}
	if term.X != workcard.X {
		t.Fatalf("pane rim: collapsed term.X=%.1f != workcard.X=%.1f (delta %.1f)",
			term.X, workcard.X, term.X-workcard.X)
	}
	if term.X+term.W != workcard.X+workcard.W {
		t.Fatalf("pane rim: collapsed right edges differ: term %.1f vs work %.1f",
			term.X+term.W, workcard.X+workcard.W)
	}

	// Seating 3 — expanded thin bar (the mirror bug's pole): the folded
	// card tracked the terminal card's ledger, not its own chromeEdge.
	app.termCollapsed = true
	app.invalidate()
	app.termZoom = false
	app.invalidate()
	app.sidebarCollapsed = false
	app.invalidate()
	pump(tr, 6)
	bar, ok := tr.Find("Terminal bar")
	if !ok {
		t.Fatalf("pane rim: expanded thin bar never showed: %v", tr.Texts())
	}
	workcard = mustFind(t, tr, "reader pane")
	t.Logf("expanded bar: bar=%s workcard=%s", pr(bar), pr(workcard))
	if bar.X != workcard.X {
		t.Fatalf("pane rim: expanded bar.X=%.1f != workcard.X=%.1f (delta %.1f)",
			bar.X, workcard.X, bar.X-workcard.X)
	}

	// Seating 4 — collapsed thin bar: flush beside the rail with the
	// rest of the band's cards.
	app.sidebarCollapsed = true
	app.invalidate()
	pump(tr, 6)
	bar, ok = tr.Find("Terminal bar")
	if !ok {
		t.Fatalf("pane rim: collapsed thin bar never showed: %v", tr.Texts())
	}
	workcard = mustFind(t, tr, "reader pane")
	t.Logf("collapsed bar: bar=%s workcard=%s", pr(bar), pr(workcard))
	if bar.X != workcard.X {
		t.Fatalf("pane rim: collapsed bar.X=%.1f != workcard.X=%.1f (delta %.1f)",
			bar.X, workcard.X, bar.X-workcard.X)
	}
	_ = dir
}

// TestVcsFamilyLeftRim checks every VCS card uses paneLeftRim.
func TestVcsFamilyLeftRim(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			sz := sizes()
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
			wt := app.tab()

			// The history walk and its tip hash are shared fixtures for
			// the history seats; the tip's changeset file drives the patch.
			vcsWait(t, tr, func() bool {
				return len(wt.commitsSnapshot()) > 0
			}, "commits")
			commits := wt.commitsSnapshot()
			tip := commits[0].Hash
			// The loaders read the seat under the tab lock; write it there too.
			seat := func(fn func()) { wt.mu.Lock(); fn(); wt.mu.Unlock(); app.invalidate() }

			checkFamily := func(side string) {
				// Reference seat: the working card on the Changes face —
				// workPane already spoke the ledger, and S3's test pins it.
				seat(func() { wt.viewSel = viewChanges; wt.selFile = "code.go" })
				pump(tr, 6)
				workcard := mustFind(t, tr, "diff pane")
				t.Logf("%s %s: workcard ref %s", name, side, pr(workcard))

				// The stash card floor (diff.go's Margin site).
				seat(func() { wt.viewSel = viewStashes })
				pump(tr, 6)
				if err := tr.Click("stash@{0}"); err != nil {
					t.Fatalf("%s %s: the stash row missing: %v", name, side, err)
				}
				pump(tr, 8)
				stash := mustFind(t, tr, "stash card")
				t.Logf("%s %s: stash card %s", name, side, pr(stash))
				if stash.X != workcard.X {
					t.Errorf("%s %s: stash.X=%.1f != workcard.X=%.1f (delta %.1f)",
						name, side, stash.X, workcard.X, stash.X-workcard.X)
				}

				// The History seats: the landing card (selCommit "" auto-picks
				// the tip) and the row-click pick, then the patch card.
				seat(func() { wt.viewSel = viewHistory })
				pump(tr, 6)
				seat(func() { wt.selCommit = "" })
				pump(tr, 8)
				land := mustFind(t, tr, "commit card")
				t.Logf("%s %s: history landing card %s", name, side, pr(land))
				if land.X != workcard.X {
					t.Errorf("%s %s: landing.X=%.1f != workcard.X=%.1f (delta %.1f)",
						name, side, land.X, workcard.X, land.X-workcard.X)
				}
				seat(func() { wt.selCommit = tip })
				vcsWait(t, tr, func() bool {
					wt.mu.Lock()
					defer wt.mu.Unlock()
					return wt.commitFilesLoadedFor == tip
				}, "changeset for tip")
				pump(tr, 6)
				card := mustFind(t, tr, "commit card")
				t.Logf("%s %s: picked commit card %s", name, side, pr(card))
				if card.X != workcard.X {
					t.Errorf("%s %s: picked.X=%.1f != workcard.X=%.1f (delta %.1f)",
						name, side, card.X, workcard.X, card.X-workcard.X)
				}
				seat(func() { wt.selCommitFile = "feature.go" })
				pump(tr, 8)
				patch := mustFind(t, tr, "commit patch card")
				t.Logf("%s %s: commit patch card %s", name, side, pr(patch))
				if patch.X != workcard.X {
					t.Errorf("%s %s: patch.X=%.1f != workcard.X=%.1f (delta %.1f)",
						name, side, patch.X, workcard.X, patch.X-workcard.X)
				}
				seat(func() { wt.selCommitFile = "" })
				pump(tr, 4)

				// The filehist chain: list card → the chain's commit card →
				// the patch card (filehist.go's three Margin sites).
				seat(func() { wt.viewSel = viewFiles })
				wt.mu.Lock()
				wt.fileHistPath, wt.fileHistSel, wt.fileHistPatchOpen = "", "", false
				wt.mu.Unlock()
				app.invalidate()
				vcsWait(t, tr, func() bool {
					wt.mu.Lock()
					defer wt.mu.Unlock()
					return wt.treeHead != ""
				}, "treeHead")
				wt.mu.Lock()
				wt.fileHistPath, wt.fileHistSel, wt.fileHistPatchOpen = "code.go", "", false
				wt.mu.Unlock()
				app.invalidate()
				var rows []git.CommitRow
				vcsWait(t, tr, func() bool {
					wt.mu.Lock()
					defer wt.mu.Unlock()
					rows = append([]git.CommitRow(nil), wt.fileHistRows...)
					return wt.fileHistKey == wt.treeHead+"\x00"+"code.go" && len(wt.fileHistRows) > 0
				}, "filehist rows for code.go")
				pump(tr, 4)
				flist := mustFind(t, tr, "filehist list card")
				t.Logf("%s %s: filehist list card %s", name, side, pr(flist))
				if flist.X != workcard.X {
					t.Errorf("%s %s: filehistList.X=%.1f != workcard.X=%.1f (delta %.1f)",
						name, side, flist.X, workcard.X, flist.X-workcard.X)
				}
				wt.mu.Lock()
				wt.fileHistSel = rows[0].Hash
				wt.mu.Unlock()
				app.invalidate()
				pump(tr, 8)
				fcard := mustFind(t, tr, "commit card")
				t.Logf("%s %s: filehist commit card %s", name, side, pr(fcard))
				if fcard.X != workcard.X {
					t.Errorf("%s %s: filehistCard.X=%.1f != workcard.X=%.1f (delta %.1f)",
						name, side, fcard.X, workcard.X, fcard.X-workcard.X)
				}
				wt.mu.Lock()
				wt.fileHistPatchOpen = true
				wt.mu.Unlock()
				app.invalidate()
				pump(tr, 8)
				fpatch := mustFind(t, tr, "filehist patch card")
				t.Logf("%s %s: filehist patch card %s", name, side, pr(fpatch))
				if fpatch.X != workcard.X {
					t.Errorf("%s %s: filehistPatch.X=%.1f != workcard.X=%.1f (delta %.1f)",
						name, side, fpatch.X, workcard.X, fpatch.X-workcard.X)
				}
				wt.mu.Lock()
				wt.fileHistPath, wt.fileHistSel, wt.fileHistPatchOpen = "", "", false
				wt.mu.Unlock()

				// The working card itself must not have moved or resized
				// through the whole walk — this fix touches the LEFT rim
				// of the family only, never the workPane's geometry.
				seat(func() { wt.viewSel = viewChanges; wt.selFile = "code.go" })
				pump(tr, 6)
				again := mustFind(t, tr, "diff pane")
				if again.X != workcard.X || again.W != workcard.W {
					t.Errorf("%s %s: the workcard moved on the view switch: %s (was %s)",
						name, side, pr(again), pr(workcard))
				}
			}

			// The collapsed derivation anchors the seat absolutely: with
			// the rim retired every card closes onto the rail's end.
			checkFamily("expanded")
			app.sidebarCollapsed = true
			app.invalidate()
			pump(tr, 8)
			rail := mustFind(t, tr, "Changes view")
			checkFamily("collapsed")
			workcard := mustFind(t, tr, "diff pane")
			if workcard.X != rail.X+rail.W+sz.ChromeEdge {
				t.Errorf("%s collapsed: workcard.X=%.1f, want the rail card's end + gutter %.1f",
					name, workcard.X, rail.X+rail.W+sz.ChromeEdge)
			}
			app.sidebarCollapsed = false
			app.invalidate()
			pump(tr, 4)
			_ = dir
		})
	}
}

// TestMainFileTabBandCornerArc pins the band's corner read, light and
// dark. One Tester lifecycle carries both states: the fresh frame's diff
// pane card is the BANDLESS reference (no open file tab — mainPane mounts
// no band), then a code tab mounts the band and the card relabels to the
// reader pane. The banded corner must paint the shelf through an ARC —
// never a square wash — the paper edge survives at k=0, the shelf's ink
// completes by the arc's opaque bound, and the plane (surface) resumes
// below the shelf. The bandless card keeps its own surface arc.
func TestMainFileTabBandCornerArc(t *testing.T) {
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
			shelf := bndInkHex(tk.TabBand)
			surface := bndInkHex(tk.Surface)
			if shelf == surface {
				t.Fatalf("%s: the shelf ink equals the plane's (%s) — the derivation collapsed", name, shelf)
			}

			// The BANDLESS reference: the fresh frame's diff pane card.
			ref, ok := tr.Find("diff pane")
			if !ok {
				t.Fatal("bandless reference: 'diff pane' card absent in the fresh frame")
			}
			refImg := tr.Image()

			// The BANDED state: a code tab mounts the file-tab band as
			// the card's own first row.
			app.openCodeTab(app.tab(), "main.go")
			pump(tr, 10)
			card, ok := tr.Find("reader pane")
			if !ok {
				t.Fatal("banded card: 'reader pane' absent after openCodeTab")
			}
			img := tr.Image()

			if card.W != ref.W {
				t.Fatalf("the two cards' widths disagree: banded %.1f vs bandless %.1f",
					card.W, ref.W)
			}
			rx, ry := int(ref.X), int(ref.Y)
			cx, cy, cw := int(card.X), int(card.Y), int(card.W)

			// The bandless card keeps its surface arc: mid-band its top
			// row still reads the plane's ink (what the 层次 ruling moved
			// AWAY from for the band — the reference must not drift).
			if got := bndHex(refImg.RGBAAt(rx+cw/2, ry+1)); got != surface {
				t.Errorf("bandless reference mid-band: %s, want the plate's surface %s", got, surface)
			}

			// The fused first seat reads the plane ink inside the arc.
			if got, want := bndHex(img.RGBAAt(cx+2, cy+24)), surface; got != want {
				t.Errorf("fused corner face (cx+2, cy+24): %s, want the seat's face %s — the plate did not arrive at the edge", got, want)
			}
			if got := bndHex(img.RGBAAt(cx+1, cy+1)); got == surface {
				t.Errorf("corner blend (%d,%d) reads the plane's surface %s — the arc was painted square", cx+1, cy+1, got)
			}
			// The fused tongue's left face meets the card edge.
			if got, want := bndHex(img.RGBAAt(cx+1, cy+24)), surface; got != want {
				t.Errorf("the melted column (cx+1, cy+24) reads %s, want the seat's face %s — the plate stopped short of the card's edge", got, want)
			}

			// Pin 3 — the paper edge (k=0) keeps the card's own 1px
			// border ink in both states: children lay inside the border
			// box, so the band's arc never crosses the card's own edge.
			// Below the band the edge belongs to the card again (the
			// seats' plate ran one band tall) — the corner itself is the
			// fused plate's by ruling, no parity there.
			for _, pair := range []struct{ bx, by, rx2, ry2 int }{
				{cx, cy + 40, rx, ry + 40},
			} {
				got := bndHex(img.RGBAAt(pair.bx, pair.by))
				want := bndHex(refImg.RGBAAt(pair.rx2, pair.ry2))
				if got != want {
					t.Errorf("paper edge banded (%d,%d)=%s vs bandless (%d,%d)=%s",
						pair.bx, pair.by, got, pair.rx2, pair.ry2, want)
				}
			}

			// Pin 4 — the shelf's ink stands mid-band (outside the arc)
			// and the PLANE resumes below it: the band row paints
			// tabBand (the 层次 ruling's resting tier, now NOT the
			// editor face's ink), the row under the band is the
			// faceBody pad riding the plate's surface again.
			if got := bndHex(img.RGBAAt(cx+cw/2, cy+10)); got != shelf {
				t.Errorf("mid band y+10 (x=%d): %s, want the shelf %s", cx+cw/2, got, shelf)
			}
			for _, dy := range []int{int(sizes().TabRowH) + 1, int(sizes().TabRowH) + 4} {
				if got := bndHex(img.RGBAAt(cx+cw/2, cy+dy)); got != surface {
					t.Errorf("below band row y+%d: %s, want the plane's surface %s", dy, got, surface)
				}
			}
		})
	}
}

func TestBandFaceInkMerge(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, _ := pSetup(t, 1100, 720, dark)
			tk := tokens(dark)
			sz := sizes()
			ws := expectedWashes(dark, tk)

			// The theme-level wash ledger first: whatever mygo mixes
			// over the new surface base must keep a visible step.
			for _, n := range []string{"addedLine", "deletedLine", "addedGutter", "deletedGutter"} {
				d := deltaInk(ws[n], tk.Surface)
				t.Logf("S1 %s %s wash: %s over %s delta=%d", name, n, pCol(ws[n]), pCol(tk.Surface), d)
				if d < 4 {
					t.Errorf("S1 %s: wash %s collapsed onto the base: %s vs %s (delta %d)",
						name, n, pCol(ws[n]), pCol(tk.Surface), d)
				}
			}

			// The code plane is the card plane: surface everywhere.
			app.openCodeTab(app.tab(), "main.go")
			pump(tr, 10)
			card := mustFind(t, tr, "reader pane")
			img := tr.Image()
			sheetTop := int(card.Y) + int(sz.TabRowH) + 4
			t.Logf("S1 %s code tab: card=%s sheetTop=%d surface=%s sunken=%s",
				name, pRect(card), sheetTop, pCol(tk.Surface), pCol(tk.Sunken))
			// The band itself: surface just above the content face.
			bandY := int(card.Y) + int(sz.TabRowH) - 2
			if !sameInk(img, int(card.X)+30, bandY, tk.Surface) {
				t.Errorf("S1 %s: the tab band at y=%d reads %s, want surface %s",
					name, bandY, pH(img.RGBAAt(int(card.X)+30, bandY)), pCol(tk.Surface))
			}
			// The content face: the active tab's surface continues; the
			// retired paper inks must not paint.
			probeX := int(card.X) + 30
			if !sameInk(img, probeX, sheetTop+3, tk.Surface) {
				t.Errorf("S1 %s: the content face at %d reads %s, want the card plane %s (tab/editor merge broken)",
					name, sheetTop+3, pH(img.RGBAAt(probeX, sheetTop+3)), pCol(tk.Surface))
			}
			if sameInk(img, probeX, sheetTop+3, tk.Sunken) {
				t.Errorf("S1 %s: the retired sunken paper paints the content face at %d", name, sheetTop+3)
			}
			if sameInk(img, probeX, sheetTop+3, tk.CodeBg) {
				t.Errorf("S1 %s: the retired codeBg paints the content face at %d", name, sheetTop+3)
			}

			// The diff tab: the same paper under its file header. The
			// body column must carry no codeBg and must not read surface
			// once the paper opens.
			tab := app.tab()
			app.openDiffTab(tab, "code.go", false)
			pump(tr, 2)
			waitDiffKey(t, tr, tab, diffKey("code.go", false))
			pump(tr, 6)
			card = mustFind(t, tr, "file diff pane")
			img = tr.Image()
			sheetTop = int(card.Y) + int(sz.TabRowH) + 4
			colX := int(card.X+card.W) - 60
			bg, surface := 0, 0
			for y := sheetTop + 2; y < int(card.Y+card.H)-4; y++ {
				if sameInk(img, colX, y, tk.CodeBg) {
					bg++
				}
				if sameInk(img, colX, y, tk.Surface) {
					surface++
				}
			}
			t.Logf("S1 %s diff tab: card=%s sheetTop=%d codeBg=%d surface=%d", name, pRect(card), sheetTop, bg, surface)
			if bg != 0 {
				t.Errorf("S1 %s: the retired codeBg still paints %d px in the paper column", name, bg)
			}
			if surface == 0 {
				t.Errorf("S1 %s: the paper column never read a surface row — the body is missing", name)
			}
		})
	}
}

// TestCardPhantomRows pins the detail card's row count to the
// changeset's: eight files, eight stat rows — the real machine drew a
// blank band between the fifth and sixth (the "graph 的 file changes
// 有空行" report), and this probe answers whether the phantom rides the
// renderer or the machine.
func TestCardPhantomRows(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := cardPhantomRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	for range 6 {
		tr.Frame()
		time.Sleep(30 * time.Millisecond)
	}
	if wt := app.tab(); wt != nil {
		wt.viewSel = viewHistory
		app.invalidate()
		if rows := wt.commitsSnapshot(); len(rows) > 0 {
			wt.selCommit = rows[0].Hash
		}
	}
	// The changeset's stat rows land on a background loader: wait for
	// the join under one pump series, then ask the row count directly.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tr.Frame()
		time.Sleep(30 * time.Millisecond)
		if wt := app.tab(); wt != nil {
			wt.mu.Lock()
			n, loaded := len(wt.commitFiles), wt.commitFilesLoadedFor
			wt.mu.Unlock()
			if loaded != "" && n == 8 {
				break
			}
		}
	}
	wt := app.tab()
	if wt == nil {
		t.Fatal("no tab")
	}
	wt.mu.Lock()
	n, loaded := len(wt.commitFiles), wt.commitFilesLoadedFor
	paths := make([]string, 0, n)
	for _, f := range wt.commitFiles {
		paths = append(paths, fmt.Sprintf("%q mark=%q adds=%d dels=%d", f.Path, f.Mark, f.Adds, f.Dels))
	}
	wt.mu.Unlock()
	if loaded == "" || n != 8 {
		t.Fatalf("changeset never landed: n=%d loadedFor=%q", n, loaded)
	}
	for i, p := range paths {
		t.Logf("file[%d] %s", i, p)
	}
	pump(tr, 4)
	// The painted truth: every row's leading mark letter sits on its
	// own text line — an extra blank band between rows shows as a
	// ninth line of nothing. The row pitch (the tallest text row's
	// height) answers via the PNG: count the ink lines in the stat
	// column.
	if shotsEnabled() {
		settleShot(tr)
		f, err := os.Create("../../bin/serow/card-phantom.png")
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tr.Image()); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	// The geometry truth: the row button's rect vs its text's rect —
	// the phantoms' air answers in DIPs, per scale. The mac runs 2x.
	for _, sc := range []float32{1, 2} {
		tr.SetScale(sc)
		tr.SetZoom(sc)
		for range 4 {
			tr.Frame()
			time.Sleep(20 * time.Millisecond)
		}
		var pitch []float32
		if wt := app.tab(); wt != nil {
			wt.mu.Lock()
			for _, f := range wt.commitFiles {
				if r, ok := tr.Find(f.Path); ok {
					pitch = append(pitch, r.H)
				}
			}
			wt.mu.Unlock()
		}
		t.Logf("scale %.0f: row button heights %v", sc, pitch)
	}
	tr.SetScale(1)
	tr.SetZoom(1)
	for range 3 {
		tr.Frame()
		time.Sleep(20 * time.Millisecond)
	}
	// The text layer must carry exactly the eight paths; a phantom
	// row shows as an empty keyed row (the ButtonBase's label of ""
	// never lands — but its padding does).
	texts := tr.Texts()
	got := 0
	for _, s := range texts {
		if strings.Contains(s, "cmd/serow/") || strings.Contains(s, "docs/rfcs/") {
			got++
		}
	}
	if got != 8 {
		t.Errorf("stat rows: got %d path texts, want 8: %v", got, texts)
	}
}

func TestInkCheckboxAndChangeRow(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{false, true} {
		t.Run(dThemeName(dark), func(t *testing.T) {
			resetAppState()
			dir := dumpGitRepo(t)
			// code.go staged → its checkbox is ON; untracked.txt stays off.
			if out, err := exec.Command("git", "-C", dir, "add", "code.go").CombinedOutput(); err != nil {
				t.Fatalf("git add: %v\n%s", err, out)
			}
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tr := ui.NewTester(app.view, float32(1100), float32(720))
			tr.SetDark(dark)
			pump(tr, 12)
			tk := tokens(dark)

			on, ok := tr.Find("Include code.go")
			if !ok {
				t.Fatalf("%s: the included checkbox never showed: %v", dThemeName(dark), tr.Texts())
			}
			img := tr.Image()
			if got := img.RGBAAt(int(on.X)+2, int(on.Y+on.H/2)); !pxIs(got, tk.Ink) {
				t.Errorf("%s: checked box face = %v, want ink %v", dThemeName(dark), got, tk.Ink)
			}

			off, ok := tr.Find("Include untracked.txt")
			if !ok {
				t.Fatalf("%s: the unchecked checkbox never showed: %v", dThemeName(dark), tr.Texts())
			}
			if got := img.RGBAAt(int(off.X)+2, int(off.Y+off.H/2)); !pxIs(got, tk.Surface) {
				t.Errorf("%s: unchecked box face = %v, want the card surface %v", dThemeName(dark), got, tk.Surface)
			}
			if got := img.RGBAAt(int(off.X), int(off.Y+off.H/2)); absI(int(got.R), int(tk.HairlineStrong.R)) > 3 ||
				absI(int(got.G), int(tk.HairlineStrong.G)) > 3 || absI(int(got.B), int(tk.HairlineStrong.B)) > 3 {
				t.Errorf("%s: unchecked box border = %v, want line2 %v", dThemeName(dark), got, tk.HairlineStrong)
			}

			// The picked row wears the shelf and 2px mark.
			row, ok := tr.Find("Change code.go")
			if !ok {
				t.Fatalf("%s: the change row never showed: %v", dThemeName(dark), tr.Texts())
			}
			tr.ClickAt(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
			pump(tr, 8)
			row, ok = tr.Find("Change code.go")
			if !ok {
				t.Fatalf("%s: the change row vanished after the pick", dThemeName(dark))
			}
			img = tr.Image()
			midY := int(row.Y + row.H/2)
			for _, x := range []int{1, 2} {
				if got := img.RGBAAt(int(row.X)+x, midY); !pxIs(got, tk.Ink) {
					t.Errorf("%s: selected row mark at x+%d = %v, want ink %v", dThemeName(dark), x, got, tk.Ink)
				}
			}
			if got := img.RGBAAt(int(row.X)+3, midY); !pxIs(got, tk.Sunken) {
				t.Errorf("%s: selected row face = %v, want the shelf %v", dThemeName(dark), got, tk.Sunken)
			}
		})
	}
}

func TestCommitBoxAnatomy(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	// One staged file lands BEFORE the tab opens, so the working set's
	// first snapshot already carries it (the button's earned face).
	if out, err := exec.Command("git", "-C", dir, "add", "code.go").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	tab.commitMsg.Set("the draft")
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 12)

	sz := sizes()
	tk := tokens(true)
	box, ok := tr.Find("commit box")
	if !ok {
		t.Fatalf("the commit box never showed: %v", tr.Texts())
	}
	img := tr.Image()
	// The sheet's face: inset, not the card's surface (sample the empty
	// upper-right of the draft area, clear of the placeholder glyphs).
	faceX := int(box.X+box.W) - int(sz.SheetInset) - 6
	faceY := int(box.Y) + int(box.H/4)
	if got := img.RGBAAt(faceX, faceY); !pxIs(got, tk.CodeBg) {
		t.Errorf("commit box face at (%d,%d) = %v, want the inset paper %v", faceX, faceY, got, tk.CodeBg)
	}
	// The sheet is a fill, not a bordered card.
	if got := img.RGBAAt(int(box.X), int(box.Y+box.H/2)); !pxIs(got, tk.CodeBg) {
		t.Errorf("commit box edge = %v, want the inset paper %v (no resting frame)", got, tk.CodeBg)
	}
	// The primary button spans the sheet's content width and closes
	// inside its bottom breathing.
	btn, ok := tr.Find("Commit action")
	if !ok {
		t.Fatalf("the commit button never showed: %v", tr.Texts())
	}
	wantW := box.W - 2*sz.SheetInset
	if d := btn.W - wantW; d < -1 || d > 1 {
		t.Errorf("commit button width %.1f, want the sheet's content width %.1f (box %.1f, rect %v)", btn.W, wantW, box.W, btn)
	}
	if btn.Y+btn.H > box.Y+box.H-sz.SheetInset+0.5 {
		t.Errorf("commit button bottom %.1f rides past the sheet's inner floor %.1f",
			btn.Y+btn.H, box.Y+box.H-sz.SheetInset)
	}
	// The earned primary face: the accent plate (the enabled state).
	if got := img.RGBAAt(int(btn.X+4), int(btn.Y+btn.H/2)); !pxIs(got, tk.AccentBg) {
		t.Errorf("enabled commit button face = %v, want the accent plate %v", got, tk.AccentBg)
	}
}
