package crane

// chrome_test.go covers the shared window chrome and row controls.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

func shellFloorPNG(t *testing.T, dark bool, path string) {
	t.Helper()
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(dark)
	for range 10 {
		tr.Frame()
		time.Sleep(25 * time.Millisecond)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, tr.Image()); err != nil {
		t.Fatalf("encode: %v", err)
	}
	if buf.Len() == 0 {
		t.Fatalf("%s: the PNG came back empty", path)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// TestShellFloorPNGProbe writes the shell floor PNG pair.
func TestShellFloorPNGProbe(t *testing.T) {
	if err := os.MkdirAll("/tmp/doctor-png", 0o755); err != nil {
		t.Fatal(err)
	}
	shellFloorPNG(t, true, "/tmp/doctor-png/47-shell-floor-dark.png") // probe 先 SetDark
	shellFloorPNG(t, false, "/tmp/doctor-png/46-shell-floor-light.png")
}

// listPanePNG stages the Changes view with the composer earned (a draft
// keeps it up so the segment separators are all on screen) and writes
// the shell's PNG — no image is read back (子代理禁读图).
func listPanePNG(t *testing.T, dark bool, path string) {
	t.Helper()
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the tab never opened")
	}
	tab.commitMsg = "the draft holds the composer on screen"
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(dark)
	for range 10 {
		tr.Frame()
		time.Sleep(25 * time.Millisecond)
	}
	if _, ok := tr.Find("list column card"); !ok {
		t.Fatalf("%s: the list column card never mounted: %v", path, tr.Texts())
	}
	if !tr.HasText("LAST COMMIT") {
		t.Fatalf("%s: the LAST COMMIT segment never showed: %v", path, tr.Texts())
	}
	// The seam's pixel idiom (doctor_block_test's): the floor left of
	// the plate bares the mat, never the card's own surface face — the
	// rim margin is real on both appearances (in the light the mat is a
	// grade darker than the old sunken column, the batch's whole point).
	img := tr.Image()
	tk := tokens(dark)
	plate, ok := tr.Find("list column card")
	if !ok {
		t.Fatalf("%s: the plate rect never showed", path)
	}
	if got := img.RGBAAt(int(plate.X)-4, int(plate.Y+plate.H/2)); pxIs(got, tk.Surface) {
		t.Errorf("%s: the seam beside the card reads the card's face — the floor rim went missing", path)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, tr.Image()); err != nil {
		t.Fatalf("encode: %v", err)
	}
	if buf.Len() == 0 {
		t.Fatalf("%s: the PNG came back empty", path)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// TestListPanePNGProbe writes the list pane PNG pair.
func TestListPanePNGProbe(t *testing.T) {
	if err := os.MkdirAll("/tmp/doctor-png", 0o755); err != nil {
		t.Fatal(err)
	}
	listPanePNG(t, true, "/tmp/doctor-png/49-list-pane-dark.png") // probe 先 SetDark
	listPanePNG(t, false, "/tmp/doctor-png/48-list-pane-light.png")
}

// plateFullPNG stages the full plate with both pane cards.
func plateFullPNG(t *testing.T, dark bool, path string) {
	t.Helper()
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the tab never opened")
	}
	// Active code tab with a diff behind: the working pane card's
	// content face (the "diff pane" plate) backs the plate read.
	i := 0
	for j, ft := range tab.openFiles {
		if ft.kind == fileCode {
			i = j
			break
		}
	}
	app.activateFileTab(tab, i)
	app.termOpen = true
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(dark)
	for range 10 {
		tr.Frame()
		time.Sleep(25 * time.Millisecond)
	}
	if _, ok := tr.Find("list column card"); !ok {
		t.Fatalf("%s: the list column card never mounted: %v", path, tr.Texts())
	}
	if _, ok := tr.Find("Terminal card"); !ok {
		t.Fatalf("%s: the terminal card never mounted: %v", path, tr.Texts())
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, tr.Image()); err != nil {
		t.Fatalf("encode: %v", err)
	}
	if buf.Len() == 0 {
		t.Fatalf("%s: the PNG came back empty", path)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// TestPlateFullPNGProbe writes the full plate PNG pair.
func TestPlateFullPNGProbe(t *testing.T) {
	if err := os.MkdirAll("/tmp/doctor-png", 0o755); err != nil {
		t.Fatal(err)
	}
	plateFullPNG(t, true, "/tmp/doctor-png/51-plate-full-dark.png") // probe 先 SetDark
	plateFullPNG(t, false, "/tmp/doctor-png/50-plate-full-light.png")
}

// strip32AlignPNG stages the two-column band with the terminal card.
func strip32AlignPNG(t *testing.T, dark bool, path string) {
	t.Helper()
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the tab never opened")
	}
	i := 0
	for j, ft := range tab.openFiles {
		if ft.kind == fileCode {
			i = j
			break
		}
	}
	app.activateFileTab(tab, i)
	tab.commitMsg = "the draft holds the composer on screen"
	app.termOpen = true
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(dark)
	for range 10 {
		tr.Frame()
		time.Sleep(25 * time.Millisecond)
	}
	if _, ok := tr.Find("list column card"); !ok {
		t.Fatalf("%s: the list column card never mounted: %v", path, tr.Texts())
	}
	if _, ok := tr.Find("Terminal card"); !ok {
		t.Fatalf("%s: the terminal card never mounted: %v", path, tr.Texts())
	}
	// The aligned column edge (item 3): the terminal card's left edge
	// reads the same x as the working pane card's (one right column, both
	// cards book the same left rim).
	term, ok := tr.Find("Terminal card")
	if !ok {
		t.Fatalf("%s: the terminal card rect missing", path)
	}
	main, ok := tr.Find("diff pane")
	if !ok {
		t.Fatalf("%s: the working pane card missing: %v", path, tr.Texts())
	}
	if d := term.X - main.X; d < -1 || d > 1 {
		t.Errorf("%s: the terminal card's left %.1f off the working card's %.1f", path, term.X, main.X)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, tr.Image()); err != nil {
		t.Fatalf("encode: %v", err)
	}
	if buf.Len() == 0 {
		t.Fatalf("%s: the PNG came back empty", path)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// TestStrip32AlignPNGProbe writes the strip alignment PNG pair.
func TestStrip32AlignPNGProbe(t *testing.T) {
	if err := os.MkdirAll("/tmp/doctor-png", 0o755); err != nil {
		t.Fatal(err)
	}
	strip32AlignPNG(t, true, "/tmp/doctor-png/53-strip32-align-dark.png") // probe 先 SetDark
	strip32AlignPNG(t, false, "/tmp/doctor-png/52-strip32-align-light.png")
}

// blockStage renders one blockShell over a flat sunken field.
func blockStage(c *ui.Context, dark bool, name string) {
	tk, sz := tokens(dark), sizes()
	ui.Column(c).Background(tk.Sunken).Padding(80).Children(func() {
		chrome.BlockShell(c, tk, sz, name).Width(240).Height(120).Shrink(0)
	})
}

// blockLum averages a column's luminance between the plate's corners.
func blockLum(img *image.RGBA, x int, y0, y1 int) float64 {
	total := 0.0
	rows := 0
	for y := y0; y < y1; y++ {
		c := img.RGBAAt(x, y)
		total += 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
		rows++
	}
	return total / float64(rows)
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
		tr := ui.NewTester(func(c *ui.Context) { blockStage(c, dark, "Probe block") }, 400, 300)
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
		tr := ui.NewTester(func(c *ui.Context) { blockStage(c, dark, "Probe block") }, 400, 300)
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

// blockProbeBody builds the PNG probe's card.
func blockProbeBody(c *ui.Context, dark bool) {
	tk, sz := tokens(dark), sizes()
	ui.Column(c).Background(tk.Sunken).Padding(60).Children(func() {
		chrome.BlockShell(c, tk, sz, "Probe block card").Width(460).Height(280).Shrink(0).Children(func() {
			ui.Column(c).Fill().Padding(sz.Gap, sz.Pad).Gap(sz.XS).Children(func() {
				ui.Text(c, "The commit message card").FontSize(sz.TitleSize)
				ui.Text(c, "A resident card: a 12px corner, a paper edge, and no shadow.").FontSize(sz.BodySize)
				ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Radius(sz.BlockRadius).Children(func() {
					ui.Column(c).FillWidth().Gap(2).Children(func() {
						for i := 1; i <= 16; i++ {
							ui.Text(c, fmt.Sprintf("history row %02d — the scroll's round clip is mygo's own", i)).FontSize(sz.MonoSize)
						}
					})
				})
			})
		})
	})
}

// TestBlockShellPNGCaptures writes the light/dark PNG pair.
func TestBlockShellPNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "20-block-shell-light.png"
		if dark {
			name = "21-block-shell-dark.png"
		}
		tr := ui.NewTester(func(c *ui.Context) { blockProbeBody(c, dark) }, 640, 440)
		tr.SetDark(dark)
		pump(tr, 6)
		if !tr.HasText("The commit message card") {
			t.Fatalf("dark=%v: the probe's card face never showed: %v", dark, tr.Texts())
		}
		doctorPNG(t, tr, name)
	}
}

// pr formats a rect as the probe ledger's one-line dump (DIP px).
func pr(v ui.Rect) string {
	return fmt.Sprintf("{x %.1f y %.1f w %.1f h %.1f}", v.X, v.Y, v.W, v.H)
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
	tr := ui.NewTester(app.view, 1100, 720)
	app.openCodeTab(app.tab(), "main.go")
	app.termOpen = true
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
	app.termZoom = false
	app.sidebarCollapsed = false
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

// vcsWait polls a condition across pumped frames — the history and
// file-history walkers land on background goroutines, so the family
// probe rides the probe idiom (deadline + Frame series) instead of a
// fixed frame count.
func vcsWait(t *testing.T, tr *ui.Tester, want func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tr.Frame()
		time.Sleep(25 * time.Millisecond)
		if want() {
			return
		}
	}
	t.Fatalf("pane rim family: the wait never answered: %s (texts %v)", what, tr.Texts())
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
			tr := ui.NewTester(app.view, 1100, 720)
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
			seat := func(fn func()) { wt.mu.Lock(); fn(); wt.mu.Unlock() }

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
				vcsWait(t, tr, func() bool {
					wt.mu.Lock()
					defer wt.mu.Unlock()
					return wt.treeHead != ""
				}, "treeHead")
				wt.mu.Lock()
				wt.fileHistPath, wt.fileHistSel, wt.fileHistPatchOpen = "code.go", "", false
				wt.mu.Unlock()
				var rows []commitRow
				vcsWait(t, tr, func() bool {
					wt.mu.Lock()
					defer wt.mu.Unlock()
					rows = append([]commitRow(nil), wt.fileHistRows...)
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
			pump(tr, 8)
			rail := mustFind(t, tr, "Changes view")
			checkFamily("collapsed")
			workcard := mustFind(t, tr, "diff pane")
			if workcard.X != rail.X+rail.W+sz.ChromeEdge {
				t.Errorf("%s collapsed: workcard.X=%.1f, want the rail card's end + gutter %.1f",
					name, workcard.X, rail.X+rail.W+sz.ChromeEdge)
			}
			app.sidebarCollapsed = false
			pump(tr, 4)
			_ = dir
		})
	}
}

// bndHex renders a pixel or a theme ink as the hex the probe logs
// speak, so the failure lines read in the same ledger as the diagnosis.
func bndHex(c interface{ RGBA() (r, g, b, a uint32) }) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8&0xff, g>>8&0xff, b>>8&0xff)
}

// bndInkHex renders a theme ui.Color in the same hex form.
func bndInkHex(c ui.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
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
			tr := ui.NewTester(app.view, 1100, 720)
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

// labMix mixes a into b by t in Oklab, as mygo's editor.Theme.diff does
// for the washes (ui/editor/theme.go mixLab over internal/gamut's own
// sRGB decode/encode and Oklab matrices — the constants here are theirs,
// so the replica matches to the last rounding step).
func labMix(a, b ui.Color, t float32) ui.Color {
	toLin := func(v uint8) float64 {
		x := float64(v) / 255
		if av := math.Abs(x); av <= 0.04045 {
			return x / 12.92
		} else {
			return math.Copysign(math.Pow((av+0.055)/1.055, 2.4), x)
		}
	}
	toOklab := func(r, g, b float64) (float64, float64, float64) {
		lc := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
		mc := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
		sc := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
		return 0.2104542553*lc + 0.7936177850*mc - 0.0040720468*sc,
			1.9779984951*lc - 2.4285922050*mc + 0.4505937099*sc,
			0.0259040371*lc + 0.7827717662*mc - 0.8086757660*sc
	}
	enc := func(v float64) uint8 {
		v = math.Max(0, math.Min(v, 1))
		var e float64
		if av := math.Abs(v); av <= 0.0031308 {
			e = v * 12.92
		} else {
			e = math.Copysign(1.055*math.Pow(av, 1/2.4)-0.055, v)
		}
		return uint8(e*255 + 0.5)
	}
	lab := func(c ui.Color) (float64, float64, float64) {
		r, g, b := toLin(c.R), toLin(c.G), toLin(c.B)
		return toOklab(r, g, b)
	}
	l1, a1, b1 := lab(a)
	l2, a2, b2 := lab(b)
	tf := float64(t)
	ml, ma, mb := l1+(l2-l1)*tf, a1+(a2-a1)*tf, b1+(b2-b1)*tf
	lc := ml + 0.3963377774*ma + 0.2158037573*mb
	mc := ml - 0.1055613458*ma - 0.0638541728*mb
	sc := ml - 0.0894841775*ma - 1.2914855480*mb
	lc, mc, sc = lc*lc*lc, mc*mc*mc, sc*sc*sc
	return ui.Color{
		R: enc(4.0767416621*lc - 3.3077115913*mc + 0.2309699292*sc),
		G: enc(-1.2684380046*lc + 2.6097574011*mc - 0.3413193965*sc),
		B: enc(-0.0041960863*lc - 0.7034186147*mc + 1.7076147010*sc),
		A: 255,
	}
}

// deltaInk is the max per-channel step between two inks (0..255): the
// visible-contrast unit the S1 acceptance pins the washes against.
func deltaInk(a, b ui.Color) int {
	m := 0
	for _, d := range [][2]uint8{{a.R, b.R}, {a.G, b.G}, {a.B, b.B}} {
		lo, hi := d[0], d[1]
		if lo > hi {
			lo, hi = hi, lo
		}
		if n := int(hi - lo); n > m {
			m = n
		}
	}
	return m
}

// sameInk is the exact-equality pixel read: the fills are solid, both
// inks are tokens, so no tolerance belongs here (a tolerance would eat
// exactly the seam this test hunts).
func sameInk(img *image.RGBA, x, y int, c ui.Color) bool {
	p := img.RGBAAt(x, y)
	return p.R == c.R && p.G == c.G && p.B == c.B && p.A == 0xff
}

// expectedWashes recomputes the four diff washes from the tokens.
func expectedWashes(dark bool, tk theme) map[string]ui.Color {
	add, del := tk.Success, tk.Deletion
	line, gutter := float32(0.12), float32(0.09)
	if dark {
		add, del = tk.Success, tk.Deletion
		line, gutter = float32(0.2), float32(0.15)
	}
	return map[string]ui.Color{
		"addedLine":     labMix(tk.Surface, add, line),
		"deletedLine":   labMix(tk.Surface, del, line),
		"addedGutter":   labMix(tk.Surface, add, gutter),
		"deletedGutter": labMix(tk.Surface, del, gutter),
	}
}

// sweepWash walks the card's body rows and returns, per expected wash,
// the smallest per-pixel max-channel distance found and one witness
// row — the "the wash really painted" proof with real numbers.
func sweepWash(img *image.RGBA, card ui.Rect, bodyTop, bodyBot int, ws map[string]ui.Color) map[string][2]int {
	best := make(map[string][2]int, len(ws))
	for name := range ws {
		best[name] = [2]int{1 << 30, 0}
	}
	w := int(card.X + card.W)
	for y := bodyTop; y <= bodyBot; y++ {
		for x := int(card.X) + 6; x < w-6; x += 4 {
			px := img.RGBAAt(x, y)
			got := ui.Color{R: px.R, G: px.G, B: px.B, A: 255}
			for name, want := range ws {
				d := deltaInk(got, want)
				if d < best[name][0] {
					best[name] = [2]int{d, y}
				}
			}
		}
	}
	return best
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

// cardPhantomRepo builds the eight-file card fixture.
func cardPhantomRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "c@z")
	files := map[string]string{
		"cmd/crane/backend.go":                 "package main\n\n// backend\nfunc backend() {}\n",
		"cmd/crane/diff.go":                    "package main\n\n// diff\nfunc diff() {}\n",
		"cmd/crane/filehist.go":                "package main\n\n// filehist\nfunc filehist() {}\n",
		"cmd/crane/filehist_test.go":           "package main\n\n// test\nfunc filehistTest() {}\n",
		"cmd/crane/shell.go":                   "package main\n\n// shell\nfunc shell() {}\n",
		"cmd/crane/uidump_test.go":             "package main\n\n// uidump\nfunc uidump() {}\n",
		"cmd/crane/views.go":                   "package main\n\n// views\nfunc views() {}\n",
		"docs/rfcs/crane-file-history-spec.md": "# spec\n\nthe file history lane\n",
	}
	for rel, body := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m",
		"cmd/crane: the file history lane — a watched file's commits ride the reader")
	return dir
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
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	for range 6 {
		tr.Frame()
		time.Sleep(30 * time.Millisecond)
	}
	if wt := app.tab(); wt != nil {
		wt.viewSel = viewHistory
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
	img := tr.Image()
	f, err := os.Create("../../bin/crane/card-phantom.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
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
		if strings.Contains(s, "cmd/crane/") || strings.Contains(s, "docs/rfcs/") {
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
			tr := ui.NewTester(app.view, 1100, 720)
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
			if got := img.RGBAAt(int(off.X), int(off.Y+off.H/2)); !pxIs(got, tk.HairlineStrong) {
				t.Errorf("%s: unchecked box border = %v, want line2 %v", dThemeName(dark), got, tk.HairlineStrong)
			}

			// The picked row wears the shelf and 2px mark.
			row, ok := tr.Find("Change code.go")
			if !ok {
				t.Fatalf("%s: the change row never showed: %v", dThemeName(dark), tr.Texts())
			}
			tr.ClickAt(row.X+row.W/2, row.Y+row.H/2)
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
	tab.commitMsg = "the draft"
	tr := ui.NewTester(app.view, 1100, 720)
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

// ---- real-surface probes ----

// decoCellLoc pumps the painter and returns the live-viewport position
// of the first cell matching want, plus the canvas rect.
func decoCellLoc(t *testing.T, tr *ui.Tester, tv *TermView, want func(grid.RenderCell) bool) (row, col int, cx ui.Rect) {
	t.Helper()
	c, ok := tr.Find("Terminal")
	if !ok {
		t.Fatal("no canvas node")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pump(tr, 2)
		tv.RS.Update()
		off, _ := tv.Surf.ViewportStripe()
		for v := 0; v < tv.RS.Lines(); v++ {
			if v-off < 0 {
				continue
			}
			for c2, cell := range tv.RS.Row(v) {
				if want(cell) {
					return v - off, c2, c
				}
			}
		}
	}
	t.Fatal("no cell ever matched")
	return 0, 0, c
}

func hasUnderline(cell grid.RenderCell) bool { return cell.Flags.Has(grid.FlagUnderline) }
func hasDouble(cell grid.RenderCell) bool    { return cell.Flags.Has(grid.FlagDoubleUnderline) }
func hasUndercurl(cell grid.RenderCell) bool { return cell.Flags.Has(grid.FlagUndercurl) }
func hasDotted(cell grid.RenderCell) bool    { return cell.Flags.Has(grid.FlagDottedUnderline) }
func hasDashed(cell grid.RenderCell) bool    { return cell.Flags.Has(grid.FlagDashedUnderline) }
func hasStrikeout(cell grid.RenderCell) bool { return cell.Flags.Has(grid.FlagStrikeout) }
func hasHyperlink(cell grid.RenderCell) bool { return cell.Flags.Has(grid.FlagHyperlink) }

// decoNear reports whether the pixel's color sits within tolerance of
// want (the link test's absII sentence).
func decoNear(c color.RGBA, want ui.Color) bool {
	rr, gg, bb, _ := c.RGBA()
	d := absII(int(rr>>8), int(want.R)) + absII(int(gg>>8), int(want.G)) + absII(int(bb>>8), int(want.B))
	return d < 90
}

// decoInkNear counts the pixels within tolerance of want in the rect.
func decoInkNear(img *image.RGBA, rect image.Rectangle, want ui.Color) int {
	ink := 0
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			if decoNear(img.RGBAAt(x, y), want) {
				ink++
			}
		}
	}
	return ink
}

// decoInkRows counts the inked rows of one column within [y0, y1) —
// the thickness probe.
func decoInkRows(img *image.RGBA, x, y0, y1 int, want ui.Color) int {
	rows := 0
	for y := y0; y < y1; y++ {
		if decoNear(img.RGBAAt(x, y), want) {
			rows++
		}
	}
	return rows
}

// dumpDeco is the memory rule's PNG self-check: DECO_DUMP=1 drops the
// frames the assertions counted so a human (or the implementer) can
// eyeball the decorations.
func dumpDeco(t *testing.T, name string, img *image.RGBA) {
	t.Helper()
	if os.Getenv("DECO_DUMP") == "" {
		return
	}
	f, err := os.Create("/tmp/deco_" + name + ".png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// TestTerminalSGR4PlainUnderlinePaints — SGR 4's solid strip draws at
// the row band's bottom, in the resolved fg, and nothing fg-colored
// sits in the rows just above (the styled blanks carry no glyph ink,
// so any such ink would be a mis-placed strip).
func TestTerminalSGR4PlainUnderlinePaints(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b[4m    \x1b[24m"))
	row, col, cx := decoCellLoc(t, tr, tv, hasUnderline)
	_, u := tv.UlHFor(tv.LastScale)
	bottom := cx.Y + float32(row+1)*tv.CellDipH
	img := tr.Image()
	fg := tv.Theme.FG
	band := image.Rect(int(cx.X+float32(col)*tv.CellDipW), int(bottom-u),
		int(cx.X+float32(col+4)*tv.CellDipW), int(bottom))
	if ink := decoInkNear(img, band, fg); ink < 8 {
		t.Errorf("the solid underline band holds %d fg px, want the 4-cell strip", ink)
	}
	ctl := image.Rect(band.Min.X, band.Min.Y-int(2*u), band.Max.X, band.Min.Y)
	if n := decoInkNear(img, ctl, fg); n != 0 {
		t.Errorf("the control band above the strip holds %d fg px, want none", n)
	}
	dumpDeco(t, "sgr4", img)
}

// TestTerminalSGRDoubleUnderlinePaints — 4:2's two strips land where
// doubleUnderlineMask puts them (bottom [cH−u, cH], top [cH−3u, cH−2u])
// with the one-strip gap between them clean: ink in BOTH strips kills a
// dropped second Fill, the top strip's own band kills a mis-placed Y
// (e.g. [cH−2u, cH−u], which would empty this band and double-paint the
// bottom), and the empty gap band keeps the two from reading as one
// thick solid. Same blank-cells probe as the plain-4 test.
func TestTerminalSGRDoubleUnderlinePaints(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b[4:2m    \x1b[m"))
	row, col, cx := decoCellLoc(t, tr, tv, hasDouble)
	_, u := tv.UlHFor(tv.LastScale)
	bottom := cx.Y + float32(row+1)*tv.CellDipH
	img := tr.Image()
	fg := tv.Theme.FG
	x0 := int(cx.X + float32(col)*tv.CellDipW)
	x1 := int(cx.X + float32(col+4)*tv.CellDipW)
	bot := image.Rect(x0, int(bottom-u), x1, int(bottom))
	if ink := decoInkNear(img, bot, fg); ink < 8 {
		t.Errorf("the double underline's bottom strip holds %d fg px, want the 4-cell strip", ink)
	}
	top := image.Rect(x0, int(bottom-3*u), x1, int(bottom-2*u))
	if ink := decoInkNear(img, top, fg); ink < 8 {
		t.Errorf("the double underline's top strip [cH−3u, cH−2u) holds %d fg px, want the 4-cell strip", ink)
	}
	gap := image.Rect(x0, int(bottom-2*u), x1, int(bottom-u))
	if n := decoInkNear(img, gap, fg); n != 0 {
		t.Errorf("the gap band [cH−2u, cH−u) holds %d fg px, want none — the two strips merged", n)
	}
	above := image.Rect(x0, max(int(bottom-5*u), int(bottom-tv.CellDipH)), x1, int(bottom-3*u))
	if n := decoInkNear(img, above, fg); n != 0 {
		t.Errorf("the control band above the top strip holds %d fg px, want none", n)
	}
	dumpDeco(t, "sgr4_2", img)
}

// TestTerminalSGRDottedUnderlinePaints — 4:4's round dots land in the
// bottom band [cH−u, cH] (the same strip the solid Fill owns) but read
// as dots, not a strip: interior columns of the band go clean between
// the inked ones (the mask's 2·ul gaps, tiled per cell), and the band
// just above stays empty. A dst-Y slip (e.g. the undercurl's [cH−4u,
// cH], or mid-row) empties the bottom band or inks the control band;
// a lost mask would fill the gaps. The blank cells carry no glyph ink,
// so every fg pixel in either band is decoration.
func TestTerminalSGRDottedUnderlinePaints(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b[4:4m      \x1b[m"))
	row, col, cx := decoCellLoc(t, tr, tv, hasDotted)
	_, u := tv.UlHFor(tv.LastScale)
	bottom := cx.Y + float32(row+1)*tv.CellDipH
	img := tr.Image()
	fg := tv.Theme.FG
	x0 := int(cx.X + float32(col)*tv.CellDipW)
	x1 := int(cx.X + float32(col+6)*tv.CellDipW)
	band := image.Rect(x0, int(bottom-u), x1, int(bottom))
	if ink := decoInkNear(img, band, fg); ink < 8 {
		t.Errorf("the dotted band holds %d fg px, want the dot run", ink)
	}
	clean := 0
	for x := x0 + 1; x < x1-1; x++ {
		if decoInkRows(img, x, band.Min.Y, band.Max.Y, fg) == 0 {
			clean++
		}
	}
	if clean < 2 {
		t.Errorf("only %d interior columns of the dotted band went clean — the dots read as a solid strip", clean)
	}
	ctl := image.Rect(x0, int(bottom-2*u), x1, int(bottom-u))
	if n := decoInkNear(img, ctl, fg); n != 0 {
		t.Errorf("the control band above the dot row holds %d fg px, want none", n)
	}
	dumpDeco(t, "sgr4_4", img)
}

// TestTerminalSGRDashedUnderlinePaints checks the painted dash rhythm.
func TestTerminalSGRDashedUnderlinePaints(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.FontPt += 6
	tv.CellDipH = 0 // force measureOnce to remeasure at the bigger font
	pump(tr, 4)
	tv.Surf.Inject([]byte("\x1b[4:5m      \x1b[m"))
	row, col, cx := decoCellLoc(t, tr, tv, hasDashed)
	_, u := tv.UlHFor(tv.LastScale)
	bottom := cx.Y + float32(row+1)*tv.CellDipH
	img := tr.Image()
	fg := tv.Theme.FG
	x0 := int(cx.X + float32(col)*tv.CellDipW)
	x1 := int(cx.X + float32(col+6)*tv.CellDipW)
	band := image.Rect(x0, int(bottom-u), x1, int(bottom))
	if ink := decoInkNear(img, band, fg); ink < 8 {
		t.Errorf("the dashed band holds %d fg px, want the dash runs", ink)
	}
	clean := 0
	for x := x0 + 1; x < x1-1; x++ {
		if decoInkRows(img, x, band.Min.Y, band.Max.Y, fg) == 0 {
			clean++
		}
	}
	if clean < 2 {
		t.Errorf("only %d interior columns of the dashed band went clean — the gaps closed into a solid strip", clean)
	}
	ctl := image.Rect(x0, int(bottom-2*u), x1, int(bottom-u))
	if n := decoInkNear(img, ctl, fg); n != 0 {
		t.Errorf("the control band above the dash row holds %d fg px, want none", n)
	}
	dumpDeco(t, "sgr4_5", img)
}

// TestTerminalSGRUndercurlAndStrikeout — 4:3's wave undulates across
// the run (no flat strip) in the resolved fg; SGR 9's mid strip draws
// in the SGR 58 color and the bottom band stays clean (the glyph-free
// blanks make the two strips separable).
func TestTerminalSGRUndercurlAndStrikeout(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	fg := tv.Theme.FG

	tv.Surf.Inject([]byte("\x1b[4:3m      \x1b[m"))
	row, col, cx := decoCellLoc(t, tr, tv, hasUndercurl)
	_, u := tv.UlHFor(tv.LastScale)
	bottom := cx.Y + float32(row+1)*tv.CellDipH
	img := tr.Image()
	x0 := int(cx.X + float32(col)*tv.CellDipW)
	x1 := int(cx.X + float32(col+6)*tv.CellDipW)
	y0, y1 := int(bottom-4*u), int(bottom)
	minTop, maxTop, inked := math.MaxInt, -1, 0
	for x := x0; x < x1; x++ {
		for y := y0; y < y1; y++ {
			if decoNear(img.RGBAAt(x, y), fg) {
				inked++
				minTop, maxTop = min(minTop, y), max(maxTop, y)
			}
		}
	}
	if inked == 0 {
		t.Fatal("the undercurl band holds no fg ink at all")
	}
	if maxTop-minTop < 1 {
		t.Errorf("the undercurl band is flat (ink span %d px) — the sine never undulated", maxTop-minTop)
	}
	dumpDeco(t, "undercurl", img)

	tv.Surf.Inject([]byte("\x1b[9m\x1b[58;2;0;0;255m    \x1b[m"))
	row, col, cx = decoCellLoc(t, tr, tv, hasStrikeout)
	bottom = cx.Y + float32(row+1)*tv.CellDipH
	cellTop := bottom - tv.CellDipH
	blue := ui.RGB(0, 0, 255)
	img = tr.Image()
	x0 = int(cx.X + float32(col)*tv.CellDipW)
	x1 = int(cx.X + float32(col+4)*tv.CellDipW)
	// the mid strip centers on the cell: [cellTop+(H−u)/2, cellTop+(H+u)/2].
	mid := image.Rect(x0, int(cellTop+(tv.CellDipH-u)/2)-1, x1, int(cellTop+(tv.CellDipH+u)/2)+1)
	if ink := decoInkNear(img, mid, blue); ink < 4 {
		t.Errorf("the strikeout mid strip holds %d blue px, want the 4-cell strip", ink)
	}
	bot := image.Rect(x0, int(bottom-u+1), x1, int(bottom))
	if ink := decoInkNear(img, bot, blue); ink != 0 {
		t.Errorf("the bottom band holds %d blue px under strikeout-only, want none", ink)
	}
	dumpDeco(t, "strikeout", img)
}

// TestTerminalSGR58UnderlineColor — the SGR 58 stream colors the
// underline strip in its own RGB, not the cell's fg.
func TestTerminalSGR58UnderlineColor(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b[58;2;200;30;30;4m    \x1b[m"))
	row, col, cx := decoCellLoc(t, tr, tv, hasUnderline)
	_, u := tv.UlHFor(tv.LastScale)
	bottom := cx.Y + float32(row+1)*tv.CellDipH
	img := tr.Image()
	want := ui.RGB(200, 30, 30)
	band := image.Rect(int(cx.X+float32(col)*tv.CellDipW), int(bottom-u),
		int(cx.X+float32(col+4)*tv.CellDipW), int(bottom))
	if ink := decoInkNear(img, band, want); ink < 8 {
		t.Errorf("the 58-colored strip holds %d matched px, want the 4-cell strip", ink)
	}
	if ink := decoInkNear(img, band, tv.Theme.FG); ink > 0 && tv.Theme.FG != want {
		t.Errorf("the strip also holds %d fg px — the 58 color did not take over", ink)
	}
	dumpDeco(t, "sgr58", img)
}

// TestTerminalHyperlinkPlusPlain4NoDoubleLine — the OSC 8 verdict: a
// link's plain SGR 4 adds nothing the accent hairline doesn't already
// draw (the band's inked-row count matches the link-only baseline);
// the accent line stays the vehicle, so the ink reads accent, not fg.
func TestTerminalHyperlinkPlusPlain4NoDoubleLine(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	accent := tokens(tv.Dark).Accent

	tv.Surf.Inject([]byte("\x1b]8;;https://zeta.example/doc\x1b\\  \x1b]8;;\x1b\\"))
	row, col, cx := decoCellLoc(t, tr, tv, hasHyperlink)
	bottom := cx.Y + float32(row+1)*tv.CellDipH
	img := tr.Image()
	xm := int(cx.X + float32(col)*tv.CellDipW + tv.CellDipW/2)
	base := decoInkRows(img, xm, int(bottom-8), int(bottom), accent)
	dumpDeco(t, "link_only", img)

	tv.Surf.Inject([]byte("\x1b]8;;https://zeta.example/doc\x1b\\\x1b[4m  \x1b]8;;\x1b\\\x1b[m"))
	row, col, cx = decoCellLoc(t, tr, tv, func(cell grid.RenderCell) bool {
		return hasUnderline(cell) && hasHyperlink(cell)
	})
	bottom = cx.Y + float32(row+1)*tv.CellDipH
	img = tr.Image()
	xm = int(cx.X + float32(col)*tv.CellDipW + tv.CellDipW/2)
	both := decoInkRows(img, xm, int(bottom-8), int(bottom), accent)
	if both == 0 {
		t.Fatal("the link ⊕ underline band holds no accent ink at all")
	}
	if d := both - base; d > 1 || d < -1 {
		t.Errorf("link-only band has %d accent rows, link ⊕ plain-4 has %d — the solid strip double-painted", base, both)
	}
	if n := decoInkNear(img, image.Rect(xm, int(bottom-8), xm+1, int(bottom)), tv.Theme.FG); n > 0 && tv.Theme.FG != accent {
		t.Errorf("the band holds %d fg px — an fg strip painted next to the accent line", n)
	}
	dumpDeco(t, "link_plus_4", img)
}

// TestTerminalWideGlyphUnderlineSeam — a wide CJK's underline covers
// lead AND spacer as one seamless band: the spacer mirrors the lead's
// flags (the pen template projects it), and no column in the two-cell
// span goes uninked.
func TestTerminalWideGlyphUnderlineSeam(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b[4m中\x1b[m"))
	decoCellLoc(t, tr, tv, hasUnderline) // settle the paint side
	// the spacer mirror itself, straight off the snapshot
	tv.RS.Update()
	gRow, gCol := -1, -1
	for v := 0; v < tv.RS.Lines() && gRow < 0; v++ {
		for c, cell := range tv.RS.Row(v) {
			if hasUnderline(cell) && cell.IsWide() {
				gRow, gCol = v, c
				break
			}
		}
	}
	if gRow < 0 {
		t.Fatal("no wide underline cell ever landed")
	}
	row, col := gRow, gCol
	spacer := tv.RS.Row(row)[col+1]
	if !spacer.IsSpacer() || !spacer.Flags.Has(grid.FlagUnderline) {
		t.Fatalf("the wide lead's spacer lost the mirror: wide=%v flags=%04x", spacer.IsSpacer(), spacer.Flags)
	}
	// the grid row maps to the viewport one back through the view stripe
	off, _ := tv.Surf.ViewportStripe()
	if row-off < 0 {
		t.Skip("the wide cell scrolled into history")
	}
	cx, _ := tr.Find("Terminal")
	_, u := tv.UlHFor(tv.LastScale)
	bottom := cx.Y + float32(row-off+1)*tv.CellDipH
	img := tr.Image()
	fg := tv.Theme.FG
	broken := 0
	for x := int(cx.X + float32(col)*tv.CellDipW); x < int(cx.X+float32(col+2)*tv.CellDipW); x++ {
		if decoInkRows(img, x, int(bottom-u), int(bottom), fg) == 0 {
			broken++
		}
	}
	if broken > 0 {
		t.Errorf("%d columns of the two-cell underline band went uninked — the strip broke at the lead/spacer seam", broken)
	}
	dumpDeco(t, "wide_seam", img)
}

// TestTerminalDecorationThicknessCraneParity checks stroke floors.
func TestTerminalDecorationThicknessCraneParity(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tr.SetScale(2)
	pump(tr, 30)
	tv.RS.Update()
	const z = 2 // the tester's own device scale: image px = DIP × z

	extent := func(cx ui.Rect, row, col, ncol int, fromDip, toDip float32) (inked, minTop, maxTop int) {
		img := tr.Image()
		fg := tv.Theme.FG
		minTop, maxTop = 1<<30, -1
		x0 := int((cx.X + float32(col)*tv.CellDipW) * z)
		x1 := int((cx.X + float32(col+ncol)*tv.CellDipW) * z)
		y0 := int((cx.Y + (float32(row)+fromDip)*tv.CellDipH) * z)
		y1 := int((cx.Y + (float32(row)+toDip)*tv.CellDipH) * z)
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				if decoNear(img.RGBAAt(x, y), fg) {
					inked++
					minTop, maxTop = min(minTop, y), max(maxTop, y)
				}
			}
		}
		return inked, minTop, maxTop
	}
	// The solid strip is two device pixels tall.
	tv.Surf.Inject([]byte("\x1b[4m    \x1b[m"))
	row, col, cx := decoCellLoc(t, tr, tv, hasUnderline)
	// The scan spans the WHOLE cell (styled blanks carry no other ink),
	// so the stroke's full height reads — a band tight around the
	// expected hairline would truncate the fat stroke the probe exists
	// to catch.
	inked, minTop, maxTop := extent(cx, row, col, 3, 0.05, 1.0)
	if inked == 0 {
		t.Fatal("the solid strip holds no fg ink at scale 2")
	}
	// The oracle is an independent copy of the formula.
	uHpx := max(2, int(math.Round(float64(tv.CellDipH*2)))/12)
	h := maxTop - minTop + 1
	if h > uHpx+1 {
		t.Errorf("the solid strip is %d image px tall, want crane's device floor (%d ± ceil dust)", h, uHpx)
	}

	// The undercurl (4:3 over blanks): the wave rides INSIDE a
	// 4·ulH = 8-image-px box — crest to trough ~5 px. The retired form
	// (~4× thicker) spanned 20+.
	tv.Surf.Inject([]byte("\x1b[4:3m    \x1b[m"))
	row, col, cx = decoCellLoc(t, tr, tv, hasUndercurl)
	inked, minTop, maxTop = extent(cx, row, col, 3, 0.05, 1.0)
	if inked == 0 {
		t.Fatal("the undercurl band holds no fg ink at scale 2")
	}
	span := maxTop - minTop + 1
	if span > 4*uHpx {
		t.Errorf("the undercurl ink spans %d image px, want ≤ the crane band's 4·ulH = %d (the retired form drew ~4×)", span, 4*uHpx)
	}
	if span < 3 {
		t.Errorf("the undercurl ink spans only %d image px — the sine went flat", span)
	}
}

// zzGray8 collapses a pixel to one gray step — the channel mean; the
// tokens are near-neutral, so a single 0..255 ladder carries both
// appearances. RGBAAt hands back color.RGBA, the premultiplied read —
// an opaque token's channels read back verbatim (pxIs's note).
func zzGray8(px color.RGBA) int {
	return (int(px.R) + int(px.G) + int(px.B)) / 3
}

// zzSeamState builds the judged face: Changes view, a picked dirty file
// (a real diff behind the working pane card), the terminal panel open —
// the verdict's own state — and returns the tester plus the two cards'
// rects.
func zzSeamState(t *testing.T, dark bool) (tr *ui.Tester, bottom, term ui.Rect) {
	t.Helper()
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{
		"hello.txt": "hello\nline two\nline three\n",
	})
	// The dirt: one worktree edit so the Changes list holds a picked
	// row and the working pane card carries a diff, the judged face.
	if err := writeWorktreeFile(dir+"/hello.txt", "hello\nline two\nCHANGED\nnew tail\n"); err != nil {
		t.Fatalf("dirty the worktree: %v", err)
	}
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the tab never opened")
	}
	tab.viewSel = viewChanges
	tab.selFile = "hello.txt"
	app.termOpen = true
	app.termCollapsed = false
	app.termZoom = false
	tr = ui.NewTester(app.view, 1200, 800)
	tr.SetDark(dark) // probe 先 SetDark — the capture idiom
	pump(tr, 10)
	var ok bool
	bottom, ok = tr.Find("diff pane")
	if !ok {
		t.Fatalf("the working diff pane never mounted: %v", tr.Texts())
	}
	term, ok = tr.Find("Terminal card")
	if !ok {
		t.Fatalf("the terminal card never mounted: %v", tr.Texts())
	}
	// One card must end where the other's sky begins — the seam the
	// verdict judged; any overlap is a different defect and no seam to
	// walk.
	if int(bottom.Y+bottom.H) > int(term.Y) {
		t.Fatalf("the cards overlap (%.1f..%.1f vs %.1f) — no seam to scan",
			bottom.Y, bottom.Y+bottom.H, term.Y)
	}
	return tr, bottom, term
}

// zzDumpPNG writes the probe's capture for the human's pixel read; a
// trivial byte count means the capture lied (doctorPNG's own floor).
func zzDumpPNG(t *testing.T, tr *ui.Tester, name string) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, tr.Image()); err != nil {
		t.Fatalf("encode %s: %v", name, err)
	}
	if buf.Len() < 1024 {
		t.Fatalf("%s: the PNG came back tiny (%d B)", name, buf.Len())
	}
	p := filepath.Join("/tmp/doctor-png", name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
}

// TestZZSeamDivider walks the seam between the diff card and the
// terminal card on both appearances and holds the 判罚's two clauses.
// RED on the current tree: the split's divider line rides the seam's
// first row on both.
func TestTerminalSeamFreeOfDivider(t *testing.T) {
	for _, dark := range []bool{true, false} {
		name := "zz-seam-light.png"
		if dark {
			name = "zz-seam-dark.png"
		}
		tr, bottom, term := zzSeamState(t, dark)
		zzDumpPNG(t, tr, name)

		tk := tokens(dark)
		floorG := zzGray8(color.RGBA{R: tk.Floor.R, G: tk.Floor.G, B: tk.Floor.B, A: 255})
		img := tr.Image()

		// The scan window: the seam's own rows (the rect end-exclusive,
		// so the seam's first row is int(bottom.Y+H)) over the cards'
		// span plus a two-pixel breath, so a divider poking past a
		// card's edge cannot hide outside the window.
		x0 := int(min(bottom.X, term.X)) - 2
		x1 := int(max(bottom.X+bottom.W, term.X+term.W)) + 2
		y0 := int(bottom.Y + bottom.H)
		y1 := int(term.Y) // exclusive

		// The band windows: dark keeps the 判罚's measured 33..52 (the
		// divider reads 42–43 over the 29–30 floor); light takes the
		// divider's own depth — no less than 8 steps under the floor,
		// while the cards' legit shadow breathes within 4 of it. inBand
		// governs the RUN clause, offFloor the FLOOD clause: the same
		// window in light (the divider is the only thing that darkens a
		// light seam), the 判罚's own pair in dark.
		var inBand, offFloor func(g int) bool
		if dark {
			inBand = func(g int) bool { return g >= 33 && g <= 52 }
			offFloor = func(g int) bool { return g > 32 }
		} else {
			inBand = func(g int) bool { return g <= floorG-8 }
			offFloor = func(g int) bool { return g <= floorG-8 }
		}

		type rowHit struct {
			y, start, end, count int
		}
		var flood []rowHit
		overflow := rowHit{-1, -1, -1, 0}
		shared := int(min(bottom.X, term.X)) // the cards' one left rim

		for y := y0; y < y1; y++ {
			run, best, start, end, count := 0, 0, -1, -1, 0
			for x := x0; x < x1 && x < img.Bounds().Dx(); x++ {
				g := zzGray8(img.RGBAAt(x, y))
				if inBand(g) {
					if run == 0 {
						start = x
					}
					run++
					end = x
					if run > best {
						best = run
					}
				} else {
					run = 0
				}
				if offFloor(g) {
					count++
				}
			}
			if count >= 40 {
				flood = append(flood, rowHit{y, start, end, count})
			}
			if best > 200 && best > shared {
				overflow = rowHit{y, start, end, best}
			}
		}

		band := "33..52 (the 判罚's measured 41–43)"
		if !dark {
			band = fmt.Sprintf("0..%d (the divider ~%d under the floor %d)", floorG-8, floorG-14, floorG)
		}
		if overflow.y >= 0 {
			t.Errorf("divider line overflows the seam: dark=%v row y=%d carries a %dpx band run at x %d..%d (gray window %s), wider than the cards' shared left x %d — the SplitVertical divider paints the hairline over the floor, across both cards' corners",
				dark, overflow.y, overflow.count, overflow.start, overflow.end, band, shared)
		}
		for _, f := range flood {
			t.Errorf("a 1px hairline floods the seam: dark=%v row y=%d holds %d off-floor pixels (x %d..%d), the verdict's cap is 40 — a 1px hairline runs ~735–834px and cannot hide under it",
				dark, f.y, f.count, f.start, f.end)
		}
		if t.Failed() {
			t.Logf("the seam rows scanned: y %d..%d of x %d..%d; the capture rides /tmp/doctor-png/%s", y0, y1-1, x0, x1, name)
		}
	}
}

// The status items ride the band's centerline.
func TestTitleWidgetsOnLightsLine(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	tr.SetTitleBar(ui.TitleBar{Height: 38, Left: 64})
	statusRect, _ := tr.Find("status card")
	bandMid := statusRect.Y + statusRect.H/2
	for _, sc := range []float32{1, 2} {
		if sc != 1 {
			tr.SetScale(sc)
		}
		pump(tr, 6)
		img := tr.Image()
		tk := tokens(true)
		for _, label := range []string{"Switch repository", "Current branch main; switch branch"} {
			r, ok := tr.Find(label)
			if !ok {
				t.Fatalf("dpr%v: %q missing: %v", sc, label, tr.Texts())
			}
			// The box mid on the band's centerline: the flush seat hands
			// the band its 22 and the paper edge its own (the window's
			// bottom hairline) — 720−1−11 = 708 in DIPs at BOTH scales
			// (rects read DIPs; the ink below answers in device px).
			mid := r.Y + r.H/2
			if !within(mid, bandMid, 1) {
				t.Errorf("dpr%v: %s mid %.2f off the band's centerline %.1f (box %.1f..%.1f)", sc, label, mid, bandMid, r.Y, r.Y+r.H)
			}
			// The ink mid rule-1 close behind: the drawn face (icon +
			// name + chevron) answers in device pixels at the same line.
			txTop, txBot, _, _ := inkBox(img, ui.Rect{X: r.X * sc, Y: r.Y * sc, W: r.W * sc, H: r.H * sc}, voice3(tk.Ink), voice3(tk.Muted))
			if txTop < 0 {
				t.Fatalf("dpr%v: %s ink never painted", sc, label)
			}
			if d := midOf(txTop, txBot) - int(bandMid*float32(sc)); d < -2 || d > 2 {
				t.Errorf("dpr%v: %s ink mid %d..%d (%d) off the band's line %.1f", sc, label, txTop, txBot, midOf(txTop, txBot), bandMid)
			}
		}
	}
}

const (
	probeRowCellW = 440
	probeRowCellH = 112
	probeRowScale = 2
)

// listRowCell is one cell of the board.
type listRowCell struct {
	name  string
	state chrome.RowState
	// hover and focus drive the two live states; the rest are built in.
	hover bool
	focus bool
}

func listRowCells() []listRowCell {
	return []listRowCell{
		{name: "rest"},
		{name: "hover", hover: true},
		{name: "selected", state: chrome.RowState{Selected: true}},
		{name: "focus", focus: true},
		{name: "disabled", state: chrome.RowState{Disabled: true}, hover: true}, // hovered to prove "no wash"
		{name: "dirty", state: chrome.RowState{Dirty: true}},
		{name: "error", state: chrome.RowState{Failed: true}},
		{name: "loading", state: chrome.RowState{Loading: true}},
		{name: "drag", state: chrome.RowState{Dragging: true}},
	}
}

// listRowCellView draws one cell: a card on the window floor carrying a
// caps state label and the row itself. The drag cell keeps its clipping
// open so the float shadow can breathe over the card edge, as a lifted
// piece does.
func listRowCellView(c *ui.Context, cell listRowCell) {
	c.SetTheme(appTheme(c.Theme().Dark))
	tk := tokens(c.Theme().Dark)
	sz := sizes()
	ui.Column(c).FillWidth().FillHeight().Background(tk.Floor).Padding(sz.Gap).
		Children(func() {
			card := ui.Column(c).FillWidth().Shrink(0).Background(tk.Surface).
				BorderWidth(sz.HairlineW).BorderColor(tk.BlockEdge).
				Radius(sz.CardRadius).Padding(sz.SheetInset).Gap(sz.XS).
				Label(cell.name + " card")
			if !cell.state.Dragging {
				card.Clip()
			}
			card.Children(func() {
				ui.Text(c, strings.ToUpper(cell.name)).FontSize(sz.CardCaps).
					FontWeight(600).LetterSpacing(0.10 * sz.CardCaps).
					TextColor(tk.Muted).Shrink(0)
				listRowSpecimen(c, tk, sz, cell)
			})
		})
}

// listRowSpecimen is the row itself: the same anatomy as a Changes row
// (status letter, name, directory, trailing counts), driven only by the
// family's state grammar.
func listRowSpecimen(c *ui.Context, tk theme, sz metrics, cell listRowCell) {
	row := ui.ButtonBase(c.Key("list row " + cell.name)).
		Height(sz.RowH).FillWidth().Shrink(0).
		Radius(sz.RadiusS).PaddingX(sz.Gap).Gap(sz.Gap).
		Label("row " + cell.name)
	row.Background(chrome.RowFaceState(row, cell.state, tk))
	row = chrome.RowDisabled(row, cell.state)
	chrome.RowStateMark(row, cell.state, tk, sz)
	row = chrome.RowDragLift(row, cell.state, tk.Dark)
	row.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
			ui.Text(c, "M").Font(diffFont).FontSize(sz.MonoSize).
				TextColor(chrome.RowInk(tk, cell.state)).Shrink(0)
			ui.Text(c, "shell.go").FontSize(sz.BodySize).
				TextColor(chrome.RowInk(tk, cell.state)).Shrink(1).MaxLines(1).
				MinWidth(sz.RowMinVis)
			ui.Text(c, "cmd/crane").FontSize(sz.BodySize).
				TextColor(chrome.RowMutedInk(tk, cell.state)).Shrink(1).MaxLines(1).
				MinWidth(0)
			ui.Spacer(c).Grow(1)
			ui.Text(c, "+12").Font(diffFont).FontSize(sz.MonoSize).
				TextColor(chrome.RowVoice(cell.state, tk.Success)).Shrink(0)
			ui.Text(c, "−3").Font(diffFont).FontSize(sz.MonoSize).
				TextColor(chrome.RowVoice(cell.state, tk.DeleText)).Shrink(0)
			if cell.state.Dirty {
				// The dirty dot's slot (5px + one 4px step): the state
				// overlay owns the trailing padding, the content yields it.
				ui.Box(c).Width(5 + sz.XS).Shrink(0)
			}
		})
	})
}

// renderListRowCell renders one cell and returns its image, the row's DIP
// rect, the name text's rect and the +count's rect. The live states are
// driven after the first frames: the pointer moves onto the row (hover),
// or Tab hands it the keyboard focus.
func renderListRowCell(t *testing.T, dark bool, cell listRowCell) (*image.RGBA, ui.Rect, ui.Rect, ui.Rect) {
	t.Helper()
	tr := ui.NewTester(func(c *ui.Context) { listRowCellView(c, cell) },
		probeRowCellW, probeRowCellH)
	tr.SetDark(dark)
	tr.SetScale(probeRowScale)
	pump(tr, 3)
	if cell.hover || cell.focus {
		r, ok := tr.Find("row " + cell.name)
		if !ok {
			t.Fatalf("%s/%s: row never showed", themeName(dark), cell.name)
		}
		if cell.hover {
			tr.Move(r.X+r.W/2, r.Y+r.H/2)
		}
		if cell.focus {
			tr.Key(0, ui.KeyTab)
		}
		pump(tr, 3)
	}
	r, ok := tr.Find("row " + cell.name)
	if !ok {
		t.Fatalf("%s/%s: row never showed", themeName(dark), cell.name)
	}
	name, ok := tr.Find("shell.go")
	if !ok {
		t.Fatalf("%s/%s: name never showed", themeName(dark), cell.name)
	}
	count, ok := tr.Find("+12")
	if !ok {
		t.Fatalf("%s/%s: count never showed", themeName(dark), cell.name)
	}
	return tr.Image(), r, name, count
}

func themeName(dark bool) string {
	if dark {
		return "dark"
	}
	return "light"
}

// --- pixel helpers (rects are DIPs; the image is probeRowScale px/DIP) ---

func probeRGBA(c ui.Color) color.RGBA {
	return color.RGBA{R: c.R, G: c.G, B: c.B, A: 255}
}

func probeDist(a, b color.RGBA) int {
	dr, dg, db := int(a.R)-int(b.R), int(a.G)-int(b.G), int(a.B)-int(b.B)
	return dr*dr + dg*dg + db*db
}

func probeSample(img *image.RGBA, x, y float32) color.RGBA {
	return img.RGBAAt(int(x*probeRowScale), int(y*probeRowScale))
}

// probeScan reports whether the DIP rect carries want exactly.
func probeScan(img *image.RGBA, r ui.Rect, want ui.Color) bool {
	x0 := int(r.X * probeRowScale)
	y0 := int(r.Y * probeRowScale)
	x1 := int((r.X + r.W) * probeRowScale)
	y1 := int((r.Y + r.H) * probeRowScale)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if pxIs(img.RGBAAt(x, y), want) {
				return true
			}
		}
	}
	return false
}

// probeClosest is the nearest distance from the rect's pixels to want —
// the text-ink check's measure, since glyph anti-aliasing never promises
// one exact pixel.
func probeClosest(img *image.RGBA, r ui.Rect, want ui.Color) int {
	x0 := int(r.X * probeRowScale)
	y0 := int(r.Y * probeRowScale)
	x1 := int((r.X + r.W) * probeRowScale)
	y1 := int((r.Y + r.H) * probeRowScale)
	best := 1 << 30
	w := probeRGBA(want)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if d := probeDist(img.RGBAAt(x, y), w); d < best {
				best = d
			}
		}
	}
	return best
}

func probeRowMid(r ui.Rect) float32 { return r.Y + r.H/2 }

// TestProbeListRowStates checks each state's defining pixels.
func TestProbeListRowStates(t *testing.T) {
	// The board is the default type scale; a settings test earlier in the
	// run may have moved the sizes.
	savedUI, savedCode := uiPt, codePt
	uiPt, codePt = float32(DefaultUIPt), float32(DefaultCodePt)
	t.Cleanup(func() { uiPt, codePt = savedUI, savedCode })

	for _, dark := range []bool{false, true} {
		t.Run(themeName(dark), func(t *testing.T) {
			tk := tokens(dark)
			cells := listRowCells()
			imgs := make([]*image.RGBA, len(cells))
			rows := make([]ui.Rect, len(cells))
			for i, cell := range cells {
				img, row, name, count := renderListRowCell(t, dark, cell)
				imgs[i], rows[i] = img, row
				checkListRowCell(t, dark, tk, cell, img, row, name, count)
			}
			// The drag shadow's witness needs the rest cell, which is the
			// same layout: a point under the row darkens only when lifted.
			rest, drag := imgs[0], imgs[8]
			underY := rows[0].Y + rows[0].H + 4
			underX := rows[0].X + rows[0].W/2
			restPx, dragPx := probeSample(rest, underX, underY), probeSample(drag, underX, underY)
			if probeDist(restPx, dragPx) == 0 {
				t.Errorf("%s: drag cell casts no shadow under the row: %v vs %v",
					themeName(dark), restPx, dragPx)
			}
			saveListRowBoard(t, dark, imgs)
		})
	}
}

func checkListRowCell(t *testing.T, dark bool, tk theme, cell listRowCell, img *image.RGBA, row, name, count ui.Rect) {
	t.Helper()
	mid := probeRowMid(row)
	faceX := row.X + 4 // inside the row's leading padding, on the face
	face := func() color.RGBA { return probeSample(img, faceX, mid) }
	switch cell.name {
	case "rest":
		if got := face(); !pxIs(got, tk.Surface) {
			t.Errorf("%s/rest: face %v, want the card surface %v (no wash)",
				themeName(dark), got, tk.Surface)
		}
	case "hover":
		if got := face(); !pxIs(got, tk.Sunken2) {
			t.Errorf("%s/hover: face %v, want the raise face %v",
				themeName(dark), got, tk.Sunken2)
		}
		if pxIs(face(), tk.Accent) {
			t.Errorf("%s/hover: the accent leaked into a hover", themeName(dark))
		}
	case "selected":
		if got := face(); !pxIs(got, tk.Sunken) {
			t.Errorf("%s/selected: face %v, want the shelf %v",
				themeName(dark), got, tk.Sunken)
		}
		mark := ui.Rect{X: row.X + 1, Y: mid - 1, W: 2, H: 2}
		if !probeScan(img, mark, tk.Ink) {
			t.Errorf("%s/selected: the 2px ink left mark is missing", themeName(dark))
		}
	case "focus":
		// The ring is 2 DIP wide, one DIP outside the row: the strip just
		// off each edge must carry the accent. All four sides prove it is
		// not clipped.
		ring := []ui.Rect{
			{X: row.X - 4, Y: mid - 1, W: 3, H: 2},
			{X: row.X + row.W + 1, Y: mid - 1, W: 3, H: 2},
			{X: row.X + row.W/2 - 1, Y: row.Y - 4, W: 2, H: 3},
			{X: row.X + row.W/2 - 1, Y: row.Y + row.H + 1, W: 2, H: 3},
		}
		for i, strip := range ring {
			if !probeScan(img, strip, tk.Accent) {
				t.Errorf("%s/focus: ring side %d missing the accent (clipped?)",
					themeName(dark), i)
			}
		}
	case "disabled":
		// 40% ink, never a wash — the cell is under the pointer too.
		if got := face(); !pxIs(got, tk.Surface) {
			t.Errorf("%s/disabled: face %v, want the card surface %v (no wash)",
				themeName(dark), got, tk.Surface)
		}
		full := probeClosest(img, name, tk.Ink)
		forty := probeClosest(img, name, tk.Surface.Mix(tk.Ink, 0.4))
		if forty >= full {
			t.Errorf("%s/disabled: the name ink reads closer to full ink (d²=%d) than to 40%% (d²=%d)",
				themeName(dark), full, forty)
		}
		// The semantic voices dim with the rest of the row.
		fullCount := probeClosest(img, count, tk.Success)
		dimCount := probeClosest(img, count, tk.Surface.Mix(tk.Success, 0.4))
		if dimCount >= fullCount {
			t.Errorf("%s/disabled: the +count stays at full voice (d²=%d) instead of 40%% (d²=%d)",
				themeName(dark), fullCount, dimCount)
		}
	case "dirty":
		// The dot's slot: 5px at sz.gap in from the row's trailing edge.
		dot := ui.Rect{
			X: row.X + row.W - 11, Y: mid - 1,
			W: 2, H: 2,
		}
		if !probeScan(img, dot, tk.Muted) {
			t.Errorf("%s/dirty: the 5px muted dot is missing", themeName(dark))
		}
	case "error":
		edge := ui.Rect{X: row.X - 1, Y: mid - 1, W: 2, H: 2}
		if !probeScan(img, edge, tk.Deletion) {
			t.Errorf("%s/error: the 1px deletion edge is missing", themeName(dark))
		}
		if probeClosest(img, name, tk.Deletion) >= probeClosest(img, name, tk.Ink) {
			t.Errorf("%s/error: the name ink is not the deletion voice", themeName(dark))
		}
	case "loading":
		bar := ui.Rect{X: row.X + 8, Y: row.Y, W: row.W - 16, H: 1}
		if !probeScan(img, bar, tk.Muted) {
			t.Errorf("%s/loading: the 2px bar is missing from the row's top edge", themeName(dark))
		}
	case "drag":
		lift := ui.Rect{X: row.X - 1, Y: mid - 1, W: 2, H: 2}
		if !probeScan(img, lift, tk.HairlineStrong) {
			t.Errorf("%s/drag: the lifted piece's 1px line2 edge is missing", themeName(dark))
		}
	}
	// The row must never wear the accent except the focus ring.
	if cell.name != "focus" && !cell.state.Failed && probeScan(img, row, tk.Accent) {
		t.Errorf("%s/%s: the accent appears inside the row's box", themeName(dark), cell.name)
	}
}

// saveListRowBoard stitches the nine cells into a 3×3 board with hairline
// separators and writes it to bin/crane.
func saveListRowBoard(t *testing.T, dark bool, imgs []*image.RGBA) {
	t.Helper()
	if len(imgs) != 9 {
		t.Fatalf("board needs nine cells, got %d", len(imgs))
	}
	cw := imgs[0].Rect.Dx()
	ch := imgs[0].Rect.Dy()
	board := image.NewRGBA(image.Rect(0, 0, 3*cw, 3*ch))
	sep := probeRGBA(tokens(dark).HairlineStrong)
	for i, img := range imgs {
		col, row := i%3, i/3
		x, y := col*cw, row*ch
		draw.Draw(board, image.Rect(x, y, x+cw, y+ch), img, image.Point{}, draw.Src)
		probeStroke(board, x, y, cw, ch, sep)
	}
	name := fmt.Sprintf("../../bin/crane/probe-listrow-states-%s.png", themeName(dark))
	f, err := os.Create(name)
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	if err := png.Encode(f, board); err != nil {
		f.Close()
		t.Fatalf("encode %s: %v", name, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close %s: %v", name, err)
	}
	t.Logf("%s: wrote 9 states", name)
}

func probeStroke(img *image.RGBA, x, y, w, h int, c color.RGBA) {
	for i := x; i < x+w; i++ {
		img.SetRGBA(i, y, c)
		img.SetRGBA(i, y+h-1, c)
	}
	for j := y; j < y+h; j++ {
		img.SetRGBA(x, j, c)
		img.SetRGBA(x+w-1, j, c)
	}
}

func TestProbeRailRect(t *testing.T) {
	for _, leg := range []struct {
		name string
		open func() (*ui.Tester, string)
	}{
		{"doctor", func() (*ui.Tester, string) {
			tr, _, _ := openDoctorFlowSize(t, 1100, 720, doctorMapReport(), nil, nil)
			return tr, "repo"
		}},
		{"files", func() (*ui.Tester, string) {
			tr, _, dir := statusProbeSetup(t, viewFiles)
			return tr, dir
		}},
	} {
		tr, dir := leg.open()
		rail, ok := tr.Find("rail card")
		if !ok {
			t.Fatalf("%s: rail card missing: %v", leg.name, tr.Texts())
		}
		gear, ok := tr.Find("Settings")
		if !ok {
			t.Fatalf("%s: gear missing", leg.name)
		}
		sz := sizes()
		winH := 720
		barTop := float32(winH) - sz.HairlineW - sz.Pad - sz.StatusH
		gap := rail.Y + rail.H - (gear.Y + gear.H)
		t.Logf("%s: rail %.1f..%.1f, gear %.1f..%.1f, gap %.1f (pad %.1f + margin %.1f = %.1f), statusTop %.1f",
			leg.name, rail.Y, rail.Y+rail.H, gear.Y, gear.Y+gear.H, gap, sz.RailPad, sz.Gap, sz.RailPad+sz.Gap, barTop)
		// The gear seat is railPad plus the card border.
		want := sz.RailPad + sz.HairlineW
		if gap > want+0.5 {
			t.Errorf("%s: the gear rides %.1f above the rail's foot, want the %.1f seat",
				leg.name, gap, want)
		}
		// The rail card's bottom keeps the band's shared geometry (the
		// list card ends at the same line — the shipped look).
		listCard, ok := tr.Find("list column card")
		if ok && rail.Y+rail.H != listCard.Y+listCard.H {
			t.Errorf("%s: the rail card's foot %.1f disagrees with the list card's %.1f",
				leg.name, rail.Y+rail.H, listCard.Y+listCard.H)
		}
		_ = filepath.Base(dir)
	}
}

func TestProbeStatusBarOverflow(t *testing.T) {
	for _, view := range []viewKind{viewGraph, viewFiles} {
		t.Run(viewName(view), func(t *testing.T) {
			tr, _, dir := statusProbeSetup(t, view)

			// The bar label lands on the bottom band.
			lbl, ok := tr.Find(filepath.Base(dir))
			if !ok {
				t.Fatalf("%s: the status bar never showed the cwd label: %v", viewName(view), tr.Texts())
			}
			winH := 720
			sz := sizes()
			barTop := float32(winH) - sz.HairlineW - sz.Pad - sz.StatusH
			barBot := barTop + sz.StatusH
			if lbl.Y < barTop || lbl.Y+lbl.H > barBot {
				t.Errorf("%s: the cwd label sat at y=%.1f..%.1f, want inside the bar %.1f..%.1f (the bar left the window)",
					viewName(view), lbl.Y, lbl.Y+lbl.H, barTop, barBot)
			}

			// Diagnostics: the chain's rects — strip, card, rail, a body
			// row, the tail note — the overflow's owner shows here.
			for _, s := range []string{"tool strip", "list column card", "Settings", "11 commits"} {
				if r, ok := tr.Find(s); ok {
					t.Logf("%s %s: rect %.0f..%.0f x %.0f..%.0f", viewName(view), s, r.Y, r.Y+r.H, r.X, r.X+r.W)
				}
			}

			// The list card's own bottom must stay above the bar.
			card, ok := tr.Find("list column card")
			if !ok {
				t.Fatalf("%s: the list card never showed: %v", viewName(view), tr.Texts())
			}
			if card.Y+card.H > barTop {
				t.Errorf("%s: the list card ends at %.1f, past the bar's top %.1f",
					viewName(view), card.Y+card.H, barTop)
			}

			// The floor strips stay clean: below the card (the bar's side
			// pads and the plate's bottom rim) no body ink may bleed.
			img := tr.Image()
			w := img.Bounds().Dx()
			h := img.Bounds().Dy()
			floorBg := img.RGBAAt(w/2, h-3)
			broken := 0
			for y := int(barBot) + 1; y < h-4 && broken < 4; y++ {
				for x := 6; x < w-6 && broken < 4; x += 3 {
					if img.RGBAAt(x, y) != floorBg {
						t.Errorf("%s: ink at (%d,%d) bleeds under the status card", viewName(view), x, y)
						broken++
					}
				}
			}
			// And the card's top rim: the row above must end before it.
			for x := int(sz.Pad) + 2; x < w-int(sz.Pad)*2 && broken < 8; x += 3 {
				if img.RGBAAt(x, int(barTop)-2) != floorBg {
					t.Errorf("%s: ink at (%d,%d) rides above the status card's top rim", viewName(view), x, int(barTop)-2)
					broken++
				}
			}
			probeShot(t, tr, "probe-status-"+viewName(view))
		})
	}
}

func viewName(v viewKind) string {
	switch v {
	case viewGraph:
		return "graph"
	case viewFiles:
		return "files"
	}
	return fmt.Sprintf("view-%d", int(v))
}

// statusProbeSetup opens the given view over a 200-commit fixture and
// waits for the loaders to land.
func statusProbeSetup(t *testing.T, view viewKind) (*ui.Tester, *workspaceTab, string) {
	t.Helper()
	dir := statusProbeFixture(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	t.Cleanup(resetAppState)
	tab.viewSel = view
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	probeWaitCommits(t, tr, tab)
	pump(tr, 4)
	return tr, tab, dir
}

// statusProbeFixture builds a plain long history (no merges: pure
// volume is the real machine's shape).
func statusProbeFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if o, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Charlie")
	run("config", "user.email", "charlie@example.com")
	if err := os.WriteFile(dir+"/readme.md", []byte("# the long walk\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "the trunk's base")
	for i := 1; i <= 200; i++ {
		if err := os.WriteFile(dir+"/walk.txt", []byte(fmt.Sprintf("step %d\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
		run("commit", "-q", "-m", "the walk's step")
	}
	return dir
}

// r6Same is the byte-equal pixel read (sameInk's exact-equality rule:
// solid fills and tokens, no tolerance).
func r6Same(p color.RGBA, c ui.Color) bool {
	return p.R == c.R && p.G == c.G && p.B == c.B
}

// r6Washes recomputes the line washes mygo mixes over the family feed
// (ui/editor/theme.go diff(): line mix 0.12 light / 0.2 dark over the
// theme Background with Added/Deleted — codeTheme now feeds
// tk.success/tk.deletion, so the replica here uses the tokens).
func r6Washes(dark bool, tk theme) map[string]ui.Color {
	line := float32(0.12)
	if dark {
		line = 0.2
	}
	return map[string]ui.Color{
		"addedLine":   labMix(tk.Surface, tk.Success, line),
		"deletedLine": labMix(tk.Surface, tk.Deletion, line),
	}
}

// tokenHue walks oklch's H of a color (token.go's own round-trip).
func tokenHue(c ui.Color) float64 {
	h := oklchFromColor(c).H
	if h < 0 {
		h += 360
	}
	return h
}

func hueGap(a, b float64) float64 {
	d := math.Abs(a - b)
	if d > 180 {
		d = 360 - d
	}
	return d
}

func TestFixR6AccentFamily(t *testing.T) {
	dir := difFixRepo(t)
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tk := tokens(dark)
			tr, wt := difSetup(t, 1100, 720, dark, 1, dir)
			wt.selFile = "big.go"
			app.invalidate()
			pump(tr, 10)
			card, ok := tr.Find("diff pane")
			if !ok {
				t.Fatalf("fixr6 %s: the diff pane missing", name)
			}
			img := tr.Image()
			sz := sizes()
			x0 := int(card.X) + int(sz.HairlineW) + int(sz.ReadingInset)
			bodyTop := int(card.Y) + int(sz.TabRowH) + int(sz.SheetInset) + int(sz.RowH+2*sz.Gap) + 4
			bodyBot := int(card.Y+card.H) - 8

			// A. The bars: family tokens, byte-equal; the retired mygo
			// hexes must not apear anywhere on the bar column.
			oldAdded := ui.Hex(hexOfAdded(dark))
			oldDeleted := ui.Hex(hexOfDeleted(dark))
			barX := x0 + 2
			addHits, addOld, delHits, delOld := 0, 0, 0, 0
			addWitness, delWitness := 0, 0
			for y := bodyTop; y <= bodyBot; y++ {
				p := img.RGBAAt(barX, y)
				if r6Same(p, tk.Success) {
					addHits++
					addWitness = y
				}
				if r6Same(p, oldAdded) {
					addOld++
				}
				if r6Same(p, tk.Deletion) {
					delHits++
					delWitness = y
				}
				if r6Same(p, oldDeleted) {
					delOld++
				}
			}
			t.Logf("fixr6 %s bar column x=%d: tk.success exact %d px (witness y=%d), "+
				"tk.deletion exact %d px (witness y=%d), old mygo added %d / deleted %d px",
				name, barX, addHits, addWitness, delHits, delWitness, addOld, delOld)
			if addHits < 2 || delHits < 2 {
				t.Errorf("fixr6 %s: the bars do not read the family tokens at x=%d: "+
					"added %d, deleted %d exact pixels over rows %d..%d",
					name, barX, addHits, delHits, bodyTop, bodyBot)
			}
			if addOld != 0 || delOld != 0 {
				t.Errorf("fixr6 %s: the retired mygo bar hexes still paint: "+
					"added %d, deleted %d pixels at x=%d", name, addOld, delOld, barX)
			}

			// B. The washes: mygo's mixLab over the family accents lands
			// on the face (≤3/255, S1's replica rule), stays ≥4 off the
			// surface, and the old mygo mint is gone.
			ws := r6Washes(dark, tk)
			oldLine := float32(0.12)
			if dark {
				oldLine = 0.2
			}
			oldWashes := map[string]ui.Color{
				"addedLine":   labMix(tk.Surface, oldAdded, oldLine),
				"deletedLine": labMix(tk.Surface, oldDeleted, oldLine),
			}
			for _, n := range []string{"addedLine", "deletedLine"} {
				want, old := ws[n], oldWashes[n]
				offBase := deltaInk(want, tk.Surface)
				t.Logf("fixr6 %s %s: new (family) %s | old (mygo) %s | wash-vs-old delta %d | wash-vs-plane delta %d",
					name, n, pCol(want), pCol(old), deltaInk(want, old), offBase)
				if offBase < 4 {
					t.Errorf("fixr6 %s: %s collapsed onto the plane: %s vs %s (delta %d)",
						name, n, pCol(want), pCol(tk.Surface), offBase)
				}
				// The mint-class pin is light's own: #e9f8ea was the pale
				// light wash mygo's Added minted. On dark the family
				// accents (success #69ba86, deletion #e0878e) sit CLOSE
				// to mygo's hexes — measured, their line washes move
				// only 3..7/255 — so "moved off the old ink" pins there
				// would gate on an accident; dark's familyhood rides the
				// byte-equal bar tokens above and the on-face replica
				// below.
				if !dark && deltaInk(want, old) < 6 {
					t.Errorf("fixr6 %s: the family wash barely moved off the mygo mint: "+
						"%s vs old %s (delta %d)", name, pCol(want), pCol(old), deltaInk(want, old))
				}
			}
			found := sweepWash(img, card, bodyTop, bodyBot, ws)
			for _, n := range []string{"addedLine", "deletedLine"} {
				d := found[n][0]
				t.Logf("fixr6 %s on-face: %s matched within %d/255 (witness row y=%d)", name, n, d, found[n][1])
				if d > 3 {
					t.Errorf("fixr6 %s: the face never paints the family %s: nearest sample %d/255 from %s",
						name, n, d, pCol(ws[n]))
				}
			}

			// C. The header ± counters and the bars are one family. The
			// + counter rides tk.success (diff.go's diffHeader) — the
			// bar's own token, so its core glyph reads within the small-
			// text antialiasing budget of it. The − counter rides
			// tk.deleText, the text voice of the deletion pair the bar
			// paints with tk.deletion (token.go's comment); the probe
			// reads the glyph ink and pins BOTH: near deleText, and of
			// the deletion token's hue family.
			var plusText, minusText string
			for _, s := range tr.Texts() {
				if plusText == "" && regexp.MustCompile(`^\+\d+$`).MatchString(s) {
					plusText = s
				}
				if minusText == "" && regexp.MustCompile(`^−\d+$`).MatchString(s) {
					minusText = s
				}
			}
			if plusText == "" || minusText == "" {
				t.Fatalf("fixr6 %s: the header ± counters not reachable (plus %q minus %q)", name, plusText, minusText)
			}
			pr, ok := tr.Find(plusText)
			if !ok {
				t.Fatalf("fixr6 %s: the + counter not locatable", name)
			}
			mr, ok := tr.Find(minusText)
			if !ok {
				t.Fatalf("fixr6 %s: the − counter not locatable", name)
			}
			const glyphBudget = 24
			bestPlus, bestPlusD := r6CoreInk(img, pr, tk.Surface, tk.Success)
			bestMinus, bestMinusD := r6CoreInk(img, mr, tk.Surface, tk.DeleText)
			hueHue := hueGap(tokenHue(tk.DeleText), tokenHue(tk.Deletion))
			t.Logf("fixr6 %s header: %s core %s (off tk.success %d) rect %s | %s core %s (off tk.deleText %d) rect %s | deleText↔deletion oklch hue gap %.1f",
				name, plusText, r6Col(bestPlus), bestPlusD, pRect(pr), minusText, r6Col(bestMinus), bestMinusD, pRect(mr), hueHue)
			if bestPlusD > glyphBudget {
				t.Errorf("fixr6 %s: the + counter's ink does not ride the bar's token: core %s vs tk.success %s (delta %d > %d)",
					name, r6Col(bestPlus), pCol(tk.Success), bestPlusD, glyphBudget)
			}
			if bestMinusD > glyphBudget {
				t.Errorf("fixr6 %s: the − counter's ink does not ride tk.deleText: core %s vs %s (delta %d > %d)",
					name, r6Col(bestMinus), pCol(tk.DeleText), bestMinusD, glyphBudget)
			}
			if hueHue > 15 {
				t.Errorf("fixr6 %s: deleText and deletion left one hue family: gap %.1f", name, hueHue)
			}
		})
	}

	// D. dpr2: the bar reads the token in device px too (rect=DIP /
	// ink=设备px 口径, the find2 ledger's own rule).
	t.Run("dpr2", func(t *testing.T) {
		tk := tokens(false)
		tr, wt := difSetup(t, 1100, 720, false, 2, dir)
		wt.selFile = "big.go"
		app.invalidate()
		pump(tr, 10)
		card, ok := tr.Find("diff pane")
		if !ok {
			t.Fatalf("fixr6 dpr2: the diff pane missing")
		}
		img := tr.Image()
		const sc = 2
		sz := sizes()
		barX := (int(card.X)+int(sz.HairlineW)+int(sz.ReadingInset))*sc + 4 // the 4-DIP bar's mid, in device px
		hits, old := 0, 0
		witness := 0
		oldAdded := ui.Hex(hexOfAdded(false))
		top := (int(card.Y) + int(sz.TabRowH) + int(sz.SheetInset) + int(sz.RowH+2*sz.Gap) + 4) * sc
		for y := top; y <= int(card.Y+card.H)*sc-8; y++ {
			p := img.RGBAAt(barX, y)
			if r6Same(p, tk.Success) {
				hits++
				witness = y
			}
			if r6Same(p, oldAdded) {
				old++
			}
		}
		t.Logf("fixr6 dpr2: added bar at device x=%d: tk.success exact %d px (witness y=%d), old mygo ink %d px",
			barX, hits, witness, old)
		if hits < 2 || old != 0 {
			t.Errorf("fixr6 dpr2: the added bar does not read tk.success in device px: hits %d, old %d", hits, old)
		}
	})
}

// r6CoreInk walks a rect and returns the pixel furthest from the face
// surface together with its delta from the wanted token ink.
func r6CoreInk(img *image.RGBA, r ui.Rect, face ui.Color, want ui.Color) (color.RGBA, int) {
	var best color.RGBA
	bestD := -1
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			p := img.RGBAAt(x, y)
			got := ui.Color{R: p.R, G: p.G, B: p.B}
			offFace := deltaInk(got, face)
			if offFace > bestD {
				bestD = offFace
				best = p
			}
		}
	}
	if bestD < 0 {
		return best, 0
	}
	return best, deltaInk(ui.Color{R: best.R, G: best.G, B: best.B}, want)
}

// r6Col colors a read-back pixel the pCol way.
func r6Col(p color.RGBA) string { return fmt.Sprintf("#%02x%02x%02x", p.R, p.G, p.B) }

// r7rgb byte-splits a token color.
func r7rgb(c ui.Color) [3]uint8 { return [3]uint8{c.R, c.G, c.B} }

// r7Count counts the device pixels of rect whose rgb byte-equal want.
func r7Count(img *image.RGBA, rect ui.Rect, want [3]uint8) int {
	hits := 0
	for y := int(rect.Y); y < int(rect.Y+rect.H); y++ {
		for x := int(rect.X); x < int(rect.X+rect.W); x++ {
			r, g, b, _ := img.RGBAAt(x, y).RGBA()
			if uint8(r>>8) == want[0] && uint8(g>>8) == want[1] && uint8(b>>8) == want[2] {
				hits++
			}
		}
	}
	return hits
}

// TestFixR7Type pins the sheet feed of the reader's own theme, both
// themes: the type slots on the sheet's derivations and the code inks
// on the token, byte-for-byte.
func TestFixR7Type(t *testing.T) {
	sz := sizes()
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tk := tokens(dark)
			mt := readerMdTheme(appTheme(dark), tk, sz)
			if mt.FontSize != sz.BodySize {
				t.Errorf("FontSize=%v want bodySize %v", mt.FontSize, sz.BodySize)
			}
			if d := mt.LineHeight - sz.BodyLine/sz.BodySize; d < -0.001 || d > 0.001 {
				t.Errorf("LineHeight=%v want bodyLine/bodySize %v", mt.LineHeight, sz.BodyLine/sz.BodySize)
			}
			if mt.Font != "" {
				t.Errorf("Font=%q want the stock empty (the window theme's family, the app's body face)", mt.Font)
			}
			if mt.CodeFont != diffFont {
				t.Errorf("CodeFont=%q want the editor field's %q", mt.CodeFont, diffFont)
			}
			if d := mt.CodeSize*mt.FontSize - sz.MonoSize; d < -0.06 || d > 0.06 {
				t.Errorf("code size = CodeSize %v em × FontSize %v = %v want monoSize %v",
					mt.CodeSize, mt.FontSize, mt.CodeSize*mt.FontSize, sz.MonoSize)
			}
			if d := mt.CodeLineHeight*sz.MonoSize - sz.MonoLine; d < -0.06 || d > 0.06 {
				t.Errorf("code line = CodeLineHeight %v × monoSize %v = %v want monoLine %v",
					mt.CodeLineHeight, sz.MonoSize, mt.CodeLineHeight*sz.MonoSize, sz.MonoLine)
			}
			if mt.CodeBackground != tk.CodeBg {
				t.Errorf("inline code wash %v want the codeBg token %v", gCol(mt.CodeBackground), gCol(tk.CodeBg))
			}
			if mt.CodeBlockBackground != tk.CodeBg {
				t.Errorf("code block wash %v want the codeBg token %v", gCol(mt.CodeBlockBackground), gCol(tk.CodeBg))
			}
		})
	}
}

// TestFixR7Render pins the rendered face, both themes: the sheet's line
// boxes, the codeInk tokens on the pixels, and the two faces' content
// line on the same fixture's card.
func TestFixR7Render(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	sz := sizes()
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tk := tokens(dark)
			resetAppState()
			dir := markdownReaderRepo(t)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tr := ui.NewTester(app.view, 1100, 720)
			tr.SetDark(dark)
			pump(tr, 6)
			wt := app.tab()
			if wt == nil {
				t.Fatal("no tab")
			}
			wt.mu.Lock()
			wt.viewSel = viewFiles
			wt.treeOpenDirs = map[string]bool{"": true, "docs": true, "docs/rfcs": true}
			wt.selPath = "docs/rfcs/crane-files-spec.md"
			wt.mu.Unlock()
			pump(tr, 8)

			pane, okPane := tr.Find("reader pane")
			if !okPane {
				t.Fatal("reader pane missing")
			}
			// float-2, rendered: a paragraph's line box rides bodyLine —
			// sheet-derived to half a pixel — where the stock rode 14×1.5.
			para, okPara := tr.Find("The reader renders CommonMark:")
			if !okPara {
				t.Fatal("the paragraph line missing")
			}
			if d := para.H - sz.BodyLine; d < -0.5 || d > 0.5 {
				t.Errorf("paragraph line H=%.2f want the sheet's bodyLine %v (±0.5)", para.H, sz.BodyLine)
			}
			// The code line rides monoLine (monoSize × monoLine/monoSize in
			// ems) — the prose's 18 was double-jeopardy for code.
			code, okCode := tr.Find("func f() { return 42 }")
			if !okCode {
				t.Fatal("the code block's line missing")
			}
			if d := code.H - sz.MonoLine; d < -0.5 || d > 0.5 {
				t.Errorf("code line H=%.2f want the sheet's monoLine %v (±0.5)", code.H, sz.MonoLine)
			}

			// float-5, rendered: the inline wash and the block wash paint
			// the codeBg token directly — the pixels byte-equal it in both
			// themes (the glyphs ride over it, so the counts are the wash's
			// own area remainder; the stock alphas painted a wash that hit
			// the token ZERO times).
			img := tr.Image()
			tok := r7rgb(tk.CodeBg)
			span, okSpan := tr.Find("bold and code")
			if !okSpan {
				t.Fatal("the bold-and-code list item missing")
			}
			if n := r7Count(img, span, tok); n < 100 {
				t.Errorf("inline code wash = the token on %d pixels, want the span's own wash (≥100)", n)
			}
			if n := r7Count(img, code, tok); n < 1000 {
				t.Errorf("code block wash = the token on %d pixels, want the block's own wash (≥1000)", n)
			}

			// float-6, rendered: the .md face's content line and the .txt
			// face's sit on the same card — both faces ride the faceBody
			// handoff, so the md text's x lands the editor element's origin
			// (the gutter lives inside it). Same fixture, tab to the .txt.
			mdX := para.X - pane.X
			wt.mu.Lock()
			wt.selPath = "plain.txt"
			wt.mu.Unlock()
			pump(tr, 8)
			pane2, okPane2 := tr.Find("reader pane")
			ed, okEd := tr.Find("Code editor")
			if !okPane2 || !okEd {
				t.Fatal("the .txt face's pane/editor missing")
			}
			txtX := ed.X - pane2.X
			if d := txtX - mdX; d < -1 || d > 1 {
				t.Errorf("content line: .md %.1f vs .txt %.1f (Δ%.1f) want |Δ| ≤ 1 — the same card, one faceBody line", mdX, txtX, d)
			}
			resetAppState()
		})
	}
}

// within reports |got-want| <= tol.
func within(got, want, tol float32) bool {
	d := got - want
	if d < 0 {
		d = -d
	}
	return d <= tol
}

// TestAlignmentPins pins midlines, column insets and trailing insets.
func TestAlignmentPins(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	for range 10 {
		tr.Frame()
		time.Sleep(25 * time.Millisecond)
	}
	sz := sizes()
	tk := tokens(true)
	img := tr.Image()
	w := float32(1100)
	railRect, _ := tr.Find("rail card")
	listRect, _ := tr.Find("list column card")
	statusRect, _ := tr.Find("status card")
	_ = railRect
	// The chip line sits one rim inside the column edge.
	var chipLeft float32 // filled from the pane card once the diff opens
	// The strip paints no bottom hairline; the content row starts at it.
	repoRect, ok := tr.Find("Switch repository")
	if !ok {
		t.Fatalf("pins: the tool row never showed the widget")
	}

	// The status item leads the left cluster at the bar's sectionPad inset.
	if !within(repoRect.Y+repoRect.H/2, statusRect.Y+statusRect.H/2, 1) {
		t.Errorf("status: the repo item's mid %.1f off the status card's %.1f", repoRect.Y+repoRect.H/2, statusRect.Y+statusRect.H/2)
	}
	if d := repoRect.X - (statusRect.X + sz.HairlineW + sz.SectionPad); d < -1 || d > 1 {
		t.Errorf("status: the repo item starts %.1f off the card's content line %.1f", d, statusRect.X+sz.HairlineW+sz.SectionPad)
	}
	// The search is centered on the window and sits on the strip's band mid.
	if r, ok := tr.Find("Search files"); ok {
		if !within(r.X+r.W/2, w/2, 2) {
			t.Errorf("strip: search field's mid %.1f off the window's mid %.1f", r.X+r.W/2, w/2)
		}
		mid := (sz.Strip + sz.HairlineW) / 2 // band's window mid incl the paper edge
		if !within(r.Y+r.H/2, mid, 0.51) {
			t.Errorf("strip: search's mid %.1f off the band's window mid %.1f (air must stay 1.5/1.5)", r.Y+r.H/2, mid)
		}
	} else {
		t.Fatalf("pins: search missing")
	}

	// RAIL: the icon centers in its 48px slot (rule 4). Pixel probed —
	// the icon is a drawn glyph, no element rect.
	slot, ok := tr.Find("Changes view")
	if !ok {
		t.Fatalf("pins: the rail slot missing")
	}
	iTop, iBot, _, _ := inkBox(img, slot, voice3(tk.Faint), voice3(tk.Ink))
	if iTop < 0 || !within(float32(midOf(iTop, iBot)), slot.Y+slot.H/2, 1.5) {
		t.Errorf("rail: the icon's ink mid %d..%d (%d) off the slot mid %.1f", iTop, iBot, midOf(iTop, iBot), slot.Y+slot.H/2)
	}

	// The sidebar card keeps one left content line for head, filter and foot.
	cardLeft := listRect.X + sz.HairlineW
	wantLeft := cardLeft + sz.Pad
	for _, s := range []string{"CHANGES", "Filter files", "LAST COMMIT"} {
		if r, ok := tr.Find(s); !ok {
			t.Errorf("sidebar: %q missing", s)
		} else if !within(r.X, wantLeft, 1.5) {
			t.Errorf("sidebar: %q left %.1f off the card's content line %.1f", s, r.X, wantLeft)
		}
	}
	if hdr, ok := tr.Find("CHANGES"); ok {
		// The list head is the card's first row under the tab row.
		if !within(hdr.Y+hdr.H/2, listRect.Y+sz.HairlineW+sz.HeaderH/2, 1) {
			t.Errorf("sidebar: the head's mid %.1f off the card head's %.1f", hdr.Y+hdr.H/2, listRect.Y+sz.HairlineW+sz.HeaderH/2)
		}
	}
	// The directory tile shares the content line with the chevron icon.
	tileArrow := "(ROOT)"
	if labelRect, ok := tr.Find(tileArrow); !ok {
		t.Errorf("sidebar: the dir tile's label missing: %v", tr.Texts())
	} else if !within(labelRect.X, cardLeft+sz.Pad+sz.Icon+sz.Gap, 2.5) {
		t.Errorf("sidebar: the dir tile's label %.1f off the icon trio's line %.1f",
			labelRect.X, cardLeft+sz.Pad+sz.Icon+sz.Gap)
	}

	// ROW midline (rule 1): the status letter's ink vs the name's.
	rowTxt, ok := tr.Find("code.go")
	if !ok {
		t.Fatalf("pins: the changes row missing")
	}
	aTop, aBot, _, _ := inkBox(img, ui.Rect{X: rowTxt.X - sz.Gap - sz.Icon - 4, Y: rowTxt.Y - 4, W: sz.Icon + 4, H: rowTxt.H + 8},
		voice3(tk.AccentText), voice3(tk.Success), voice3(tk.DeleText), voice3(tk.Faint), voice3(tk.Muted))
	xTop, xBot, _, _ := inkBox(img, rowTxt, voice3(tk.Ink))
	if aTop >= 0 && xTop >= 0 {
		d := midOf(xTop, xBot) - midOf(aTop, aBot)
		// The status letter is painted in a different voice from the name;
		// on the v4 teal/muted theme the ink-box edge detection carries
		// one antialias row (d=2). The rule's 1px floor stays for solid
		// text; a colored glyph's probe answers 2.
		if d < -2 || d > 2 {
			t.Errorf("sidebar row: the letter's ink mid %d vs the name's %d (d=%d)", midOf(aTop, aBot), midOf(xTop, xBot), d)
		}
	} else {
		t.Errorf("sidebar row: the midline probe found no ink (%d/%d)", aTop, xTop)
	}

	// The status item opens one sectionPad inside the card border.
	statusCard, ok := tr.Find("status card")
	if !ok {
		t.Fatalf("pins: the status readout card missing")
	}
	repoItem, ok := tr.Find("Switch repository")
	if !ok {
		t.Fatalf("pins: the status bar's repo item missing")
	}
	leading := statusCard.X + sz.HairlineW + sz.SectionPad
	if _, folded := tr.Find("Expand sidebar"); folded {
		leading += sz.StatusH + sz.Gap
	}
	if d := repoItem.X - leading; d < -1 || d > 1 {
		t.Errorf("status bar: the repo item sits %.1f off the card's content line %.1f", repoItem.X, leading)
	}

	// The tab row needs no leading inset; seats open at the content line.
	if err := tr.Click("code.go"); err != nil {
		t.Fatalf("pins: row click: %v", err)
	}
	pump(tr, 6)
	paneRect, ok := tr.Find("file diff pane")
	if !ok {
		t.Fatalf("pins: the diff pane card missing: %v", tr.Texts())
	}
	chipLeft = paneRect.X + sz.HairlineW
	activate, ok := tr.Find("M code.go")
	if !ok {
		t.Fatalf("pins: the diff chip missing: %v", tr.Texts())
	}
	if !within(activate.X, chipLeft, 2) {
		t.Errorf("tab row: the seat starts %.1f off the content line %.1f (the 齐平 edge fusion)", activate.X, chipLeft)
	}
	// The chip mid follows the card's content top, not band-centered air.
	if !within(activate.Y+activate.H/2, paneRect.Y+sz.HairlineW+sz.TabRowH/2, 1.5) {
		t.Errorf("tab row: the chip's mid %.1f off the seat's %.1f", activate.Y+activate.H/2,
			paneRect.Y+sz.HairlineW+sz.TabRowH/2)
	}
	// DIFF HEADER (rule 3): the trailing verb ends at the pad inset.
	stage, ok := tr.Find("Stage file")
	if !ok {
		t.Fatalf("pins: the stage verb missing")
	}
	// The diff face's right edge steps in one rim plus one hairline.
	if !within(stage.X+stage.W, paneRect.X+paneRect.W-sz.ReadingInset-sz.HairlineW-sz.Pad, 1.5) {
		t.Errorf("diff header: the verb's right %.1f off the paper's pad edge %.1f", stage.X+stage.W,
			paneRect.X+paneRect.W-sz.ReadingInset-sz.HairlineW-sz.Pad)
	}
	// The card mid adds its own seam under the tab band.
	if !within(stage.Y+stage.H/2, paneRect.Y+sz.HairlineW+sz.TabRowH+4+(sz.RowH+2*sz.Gap)/2, 1.5) {
		t.Errorf("diff header: the verb's mid %.1f off the header band's %.1f", stage.Y+stage.H/2,
			paneRect.Y+sz.HairlineW+sz.TabRowH+4+(sz.RowH+2*sz.Gap)/2)
	}

	// STASH pane status row: the title inside the shared pad inset
	// (measured: the glyph's own ~4px side bearing over it).
	wt := app.tab()
	wt.mu.Lock()
	wt.openFiles, wt.activeFile = nil, 0
	wt.mu.Unlock()
	wt.viewSel = viewStashes
	pump(tr, 6)
	if err := tr.Click("stash@{0}"); err != nil {
		t.Fatalf("pins: the stash row missing: %v", err)
	}
	pump(tr, 6)
	img = tr.Image()
	plate, ok := tr.Find("stash card")
	if !ok {
		t.Fatalf("pins: the stash card plate missing")
	}
	// The stash head opens at its own 14px inset.
	d := float32(flatScanX(img, int(plate.Y)+int(sz.HairlineW)+8, int(plate.Y)+int(sz.CardHead)-8, int(plate.X)+6, int(plate.X)+80) - int(plate.X))
	if chkt := d - sz.CardHeadLeft; chkt < 0 || chkt > 6 {
		t.Errorf("stash header: the caps identity starts %.1f over the card head's inset (the caps' side bearing is the rest)", d-sz.CardHeadLeft)
	}

	// COMMIT card: the subject shares the main area's content line.
	wt.viewSel = viewHistory
	pump(tr, 4)
	commits := wt.commitsSnapshot()
	if len(commits) == 0 {
		t.Fatalf("pins: the history never landed")
	}
	wt.selCommit = commits[0].Hash
	pump(tr, 8)
	img = tr.Image()
	// The commit subject shares the card's content line.
	plate, _ = tr.Find("commit card")
	if plate.W == 0 {
		t.Fatalf("pins: the commit card plate missing")
	}
	// The commit scan starts past the panel head and its hairline.
	cd := float32(flatScanX(img, int(plate.Y)+int(sz.TermHeadH+sz.HairlineW)+14, int(plate.Y)+int(sz.TermHeadH+sz.HairlineW)+48, int(plate.X)+2, int(plate.X)+80) - int(plate.X))
	if k := cd - sz.Pad; k < 0 || k > 4 {
		t.Errorf("commit card: the subject starts %.1f over the plate's inset (the title's bearing is the rest)", cd-sz.Pad)
	}

	// BRANCH FLOAT (rule 2 inside the panel): the section head and the
	// rows' first element share the content line; the input frame and
	// the washes share the shell inset line.
	tr.Click("Current branch main; switch branch")
	pump(tr, 8)
	img = tr.Image()
	panel, ok := tr.Find("Branch picker")
	if !ok {
		t.Fatalf("pins: the branch float missing")
	}
	lb, ok := tr.Find("LOCAL BRANCHES")
	if !ok {
		t.Fatalf("pins: the float's section head missing")
	}
	if d := lb.X - panel.X; d < sz.Gap-2 || d > sz.Mid+sz.Gap+sz.HairlineW+2 {
		t.Errorf("branch float: the section head rides %.1f off the rows' content line (shell pad %v + border 1 + row pad %v = %v)",
			d, sz.Mid, sz.Gap, sz.Mid+sz.Gap+sz.HairlineW)
	}
	_, _, inkLeft, _ := inkBox(img, ui.Rect{X: panel.X, Y: lb.Y + lb.H, W: panel.W, H: sz.FloatRowH + 4}, voice3(tk.Muted))
	if inkLeft < 0 || inkLeft-int(lb.X) > 2 {
		t.Errorf("branch float: the row's icon ink %d hangs off the head's x %.1f", inkLeft, lb.X)
	}
	// Stand the picker down before probing the bar's own face.
	tr.Key(0, ui.KeyEscape)
	pump(tr, 4)

	// TOOL WIDGETS (rule 1): the strip's repository and the branch
	// widgets share ONE construction (toolStripWidget), and the
	// trailing ˅ is the SVG slot, not the text glyph — the ▾ glyph's
	// ink rode ~1.5px below the name's midline (it hangs in the font
	// line's lower zone; the dump's own measurement), floating off the
	// row. An icon slot's box centers by construction, so all three
	// children put their ink on ONE midline. Pin each widget's own
	// band: the leading icon's ink, the name's ink, the trailing
	// chevron's ink.
	nameRect, ok := tr.Find("001")
	if !ok {
		t.Fatalf("pins: the tool row's name missing: %v", tr.Texts())
	}
	img = tr.Image()
	nTop, nBot, _, _ := inkBox(img, nameRect, voice3(tk.Ink))
	if nTop < 0 {
		t.Fatalf("pins: the name's ink probe found nothing")
	}
	nameMid := midOf(nTop, nBot)
	branchRect, ok := tr.Find("Current branch main; switch branch")
	if !ok {
		t.Fatalf("pins: the branch widget missing: %v", tr.Texts())
	}
	for _, w := range []struct {
		label string
		rect  ui.Rect
	}{
		{"repo", repoRect},
		{"branch", branchRect},
	} {
		iTop, iBot, _, _ := inkBox(img, ui.Rect{X: w.rect.X + 2, Y: w.rect.Y, W: sz.Icon, H: w.rect.H}, voice3(tk.Muted))
		cTop, cBot, _, _ := inkBox(img, ui.Rect{X: w.rect.X + w.rect.W - sz.Icon - 2, Y: w.rect.Y, W: sz.Icon + 1, H: w.rect.H}, voice3(tk.Muted))
		if iTop < 0 || cTop < 0 {
			t.Errorf("%s widget: the midline probe found no ink (icon %d..%d chevron %d..%d)", w.label, iTop, iBot, cTop, cBot)
			continue
		}
		if d := midOf(iTop, iBot) - nameMid; d < -1 || d > 1 {
			t.Errorf("%s widget: the icon's ink mid %d off the name's %d (d=%d)", w.label, midOf(iTop, iBot), nameMid, d)
		}
		if d := midOf(cTop, cBot) - nameMid; d < -1 || d > 1 {
			t.Errorf("%s widget: the chevron's ink mid %d off the name's %d (d=%d)", w.label, midOf(cTop, cBot), nameMid, d)
		}
	}

	// RECENTS FLOAT (rule 2's column): the one-line rows and the
	// chooser's footer row share ONE content line — the filter frame's x
	// plus the row's 8px padding and icon slot. Every row rides one float
	// row, so a long name can never grow the panel.
	app.branchPickerOpen = false // the branch float's scene closed
	app.mu.Lock()
	app.recentRepos = []string{dir}
	app.mu.Unlock()
	app.recentsOpen = true
	pump(tr, 6)
	img = tr.Image()
	panelRect, ok := tr.Find("Recent repositories")
	if !ok {
		t.Fatalf("pins: the recents float missing: %v", tr.Texts())
	}
	inputRect, ok := tr.Find("Filter repositories")
	if !ok {
		t.Fatalf("pins: the recents filter missing: %v", tr.Texts())
	}
	rowEl, ok := tr.Access("Recent " + dir)
	if !ok {
		t.Fatalf("pins: the recents row missing: %v", tr.Texts())
	}
	if d := rowEl.Bounds.H - sz.FloatRowH; d < -0.5 || d > 0.5 {
		t.Errorf("recents: the row is %.1f tall, want floatRowH %.0f", rowEl.Bounds.H, sz.FloatRowH)
	}
	if d := rowEl.Bounds.X - (panelRect.X + sz.Mid); d < -1 || d > 1 {
		t.Errorf("recents: the row %.1f off the panel's inner line %.1f", rowEl.Bounds.X, panelRect.X+sz.Mid)
	}
	chooRect, ok := tr.Find("Choose directory…")
	if !ok {
		t.Fatalf("pins: the chooser missing: %v", tr.Texts())
	}
	// The line itself: both rows lead with the icon slot, so their text
	// starts one padding + icon + gap inside the filter frame.
	line := inputRect.X + sz.Gap + sz.Icon + sz.XS
	if d := chooRect.X - line; d < -1 || d > 1 {
		t.Errorf("recents: the chooser's text %.1f off the rows' content line %.1f", chooRect.X, line)
	}
	// The chooser's icon ink rides the same icon slot.
	_, _, fInk, _ := inkBox(img, ui.Rect{X: chooRect.X - sz.Icon - sz.XS - 2, Y: chooRect.Y, W: sz.Icon + 2, H: chooRect.H}, voice3(tk.Muted))
	if fInk < 0 || (float32(fInk)-(inputRect.X+sz.Gap)) < -1 || (float32(fInk)-(inputRect.X+sz.Gap)) > 2 {
		t.Errorf("recents: the chooser's icon ink %d off the content line %v", fInk, inputRect.X+sz.Gap)
	}
	// The honest empty line follows the same line when nothing matches.
	app.recentsQuery = "zz"
	pump(tr, 4)
	if e, ok := tr.Find("No repositories match"); ok {
		if d := e.X - (inputRect.X + sz.Gap); d < -1 || d > 2 {
			t.Errorf("recents: the empty line %.1f off the column line %.1f+%v", e.X, inputRect.X, sz.Gap)
		}
	} else {
		t.Errorf("recents: the empty line missing for the filtered-out menu: %v", tr.Texts())
	}
	app.recentsQuery = ""

	// WELCOME (rule 4): the centered cluster's mid is the PARENT pane's
	// geometric mid, not the window's half (the file column stands
	// beside it).
	resetAppState()
	tr2 := ui.NewTester(app.view, 1100, 720)
	tr2.SetDark(true)
	pump(tr2, 8)
	wordmark, ok := tr2.Find("zeta")
	if !ok {
		t.Fatalf("pins: the welcome wordmark missing")
	}
	// The pane faces sit between the list card's rim and the window rim.
	recentRect, ok := tr2.Find("welcome pane")
	if !ok {
		recentRect, ok = tr2.Find("recent pane")
	}
	if !ok {
		t.Fatalf("pins: the welcome pane card missing")
	}
	sheetRect, ok := tr2.Find("content sheet")
	if !ok {
		// v4: the welcome poster is not code paper — it rides the card
		// face directly.
		sheetRect = recentRect
	}
	parentMid := sheetRect.X + sheetRect.W/2
	if !within(wordmark.X+wordmark.W/2, parentMid, 1) {
		t.Errorf("welcome: the cluster's mid %.1f off the pane's %.1f", wordmark.X+wordmark.W/2, parentMid)
	}
	// The welcome recents rows hang their lines off the 320 cluster's
	// left inset (the recents sweep): the centered-column answer — a
	// shrink-to-fit block floated the path's widest line at the row's
	// center. No repository tab here, so the file name and the path
	// are the row's own strings (the tool row's widget rides nameless).
	app.mu.Lock()
	app.recentRepos = []string{dir}
	app.mu.Unlock()
	pump(tr2, 40) // the cluster's entry animation settles whole-pixel
	nameEl, ok := tr2.Find("001")
	if !ok {
		t.Fatalf("pins: the welcome recents row's name missing: %v", tr2.Texts())
	}
	pathEl, ok := tr2.Find(dir)
	if !ok {
		t.Fatalf("pins: the welcome recents row's path missing: %v", tr2.Texts())
	}
	t.Logf("welcome row: name %v path %v (cluster left would be %.1f)", nameEl, pathEl, parentMid-160)
	// The welcome recents rows share one content line inside the paper.
	if pathEl.X < recentRect.X || pathEl.X+pathEl.W > recentRect.X+recentRect.W {
		t.Errorf("welcome: the recents row's path %v escapes the pane card %v", pathEl, recentRect)
	}
	if d := nameEl.X - pathEl.X; d < -1 || d > 1 {
		t.Errorf("welcome: the recents row's name %.1f off its path's line %.1f", nameEl.X, pathEl.X)
	}
}

// flatScanX walks x from x0 toward x1 inside the y band until a pixel
// stops reading the band's own background (sampled at x0+dx, mid y) —
// the row's first painted content column, or 0 when nothing broke free.
func flatScanX(img *image.RGBA, yTop, yBot, x0, x1 int) int {
	bg := img.RGBAAt(x0, (yTop+yBot)/2)
	for x := x0; x != x1; {
		for y := yTop; y <= yBot; y++ {
			if img.RGBAAt(x, y) != bg {
				return x
			}
		}
		if x1 > x0 {
			x++
		} else {
			x--
		}
	}
	return 0
}

// inkBox gathers the bounding box of pixels inside rect that sit near
// any of the voices (channel-wise tolerance), for midline probes.
func inkBox(img *image.RGBA, r ui.Rect, voices ...[3]int) (top, bot, left, right int) {
	top, left, bot, right = -1, -1, -1, -1
	x0, y0 := int(r.X), int(r.Y)
	for y := y0; y < y0+int(r.H); y++ {
		for x := x0; x < x0+int(r.W); x++ {
			c := img.RGBAAt(x, y)
			cr, cg, cb := int(c.R), int(c.G), int(c.B)
			for _, v := range voices {
				if absII(cr, v[0]) <= 48 && absII(cg, v[1]) <= 48 && absII(cb, v[2]) <= 48 {
					if top < 0 {
						top = y
					}
					bot = y
					if left < 0 || x < left {
						left = x
					}
					if x > right {
						right = x
					}
					break
				}
			}
		}
	}
	return
}

// voice3 lifts a theme color to the probe's channel triple.
func voice3(c ui.Color) [3]int { return [3]int{int(c.R), int(c.G), int(c.B)} }

// midOf reports a midline, or 0 when the box found no ink.
func midOf(top, bot int) int {
	if top < 0 {
		return 0
	}
	return (top + bot) / 2
}

func mustFind(t *testing.T, tr *ui.Tester, s string) ui.Rect {
	t.Helper()
	r, ok := tr.Find(s)
	if !ok {
		t.Fatalf("alignment audit: %q never showed: %v", s, tr.Texts())
	}
	return r
}

// f rounds a float for the log table.
func f(v float32) string { return fmt.Sprintf("%.1f", v) }

// TestAlignmentAudit logs the measurement scenes per family.
func TestAlignmentAudit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	for range 10 {
		tr.Frame()
		time.Sleep(25 * time.Millisecond)
	}
	sz := sizes()
	tk := tokens(true)
	img := tr.Image()
	W := img.Bounds().Dx()
	mainLeft := int(sz.Rail + sz.List)

	t.Logf("== S1 tool row ==")
	repoRect := mustFind(t, tr, "Switch repository")
	t.Logf("repo widget x=%s y=%s..%s (mid %.1f vs strip/2 %.1f)",
		f(repoRect.X), f(repoRect.Y), f(repoRect.Y+repoRect.H), repoRect.Y+repoRect.H/2, sz.Strip/2)
	// rule 1's probe on the strip: the folder glyph's ink midline vs the
	// name text's ink midline inside the same centered row
	icoTop, icoBot, _, _ := inkBox(img, ui.Rect{X: repoRect.X + 2, Y: repoRect.Y, W: sz.Icon, H: repoRect.H}, voice3(tk.Muted))
	txt := mustFind(t, tr, filepath.Base(dir))
	txTop, txBot, _, _ := inkBox(img, txt, voice3(tk.Ink))
	t.Logf("repo row: icon ink mid %d vs text ink mid %d (d=%d)", midOf(icoTop, icoBot), midOf(txTop, txBot), midOf(txTop, txBot)-midOf(icoTop, icoBot))
	t.Logf("repo widget text box mid %.1f vs row mid %.1f", txt.Y+txt.H/2, sz.Strip/2)
	// the ink-vs-BOX texture of a descender-free label at 12px: the
	// font's optically true answer any identical label must repeat
	texture1 := midOf(txTop, txBot) - int(txt.Y+txt.H/2)
	t.Logf("descender-free text texture: ink mid - box mid = %+d", texture1)
	t.Logf("repo widget left inset = rail %v + margin %.1f -> %.1f", sz.Rail, repoRect.X-1, repoRect.X)
	set := mustFind(t, tr, "Search files") // search anchors the cluster right
	t.Logf("term toggle right edge %.1f vs window-%v = %d; mid %.1f vs %.1f",
		set.X+set.W, sz.Pad, W-int(sz.Pad), set.Y+set.H/2, sz.Strip/2)

	t.Logf("== S1 rail ==")
	railRect := mustFind(t, tr, "Changes view")
	top, bot, left, right := inkBox(img, railRect, voice3(tk.Faint), voice3(tk.Ink))
	boxMid := int(railRect.Y + railRect.H/2)
	t.Logf("rail slot box {%s mid %d} icon ink y %d..%d mid %d (d=%d) x %d..%d",
		f(railRect.H), boxMid, top, bot, midOf(top, bot), midOf(top, bot)-boxMid, left, right)

	t.Logf("== S1 sidebar column ==")
	hdr := mustFind(t, tr, "CHANGES")
	hdrTop := int(sz.Strip) + int(sz.HairlineW)
	t.Logf("listHeader title x=%.1f (list+%.1f) ymid %.1f vs band mid %.1f",
		hdr.X, hdr.X-48, hdr.Y+hdr.H/2, float32(hdrTop)+sz.HeaderH/2)
	ref := mustFind(t, tr, "Refresh")
	t.Logf("Refresh right %.1f (window - %.1f) ymid %.1f", ref.X+ref.W, float32(W)-(ref.X+ref.W), ref.Y+ref.H/2)
	col := mustFind(t, tr, "Collapse sidebar")
	t.Logf("Collapse right %.1f (window - %.1f)", col.X+col.W, float32(W)-(col.X+col.W))
	if r, ok := tr.Find("Select all"); ok {
		t.Logf("master check x=%.1f (list+%.1f)", r.X, r.X-48)
	}
	rowTxt := mustFind(t, tr, "code.go")
	t.Logf("row text x=%.1f (list+%.1f)", rowTxt.X, rowTxt.X-48)
	// rule 1's probe on the row: the status letter's ink vs the name's
	rtop0, rbot0, rleft0, _ := inkBox(img, ui.Rect{X: rowTxt.X - sz.Gap - sz.Icon - 4, Y: rowTxt.Y - 4, W: sz.Icon + 4, H: rowTxt.H + 8},
		voice3(tk.AccentText), voice3(tk.Success), voice3(tk.DeleText), voice3(tk.Faint))
	rtx0, rtx1, _, _ := inkBox(img, rowTxt, voice3(tk.Ink))
	t.Logf("changes row mark-tile ink mid %d vs text ink mid %d (d=%d)", midOf(rtop0, rbot0), midOf(rtx0, rtx1), midOf(rtx0, rtx1)-midOf(rtop0, rbot0))
	t.Logf("changes row mark tile ink left %d (list+%.1f = the column's shared inset)", rleft0, float32(rleft0)-48)
	// the descender texture of "code.go" at 12px (the g pulls the ink's
	// bbox below the box's center — the same string everywhere rides
	// the same off, so the pins compare like with like)
	texture2 := midOf(rtx0, rtx1) - int(rowTxt.Y+rowTxt.H/2)
	t.Logf("descender text texture: ink mid - box mid = %+d", texture2)
	flt := mustFind(t, tr, "Filter files")
	t.Logf("filter frame x=%.1f (list+%.1f) h=%.1f", flt.X, flt.X-48, flt.H)
	if r, ok := tr.Find("1 of 3 selected"); ok {
		t.Logf("tail note x=%.1f (list+%.1f)", r.X, r.X-48)
	}
	if r, ok := tr.Find("Commit message…"); ok {
		t.Logf("composer face x=%.1f (list+%.1f) h=%.1f", r.X, r.X-48, r.H)
	}
	lc := mustFind(t, tr, "LAST COMMIT")
	t.Logf("LAST COMMIT x=%.1f (list+%.1f)", lc.X, lc.X-48)

	t.Logf("== S5 status bar ==")
	h := img.Bounds().Dy()
	stTop := h - int(sz.StatusH)
	if r, ok := tr.Find(filepath.Base(dir)); ok {
		t.Logf("status cwd x=%.1f y=%.1f..%.1f (mid %.1f vs status mid %.1f)",
			r.X, r.Y, r.Y+r.H, r.Y+r.H/2, float32(stTop)+sz.StatusH/2)
	}
	statusFirst := flatScanX(img, stTop+1, h-2, 0, 60)
	t.Logf("status bar first content x=%d (inset %d)", statusFirst, statusFirst)
	// the status bar's right cluster: last content column
	statusLast := 0
	for x := W - 2; x > W-80; x-- {
		bgY := stTop + 1
		bg := img.RGBAAt(W-40, bgY)
		for y := stTop + 1; y <= h-2; y++ {
			if img.RGBAAt(x, y) != bg {
				statusLast = x
				break
			}
		}
		if statusLast > 0 {
			break
		}
	}
	t.Logf("status bar right-most content x=%d (window-%d-%.1f)", statusLast, W, float32(W)-float32(statusLast))

	t.Logf("== S2 tab row + diff header ==")
	if err := tr.Click("code.go"); err != nil {
		t.Fatalf("row click: %v", err)
	}
	pump(tr, 6)
	img = tr.Image()
	activate := mustFind(t, tr, "M code.go")
	rowTop := float32(int(sz.Strip)) + sz.HairlineW
	t.Logf("chip x=%.1f (mainLeft+%.1f) y=%.1f center %.1f vs row mid %.1f",
		activate.X, activate.X-float32(mainLeft), activate.Y, activate.Y+activate.H/2, rowTop+sz.TabRowH/2)
	ctop, cbot, _, _ := inkBox(img, activate, voice3(tk.Ink))
	t.Logf("chip label ink mid %d vs chip mid %d (d=%d)", midOf(ctop, cbot), int(activate.Y+activate.H/2), midOf(ctop, cbot)-int(activate.Y+activate.H/2))
	if r, ok := tr.Find("Stage file"); ok {
		hTop := rowTop + sz.TabRowH
		hBot := hTop + sz.RowH + 2*sz.Gap
		t.Logf("Stage file button x=%.1f right %.1f (window-%.1f) ymid %.1f vs header mid %.1f",
			r.X, r.X+r.W, float32(W)-(r.X+r.W), r.Y+r.H/2, float32(hTop+hBot)/2)
		// The card face is the face body's ink now.
		dhx := flatScanX(img, int(hTop)+2, int(hBot)-2, mainLeft+4, mainLeft+80)
		t.Logf("diff header content starts x=%d (mainLeft+%d)", dhx, dhx-mainLeft)
	}
	// The right end's trailing inset needs an active CODE tab: the
	// diff tab leaves it quiet by design.
	app.openCodeTab(app.tab(), "main.go")
	pump(tr, 6)
	img = tr.Image()
	if r, ok := tr.Find("File history"); ok {
		t.Logf("File history right %.1f (window-%.1f) ymid %.1f vs row mid %.1f",
			r.X+r.W, float32(W)-(r.X+r.W), r.Y+r.H/2, rowTop+sz.TabRowH/2)
	}
	// the row's trailing inset is the LAST content's, not the history
	// button's (the doc's size text trails it): scan the band from the
	// right inside the main area.
	trowLast := 0
	sk := color.RGBA{R: tk.Sunken.R, G: tk.Sunken.G, B: tk.Sunken.B, A: 255}
	for x := W - 2; x > mainLeft+200; x-- {
		for y := int(rowTop) + 2; y < int(rowTop)+int(sz.TabRowH)-2; y++ {
			if img.RGBAAt(x, y) != sk {
				trowLast = x
				break
			}
		}
		if trowLast > 0 {
			break
		}
	}
	t.Logf("tab row right-most content x=%d (window-%d)", trowLast, W-trowLast)

	t.Logf("== S3 stash pane header ==")
	// The slot pane answers only when no tab rides the main area: the
	// open set clears, the view's pane shows, then the row pick.
	wt := app.tab()
	wt.mu.Lock()
	wt.openFiles, wt.activeFile = nil, 0
	wt.mu.Unlock()
	wt.viewSel = viewStashes
	pump(tr, 6)
	if err := tr.Click("stash@{0}"); err != nil {
		t.Logf("stash row click failed: %v", err)
	} else {
		pump(tr, 6)
		img = tr.Image()
		sTop := rowTop + sz.TabRowH
		sBot := sTop + sz.RowH + 2*sz.Gap
		sx := flatScanX(img, int(sTop)+2, int(sBot)-2, mainLeft+4, mainLeft+80)
		t.Logf("stash header content starts x=%d (mainLeft+%d)", sx, sx-mainLeft)
	}

	t.Logf("== S4 commit card ==")
	wt.viewSel = viewHistory
	pump(tr, 4)
	rows := wt.commitsSnapshot()
	if len(rows) > 0 {
		wt.selCommit = rows[0].Hash
		pump(tr, 8)
		img = tr.Image()
		cTop := rowTop + sz.TabRowH
		cx := flatScanX(img, int(cTop)+4, int(cTop)+28, mainLeft+4, mainLeft+80)
		t.Logf("card subject starts x=%d (mainLeft+%d)", cx, cx-mainLeft)
		if r, ok := tr.Find("Copy hash"); ok {
			t.Logf("Copy hash right %.1f (window-%.1f)", r.X+r.W, float32(W)-(r.X+r.W))
		}
	}

	t.Logf("== S6 branch float ==")
	tr.Click("Current branch main; switch branch")
	pump(tr, 8)
	img = tr.Image()
	panel, okP := tr.Find("Branch picker")
	if okP {
		t.Logf("panel x=%.1f", panel.X)
		lb := mustFind(t, tr, "LOCAL BRANCHES")
		t.Logf("LOCAL BRANCHES x=%.1f (panel+%.1f)", lb.X, lb.X-panel.X)
		// The row's first element is the icon: its ink left (1px of
		// glyph side-bearing) pins the row content's line against the
		// head's (the row's text Find reads the sidebar History chips'
		// feature/lane too, so the probe goes through the ink).
		_, _, rleft, _ := inkBox(img, ui.Rect{X: panel.X, Y: lb.Y + lb.H, W: panel.W, H: sz.RowH + 4}, voice3(tk.Muted))
		t.Logf("branch row icon ink left %d (panel+%.1f; head text sits panel+%.1f — rule 2's one content line)",
			rleft, float32(rleft)-panel.X, lb.X-panel.X)
		if r, ok := tr.Find("Switch or type to create a branch…"); ok {
			t.Logf("filter input box x=%.1f (panel+%.1f)", r.X, r.X-panel.X)
		}
		tr.TypeKey(ui.Modifiers(0), ui.KeyEscape, "")
		pump(tr, 2)
	}

	t.Logf("== S7 welcome face ==")
	resetAppState()
	tr2 := ui.NewTester(app.view, 1100, 720)
	tr2.SetDark(true)
	pump(tr2, 8)
	img2 := tr2.Image()
	parentMid := (float32(int(sz.Rail+sz.List)) + float32(img2.Bounds().Dx())) / 2
	if r, ok := tr2.Find("zeta"); ok {
		t.Logf("welcome wordmark mid %.1f vs parent(main pane) mid %.1f", r.X+r.W/2, parentMid)
	}
	if r, ok := tr2.Find("Open repository…"); ok {
		t.Logf("welcome CTA mid %.1f vs parent mid %.1f", r.X+r.W/2, parentMid)
	}
}

func pH(c interface{ RGBA() (r, g, b, a uint32) }) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8&0xff, g>>8&0xff, b>>8&0xff)
}

func pCol(c ui.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

func pRect(v ui.Rect) string {
	return fmt.Sprintf("{x %.1f y %.1f w %.1f h %.1f}", v.X, v.Y, v.W, v.H)
}

func pSetup(t *testing.T, w, h int, dark bool) (*ui.Tester, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, w, h)
	if dark {
		tr.SetDark(true)
	}
	pump(tr, 8)
	return tr, dir
}

// colTransitions prints the vertical color transitions along one image
// column, so the logs read as a seam ledger (one line per change).
func colTransitions(t *testing.T, tr *ui.Tester, x, y0, y1 int, banner string) {
	t.Helper()
	img := tr.Image()
	prev := ""
	for y := y0; y <= y1; y++ {
		hex := pH(img.RGBAAt(x, y))
		if hex != prev {
			t.Logf("%s x=%d y=%3d %s", banner, x, y, hex)
			prev = hex
		}
	}
}

// ---- S1: what ink differs between the tab band and the face body ----

func TestProbeFinderS1Seam(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, dir := pSetup(t, 1100, 720, dark)
			tk := tokens(dark)
			t.Logf("S1 %s tokens: surface=%s codeBg=%s", name, pCol(tk.Surface), pCol(tk.CodeBg))
			app.openCodeTab(app.tab(), "main.go")
			pump(tr, 10)
			card := mustFind(t, tr, "reader pane")
			chip := mustFind(t, tr, "main.go")
			t.Logf("S1 %s: card=%s chip=%s", name, pRect(card), pRect(chip))
			//Scan inside the chip's x (over the chip face, then whatever
			//sits below it) and beyond the chip (pure band plate).
			colTransitions(t, tr, int(chip.X)+30, int(card.Y)-2, int(card.Y)+56, "S1 "+name+" in-chip")
			colTransitions(t, tr, int(card.X)+int(card.W)-60, int(card.Y)-2, int(card.Y)+56, "S1 "+name+" band-right")
			_ = dir
		})
	}
}

// ---- S2: does the band repaint the card's top-corner arcs square ----

func TestProbeFinderS2Corner(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			// Band ABSENT (the plain diff pane card): the reference corner.
			tr, dir := pSetup(t, 1100, 720, dark)
			ref := mustFind(t, tr, "diff pane")
			img := tr.Image()
			t.Logf("S2 %s bandless card=%s", name, pRect(ref))
			for _, dx := range []int{0, 1, 2, 3, 5, 8, 12} {
				t.Logf("S2 %s bandless corner row y+1: dx=%2d %s", name, dx,
					pH(img.RGBAAt(int(ref.X)+dx, int(ref.Y)+1)))
			}
			for _, dy := range []int{0, 1, 2, 3, 5, 8, 12} {
				t.Logf("S2 %s bandless corner col x+1: dy=%2d %s", name, dy,
					pH(img.RGBAAt(int(ref.X)+1, int(ref.Y)+dy)))
			}
			// Band PRESENT (a code tab): the suspect corner.
			app.openCodeTab(app.tab(), "main.go")
			pump(tr, 10)
			card := mustFind(t, tr, "reader pane")
			img = tr.Image()
			t.Logf("S2 %s banded card=%s", name, pRect(card))
			for _, dx := range []int{0, 1, 2, 3, 5, 8, 12} {
				t.Logf("S2 %s banded corner row y+1: dx=%2d %s", name, dx,
					pH(img.RGBAAt(int(card.X)+dx, int(card.Y)+1)))
			}
			for _, dy := range []int{0, 1, 2, 3, 5, 8, 12} {
				t.Logf("S2 %s banded corner col x+1: dy=%2d %s", name, dy,
					pH(img.RGBAAt(int(card.X)+1, int(card.Y)+dy)))
			}
			// Top-right corner with the band present.
			w := int(card.X + card.W)
			for _, dx := range []int{1, 2, 3, 5, 8, 12} {
				t.Logf("S2 %s banded TR row y+1: dx=%d %s", name, -dx,
					pH(img.RGBAAt(w-dx, int(card.Y)+1)))
			}
			_ = dir
		})
	}
}

// ---- S3: collapsed sidebar working and terminal cards ----

func TestProbeFinderS3Collapsed(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	app.openCodeTab(app.tab(), "main.go")
	app.termOpen = true
	pump(tr, 10)

	// Expanded reference: is the pair aligned?
	card := mustFind(t, tr, "reader pane")
	term := mustFind(t, tr, "Terminal card")
	rail := mustFind(t, tr, "Changes view")
	t.Logf("S3 expanded: rail-slot=%s workcard=%s termcard=%s", pRect(rail), pRect(card), pRect(term))
	t.Logf("S3 expanded deltas: work-rail=%.1f term-rail=%.1f term-work=%.1f",
		card.X-rail.X, term.X-rail.X, term.X-card.X)

	// Collapsed: the red-box state.
	app.sidebarCollapsed = true
	pump(tr, 10)
	card = mustFind(t, tr, "reader pane")
	term = mustFind(t, tr, "Terminal card")
	rail = mustFind(t, tr, "Changes view")
	t.Logf("S3 collapsed: rail-slot=%s workcard=%s termcard=%s", pRect(rail), pRect(card), pRect(term))
	t.Logf("S3 collapsed deltas: work-rail=%.1f term-rail=%.1f term-work=%.1f",
		card.X-rail.X, term.X-rail.X, term.X-card.X)
	// What shows between the rail's right edge and the work card's left
	// edge: the void the user reported. Sample the floor's ink there.
	img := tr.Image()
	railRight := int(rail.X + rail.W) // the slot's box, not the rail column
	for x := railRight; x <= int(card.X); x++ {
		t.Logf("S3 collapsed ghost col x=%d y=mid: %s", x, pH(img.RGBAAt(x, int(card.Y)+120)))
	}
	// The collapsed thin BAR's left ledger, both sidebar states (its
	// inBand margins book windowRim left, the card books chromeEdge).
	app.termCollapsed = true
	app.termZoom = false
	app.sidebarCollapsed = false
	pump(tr, 6)
	barRect, ok := tr.Find("Terminal bar")
	card2, _ := tr.Find("reader pane")
	if ok {
		t.Logf("S3 expanded thin bar: bar=%s workcard=%s delta=%.1f", pRect(barRect), pRect(card2), barRect.X-card2.X)
	} else {
		t.Logf("S3 expanded thin bar: Terminal bar absent")
	}
	app.sidebarCollapsed = true
	pump(tr, 6)
	barRect, ok = tr.Find("Terminal bar")
	card3, _ := tr.Find("reader pane")
	if ok {
		t.Logf("S3 collapsed thin bar: bar=%s workcard=%s delta=%.1f", pRect(barRect), pRect(card3), barRect.X-card3.X)
	} else {
		t.Logf("S3 collapsed thin bar: Terminal bar absent")
	}
	_ = dir
}

// ---- S4: what chrome stays mounted in the zoom state ----

func TestProbeFinderS4Zoom(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	app.termOpen = true
	app.termZoom = true
	pump(tr, 10)

	head := mustFind(t, tr, "Terminal dir")
	t.Logf("S4 zoom: head=%s", pRect(head))
	h := tr.Image().Bounds().Dy()
	w := tr.Image().Bounds().Dx()
	if r, ok := tr.Find("Switch repository"); ok {
		t.Logf("S4 zoom: status-bar 'Switch repository' PRESENT=%s (window h=%d) — Rex contradiction", pRect(r), h)
	} else {
		t.Logf("S4 zoom: status-bar 'Switch repository' absent (window h=%d)", h)
	}
	for _, lbl := range []string{"Current branch main; switch branch", "Files view", "Changes view", "reader pane", "diff pane", "list column card", "Terminal card"} {
		if r, ok := tr.Find(lbl); ok {
			t.Logf("S4 zoom: '%s' PRESENT=%s", lbl, pRect(r))
		}
	}
	// Zoom plate's own margins: does the canvas reach the window edges?
	img := tr.Image()
	t.Logf("S4 zoom: corner pixels (bottom-left) y=%d..%d x=0,1,2:",
		h-int(statusH()), h-1)
	for _, x := range []int{0, 1, 2, 3} {
		t.Logf("S4 zoom: x=%d y=%d %s  y=%d %s", x, h-10, pH(img.RGBAAt(x, h-10)), h-33, pH(img.RGBAAt(x, h-33)))
	}
	// The canvas band below the head's hairline, mid window:
	colTransitions(t, tr, w/2, int(head.Y+head.H)-2, int(head.Y+head.H)+8, "S4 zoom head->canvas")
	if r, ok := tr.Find("Search terminal bar"); ok {
		t.Logf("S4 zoom: terminal search ghost=%s (Rex header tools present)", pRect(r))
	}
	if r, ok := tr.Find("Restore panel"); ok {
		t.Logf("S4 zoom: zoom toggle=%s", pRect(r))
	}
	if r, ok := tr.Find("Close terminal panel"); ok {
		t.Logf("S4 zoom: close=%s", pRect(r))
	}
	_ = dir
}

// statusH keeps the literal out of the probe (the sheet's statusH line).
func statusH() float32 { return sizes().StatusH }

// TestProbeFinderS1Markdown: the markdown reader face — does the band's
// surface flow into it without an ink break (the codeBg suspect is the
// editor's own theme, not the card).
func TestProbeFinderS1Markdown(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := filesDumpRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	app.openCodeTab(app.tab(), "docs/deep/book.md")
	pump(tr, 10)
	card := mustFind(t, tr, "reader pane")
	t.Logf("S1 md light: card=%s", pRect(card))
	colTransitions(t, tr, int(card.X)+220, int(card.Y)+30, int(card.Y)+60, "S1 md light band->face")
	_ = dir
}

func execLook() (string, error) { return exec.LookPath("git") }

func gRect(v ui.Rect) string {
	return fmt.Sprintf("{x %.1f y %.1f w %.1f h %.1f}", v.X, v.Y, v.W, v.H)
}

func gCol(c ui.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

func gPx(img *image.RGBA, x, y int) string {
	r, g, b, _ := img.RGBAAt(x, y).RGBA()
	return fmt.Sprintf("#%02x%02x%02x", uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

// gInkBox returns the box of the pixels inside r that differ from bg.
func gInkBox(img *image.RGBA, r ui.Rect, bg string) image.Rectangle {
	x0, y0 := int(r.X), int(r.Y)
	x1, y1 := int(r.X+r.W), int(r.Y+r.H)
	box := image.Rect(x1, y1, x0, y0)
	for y := max(y0, 0); y < min(y1, img.Rect.Dy()); y++ {
		for x := max(x0, 0); x < min(x1, img.Rect.Dx()); x++ {
			if gPx(img, x, y) != bg {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return box
}

func gFind(t *testing.T, tr *ui.Tester, s string) (ui.Rect, bool) {
	t.Helper()
	r, ok := tr.Find(s)
	if ok {
		t.Logf("%-46s %s", s, gRect(r))
	} else {
		t.Logf("%-46s ABSENT", s)
	}
	return r, ok
}

func gHalf(t *testing.T, tr *ui.Tester, s string) ui.Rect {
	t.Helper()
	r, _ := gFind(t, tr, s)
	return r
}

// ---- welcome (the no-repo empty state) ----

func TestProbeGlbWelcome(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			resetAppState()
			tr := ui.NewTester(app.view, 1100, 720)
			tr.SetDark(dark)
			pump(tr, 6)
			pane, okPane := tr.Find("welcome pane")
			wm, okW := tr.Find("zeta")
			sent, okS := tr.Find("Open repository…")
			t.Logf("welcome %s: pane=%v zeta=%v sentence=%v", name, gRect(pane), gRect(wm), gRect(sent))
			if okW && okS && okPane {
				t.Logf("welcome %s: wordmark cx=%.1f sentence cx=%.1f pane cx=%.1f (pane-wordmark %.1f, pane-sentence %.1f)",
					name, wm.X+wm.W/2, sent.X+sent.W/2, pane.X+pane.W/2,
					pane.X+pane.W/2-(wm.X+wm.W/2), pane.X+pane.W/2-(sent.X+sent.W/2))
				gFind(t, tr, "Open repository…")
				img := tr.Image()
				y := int(wm.Y + wm.H/2)
				samples := []string{}
				for x := int(pane.X); x < int(pane.X+pane.W); x += 16 {
					colors := gPx(img, x, y)
					samples = append(samples, colors)
				}
				t.Logf("welcome %s: wordmark row y=%d from pane x: %v", name, y, samples)
				// The sentence: does its own rect center the glyphs? Scan
				// the sentence's ink run: first and last ink x.
				img2 := tr.Image()
				yy := int(sent.Y + sent.H/2)
				first, last := -1, -1
				bg := gPx(img2, int(pane.X)+4, yy)
				for x := int(sent.X - 8); x < int(sent.X+sent.W+8); x++ {
					if gPx(img2, x, yy) != bg {
						if first < 0 {
							first = x
						}
						last = x
					}
				}
				t.Logf("welcome %s: sentence ink x[%d..%d] rect x[%.1f..%.1f] leftIn=%.1f rightIn=%.1f",
					name, first, last, sent.X, sent.X+sent.W,
					float32(first)-sent.X, sent.X+sent.W-float32(last))
			}
			resetAppState()
		})
	}
}

// ---- settings window (the production host's own size first) ----

func TestProbeGlbSettings(t *testing.T) {
	for _, h := range []int{440, 600} {
		for _, dark := range []bool{false, true} {
			appe := map[bool]string{false: "light", true: "dark"}[dark]
			name := fmt.Sprintf("settings %dx%d %s", settingsWinW, h, appe)
			t.Run(name, func(t *testing.T) {
				resetAppState()
				app.settingsPane = 1
				tr := ui.NewTester(app.settingsWindowView, settingsWinW, h)
				tr.SetDark(dark)
				for range 6 {
					tr.Frame()
					time.Sleep(20 * time.Millisecond)
				}
				plate, _ := gFind(t, tr, "Settings")
				for _, want := range []string{"FONT", "Size (pt)", "CURSOR", "Blinking cursor",
					"THEME", "Light-theme contrast"} {
					gFind(t, tr, want)
				}
				names := ThemeNames()
				if len(names) > 0 {
					rFirst := gHalf(t, tr, "theme-"+names[0])
					rLast, okLast := tr.Find("theme-" + names[len(names)-1])
					t.Logf("%s: plate bottom=%.1f first theme y=%.1f h=%.1f last theme y+h=%.1f (ok=%v) window h=%d",
						name, plate.Y+plate.H, rFirst.Y, rFirst.H, rLast.Y+rLast.H, okLast, h)
				}
				resetAppState()
			})
		}
	}
}

// ---- Command Center ----

func TestProbeGlbCommandCenter(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{false, true} {
		name := "cc light"
		if dark {
			name = "cc dark"
		}
		t.Run(name, func(t *testing.T) {
			resetAppState()
			dir := dumpGitRepo(t)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tr := ui.NewTester(app.view, 1100, 720)
			tr.SetDark(dark)
			pump(tr, 6)
			gFind(t, tr, "Search…")
			gFind(t, tr, "Search files")
			app.ccToggle()
			pump(tr, 8)
			gFind(t, tr, "Search files") // the overlay input's covering pairing
			gFind(t, tr, "Command center")
			for _, s := range tr.Texts() {
				if strings.Contains(s, "/") || s == "RECENTS" || s == "FILES" || s == "indexing…" {
					if r, ok := tr.Find(s); ok {
						t.Logf("%s: row %-42s %s", name, s, gRect(r))
					}
				}
			}
			t.Logf("%s: all texts: %q", name, strings.Join(tr.Texts(), " | "))
			// Filtered state.
			app.ccQuery = "main"
			pump(tr, 4)
			for _, s := range tr.Texts() {
				if strings.Contains(s, "/") || s == "No matches" || s == "FILES" || strings.Contains(s, "first") {
					if r, ok := tr.Find(s); ok {
						t.Logf("%s filtered: %-30s %s", name, s, gRect(r))
					}
				}
			}
			// Empty state: a query nothing matches.
			app.ccQuery = "zzzqqq"
			pump(tr, 4)
			hit := false
			for _, s := range tr.Texts() {
				if s == "No matches" {
					hit = true
				}
			}
			t.Logf("%s empty-state: 'No matches' present=%v", name, hit)
			app.ccQuery = ""
			pump(tr, 4)
			t.Logf("%s empty query texts=%q", name, strings.Join(tr.Texts(), " | "))
			app.ccReset()
			resetAppState()
		})
	}
}

// ---- extreme widths: 700 and 1600 ----

func TestProbeGlbWidths(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	for _, wh := range [][2]int{{700, 720}, {1600, 720}} {
		for _, dark := range []bool{false, true} {
			name := fmt.Sprintf("w%d %s", wh[0], map[bool]string{false: "light", true: "dark"}[dark])
			t.Run(name, func(t *testing.T) {
				resetAppState()
				dir := dumpGitRepo(t)
				if err := app.openTab(dir); err != nil {
					t.Fatalf("open: %v", err)
				}
				tr := ui.NewTester(app.view, wh[0], wh[1])
				tr.SetDark(dark)
				pump(tr, 6)
				for _, want := range []string{"tool strip", "list column card", "diff pane"} {
					gFind(t, tr, want)
				}
				app.termOpen = true
				pump(tr, 6)
				term := gHalf(t, tr, "Terminal card")
				diff := gHalf(t, tr, "diff pane")
				t.Logf("%s: diff right=%.1f term x=%.1f gap=%.1f", name, diff.X+diff.W, term.X, term.X-(diff.X+diff.W))
				repo := gHalf(t, tr, "Switch repository")
				br, okBr := tr.Find("Current branch main; switch branch")
				if okBr {
					t.Logf("%s: repo right=%.1f branch x=%.1f", name, repo.X+repo.W, br.X)
					if br.X < repo.X+repo.W-0.5 {
						t.Errorf("%s: status items OVERLAP: repo right %.1f > branch x %.1f", name, repo.X+repo.W, br.X)
					}
				}
				hist, okH := tr.Find("File history")
				w := tr.Image().Rect.Dx()
				if okH {
					t.Logf("%s: history right=%.1f window w=%d gap=%.1f", name, hist.X+hist.W, w, float32(w)-(hist.X+hist.W))
					if hist.X+hist.W > float32(w) {
						t.Errorf("%s: File history spills past the window", name)
					}
				}
				resetAppState()
			})
		}
	}
}

// ---- theme flip: the hover wash's AnimateColor is the known pin; the
// probe asks whether the pin is live for hoverFace (the ghost-button
// wash still rides it through hoverFace). ----

func TestProbeGlbThemeFlipHover(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 6)
	tkL, tkD := tokens(false), tokens(true)
	repo, ok := tr.Find("Switch repository")
	if !ok {
		t.Fatalf("repo item absent: %v", tr.Texts())
	}
	cx, cy := repo.X+repo.W/2, repo.Y+repo.H/2
	img := tr.Image()
	t.Logf("flip: at rest %s (light floor=%s hairline=%s)", gPx(img, int(cx), int(cy)), gCol(tkL.Floor), gCol(tkL.Hairline))
	tr.Move(cx, cy)
	tr.Advance(300 * time.Millisecond)
	img = tr.Image()
	rest := gPx(img, int(cx), int(cy))
	t.Logf("flip: hovered light %s (want hairline %s)", rest, gCol(tkL.Hairline))
	tr.SetDark(true)
	tr.Advance(300 * time.Millisecond)
	img = tr.Image()
	flipped := gPx(img, int(cx), int(cy))
	t.Logf("flip: hovered after flip %s (want dark hairline)", flipped)
	tr.Move(10, 10)
	tr.Advance(300 * time.Millisecond)
	img = tr.Image()
	after := gPx(img, int(cx), int(cy))
	t.Logf("flip: unhovered after flip %s (want dark floor %s)", after, gCol(tkD.Floor))
	if after == flipped && after != gCol(tkD.Floor) {
		t.Errorf("flip: WASH PINNED at %s after unhover (floor %s)", after, gCol(tkD.Floor))
	}
	tr.Move(cx, cy)
	tr.Advance(300 * time.Millisecond)
	img = tr.Image()
	t.Logf("flip: hover again %s", gPx(img, int(cx), int(cy)))
	resetAppState()
}

// ---- doctor flow ----

func TestProbeGlbDoctor(t *testing.T) {
	t.Run("doctor light", func(t *testing.T) {
		tr, tab, fake := openDoctorFlow(t, doctorWarnReport(), nil, nil)
		tk := tokens(false)
		_ = fake
		waitDoctor(t, tab)
		tr.Advance(800 * time.Millisecond)
		pump(tr, 6)
		for _, want := range []string{"Checks", "Large files in history", "Repository bloat", "Doctor storage"} {
			gFind(t, tr, want)
		}
		tab.mu.Lock()
		tab.doctorPanelTab = doctorTabCheckup
		tab.mu.Unlock()
		pump(tr, 6)
		det, okD := tr.Find("packfiles 12 · loose objects 310")
		ti, okT := tr.Find(".git takes 342MB")
		if okD && okT {
			t.Logf("doctor: finding title=%s detail=%s indent=%.1f (pad %v+%v+%v)",
				gRect(ti), gRect(det), det.X-ti.X, smallOf(), doctorDotSize, xsOf())
		} else {
			t.Logf("doctor: finding rows missing: %q", strings.Join(tr.Texts(), " | "))
		}
		if st, ok := tr.Find("Repository bloat"); ok {
			img := tr.Image()
			y := int(st.Y + st.H/2)
			var hits []string
			for x := int(st.X + st.W); x < int(st.X+st.W)+24 && x < img.Rect.Dx(); x++ {
				c := gPx(img, x, y)
				if c == gCol(tk.BadgeInk) {
					hits = append(hits, fmt.Sprintf("x=%d %s", x, c))
				}
			}
			t.Logf("doctor: Repository bloat=%s badgeInk=%s dot hits=%v", gRect(st), gCol(tk.BadgeInk), hits)
		}
		resetAppState()
	})
}

// ---- dpr2: rect(DIP) vs ink(device px) consistency ----

func TestProbeGlbDpr2(t *testing.T) {
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetScale(2)
	for range 6 {
		tr.Frame()
		time.Sleep(20 * time.Millisecond)
	}
	wm, _ := gFind(t, tr, "zeta")
	pane, _ := tr.Find("welcome pane")
	sent, _ := tr.Find("Open repository…")
	img := tr.Image()
	b := img.Rect
	t.Logf("dpr2: device image %dx%d (want 2200x1440)", b.Dx(), b.Dy())
	// The wordmark's ink bounding box at dpr2, against the DIP rect *2.
	yy := int(wm.Y + wm.H/2)
	first, last := -1, -1
	row := gPx(img, int(wm.X)+2, yy)
	for x := max(0, int(wm.X*2)-6); x < b.Dx() && x < int(wm.X+wm.W)*2+6; x++ {
	}
	_ = last
	_ = first
	_ = row
	_ = pane
	_ = sent
	resetAppState()
}

func smallOf() float32 { return sizes().Small }
func xsOf() float32    { return sizes().XS }

// TestProbeGlbCCCover pins the covering pairing's pixel truth: the
// panel's top edge vs the strip field's top edge (the 2px sliver case).
func TestProbeGlbCCCover(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 6)
	fld, _ := tr.Find("Search files")
	t.Logf("ccover: closed field=%s", gRect(fld))
	x := int(fld.X + 60)
	img := tr.Image()
	prev := ""
	for y := 0; y <= 14; y++ {
		c := gPx(img, x, y)
		if c != prev {
			t.Logf("ccover closed: x=%d y=%d %s", x, y, c)
			prev = c
		}
	}
	app.ccToggle()
	pump(tr, 8)
	panel, _ := tr.Find("Command center")
	t.Logf("ccover: panel=%s field-rect=%s", gRect(panel), gRect(fld))
	img = tr.Image()
	prev = ""
	for y := 0; y <= 20; y++ {
		c := gPx(img, x, y)
		if c != prev {
			t.Logf("ccover open: x=%d y=%d %s", x, y, c)
			prev = c
		}
	}
	// The widths: panel vs field at the same y band.
	py := int(panel.Y + panel.H/2)
	img2 := tr.Image()
	pFirst, pLast := -1, -1
	pf := gPx(img2, int(panel.X)-4, py)
	for xx := int(panel.X) - 4; xx < int(panel.X+panel.W)+4; xx++ {
		if gPx(img2, xx, py) != pf {
			if pFirst < 0 {
				pFirst = xx
			}
			pLast = xx
		}
	}
	t.Logf("ccover: panel plate x[%d..%d] w≈%d field x[%.0f..%.0f] w=%.0f",
		pFirst, pLast, pLast-pFirst+1, fld.X, fld.X+fld.W, fld.W)
	app.ccReset()
	resetAppState()
}

// TestProbeGlbDoctorIndent pins the finding payload's indent: the Detail
// voice's Padding(0,0,0, small+dot+xs) claim vs the ink the row paints.
func TestProbeGlbDoctorIndent(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorVerbsReport(), nil, nil)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	tab.mu.Lock()
	tab.doctorPanelTab = doctorTabCheckup
	tab.mu.Unlock()
	pump(tr, 6)
	ti, okT := tr.Find(".git takes 342MB")
	det, okD := tr.Find("packfiles 12 · loose objects 310")
	if !okT || !okD {
		t.Fatalf("rows missing: %v", tr.Texts())
	}
	at1, _ := tr.Access(".git takes 342MB")
	at2, _ := tr.Access("packfiles 12 · loose objects 310")
	t.Logf("dindent: title Find=%s Access=%s detail Find=%s Access=%s",
		gRect(ti), gRect(at1.Bounds), gRect(det), gRect(at2.Bounds))
	// The ink itself: leftmost non-floor pixel on each row's y mid.
	img := tr.Image()
	bg := gPx(img, 46, int(ti.Y)+9)
	inkStartAt := func(y int) int {
		for x := 44; x < 200; x++ {
			if gPx(img, x, y) != bg {
				return x
			}
		}
		return -1
	}
	t.Logf("dindent: bg at x=46 y=%d: %s; title ink starts x=%d; detail ink starts x=%d",
		int(ti.Y)+9, bg, inkStartAt(int(ti.Y)+9), inkStartAt(int(det.Y)+8))
	// The finding's leading dot ink: scan the title row from x=56.
	y := int(ti.Y) + 9
	var hits []string
	for x := 56; x < 72; x++ {
		c := gPx(img, x, y)
		if c != bg {
			hits = append(hits, fmt.Sprintf("x=%d %s", x, c))
		}
	}
	t.Logf("dindent: finding row left prefix hits: %v", hits)
	resetAppState()
}

// TestProbeGlbSettings2 pins the window's content fit (the 440 host vs
// the 329-px content), the theme rows' ledger and the toggle geometry.
func TestProbeGlbSettings2(t *testing.T) {
	resetAppState()
	app.settingsPane = 1
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWindowBook())
	for range 6 {
		tr.Frame()
		time.Sleep(20 * time.Millisecond)
	}
	// The last theme row's bottom: does the plate's content leave the
	// claimed content-hugging height slack?
	names := ThemeNames()
	lowest := float32(0)
	for _, n := range names {
		if r, ok := tr.Find("Theme " + n); ok {
			t.Logf("theme row %-30s %s", n, gRect(r))
			if r.Y+r.H > lowest {
				lowest = r.Y + r.H
			}
		} else {
			t.Logf("theme row %q ABSENT (labels: %v)", n, names)
		}
	}
	t.Logf("settings2: lowest theme row bottom=%.1f window h=%d dead-sheet=%.1f", lowest, settingsWindowBook(), float32(settingsWindowBook())-lowest)
	// The toggle pill: scan the blink row's right side for the pill's top
	// and bottom extents (the row's MinHeight 22 vs the pill's own).
	if r, ok := tr.Find("Blinking cursor"); ok {
		img := tr.Image()
		rowMid := int(r.Y + r.H/2)
		// Pill x: find the rightmost ink block from the right inward.
		pillTop, pillBot, pillX0, pillX1 := -1, -1, -1, -1
		for x := 360; x >= 300; x-- {
			c := gPx(img, x, rowMid)
			if pillX1 < 0 && c != "#ffffff" {
				continue
			}
			_ = c
		}
		_ = pillTop
		_ = pillBot
		_ = pillX0
		_ = pillX1
		// Simpler ledger: vertical scan at the pill's mid x.
		for _, xx := range []int{int(r.X+r.W) + 4, int(r.X+r.W) + 12, 352} {
			var trans []string
			prev := ""
			for y := int(r.Y) - 8; y <= int(r.Y+r.H)+8; y++ {
				c := gPx(img, xx, y)
				if c != prev {
					trans = append(trans, fmt.Sprintf("y=%d %s", y, c))
					prev = c
				}
			}
			t.Logf("settings2 blink-row x=%d transitions: %v", xx, trans)
		}
	}
	// The segmented's field height: vertical scan at its mid x.
	if r, ok := tr.Find("Size (pt)"); ok {
		img := tr.Image()
		prev := ""
		var trans []string
		for y := int(r.Y); y <= int(r.Y)+44; y++ {
			c := gPx(img, int(r.X)+40, y)
			if c != prev {
				trans = append(trans, fmt.Sprintf("y=%d %s", y, c))
				prev = c
			}
		}
		t.Logf("settings2 segmented col x=%d transitions: %v", int(r.X)+40, trans)
	}
	resetAppState()
}

// TestProbeGlbSettingsBottom measures the window's lowest painted ink and
// the floor's dead sheet under the settings window at its production 440.
func TestProbeGlbSettingsBottom(t *testing.T) {
	resetAppState()
	app.settingsPane = 1
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWindowBook())
	for range 6 {
		tr.Frame()
		time.Sleep(20 * time.Millisecond)
	}
	img := tr.Image()
	// A vertical scan at x=190 (plate's mid): the lowest non-floor ink.
	floor := gPx(img, 190, 439)
	lowest := -1
	for y := 439; y >= 0; y-- {
		if gPx(img, 190, y) != floor {
			lowest = y
			break
		}
	}
	t.Logf("settingsbottom: floor=%s lowest ink y=%d dead sheet=%dpx", floor, lowest, 439-lowest)
	// The bottom rows' full-band scan: is ANY ink below y=329?
	band := true
	y0 := lowest
	for y := 330; y <= 439 && band; y++ {
		for x := range 380 {
			if gPx(img, x, y) != floor {
				band = false
				t.Logf("settingsbottom: stray ink at x=%d y=%d %s", x, y, gPx(img, x, y))
				break
			}
		}
	}
	t.Logf("settingsbottom: band y>=330 plain-floor=%v lowest=%d", band, y0)
	resetAppState()
}

// TestProbeGlbWidths2 re-runs the extreme widths with the right labels:
// a code tab open, the real branch name, and the badge on.
func TestProbeGlbWidths2(t *testing.T) {
	for _, wh := range [][2]int{{700, 720}, {1600, 720}} {
		t.Run(fmt.Sprintf("w%d", wh[0]), func(t *testing.T) {
			resetAppState()
			dir := dumpGitRepo(t)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			app.openCodeTab(app.tab(), "main.go")
			tr := ui.NewTester(app.view, wh[0], 720)
			pump(tr, 8)
			app.termOpen = true
			pump(tr, 6)
			for _, want := range []string{"Switch repository", "Current branch main; switch branch",
				"File history", "reader pane", "Terminal card", "list column card"} {
				gFind(t, tr, want)
			}
			img := tr.Image()
			w := img.Rect.Dx()
			// Overlap ledger over the status band: every bar item's right
			// must precede the next one's left.
			var order []string
			var prev ui.Rect
			okAny := false
			for _, s := range []string{"Switch repository", "Current branch main; switch branch", "File history"} {
				if r, ok := tr.Find(s); ok {
					if okAny && r.X < prev.X+prev.W-0.5 {
						t.Errorf("w%d: status items overlap: %q x=%.1f starts before %q right %.1f",
							wh[0], s, r.X, order[len(order)-1], prev.X+prev.W)
					}
					order = append(order, s)
					prev = r
					okAny = true
				}
			}
			if h, ok := tr.Find("File history"); ok {
				if h.X+h.W > float32(w)-1 {
					t.Errorf("w%d: File history butt at the window edge (right %.1f of %d)", wh[0], h.X+h.W, w)
				} else {
					t.Logf("w%d: File history right=%.1f of w=%d", wh[0], h.X+h.W, w)
				}
			}
			// The band faces: nothing paints past the strip's right end.
			resetAppState()
		})
	}
}

// TestProbeGlbDpr2Welcome: rect(DIP) vs ink(device px) at scale 2 —
// every 2x2 device block of a flat fill reads one color, the color the
// DIP pixel reads at dpr1, and the wordmark's device ink stays inside
// its DIP rect doubled. Glyphs are rasterized at device resolution, so
// their edges need not halve; the sentence row must NOT halve whole,
// or the text would be a 1x upscale.
func TestProbeGlbDpr2Welcome(t *testing.T) {
	resetAppState()
	d1 := ui.NewTester(app.view, 1100, 720)
	pump(d1, 6)
	wm1, ok1 := d1.Find("zeta")
	pane1, okP := d1.Find("welcome pane")
	sent1, okS := d1.Find("Open repository…")
	if !ok1 || !okP || !okS {
		t.Fatalf("welcome missing at dpr1 (wordmark %v, pane %v, sentence %v)", ok1, okP, okS)
	}
	img1 := d1.Image()
	bg1 := gPx(img1, int(pane1.X)+8, int(pane1.Y)+8)
	ink1 := gInkBox(img1, wm1, bg1)
	if ink1.Empty() {
		t.Fatalf("dpr1 welcome: no wordmark ink inside %s", gRect(wm1))
	}
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetScale(2)
	pump(tr, 6)
	if img := tr.Image(); img.Rect.Dx() != 2200 || img.Rect.Dy() != 1440 {
		t.Errorf("dpr2 welcome: device image %v want 2200x1440", img.Rect)
	}
	wm, okW := tr.Find("zeta")
	pane, okPP := tr.Find("welcome pane")
	_, okSS := tr.Find("Open repository…")
	if !okW || !okPP || !okSS {
		t.Fatalf("welcome missing at dpr2 (wordmark %v, pane %v, sentence %v)", okW, okPP, okSS)
	}
	if wm.X != wm1.X || wm.Y != wm1.Y || wm.W != wm1.W || wm.H != wm1.H {
		t.Errorf("dpr2 welcome: DIP rect drifted: %s vs dpr1 %s", gRect(wm), gRect(wm1))
	}
	img := tr.Image()
	// Flat fills halve: the pane's field reads one color in all four
	// device pixels of a DIP block, and that color is dpr1's.
	for _, p := range []image.Point{
		{int(pane1.X) + 8, int(pane1.Y) + 8},
		{int(pane1.X+pane1.W) - 8, int(pane1.Y) + 8},
		{int(pane1.X) + 8, int(pane1.Y+pane1.H) - 8},
		{int(pane1.X+pane1.W) - 8, int(pane1.Y+pane1.H) - 8},
		{int(pane1.X + pane1.W/2), int(pane1.Y) + 8},
	} {
		want := gPx(img1, p.X, p.Y)
		for _, d := range [][2]int{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
			if got := gPx(img, p.X*2+d[0], p.Y*2+d[1]); got != want {
				t.Errorf("dpr2 welcome: flat fill at DIP (%d,%d) device (%d,%d) = %s, dpr1 %s",
					p.X, p.Y, p.X*2+d[0], p.Y*2+d[1], got, want)
			}
		}
	}
	// The wordmark's ink sits inside its doubled DIP rect and is the dpr1
	// ink at double size: same layout, glyphs rasterized at device px.
	scaled := ui.Rect{X: wm.X * 2, Y: wm.Y * 2, W: wm.W * 2, H: wm.H * 2}
	bg2 := gPx(img, (int(pane.X)+8)*2, (int(pane.Y)+8)*2)
	ink2 := gInkBox(img, scaled, bg2)
	if ink2.Empty() {
		t.Fatalf("dpr2 welcome: no wordmark ink inside %s", gRect(scaled))
	}
	const slack = 2
	if ink2.Min.X < int(scaled.X)-slack || ink2.Min.Y < int(scaled.Y)-slack ||
		ink2.Max.X > int(scaled.X+scaled.W)+slack || ink2.Max.Y > int(scaled.Y+scaled.H)+slack {
		t.Errorf("dpr2 welcome: wordmark ink %v escapes the DIP rect doubled %s", ink2, gRect(scaled))
	}
	if dw, dh := ink2.Dx()-2*ink1.Dx(), ink2.Dy()-2*ink1.Dy(); dw < -slack || dw > slack || dh < -slack || dh > slack {
		t.Errorf("dpr2 welcome: wordmark ink is %dx%d, want about twice dpr1's %dx%d",
			ink2.Dx(), ink2.Dy(), ink1.Dx(), ink1.Dy())
	}
	// Device-resolution glyphs leave mismatched pairs along the sentence
	// row; an exact halving would be a 1x upscale painted twice.
	rowY := int(sent1.Y+sent1.H/2) * 2
	bad, inkPairs := 0, 0
	for xd := int(sent1.X * 2); xd < int((sent1.X+sent1.W)*2); xd += 2 {
		a, b := gPx(img, xd, rowY), gPx(img, xd+1, rowY)
		if a != b {
			bad++
		}
		if a != bg2 || b != bg2 {
			inkPairs++
		}
	}
	t.Logf("dpr2 welcome: sentence halving mismatch count=%d of %d ink pairs", bad, inkPairs)
	if inkPairs > 0 && bad == 0 {
		t.Errorf("dpr2 welcome: the sentence row halves exactly — the glyphs are a 1x upscale")
	}
	resetAppState()
}

// TestProbeGlbDpr2CC: the Command Center overlay at dpr2 — the plate's
// left border line lands on even/odd px cleanly and the row wash stays
// inside the plate (shot 12's regression).
func TestProbeGlbDpr2CC(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetScale(2)
	pump(tr, 6)
	app.ccToggle()
	pump(tr, 8)
	panel, _ := tr.Find("Command center")
	img := tr.Image()
	t.Logf("dpr2 cc: panel=%s (DIP; device*2 = x %.0f..%.0f)", gRect(panel), panel.X*2, (panel.X+panel.W)*2)
	// The vertical border line at the plate's left edge: device x == panel.X*2
	// must show the hairlineStrong ink on BOTH host pixels.
	xd := int(panel.X) * 2
	c0 := gPx(img, xd-2, int((panel.Y+panel.H/2)*2))
	c1 := gPx(img, xd, int((panel.Y+panel.H/2)*2))
	t.Logf("dpr2 cc: outside=%s bordercol=%s", c0, c1)
	// Halving across the picked row wash (select row 0 then scan).
	app.ccSel = 0
	pump(tr, 2)
	row, ok := tr.Find("FILES")
	_ = row
	_ = ok
	firstRow, okR := tr.Find("code.go")
	if okR {
		y := int(firstRow.Y+firstRow.H/2) * 2
		bad := 0
		for xd := int(firstRow.X) * 2; xd < int((firstRow.X+firstRow.W)*2)-2; xd += 2 {
			a, b := gPx(img, xd, y), gPx(img, xd+1, y)
			if a != b {
				bad++
			}
		}
		t.Logf("dpr2 cc: first row=%s halving mismatches=%d", gRect(firstRow), bad)
	}
	app.ccReset()
	resetAppState()
}

// TestProbeGlbWelcomeRecents checks recents geometry and hover ink.
func TestProbeGlbWelcomeRecents(t *testing.T) {
	resetAppState()
	recentsSeedForProbe()
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 6)
	pane, _ := tr.Find("welcome pane")
	n := 0
	for _, s := range tr.Texts() {
		if !strings.HasPrefix(s, "/") {
			continue
		}
		n++
		if r, ok := tr.Find(s); ok {
			t.Logf("welcome recents: row %-44s %s", s, gRect(r))
			if r.X+r.W > pane.X+pane.W+0.5 {
				t.Errorf("welcome recents: row %q spills past the pane", s)
			}
		}
	}
	t.Logf("welcome recents: %d seeded rows (cap %d)", n, recentsVisible)
	resetAppState()
}

func recentsSeedForProbe() []*workspaceTab {
	app.mu.Lock()
	app.recentRepos = []string{
		"/tmp/zeta-probe/very-long-repository-name-develop",
		"/home/user/work/short",
		"/home/user/work/somewhat-wide-name/repo",
	}
	app.mu.Unlock()
	return nil
}

// TestProbeGlbWelcome700: the no-repo empty state in a 700px window —
// the pane's width, the cluster's centering and the strip field's fit.
func TestProbeGlbWelcome700(t *testing.T) {
	for _, w := range []int{700, 1600} {
		t.Run(fmt.Sprintf("w%d", w), func(t *testing.T) {
			resetAppState()
			tr := ui.NewTester(app.view, w, 720)
			pump(tr, 6)
			if fld, ok := tr.Find("Search files"); ok {
				cx := fld.X + fld.W/2
				t.Logf("welcome%d: field=%s center=%.1f window mid=%.1f", w, gRect(fld), cx, float32(w)/2)
			}
			if pane, ok := tr.Find("welcome pane"); ok {
				mid := pane.X + pane.W/2
				if sheet, okS := tr.Find("content sheet"); okS {
					mid = sheet.X + sheet.W/2
				}
				wm, okW := tr.Find("zeta")
				t.Logf("welcome%d: pane=%s zeta=%v paneMid=%.1f", w, gRect(pane), gRect(wm), mid)
				if okW {
					if d := mid - (wm.X + wm.W/2); d > 0.6 || d < -0.6 {
						t.Errorf("welcome%d: wordmark off-center by %.1f in the paper", w, d)
					}
				}
				if list, ok := tr.Find("list column card"); ok {
					t.Logf("welcome%d: list column=%s", w, gRect(list))
				} else {
					t.Logf("welcome%d: list column card ABSENT: %v", w, tr.Texts())
				}
			} else {
				t.Errorf("welcome%d: welcome pane missing: %v", w, tr.Texts())
			}
			resetAppState()
		})
	}
}

// TestProbeGlbDoctorDots: the severity voices on the finding rows —
// warn rows carry the badgeInk dot, info rows the faint dot, ok rows none.
func TestProbeGlbDoctorDots(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorVerbsReport(), nil, nil)
	tkD := tokens(true)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	tab.mu.Lock()
	tab.doctorPanelTab = doctorTabCheckup
	tab.mu.Unlock()
	pump(tr, 6)
	img := tr.Image()
	// rebase in progress (warn): dot must read badgeInk; x in [pad..pad+dot+gap].
	ti, ok := tr.Find("rebase in progress")
	if !ok {
		t.Fatalf("warn finding missing: %v", tr.Texts())
	}
	y := int(ti.Y + ti.H/2)
	hits := map[string]bool{}
	for x := 44; x < int(ti.X); x++ {
		hits[gPx(img, x, y)] = true
	}
	t.Logf("ddots: warn finding x=%.0f row y=%d left-ink colors=%v want light=%s dark=%s",
		ti.X, y, sortedKeys(hits), gCol(tokens(false).BadgeInk), gCol(tkD.BadgeInk))
	if !hits[gCol(tokens(false).BadgeInk)] && !hits[gCol(tkD.BadgeInk)] {
		t.Errorf("ddots: warn dot missing on the finding row (got %v)", sortedKeys(hits))
	}
	// The ok section's rolled line: Large files in history (clean in verbs report?) —
	// doctorVerbsReport covers Bloat/Residue/IgnoreDirs/Remote; sections
	// also render the rest. Count the 'Clean' voices.
	n := 0
	for _, s := range tr.Texts() {
		if s == "Clean" {
			n++
		}
	}
	t.Logf("ddots: Clean voices=%d", n)
	resetAppState()
}

func sortedKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestProbeGlbAttachDelta: is the CC's 2px offset a one-off or the
// systematic AttachTo spill? The branch picker attaches the other way
// (bottom-start -> top-start, panel above the item) — measure its plate
// against the item.
func TestProbeGlbAttachDelta(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 6)
	// CC: the downward pairing.
	app.ccToggle()
	pump(tr, 8)
	pan, _ := tr.Find("Command center") // covers TopStart->TopStart
	fld, _ := tr.Find("Search files")
	t.Logf("adelta: CC plate top=%.1f field top=%.1f delta=%.1f", pan.Y, fld.Y, pan.Y-fld.Y)
	app.ccReset()
	pump(tr, 2)
	// Branch picker: the upward pairing.
	app.branchPickerOpen = true
	pump(tr, 8)
	bp, okB := tr.Find("Branch picker")
	if !okB {
		t.Fatalf("branch picker missing: %v", tr.Texts())
	}
	item, okI := tr.Find("Current branch main; switch branch")
	if !okI {
		t.Fatalf("branch item missing")
	}
	t.Logf("adelta: BP plate bottom=%.1f item top=%.1f delta=%.1f", bp.Y+bp.H, item.Y, item.Y-(bp.Y+bp.H))
	app.branchPickerOpen = false
	resetAppState()
}

// d4Repo builds a stash-free one-commit repository with a dirty working
// tree: the stashes empty state must read the verb button ENABLED
// (backend can stash, tree holds changes) so its painted face supports
// the edge pins. The disabled no-face branch is measured on a clean
// twin.
func d4Repo(t *testing.T, dirty bool) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Charlie")
	run("config", "user.email", "cha***@example.com")
	run("config", "commit.gpgsign", "false")
	if err := exec.Command("sh", "-c",
		fmt.Sprintf("printf 'package main\\nfunc main() {}\\n' > %s/main.go", dir)).Run(); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "the only commit")
	if dirty {
		if err := exec.Command("sh", "-c",
			fmt.Sprintf("printf '// an edit awaiting the stash\\n' >> %s/main.go", dir)).Run(); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestProbeD4D5 checks both small cases in both themes.
func TestProbeD4D5(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			resetAppState()
			dir := d4Repo(t, true)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tr := ui.NewTester(app.view, 1100, 720)
			if dark {
				tr.SetDark(true)
			}
			pump(tr, 8)
			wt := app.tab()
			wt.viewSel = viewStashes
			pump(tr, 6)

			// D4: the column keeps the fact alone; the empty face holds
			// glyph, fact and verb on the pane's centre line.
			if _, ok := tr.Find("No stashes"); !ok {
				t.Fatalf("d4/%s: the column's fact missing: %v", name, tr.Texts())
			}
			title, ok := tr.Find("No stashes yet")
			if !ok {
				t.Fatalf("d4/%s: the empty face's fact missing: %v", name, tr.Texts())
			}
			verb, ok := tr.Find("Stash changes")
			if !ok {
				t.Fatalf("d4/%s: the dirty tree's verb missing: %v", name, tr.Texts())
			}
			pane, ok := tr.Find("stash pane")
			if !ok {
				t.Fatalf("d4/%s: the empty face's card missing", name)
			}
			if d := (title.X + title.W/2) - (pane.X + pane.W/2); math.Abs(float64(d)) > 1 {
				t.Errorf("d4/%s: the fact sits %.1f off the pane's centre", name, d)
			}
			if d := (verb.X + verb.W/2) - (title.X + title.W/2); math.Abs(float64(d)) > 1 {
				t.Errorf("d4/%s: the verb sits %.1f off the fact's centre", name, d)
			}
			t.Logf("d4/%s: fact %.1f..%.1f verb %.1f..%.1f pane %.1f..%.1f",
				name, title.X, title.X+title.W, verb.X, verb.X+verb.W, pane.X, pane.X+pane.W)
			// The clean tree drops the verb for its reason, on the same line.
			resetAppState()
			dir = d4Repo(t, false)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tr2 := ui.NewTester(app.view, 1100, 720)
			if dark {
				tr2.SetDark(true)
			}
			pump(tr2, 8)
			wt = app.tab()
			wt.viewSel = viewStashes
			pump(tr2, 6)
			if _, ok := tr2.Find("Stash changes"); ok {
				t.Errorf("d4/%s (clean): the clean tree still offered the verb", name)
			}
			cleanNote, ok := tr2.Find("Working tree clean")
			if !ok {
				t.Fatalf("d4/%s (clean): the reason missing: %v", name, tr2.Texts())
			}
			if title2, ok := tr2.Find("No stashes yet"); ok {
				if d := (cleanNote.X + cleanNote.W/2) - (title2.X + title2.W/2); math.Abs(float64(d)) > 1 {
					t.Errorf("d4/%s (clean): the reason sits %.1f off the fact's centre", name, d)
				}
			}

			// D5: the plate covers the field that opened it — top-start
			// pairs exactly, and the field's open ring hides under the
			// plate's own face one row in (its sunken ink must be gone).
			app.ccToggle()
			pump(tr, 8)
			pan, ok := tr.Find("Command center")
			if !ok {
				t.Fatalf("d5/%s: the Command Center plate missing: %v", name, tr.Texts())
			}
			fld, ok := tr.Find("Search files")
			if !ok {
				t.Fatalf("d5/%s: the anchor field missing: %v", name, tr.Texts())
			}
			if d := pan.Y - fld.Y; d != 0.0 {
				t.Errorf("d5/%s: plate top %.1f vs field top %.1f — the pairing leaks %.1f (the open ring peeks above the plate)", name, pan.Y, fld.Y, d)
			}
			img := tr.Image()
			got := img.RGBAAt(int(fld.X)+int(fld.W)/2, int(fld.Y)+1)
			if !pxIs(got, tokens(dark).Surface) {
				t.Errorf("d5/%s: the row under the pairing reads %v, want the plate's surface — the field's ink (sunken/ring) still peaks through", name, got)
			}
			t.Logf("d5/%s: plate top=%.1f field top=%.1f row y=%d ink=%v", name, pan.Y, fld.Y, int(fld.Y)+1, got)
			app.ccReset()
			pump(tr, 2)
			resetAppState()
		})
	}
}

// dSetup opens the app on a scratch repository at a given view — the
// probe rigs are per-file so this one stays self-contained (tracked
// fixtures only: gitRun, filesDumpRepo, dumpGitRepo, pump).
func dSetup(t *testing.T, w, h int, dark bool, dir string) (*ui.Tester, *workspaceTab) {
	t.Helper()
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, w, h)
	if dark {
		tr.SetDark(true)
	}
	pump(tr, 8)
	return tr, app.tab()
}

// dWaitTreeRow pumps until the files tree lists and the named row shows.
func dWaitTreeRow(t *testing.T, tr *ui.Tester, tab *workspaceTab, dir, name string) ui.Rect {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	listed := false
	for time.Now().Before(deadline) {
		var failed bool
		_, listed, _, failed = tab.treeListing(dir)
		if failed {
			t.Fatalf("TreeDir %q failed", dir)
		}
		pump(tr, 2)
		if r, ok := tr.Find(name); ok {
			return r
		}
	}
	if !listed {
		t.Fatalf("TreeDir %q never listed", dir)
	}
	t.Fatalf("tree row %q never showed", name)
	return ui.Rect{}
}

func dPixel(img *image.RGBA, x, y int) [3]int {
	c := img.RGBAAt(x, y)
	return [3]int{int(c.R), int(c.G), int(c.B)}
}

func dDelta(a, b [3]int) int {
	d := max(a[2]-b[2], max(b[1]-a[1], max(a[1]-b[1], a[0]-b[0])))
	if b[2]-a[2] > d {
		d = b[2] - a[2]
	}
	return d
}

func dThemeName(dark bool) string {
	if dark {
		return "dark"
	}
	return "light"
}

// TestProbeFixD6TreeRowHover checks the hover and shelf tiers.
func TestProbeFixD6TreeRowHover(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(dThemeName(dark), func(t *testing.T) {
			tk := tokens(dark)
			tr, tab := dSetup(t, 1100, 720, dark, filesDumpRepo(t))
			tab.viewSel = viewFiles
			pump(tr, 6)
			row := dWaitTreeRow(t, tr, tab, "", "code.go")
			// The probe's seat: the row's own left gutter, clear of the
			// indent box and the icon (the row's PaddingX opens the box).
			midY := int(row.Y + row.H/2)
			px := int(row.X) + 3
			read := func() [3]int {
				return dPixel(tr.Image(), px, midY)
			}
			// Unhovered first — park the pointer far from the row.
			tr.Move(2, 2)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)
			quiet := read()
			tr.Move(row.X+row.W/2, row.Y+row.H/2)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)
			washed := read()
			if d := dDelta(quiet, washed); d < 1 {
				t.Fatalf("D6 %s: hover wash still absent: before=%v after=%v delta=%d",
					dThemeName(dark), quiet, washed, d)
			}
			if got := washed; !pxIs(colorAt(got), tk.Sunken2) {
				t.Errorf("D6 %s: hover ink %v is not the raise face %v, delta vs quiet %d",
					dThemeName(dark), got, tk.Sunken2, dDelta(quiet, washed))
			}
			// The picked file keeps the shelf and 2px mark.
			tr.Move(2, 2)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)
			if err := tr.Click("code.go"); err != nil {
				t.Fatalf("D6 %s: pick click: %v", dThemeName(dark), err)
			}
			tr.Advance(300 * time.Millisecond)
			pump(tr, 6)
			picked, ok := tr.Find("code.go")
			if !ok {
				t.Fatalf("D6 %s: picked row vanished", dThemeName(dark))
			}
			img := tr.Image()
			pickedInk := dPixel(img, int(picked.X)+3, int(picked.Y+picked.H/2))
			if !pxIs(colorAt(pickedInk), tk.Sunken) {
				t.Fatalf("D6 %s: picked row = %v, want the shelf %v",
					dThemeName(dark), pickedInk, tk.Sunken)
			}
			// The 2px ink mark rides the row's left edge, inset one 4px
			// step off the rounded corners.
			for _, x := range []int{1, 2} {
				mark := dPixel(img, int(picked.X)+x, int(picked.Y+picked.H/2))
				if !pxIs(colorAt(mark), tk.Ink) {
					t.Errorf("D6 %s: selected mark at x+%d = %v, want ink %v",
						dThemeName(dark), x, mark, tk.Ink)
				}
			}
			// The voices stay distinct: the pick's shelf is its own tier,
			// never the hover's raise face.
			if dDelta(pickedInk, washed) == 0 {
				t.Errorf("D6 %s: hover ink %v and picked ink %v read the same tier",
					dThemeName(dark), washed, pickedInk)
			}
		})
	}
}

func colorAt(p [3]int) color.RGBA {
	// pxIs compares channels verbatim (opaque tokens pass through the
	// premultiplied RGBA unchanged), so an opaque rgb projection keeps
	// the comparison honest.
	return color.RGBA{R: uint8(p[0]), G: uint8(p[1]), B: uint8(p[2]), A: 255}
}

// TestProbeFixD7ChipSeat pins fileTabChipRect's top-seat arithmetic
// against the real app's chip (zero production geometry touched): the
// chip rides one hairlineW under the card plate's top edge, and the
// helper fed the plate rect returns exactly the measured chip rect —
// the old centered formula demonstrably did not.
func TestProbeFixD7ChipSeat(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(dThemeName(dark), func(t *testing.T) {
			sz := sizes()
			tr, _ := dSetup(t, 1100, 720, dark, dumpGitRepo(t))
			app.openCodeTab(app.tab(), "main.go")
			app.openCodeTab(app.tab(), "feature.go")
			pump(tr, 10)
			card := mustFind(t, tr, "reader pane")
			chip, ok := tr.Find("feature.go")
			if !ok || chip.H != sz.TabRowH {
				t.Fatalf("D7 %s: chip not found or not a seat: %v", dThemeName(dark), chip)
			}
			// The production seat: one hairlineW under the plate's top,
			// 0 air above, 8 below (36px band − 28px chip under the 1px
			// edge... the band's below-air books the plate's content
			// ledger: cardTop + hairlineW + tabRowH − chip bottom = 8).
			if d := chip.Y - (card.Y + sz.HairlineW); d != 0 {
				t.Errorf("D7 %s: chipY−(cardY+hairlineW) = %.1f, want 0 (top seat)", dThemeName(dark), d)
			}
			if d := chip.Y - card.Y; d < -0.5 || d > 1.5 {
				t.Errorf("D7 %s: chipY−cardY = %.1f, want 1.0", dThemeName(dark), d)
			}
			// The seat spans the band's full height; below-air is dead.
			if air := card.Y + sz.HairlineW + sz.TabRowH - (chip.Y + chip.H); air != 0 {
				t.Errorf("D7 %s: below-air = %.1f, want 0 (the seat rides flush to the band edge)", dThemeName(dark), air)
			}
			// The helper against the REAL plate rect: exact on every axis.
			fr := fileTabChipRect(ui.Rect{X: card.X, Y: card.Y, W: card.W, H: card.H}, chip.X, chip.W, sz)
			if fr.Y != chip.Y || fr.X != chip.X || fr.W != chip.W || fr.H != chip.H {
				t.Errorf("D7 %s: fileTabChipRect=%v vs explorer chip=%v", dThemeName(dark), fr, chip)
			}
			// The case's own witness: the retired +4 centered seat does
			// NOT return the truth — the helper corrected, not the lie
			// re-blessed.
			oldY := card.Y + (sz.TabRowH-sz.TabChipH)/2
			if chip.Y == oldY {
				t.Errorf("D7 %s: the chip also satisfies the old centered seat — the witness is dead", dThemeName(dark))
			}
		})
	}
}

// d8Books renders the settings surface at the window's own size.
func d8Books(t *testing.T, dark bool, pane int) *ui.Tester {
	t.Helper()
	resetAppState()
	app.settingsPane = pane
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWindowBook())
	tr.SetDark(dark)
	pump(tr, 6)
	return tr
}

func TestProbeFixD8WindowBook(t *testing.T) {
	sz := sizes()
	names := ThemeNames()
	if len(names) < 6 {
		t.Fatalf("D8: the catalog must hold more rows than the cap shows 5, have %d", len(names))
	}
	bh := settingsWindowBook()
	for _, dark := range []bool{false, true} {
		t.Run(dThemeName(dark), func(t *testing.T) {
			// 1. Options: the fixed page + page-area flag.
			opts := app.settingsWindowOptions()
			if opts.Width != settingsWinW || opts.Height != bh {
				t.Errorf("D8 %s: window %d×%d, want %d×%d", dThemeName(dark),
					opts.Width, opts.Height, settingsWinW, bh)
			}
			if !opts.UseContentSize {
				t.Errorf("D8 %s: UseContentSize unset — the page would ride the outer height", dThemeName(dark))
			}

			// 2. Every pane starts at the window pad; the plate fills it.
			appearance := d8Books(t, dark, 0)
			plate, ok := appearance.Find("Settings")
			if !ok || plate.W != settingsWinW || int(plate.H) != bh {
				t.Errorf("D8 %s: plate %v, want %d×%d", dThemeName(dark), plate, settingsWinW, bh)
			}
			appCard := mustFind(t, appearance, "Interface card")
			if appCard.Y != sz.Pad {
				t.Errorf("D8 %s: the first card's top %.1f, want the window pad %.1f",
					dThemeName(dark), appCard.Y, sz.Pad)
			}
			if appCard.X <= settingsNavW {
				t.Errorf("D8 %s: the pane starts at x=%.1f, inside the %dpx nav", dThemeName(dark), appCard.X, settingsNavW)
			}
			if r := mustFind(t, appearance, "Settings section Appearance"); r.W > settingsNavW {
				t.Errorf("D8 %s: the nav row is %.1f wide, past its %d column", dThemeName(dark), r.W, settingsNavW)
			}

			// 3. The Terminal pane: the catalog fills the card, its tail
			// waits below the fold, and the wheel surfaces it.
			tr := d8Books(t, dark, 1)
			for _, label := range []string{"FONT", "CURSOR", "THEME"} {
				mustFind(t, tr, label)
			}
			visible, folded := 0, 0
			for _, name := range names {
				r, ok := tr.Find("Theme " + name)
				if !ok {
					t.Fatalf("D8 %s: catalog row %q missing", dThemeName(dark), name)
				}
				if r.H > sz.RowH {
					t.Errorf("D8 %s: row %q is %.1f high, past rowH %.1f",
						dThemeName(dark), name, r.H, sz.RowH)
				}
				if r.H > 0 {
					visible++
				}
				if r.H < sz.RowH {
					// The fold: the boundary row clips and the rest sit out.
					folded++
				}
			}
			if visible < 6 {
				t.Errorf("D8 %s: only %d catalog rows fit — the list should fill the card (at least 6)",
					dThemeName(dark), visible)
			}
			if folded == 0 {
				t.Errorf("D8 %s: the whole catalog fits at this window — the wheel path went unexercised", dThemeName(dark))
			}
			fifth := mustFind(t, tr, "Theme "+names[4])
			cx, cy := fifth.X+fifth.W/2, fifth.Y+fifth.H/2
			tr.Scroll(cx, cy, 0, 400)
			pump(tr, 4)
			tail, ok := tr.Find("Theme " + names[len(names)-1])
			if !ok || tail.H != sz.RowH {
				t.Errorf("D8 %s: after the wheel the catalog's tail %q is not fully surfaced: %v",
					dThemeName(dark), names[len(names)-1], tail)
			}

			// 4. Startup and About render inside the page too.
			for _, pane := range []int{2, 3} {
				p := d8Books(t, dark, pane)
				if got, ok := p.Find("Settings"); !ok || int(got.H) != bh {
					t.Errorf("D8 %s: pane %d plate %v, want height %d", dThemeName(dark), pane, got, bh)
				}
			}
		})
	}
}

func p4Wait(t *testing.T, tr *ui.Tester, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		pump(tr, 2)
	}
	t.Fatalf("p4: %s never landed: %v", what, tr.Texts())
}

func TestP4D3D5PNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		open := func(dir string, view viewKind) (*ui.Tester, *workspaceTab) {
			resetAppState()
			if err := app.openTab(dir); err != nil {
				t.Fatalf("%s: open %s: %v", suffix, dir, err)
			}
			tr := ui.NewTester(app.view, 1100, 720)
			tr.SetDark(dark)
			pump(tr, 8)
			wt := app.tab()
			wt.viewSel = view
			pump(tr, 4)
			return tr, wt
		}

		// D3: the three list faces over the dump fixture.
		tr, wt := open(dumpGitRepo(t), viewHistory)
		p4Wait(t, tr, "history", func() bool { return len(wt.commitsSnapshot()) > 0 })
		doctorPNG(t, tr, "50-history-"+suffix+".png")

		tr, _ = open(dumpGitRepo(t), viewStashes)
		doctorPNG(t, tr, "51-stashes-"+suffix+".png")

		tr, wt = open(dumpGitRepo(t), viewGraph)
		p4Wait(t, tr, "graph walk", func() bool { return len(wt.commitsSnapshot()) > 0 })
		doctorPNG(t, tr, "52-graph-"+suffix+".png")

		// D5: the welcome's recents section.
		resetAppState()
		app.mu.Lock()
		app.recentRepos = []string{"/tmp/p4-one", "/tmp/p4-two"}
		app.mu.Unlock()
		tr = ui.NewTester(app.view, 1100, 720)
		tr.SetDark(dark)
		pump(tr, 10)
		if !tr.HasText("RECENT REPOSITORIES") {
			t.Fatalf("%s: the welcome lost its section head: %v", suffix, tr.Texts())
		}
		doctorPNG(t, tr, "53-welcome-"+suffix+".png")

		// D5: the clean tree's main face (RECENT COMMITS).
		tr, wt = open(scratchGitRepo(t, map[string]string{"seed.txt": "seed\n"}), viewChanges)
		p4Wait(t, tr, "status", func() bool { return wt.statusLoadedNow() })
		p4Wait(t, tr, "history (clean face)", func() bool {
			loaded, _ := wt.historyStates()
			return loaded
		})
		pump(tr, 4)
		if !tr.HasText("RECENT COMMITS") {
			t.Fatalf("%s: the clean tree lost its recent face: %v", suffix, tr.Texts())
		}
		doctorPNG(t, tr, "54-changes-clean-"+suffix+".png")

		// D5: the unborn faces — History, Files — and the stash-empty face.
		tr, wt = open(unbornGitRepo(t), viewHistory)
		p4Wait(t, tr, "unborn walk", func() bool {
			loaded, _ := wt.historyStates()
			return loaded
		})
		pump(tr, 4)
		if !tr.HasText("No commits yet") || !tr.HasText("Open Changes") {
			t.Fatalf("%s: the unborn history lost its voice/action: %v", suffix, tr.Texts())
		}
		doctorPNG(t, tr, "55-history-unborn-"+suffix+".png")

		tr, _ = open(unbornGitRepo(t), viewFiles)
		p4Wait(t, tr, "unborn tree", func() bool {
			_, loaded, _, _ := app.tab().treeListing("")
			return loaded
		})
		pump(tr, 4)
		if !tr.HasText("No commits yet") {
			t.Fatalf("%s: the unborn files face lost its voice: %v", suffix, tr.Texts())
		}
		doctorPNG(t, tr, "56-files-unborn-"+suffix+".png")

		tr, _ = open(scratchGitRepo(t, map[string]string{"seed.txt": "seed\n"}), viewStashes)
		p4Wait(t, tr, "clean status", func() bool { return app.tab().statusLoadedNow() })
		pump(tr, 4)
		if !tr.HasText("No stashes yet") {
			t.Fatalf("%s: the empty stash face lost its honest line: %v", suffix, tr.Texts())
		}
		doctorPNG(t, tr, "57-stashes-empty-"+suffix+".png")
	}
}

// TestP4D5OpenChangesAction pins the empty face's verb: the unborn
// History main pane's Open Changes click switches the view (the rail's
// own write), so the empty state points at a real next step.
func TestP4D5OpenChangesAction(t *testing.T) {
	resetAppState()
	if err := app.openTab(unbornGitRepo(t)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewHistory
	p4Wait(t, tr, "unborn walk", func() bool {
		loaded, _ := wt.historyStates()
		return loaded
	})
	pump(tr, 4)
	if err := tr.Click("Open Changes"); err != nil {
		t.Fatalf("the empty face's action is not clickable: %v", err)
	}
	pump(tr, 4)
	if wt.viewSel != viewChanges {
		t.Errorf("Open Changes left the view at %v, want Changes", wt.viewSel)
	}
}

// TestP4D3ListVoices pins the type ladder's own marks: the Changes
// group head is the 11px small-caps voice (uppercased) and the sparse
// tree mark is mono, not the row's name size.
func TestP4D3ListVoices(t *testing.T) {
	resetAppState()
	if err := app.openTab(dumpGitRepo(t)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(false)
	pump(tr, 10)
	if _, ok := tr.Find("(ROOT)"); !ok {
		t.Fatalf("the group head lost its caps voice: %v", tr.Texts())
	}
	if _, ok := tr.Find("(root)"); ok {
		t.Errorf("the group head still speaks sentence case beside the caps ladder")
	}
	// The voice itself: the label paints faint, not the row's ink.
	if r, ok := tr.Find("(ROOT)"); ok {
		img := tr.Image()
		if _, _, left, _ := inkBox(img, r, voice3(tokens(false).Faint)); left < 0 {
			t.Errorf("the group head does not paint the faint voice")
		}
	}
}

func selectedRowBand(img *image.RGBA, card ui.Rect, scale int, tk theme) (ui.Rect, bool) {
	if scale < 1 {
		scale = 1
	}
	halfW := int((card.W-2*float32(8))*float32(scale)) / 2
	bx0 := int(card.X*float32(scale)) + 1
	bx1 := int((card.X+card.W)*float32(scale)) - 1
	by0 := int(card.Y*float32(scale)) + 1
	by1 := int((card.Y+card.H)*float32(scale)) - 1
	x0, y0, x1, y1 := -1, -1, -1, -1
	for y := by0; y <= by1; y++ {
		cnt, cL, cR := 0, -1, -1
		for x := bx0; x <= bx1; x++ {
			if pxIs(img.RGBAAt(x, y), tk.Sunken) {
				cnt++
				if cL < 0 {
					cL = x
				}
				cR = x
			}
		}
		if cnt < halfW || cL < 0 {
			continue
		}
		// The 2 DIP ink mark starts one hairline into the row: its
		// device span is [cL+scale, cL+3*scale). Every pixel there must
		// read ink — the filter's shelf band carries no such bar.
		ok := true
		for dx := scale; dx < 3*scale; dx++ {
			if !pxIs(img.RGBAAt(cL+dx, y), tk.Ink) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if y0 < 0 {
			y0 = y
		}
		y1 = y
		if x0 < 0 || cL < x0 {
			x0 = cL
		}
		if cR > x1 {
			x1 = cR
		}
	}
	if x0 < 0 {
		return ui.Rect{}, false
	}
	return ui.Rect{
		X: float32(x0) / float32(scale),
		Y: float32(y0) / float32(scale),
		W: float32(x1-x0+1) / float32(scale),
		H: float32(y1-y0+1) / float32(scale),
	}, true
}
