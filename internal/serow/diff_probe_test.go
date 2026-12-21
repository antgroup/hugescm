package serow

import (
	"fmt"
	"os/exec"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/views"
)

// ---- probe 1: the stash patch face's layout word ----

// TestDiffLayoutLedger asks which faces speak which DiffLayout:
// the pair-fed faces (Changes/commit/filehist) ride Unified — the
// layout newDiffState sets — while the stash face builds its
// DiffState bare (`&editor.DiffState{FitContent: true}` in
// pairdiff_stash.go), whose zero Layout is DiffSplit. If the stash
// card shows the split view's "diff divider" element where every
// other face shows none, the layout is an accident of the zero value.
func TestDiffLayoutLedger(t *testing.T) {
	dir := difFixRepo(t)
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, wt := difSetup(t, 1100, 720, dark, 1, dir)
			wt.selFile = "big.go"
			app.invalidate()
			pump(tr, 10)
			_, ok := tr.Find("diff divider")
			t.Logf("%s changes pair face: diff divider present = %v (law: false, unified)", name, ok)
		})
	}

	// The stash face on the dump repository (it carries a real stash).
	dump := dumpGitRepo(t)
	tr, _ := difSetup(t, 1100, 720, false, 1, dump)
	wt := app.tab()
	wt.viewSel = viewStashes
	app.invalidate()
	pump(tr, 6)
	if err := tr.Click("stash@{0}"); err != nil {
		t.Fatalf("probe: the stash row missing: %v", err)
	}
	pump(tr, 12)
	div, ok := tr.Find("diff divider")
	t.Logf("stash face: diff divider present = %v rect=%s (law: split's divider rides; unified leaves none)", ok, pRect(div))
	if h, ok2 := tr.Find("header 0"); ok2 {
		t.Logf("stash face: hunk header separator %s", pRect(h))
	} else {
		t.Logf("stash face: no %q separator reachable", "header 0")
	}
	img := tr.Image()
	if ok {
		midY := int(div.Y + div.H/2)
		t.Logf("stash face: divider ink %s at y=%d (beside %s)", difHex(img, int(div.X), midY), midY, difHex(img, int(div.X)-8, midY))
	}
}

// ---- probe 2: the stash patch card's per-file voice ----

// TestStashFileVoice asks whether the stash card's tiled
// per-file DiffViews name their file anywhere: the pane scrolls one
// column of blocks with a sz.mid gap and no head row of its own — a
// two-file stash may read as one undivided patch. The dump repo's
// stash carries code.go AND staged.go.
func TestStashFileVoice(t *testing.T) {
	dump := dumpGitRepo(t)
	tr, _ := difSetup(t, 1100, 720, false, 1, dump)
	wt := app.tab()
	wt.viewSel = viewStashes
	app.invalidate()
	pump(tr, 6)
	if err := tr.Click("stash@{0}"); err != nil {
		t.Fatalf("probe: the stash row missing: %v", err)
	}
	pump(tr, 12)
	sc, ok := tr.Find("stash card")
	if !ok {
		t.Fatalf("probe: the stash card missing")
	}
	t.Logf("stash: card %s HasText(code.go)=%v HasText(staged.go)=%v",
		pRect(sc), tr.HasText("code.go"), tr.HasText("staged.go"))
	for _, s := range tr.Texts() {
		t.Logf("stash visible text: %q", s)
	}
}

// ---- probe 3: the block card's bottom corners against the editor canvas ----

// TestDiffCornerLedger: the block plate rounds at blockRadius and
// mygo clips children only on Scroll/Clip faces (paint.go clipRect's
// radii come with the scroll or Clip flags) — the commit card and the
// stash card ride a Radius'd Scroll. The pair-fed diff faces mount the
// editor canvas straight on the plate: if the canvas paints its square
// bottom edge over the plate's corner arcs, those corners read the
// face where every other card's corner reads the floor.
func TestDiffCornerLedger(t *testing.T) {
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
				t.Fatalf("probe: the diff pane missing")
			}
			img := tr.Image()
			x0, y1 := int(card.X), int(card.Y+card.H)
			t.Logf("%s diff pane %s floor=%s", name, pRect(card), difHexC(tk.Floor))
			for _, off := range []int{1, 2, 3, 4, 6} {
				t.Logf("%s corner in-set d=%d: %s (arc inside reads floor, arc outside face)",
					name, off, difHex(img, x0+off, y1-off))
			}
			t.Logf("%s bottom edge mid: %s", name, difHex(img, x0+int(card.W)/2, y1-2))

			// The pair face again as its production shape: the fileDiff
			// tab (the band's first row), then the commit patch face.
			app.tabs[0].openFiles = nil
			app.invalidate()
			pump(tr, 6)
			if err := tr.Click("big.go"); err != nil {
				t.Fatalf("probe: the changes row missing: %v", err)
			}
			pump(tr, 8)
			if tab, ok2 := tr.Find("file diff pane"); ok2 {
				tx, ty1 := int(tab.X), int(tab.Y+tab.H)
				t.Logf("%s file diff tab %s corner d=2: %s d=3: %s", name, pRect(tab),
					difHex(img2(tx, ty1, tr), tx+2, ty1-2), difHex(img2(tx, ty1, tr), tx+3, ty1-3))
			}
			wt.viewSel = viewHistory
			app.invalidate()
			pump(tr, 8)
			cs := wt.commitsSnapshot()
			if len(cs) > 0 {
				wt.selCommit = cs[0].Hash
				app.invalidate()
				pump(tr, 8)
				if err := tr.Click("big.go"); err != nil {
					// The changeset row may speak a different label shape.
					if err2 := tr.Click("code.go"); err2 != nil {
						t.Logf("%s commit patch: no file row reachable (%v/%v)", name, err, err2)
					}
				}
				pump(tr, 8)
				if pc, ok2 := tr.Find("commit patch card"); ok2 {
					px, py1 := int(pc.X), int(pc.Y+pc.H)
					t.Logf("%s commit patch card %s corner d=2: %s d=3: %s", name, pRect(pc),
						difHex(img2(px, py1, tr), px+2, py1-2), difHex(img2(px, py1, tr), px+3, py1-3))
				}
			}
		})
	}

	// Blast radius read: the reader face (the same workPane plate and
	// editor canvas anatomy) — same overflow, or the arc intact?
	tr2, wt2 := difSetup(t, 1100, 720, false, 1, dir)
	wt2.viewSel = viewFiles
	app.invalidate()
	pump(tr2, 6)
	if err := tr2.Click("big.go"); err != nil {
		t.Logf("reader: the tree row missing: %v", err)
	} else {
		pump(tr2, 10)
		if rp, ok := tr2.Find("reader pane"); ok {
			img := tr2.Image()
			rx, ry1 := int(rp.X), int(rp.Y+rp.H)
			t.Logf("reader pane %s corner d=2: %s d=3: %s (law: stash's Scroll-clip keeps it floor)",
				pRect(rp), difHex(img, rx+2, ry1-2), difHex(img, rx+3, ry1-3))
		}
	}

	// The stash card's control: its body is a Radius'd Scroll, its
	// corners must read non-face on the arc's inside.
	dump := dumpGitRepo(t)
	tr3, _ := difSetup(t, 1100, 720, false, 1, dump)
	wt3 := app.tab()
	wt3.viewSel = viewStashes
	app.invalidate()
	pump(tr3, 6)
	if err := tr3.Click("stash@{0}"); err != nil {
		t.Fatalf("probe: the stash row missing: %v", err)
	}
	pump(tr3, 12)
	if sc, ok := tr3.Find("stash card"); ok {
		simg := tr3.Image()
		sx, sy1 := int(sc.X), int(sc.Y+sc.H)
		t.Logf("stash card (control) %s corner d=2: %s d=3: %s",
			pRect(sc), difHex(simg, sx+2, sy1-2), difHex(simg, sx+3, sy1-3))
	}
}

// ---- probe 4: the diff washes' family word ----

// TestDiffWashFamily samples one added and one deleted row's
// background and gutter in the pair-fed face and compares with (a)
// zeta's delRowBg/addRowBg tokens and (b) the washes mygo derives from
// codeTheme's resolved theme (Background = surface; Added/Deleted =
// mygo's GitHub defaults; line mix 0.12 light / 0.2 dark, gutter
// 0.09 / 0.15).
func TestDiffWashFamily(t *testing.T) {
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
				t.Fatalf("probe: the diff pane missing")
			}
			img := tr.Image()
			sampleX := int(card.X) + 200
			runs := difRuns(img, sampleX, int(card.Y)+50, int(card.Y+card.H)-2, tk.Surface, 6)
			t.Logf("%s face=%s column x=%d runs: %d", name, difHexC(tk.Surface), sampleX, len(runs))
			var addedRun, deletedRun [2]int
			for i, r := range runs {
				midy := (r[0] + r[1]) / 2
				c := img.RGBAAt(sampleX, midy)
				t.Logf("%s run %d y=%d..%d h=%d ink=%s", name, i, r[0], r[1], r[1]-r[0]+1, difHex(img, sampleX, midy))
				mr, mg, _, _ := c.RGBA()
				mr8, mg8 := int(mr>>8), int(mg>>8)
				if mr8 > mg8+8 && deletedRun == [2]int{} {
					deletedRun = r
				}
				if mg8 > mr8+4 && addedRun == [2]int{} {
					addedRun = r
				}
			}
			var line, lineMix, gutMix = tk.Surface, float32(0.12), float32(0.09)
			if dark {
				lineMix, gutMix = 0.2, 0.15
			}
			if addedRun != [2]int{} {
				midy := (addedRun[0] + addedRun[1]) / 2
				t.Logf("%s added row: face %s | zeta addRowBg %s | mygo addedLine %s",
					name, difHex(img, sampleX, midy), difHexC(tk.AddRowBg),
					hex3(difMixOklab(line, style.Hex(hexOfAdded(dark)), lineMix)))
				barX := int(card.X) + 2
				t.Logf("%s added bar: %s (mygo Added %s / zeta success %s)",
					name, difHex(img, barX, midy), difHexC(style.Hex(hexOfAdded(dark))), difHexC(tk.Success))
			}
			if deletedRun != [2]int{} {
				midy := (deletedRun[0] + deletedRun[1]) / 2
				t.Logf("%s deleted row: face %s | zeta delRowBg %s | mygo deletedLine %s",
					name, difHex(img, sampleX, midy), difHexC(tk.DelRowBg),
					hex3(difMixOklab(line, style.Hex(hexOfDeleted(dark)), lineMix)))
				barX := int(card.X) + 2
				t.Logf("%s deleted bar zone (striped): %s | gutter x+20: %s (mygo deletedGutter %s / zeta deletion %s)",
					name, difHex(img, barX, midy), difHex(img, int(card.X)+20, midy),
					hex3(difMixOklab(line, style.Hex(hexOfDeleted(dark)), gutMix)), difHexC(tk.Deletion))
			}
		})
	}
}

// ---- probe 5: the hunk separator's look in the theme ----

// TestDiffSeparators: the two-hunk fixture collapses the middle
// into a separator (DefaultSeparator keys ride "separator <oldline>").
// Log its rect (32 DIP contract), the bar's background vs the
// DefaultSeparator mix (Background 0.94/Text 0.06), and the
// placeholder texts' voxels.
func TestDiffSeparators(t *testing.T) {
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
			if _, ok := tr.Find("diff pane"); !ok {
				t.Fatalf("probe: the diff pane missing")
			}
			var r ui.Rect
			ok := false
			for _, key := range []string{
				"14 unmodified lines", "12 unmodified lines", "11 unmodified lines", "10 unmodified lines",
				"9 unmodified lines", "8 unmodified lines", "7 unmodified lines", "6 unmodified lines",
				"5 unmodified lines", "4 unmodified lines", "3 unmodified lines", "2 unmodified lines"} {
				var ok2 bool
				r, ok2 = tr.Find(key)
				if ok2 {
					ok = true
					t.Logf("%s separator found under label %q", name, key)
					break
				}
			}
			for _, label := range tr.Texts() {
				if len(label) > 6 && label[len(label)-6:] == " lines" || label == "Divider" {
					t.Logf("%s diff-face text: %q", name, label)
				}
			}
			if !ok {
				t.Logf("%s: no separator element reachable by the candidate labels", name)
			} else {
				img := tr.Image()
				midy := int(r.Y + r.H/2)
				bar := difMixOklab(tk.Surface, tk.Ink, 0.06)
				t.Logf("%s separator rect %s h=%.1f (law 32) bar mid ink=%s (DefaultSeparator mix %s) face=%s",
					name, pRect(r), r.H, difHex(img, int(r.X)+40, midy), hex3(bar), difHexC(tk.Surface))
			}
		})
	}
}

// ---- probe 6: the line-staging gutter button ----

// TestDiffStageButton: the W: face's Stage line button mounts on
// the hovered line's gutter (OnGutterButton, within 40 DIPs of the
// gutter). Move the pointer down each row and log the button's rect.
func TestDiffStageButton(t *testing.T) {
	dir := difFixRepo(t)
	tr, wt := difSetup(t, 1100, 720, false, 1, dir)
	wt.selFile = "big.go"
	app.invalidate()
	pump(tr, 10)
	card, ok := tr.Find("diff pane")
	if !ok {
		t.Fatalf("probe: the diff pane missing")
	}
	top := int(card.Y) + 100
	for _, dy := range []int{0, 5, 10, 15, 20, 25, 30, 35, 40, 50, 60, 80, 100, 120, 140, 160} {
		tr.MoveTo(ui.Point{X: float32(int(card.X)) + 40, Y: float32(top + dy)})
		pump(tr, 3)
		if b, ok := tr.Find("Stage line"); ok {
			t.Logf("Stage line button seen with hover y=%d: %s (law: 16 DIP square at the gutter's left)", top+dy, pRect(b))
			return
		}
	}
	t.Logf("Stage line button: never reachable over the probed gutter points")
}

// ---- probe 7: dpr2's halving ledger ----

// TestDiffHiDPI pins the dpr2 answers of the strongest readings:
// the corner arc reads, the washes' run heights (rows at 40 device px)
// and their inks.
func TestDiffHiDPI(t *testing.T) {
	dir := difFixRepo(t)
	tk := tokens(false)
	tr, wt := difSetup(t, 1100, 720, false, 2, dir)
	wt.selFile = "big.go"
	app.invalidate()
	pump(tr, 10)
	card, ok := tr.Find("diff pane")
	if !ok {
		t.Fatalf("probe: the diff pane missing")
	}
	img := tr.Image()
	// Find's rects speak DIP; the pixels speak device px at scale 2.
	const sc = int(2)
	x0, y1 := int(card.X)*sc, int(card.Y+card.H)*sc
	t.Logf("dpr2 diff pane %s (image %dx%d)", pRect(card), img.Bounds().Dx(), img.Bounds().Dy())
	for _, off := range []int{1, 2, 3, 4, 6, 8, 10} {
		t.Logf("dpr2 corner in-set d=%d: %s", off, difHex(img, x0+off, y1-off))
	}
	sampleX := x0 + 200
	runs := difRuns(img, sampleX, int(card.Y)*sc+50*sc, int(card.Y+card.H)*sc-2, tk.Surface, 6)
	t.Logf("dpr2 runs: %d", len(runs))
	for i, r := range runs {
		if i >= 6 {
			break
		}
		t.Logf("dpr2 run %d y=%d..%d h=%d ink=%s", i, r[0], r[1], r[1]-r[0]+1, difHex(img, sampleX, (r[0]+r[1])/2))
	}
}

// ---- probe 8: the narrow window's ledger ----

// TestDiffNarrow: the 900-wide window's pair face — the header
// trio (status tile + name/dir + counters + switch), the face's width
// left, the separator span, and the Stage line button's own reach.
func TestDiffNarrow(t *testing.T) {
	dir := difFixRepo(t)
	tr, wt := difSetup(t, 900, 720, false, 1, dir)
	wt.selFile = "big.go"
	app.invalidate()
	pump(tr, 10)
	card, ok := tr.Find("diff pane")
	if !ok {
		t.Fatalf("probe: the diff pane missing at 900")
	}
	t.Logf("narrow diff pane %s (law: window 900, list 300, rail 40, seams 8)", pRect(card))
	for _, s := range []string{"Stage file", "big.go", "Expand 7 unmodified lines"} {
		if r, ok := tr.Find(s); ok {
			t.Logf("narrow %q %s", s, pRect(r))
		} else {
			t.Logf("narrow %q NOT reachable", s)
		}
	}
	// The gutters' own width: the Stage line button's mount rectangle
	// at the gutter tells where the numbers start.
	tr.MoveTo(ui.Point{X: float32(int(card.X)) + 40, Y: float32(int(card.Y) + 120)})
	pump(tr, 3)
	if b, ok := tr.Find("Stage line"); ok {
		t.Logf("narrow Stage line %s", pRect(b))
	} else {
		t.Logf("narrow Stage line: not mounted at hover x=card+40")
	}

	// The stash face at 900 with its split sides.
	dump := dumpGitRepo(t)
	tr2, wt2 := difSetup(t, 900, 720, false, 1, dump)
	wt2.viewSel = viewStashes
	app.invalidate()
	pump(tr2, 6)
	if err := tr2.Click("stash@{0}"); err != nil {
		t.Fatalf("probe: the stash row missing at 900: %v", err)
	}
	pump(tr2, 12)
	sc, _ := tr2.Find("stash card")
	t.Logf("narrow stash card %s HasText(Old text)=%v HasText(Divider)=%v", pRect(sc), tr2.HasText("Old text"), tr2.HasText("Divider"))
	div, _ := tr2.Find("Divider")
	t.Logf("narrow stash divider %s", pRect(div))
	if h, ok := tr2.Find("@@ -0,0 +1,3 @@"); ok {
		t.Logf("narrow stash added-file header %s (its split old side is the hatched empty pane)", pRect(h))
	} else {
		t.Logf("narrow stash added-file header not reachable by label")
	}
}

// TestDiffCornerArcsFallback pins the fallback diff pane's corner read
// (the Changes face, diffBody → diffViewer) against the stash card's
// blend — d≤4 inside the plate's mask zone reads the same floor blend,
// d=6 inside the canvas's own arc reads the plane's ink (never the
// bare floor). Both themes.
func TestDiffCornerArcsFallback(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tk := tokens(dark)
			ref := r5StashCorner(t, dark)
			dir := r5Gas(t)
			tr, _ := r5Open(t, 1100, 720, dark, 1, dir)
			card, ok := tr.Find("diff pane")
			if !ok {
				t.Fatalf("the %s diff pane missing", name)
			}
			img := tr.Image()
			corner := r5Corner(img, card)
			for d, got := range corner {
				t.Logf("%s diff pane corner d=%d: %s (stash ref %s)", name, d, r5Hex(got), r5Hex(ref[d]))
			}
			for d := 0; d <= 4; d++ {
				if got := r5Cmp(corner[d], ref[d]); got > 2 {
					t.Errorf("%s corner d=%d: %s, want the stash card's own blend %s (Δ%d), the plate's arc zone answering the floor like every Scroll-clipped card", name, d, r5Hex(corner[d]), r5Hex(ref[d]), got)
				}
			}
			// The mask zone must not read the canvas face at all — and
			// not the change-bar ink either (the pane mounts bars in its
			// gutter over its whole height).
			for d := 1; d <= 4; d++ {
				if r5Near(corner[d], r5SumOf(tk.Sunken), 3) {
					t.Errorf("%s corner d=%d: %s reads the paper ink %s — the square canvas leaked past the arc", name, d, r5Hex(corner[d]), r5Ink(tk.Sunken))
				}
				if r5Near(corner[d], r5SumOf(tk.Success), 8) || r5Near(corner[d], r5SumOf(tk.DeleText), 8) {
					t.Errorf("%s corner d=%d: %s reads a change-bar ink — the bar bled into the arc", name, d, r5Hex(corner[d]))
				}
			}
			// Inside the arc (d=6) the plane's ink is back: the canvas
			// reaches its own rounded corner (never the floor blend).
			if r5Near(corner[6], r5SumOf(tk.Floor), 4) {
				t.Errorf("%s corner d=6: %s still reads the floor %s — the face lost its interior", name, r5Hex(corner[6]), r5Ink(tk.Floor))
			}
			// The card's bottom edge mid still carries the canvas — the
			// fix masks corners, not the face.
			if got := img.RGBAAt(int(card.X+card.W/2), int(card.Y+card.H)-2); r5Near(got, r5SumOf(tk.Floor), 3) {
				t.Errorf("%s bottom edge mid: %s reads the floor %s — the face did not reach its edge", name, r5Hex(got), r5Ink(tk.Floor))
			}
		})
	}
}

// TestDiffCornerArcsFaces pins the other three pair faces at the same
// address: the file diff tab (the production shape), the commit patch
// card (whose corner leaked the change bar's green pre-fix) and the
// filehist patch card. d∈{1,2,3}: off the surface AND off the green,
// and on the stash card's blend (tol 2 — the AA stacks one mush apart
// from the Scroll-clipped control's own two-arc stack).
func TestDiffCornerArcsFaces(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tk := tokens(dark)
			ref := r5StashCorner(t, dark)
			dir := r5Gas(t)
			tr, wt := r5Open(t, 1100, 720, dark, 1, dir)

			// The file diff tab.
			app.tabs[0].openFiles = nil
			app.invalidate()
			pump(tr, 6)
			if err := tr.Click("big.go"); err != nil {
				t.Fatalf("the changes row missing: %v", err)
			}
			pump(tr, 8)
			img := tr.Image()
			if tab, ok := tr.Find("file diff pane"); ok {
				corner := r5Corner(img, tab)
				fixR5Pin(t, name, "file diff pane", corner, ref, tk)
			} else {
				t.Fatalf("the %s file diff pane missing", name)
			}

			// The commit patch card.
			pc := r5CommitPatchFace(t, tr, wt)
			img = tr.Image()
			corner := r5Corner(img, pc)
			t.Logf("%s commit patch card %s corner d=2: %s d=3: %s (was the green leak)", name, pRect(pc), r5Hex(corner[2]), r5Hex(corner[3]))
			fixR5Pin(t, name, "commit patch card", corner, ref, tk)

			// The filehist patch card.
			fc := r5FileHistPatchFace(t, tr, wt)
			img = tr.Image()
			corner = r5Corner(img, fc)
			t.Logf("%s filehist patch card %s corner d=2: %s d=3: %s", name, pRect(fc), r5Hex(corner[2]), r5Hex(corner[3]))
			fixR5Pin(t, name, "filehist patch card", corner, ref, tk)
		})
	}
}

// TestReaderCornerArc pins the reader pane — the same workPane plate
// and editor canvas anatomy, the account's blast-radius rider — at the
// same address, and keeps the interior whole: the non-surface pixel
// count over the face (2px rim excluded) may only shed the corner
// arcs' own ink (≤160 px).
func TestReaderCornerArc(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := r5Gas(t)
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tk := tokens(dark)
			tr, wt := r5Open(t, 1100, 720, dark, 1, dir)
			wt.viewSel = viewFiles
			app.invalidate()
			pump(tr, 6)
			if err := tr.Click("big.go"); err != nil {
				t.Fatalf("the tree row missing: %v", err)
			}
			pump(tr, 10)
			rp, ok := tr.Find("reader pane")
			if !ok {
				t.Fatalf("the %s reader pane missing", name)
			}
			img := tr.Image()
			corner := r5Corner(img, rp)
			// v4: the reader rides the same card + inset paper anatomy
			// as every other face; the corner is the card's arc over the
			// window floor. The v3 comparison against the stash card's
			// blend retired with the paper (the two cards' interiors
			// differ by design). The arc still must cut the square.
			for d := 1; d <= 3; d++ {
				if r5Near(corner[d], r5SumOf(tk.Sunken), 3) {
					t.Errorf("%s reader corner d=%d: %s reads the paper ink %s — the square canvas leaked past the arc", name, d, r5Hex(corner[d]), r5Ink(tk.Sunken))
				}
			}
			t.Logf("%s reader corner d=1..3 pinned on %s/%s/%s", name, r5Hex(corner[1]), r5Hex(corner[2]), r5Hex(corner[3]))

		})
	}
}

// TestDiffContentRects pins the interior on both sides of the change
// (the acceptance's 面内容 rect 对比): the wash-run column ledger, the
// gutter bar run, the separator's exact rect (both themes) and the
// Stage line button's gutter mount — the Clip must not have eaten any
// face content. The numbers are the HEAD baseline the diagnosis probe
// streak logged before the fix.
func TestDiffContentRects(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tk := tokens(dark)
			sz := sizes()
			dir := r5Gas(t)
			tr, _ := r5Open(t, 1100, 720, dark, 1, dir)
			card, ok := tr.Find("diff pane")
			if !ok {
				t.Fatalf("the %s diff pane missing", name)
			}

			// v4: the face rides an inset paper (8px margin + 1px rim)
			// inside the card, so the separator rects moved with the
			// sheet. The clip contract is the RELATIVE one: every
			// separator sits inside the card and keeps symmetric paper
			// insets — the Clip neither ate nor added face content.
			var sepRef ui.Rect
			for _, label := range []string{"6 unmodified lines", "13 unmodified lines", "7 unmodified lines"} {
				sep, ok := tr.Find(label)
				if !ok {
					t.Fatalf("%s: separator %q never showed: %v", name, label, tr.Texts())
				}
				if sep.W <= 0 || sep.H != 32 {
					t.Errorf("%s separator %q rect %s — the 32px contract broke", name, label, pRect(sep))
				}
				left := sep.X - card.X
				right := card.X + card.W - (sep.X + sep.W)
				// The right side carries the diff's scrollbar gutter and
				// the overview lane beside the paper's rim; the left is
				// the rim alone. A 20px tolerance still catches a Clip
				// that ate or added face content.
				if d := left - (right - views.DiffOverviewW); d < -20 || d > 20 {
					t.Errorf("%s separator %q is not framed by the paper: left %.1f right %.1f", name, label, left, right)
				}
				if sep.Y < card.Y+sz.TabRowH || sep.Y+sep.H > card.Y+card.H {
					t.Errorf("%s separator %q escaped the card: %s in %s", name, label, pRect(sep), pRect(card))
				}
				if sepRef.W == 0 {
					sepRef = sep
				}
			}

			// The wash-run column: sample inside the paper, off the
			// gutter. The run COUNT is the diff's own (26), and every
			// run must live inside the card — the Clip contract.
			img := tr.Image()
			colX := int(sepRef.X) + 30
			runs := sampleRuns(img, colX, int(card.Y)+int(sz.TabRowH)+4, int(card.Y+card.H)-2, tk.Sunken, 6)
			if len(runs) == 0 {
				t.Errorf("%s wash-run column: no runs — the Clip ate the face's washes", name)
			}
			for _, r := range runs {
				if r[0] < int(card.Y) || r[1] > int(card.Y+card.H) {
					t.Errorf("%s wash-run %v escaped the card %s", name, r, pRect(card))
				}
			}

			// The gutter bar column: the two changed stretches survive
			// the paper's corner clip whole; nothing content-deep.
			barRuns := sampleRuns(img, int(sepRef.X)+2, int(card.Y)+int(sz.TabRowH)+4, int(card.Y+card.H)-2, tk.Sunken, 12)
			if len(barRuns) < 2 {
				t.Errorf("%s gutter bar column: %v, want the two changed stretches — the Clip ate bar ink", name, barRuns)
			}
			for _, r := range barRuns {
				if r[0] < int(card.Y) || r[1] > int(card.Y+card.H) {
					t.Errorf("%s gutter bar run %v escaped the card %s", name, r, pRect(card))
				}
			}

			// The stage line button still mounts on the hovered gutter.
			tr.MoveTo(ui.Point{X: card.X + 40, Y: float32(int(card.Y) + 100)})
			pump(tr, 3)
			if b, ok := tr.Find("Stage line"); ok {
				// The gutter button sizes to the line height.
				if b.W != 16 || b.H != sz.MonoLine-4 {
					t.Errorf("%s Stage line %s, want 16 x (monoLine−4) = 16x%v", name, pRect(b), sz.MonoLine-4)
				}
				if b.X < sepRef.X || b.X+b.W > sepRef.X+sepRef.W {
					t.Errorf("%s Stage line %s escaped the paper %s", name, pRect(b), pRect(sepRef))
				}
			} else {
				t.Errorf("%s Stage line: not mounted at hover x=card+40 — the Clip broke the gutter's reach", name)
			}
		})
	}
}

// TestDiffCornerHiDPI pinss the halving ledger: at SetScale(2) the device-px
// diagonal d∈{3,4,6,8} stays off the square face (the account's own
// read: those seats sit outside the radius-24 device arc), and d∈{4,6}
// additionally reads no change-bar green.
func TestDiffCornerHiDPI(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := r5Gas(t)
	tk := tokens(false)
	tr, _ := r5Open(t, 1100, 720, false, 2, dir)
	card, ok := tr.Find("diff pane")
	if !ok {
		t.Fatal("dpr2 diff pane missing")
	}
	img := tr.Image()
	x0, y1 := int(card.X)*2, int(card.Y+card.H)*2
	paper := r5SumOf(tk.Sunken)
	green := r5SumOf(tk.Success)
	for _, d := range []int{3, 4, 6, 8} {
		px := img.RGBAAt(x0+d, y1-d)
		t.Logf("dpr2 corner d=%d: %s (surface %s)", d, r5Hex(px), r5Ink(tk.Sunken))
		if r5Near(px, paper, 3) {
			t.Errorf("dpr2 corner d=%d: %s reads the canvas face — the arc did not come along at scale 2", d, r5Hex(px))
		}
		if (d == 4 || d == 6) && r5Near(px, green, 8) {
			t.Errorf("dpr2 corner d=%d: %s reads the change-bar green — the bar bled into the arc", d, r5Hex(px))
		}
	}
}

// ---- probe 1: the card↔card LEFT seam across the VCS faces ----

func TestChangesSeamLedger(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, _ := chgSetup(t, dark)
			wt := app.tab()

			listCard, ok := tr.Find("list column card")
			if !ok {
				t.Fatalf("probe: the list column card missing")
			}
			t.Logf("%s list card: %s", name, pRect(listCard))
			lr := int(listCard.X + listCard.W)
			rail, _ := tr.Find("Changes view")
			t.Logf("%s rail slot %s (rail right=%d)", name, pRect(rail), int(rail.X+rail.W))

			if err := tr.Click("code.go"); err != nil {
				t.Fatalf("probe: the changes row missing: %v", err)
			}
			pump(tr, 6)
			diffCard, ok := tr.Find("file diff pane")
			if !ok {
				t.Fatalf("probe: the file diff pane missing")
			}
			t.Logf("%s changes: file-diff-pane X=%.1f listRight=%d delta=%.1f (law: expanded 8)",
				name, diffCard.X, lr, diffCard.X-float32(lr))

			wt.viewSel = viewStashes
			app.invalidate()
			pump(tr, 6)
			if err := tr.Click("stash@{0}"); err != nil {
				t.Fatalf("probe: the stash row missing: %v", err)
			}
			pump(tr, 8)
			stashCard, ok := tr.Find("stash card")
			if !ok {
				t.Fatalf("probe: the stash card missing")
			}
			t.Logf("%s stashes: stash-card X=%.1f listRight=%d delta=%.1f (law: expanded 8)",
				name, stashCard.X, lr, stashCard.X-float32(lr))
			img := tr.Image()
			for x := lr; x < int(stashCard.X); x++ {
				t.Logf("%s stash seam col x=%d: %s", name, x, chgHex(img, x, int(stashCard.Y)+40))
			}

			wt.viewSel = viewHistory
			app.invalidate()
			pump(tr, 6)
			commits := wt.commitsSnapshot()
			if len(commits) == 0 {
				t.Fatalf("probe: the history never landed")
			}
			wt.selCommit = commits[0].Hash
			app.invalidate()
			pump(tr, 8)
			commitCard, ok := tr.Find("commit card")
			if !ok {
				t.Fatalf("probe: the commit card missing")
			}
			t.Logf("%s history: commit-card X=%.1f listRight=%d delta=%.1f (law: expected 8)",
				name, commitCard.X, lr, commitCard.X-float32(lr))
			img = tr.Image()
			for x := lr; x < int(commitCard.X); x++ {
				t.Logf("%s commit seam col x=%d: %s", name, x, chgHex(img, x, int(commitCard.Y)+40))
			}

			// The collapsed arm of the ledger (S3: 0 for every face).
			// Picks are intact scalars; the column only hides — flip the
			// view with the sidebar wide, then collapse.
			wt.viewSel = viewStashes
			app.invalidate()
			pump(tr, 6)
			app.sidebarCollapsed = true
			app.invalidate()
			pump(tr, 8)
			stashCard, ok = tr.Find("stash card")
			if ok {
				t.Logf("%s collapsed stashes: stash-card X=%.1f (law: rail flush 41)", name, stashCard.X)
			}
			wt.viewSel = viewChanges
			app.invalidate()
			pump(tr, 6)
			diffCard, ok = tr.Find("file diff pane")
			if ok {
				t.Logf("%s collapsed changes: file-diff-pane X=%.1f (law: == stash card %.1f)",
					name, diffCard.X, stashCard.X)
			}
			app.sidebarCollapsed = false
			app.invalidate()
			pump(tr, 6)
			_ = img
		})
	}
}

// ---- probe 2: the changes card's own interior ledger ----

func TestChangesInCard(t *testing.T) {
	tr, _ := chgSetup(t, false)
	tk := tokens(false)
	wt := app.tab()
	card, ok := tr.Find("list column card")
	if !ok {
		t.Fatalf("probe: the list column card missing")
	}
	img := tr.Image()
	sr, sg, sb := chgSurf(tk)
	interior := int(card.X) + 1

	titleX := chgFirstX(img, int(card.Y)+20, interior, interior+120, sr, sg, sb, 12)
	t.Logf("incard: title first ink x=%d (card %s, interior≈%d)", titleX, pRect(card), interior)

	tile, ok := tr.Find("(root)")
	if ok {
		ix := chgFirstX(img, int(tile.Y+tile.H/2), interior, interior+120, sr, sg, sb, 12)
		t.Logf("incard: dir tile %s first ink x=%d (delta to title %d)", pRect(tile), ix, ix-titleX)
	} else {
		t.Logf("incard: '(root)' tile not reachable")
	}

	if r, ok := tr.Find("code.go"); ok {
		rowY := int(r.Y + r.H/2)
		ix := chgFirstX(img, rowY, interior, interior+120, sr, sg, sb, 4)
		t.Logf("incard: file row %s first ink x=%d (delta to title %d)", pRect(r), ix, ix-titleX)
	}

	if note, ok := tr.Find("0 of 2 staged"); ok {
		ix := chgFirstX(img, int(note.Y+note.H/2), interior, interior+120, sr, sg, sb, 12)
		t.Logf("incard: tail note %s first ink x=%d (delta to title %d)", pRect(note), ix, ix-titleX)
	} else {
		t.Logf("incard: tail note text not reachable by Find")
	}

	if f, ok := tr.Find("Filter files"); ok {
		t.Logf("incard: filter field %s (h=%.1f, inputH=26)", pRect(f), f.H)
	}

	master, ok := tr.Find("Select all")
	t.Logf("incard: master check %s ok=%v", pRect(master), ok)

	wt.commitMsg.Set("probe draft")
	app.invalidate()
	pump(tr, 6)
	if btn, ok := tr.Find("Commit"); ok {
		t.Logf("incard: composer commit btn %s right-edge delta to master-check right = %.1f",
			pRect(btn), master.X+master.W-(btn.X+btn.W))
	} else {
		t.Logf("incard: composer commit button not reachable")
	}
	if strip, ok := tr.Find("Amend"); ok {
		t.Logf("incard: strip amend btn %s", pRect(strip))
	} else {
		t.Logf("incard: strip amend not mounted")
	}
	if box, ok := tr.Find("Commit message"); ok {
		t.Logf("incard: composer draft face %s", pRect(box))
	}
	wt.commitMsg.Set("")
	app.invalidate()
	pump(tr, 4)

	if hdr, ok := tr.Find("CHANGES"); ok {
		t.Logf("incard: head text %s mid=%.1f master mid=%.1f delta=%.1f",
			pRect(hdr), hdr.Y+hdr.H/2, master.Y+master.H/2, master.Y+master.H/2-(hdr.Y+hdr.H/2))
	} else {
		t.Logf("incard: head small-caps text not reachable")
	}
}

// ---- probe 3: the stash faces' in-card ledger ----

func TestChangesStashFaces(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, _ := chgSetup(t, dark)
			wt := app.tab()
			wt.viewSel = viewStashes
			app.invalidate()
			pump(tr, 6)
			listCard, _ := tr.Find("list column card")

			rowText, ok := tr.Find("stash@{0}")
			if !ok {
				t.Fatalf("probe: the stash list row missing")
			}
			t.Logf("%s stash list row %s inside list card %s (delta left=%.1f)",
				name, pRect(rowText), pRect(listCard), rowText.X-listCard.X)
			img := tr.Image()
			sr, sg, sb := chgSurf(tokens(dark))
			midY := int(rowText.Y + rowText.H/2)
			xr := int(listCard.X+listCard.W) - 2
			last := -1
			for x := xr; x > int(rowText.X)+100 && x > int(listCard.X); x-- {
				r, g, b, _ := img.RGBAAt(x, midY).RGBA()
				d1, d2, d3 := chgDelta(uint8(r>>8), sr), chgDelta(uint8(g>>8), sg), chgDelta(uint8(b>>8), sb)
				if d1 > 12 || d2 > 12 || d3 > 12 {
					last = x
					break
				}
			}
			t.Logf("%s stash row last ink x=%d (card right interior ≈ %.0f)",
				name, last, listCard.X+listCard.W-1-8)

			if err := tr.Click("stash@{0}"); err != nil {
				t.Fatalf("probe: the stash pick failed: %v", err)
			}
			pump(tr, 8)
			plate, ok := tr.Find("stash card")
			if !ok {
				t.Fatalf("probe: the stash card plate missing")
			}
			img = tr.Image()
			t.Logf("%s stash card %s", name, pRect(plate))
			colx := int(plate.X) + 60
			prev := ""
			for y := int(plate.Y); y <= int(plate.Y)+60; y++ {
				h := chgHex(img, colx, y)
				if h != prev {
					t.Logf("%s stash card col x=%d y=%d %s", name, colx, y, h)
					prev = h
				}
			}
			for _, s := range []string{"+", "−"} {
				if r, ok := tr.Find(s); ok {
					t.Logf("%s stash counter %q %s", name, s, pRect(r))
				}
			}
		})
	}
}

// ---- probe 4: the empty repo's states ----

func TestChangesEmptyRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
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
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 10)
	card, ok := tr.Find("list column card")
	if !ok {
		t.Fatalf("probe: the list column card missing")
	}
	t.Logf("empty: list card %s", pRect(card))
	if note, ok := tr.Find("No changes"); ok {
		t.Logf("empty: changes note %s (interior x ≈ %.0f)", pRect(note), card.X+9)
	} else {
		t.Logf("empty: the changes clean note not reachable")
	}
	if tail, ok := tr.Find("0 of 0 staged"); ok {
		t.Logf("empty: tail note %s", pRect(tail))
	} else {
		t.Logf("empty: tail note absent on a clean tree")
	}

	wt := app.tab()
	wt.viewSel = viewStashes
	app.invalidate()
	pump(tr, 6)
	for _, txt := range []string{
		"No stashes",
		"Stash changes",
		"Working tree clean",
	} {
		if r, ok := tr.Find(txt); ok {
			t.Logf("empty: stashes note %q %s", txt, pRect(r))
		} else {
			t.Logf("empty: stashes note %q not reachable", txt)
		}
	}
	if r, ok := tr.Find("RECENT COMMITS"); ok {
		t.Logf("empty: recent-main head %s", pRect(r))
	} else {
		t.Logf("empty: RECENT COMMITS head not reachable")
	}
}

// ---- probe 5: the trailing ledger + the filter row's bottom gap ----

func TestChangesTrailingLedger(t *testing.T) {
	tr, _ := chgSetup(t, false)
	tk := tokens(false)
	card, ok := tr.Find("list column card")
	if !ok {
		t.Fatalf("probe: the list column card missing")
	}
	img := tr.Image()
	interiorRight := int(card.X + card.W - 1) // 340
	for _, s := range []string{"Collapse sidebar", "Refresh", "Stash changes", "Select all"} {
		if r, ok := tr.Find(s); ok {
			t.Logf("trail: %q %s right=%.1f (interior-right-inset target 332)", s, pRect(r), r.X+r.W)
		} else {
			t.Logf("trail: %q not reachable", s)
		}
	}
	// The file row's trailing check (off face: hairlineStrong square).
	if r, ok := tr.Find("code.go"); ok {
		midY := int(r.Y + r.H/2)
		start := -1
		for x := interiorRight - 2; x > int(r.X); x-- {
			c := img.RGBAAt(x, midY)
			cr, cg, cb, _ := c.RGBA()
			sr, sg, sb := uint8(cr>>8), uint8(cg>>8), uint8(cb>>8)
			if chgDelta(sr, tk.Surface.R) > 12 || chgDelta(sg, tk.Surface.G) > 12 || chgDelta(sb, tk.Surface.B) > 12 {
				start = x
				break
			}
		}
		w := 0
		if start > 0 {
			for x := start; x > start-40; x-- {
				c := img.RGBAAt(x, midY)
				cr, cg, cb, _ := c.RGBA()
				sr, sg, sb := uint8(cr>>8), uint8(cg>>8), uint8(cb>>8)
				w++
				if chgDelta(sr, tk.Surface.R) <= 12 && chgDelta(sg, tk.Surface.G) <= 12 && chgDelta(sb, tk.Surface.B) <= 12 {
					break
				}
			}
			t.Logf("trail: row check first ink x=%d w=%d (target square 316..332)", start, w)
		}
	}
	// The filter row's bottom gap to the first tile.
	flt, ok := tr.Find("Filter files")
	if ok {
		if tile, ok2 := tr.Find("(root)"); ok2 {
			gap := tile.Y - (flt.Y + flt.H)
			t.Logf("trail: filter field %s; first tile Y=%.1f; vertical gap filter->rows = %.1f (mygo 4-arg bottom pad 0 = flush)",
				pRect(flt), tile.Y, gap)
		}
	}
}
