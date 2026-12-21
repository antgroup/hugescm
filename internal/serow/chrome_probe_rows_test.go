package serow

import (
	"image"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestListRowStates checks each state's defining pixels.
func TestListRowStates(t *testing.T) {
	// The board is the default type scale; a settings test earlier in the
	// run may have moved the sizes.
	savedUI, savedCode := uiPt, codePt
	uiPt, codePt = float32(config.DefaultUIPt), float32(config.DefaultCodePt)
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

func TestRailRect(t *testing.T) {
	for _, leg := range []struct {
		name string
		open func() (*ui.Tester, string)
	}{
		{"diagnostics", func() (*ui.Tester, string) {
			tr, _, _ := openDiagnosticsFlowSize(t, 1100, 720, diagnosticsMapReport(), nil, nil)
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

func TestStatusBarOverflow(t *testing.T) {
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

func TestAccentFamily(t *testing.T) {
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
			oldAdded := style.Hex(hexOfAdded(dark))
			oldDeleted := style.Hex(hexOfDeleted(dark))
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
			oldWashes := map[string]style.Color{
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
		oldAdded := style.Hex(hexOfAdded(false))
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

// TestReaderTypeSlots pins the sheet feed of the reader's own theme, both
// themes: the type slots on the sheet's derivations and the code inks
// on the token, byte-for-byte.
func TestReaderTypeSlots(t *testing.T) {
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

// TestReaderRenderInk pins the rendered face, both themes: the sheet's line
// boxes, the codeInk tokens on the pixels, and the two faces' content
// line on the same fixture's card.
func TestReaderRenderInk(t *testing.T) {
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
			tr := ui.NewTester(app.view, float32(1100), float32(720))
			tr.SetDark(dark)
			pump(tr, 6)
			wt := app.tab()
			if wt == nil {
				t.Fatal("no tab")
			}
			wt.mu.Lock()
			wt.viewSel = viewFiles
			app.invalidate()
			wt.treeOpenDirs = map[string]bool{"": true, "docs": true, "docs/rfcs": true}
			wt.selPath = "docs/rfcs/serow-files-spec.md"
			app.invalidate()
			wt.mu.Unlock()
			app.invalidate()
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
			app.invalidate()
			wt.mu.Unlock()
			app.invalidate()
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

// ---- S1: what ink differs between the tab band and the face body ----

func TestFinderSeam(t *testing.T) {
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

func TestFinderCorner(t *testing.T) {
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

func TestFinderCollapsed(t *testing.T) {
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	app.openCodeTab(app.tab(), "main.go")
	app.termOpen = true
	app.invalidate()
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
	app.invalidate()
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
	app.invalidate()
	app.termZoom = false
	app.invalidate()
	app.sidebarCollapsed = false
	app.invalidate()
	pump(tr, 6)
	barRect, ok := tr.Find("Terminal bar")
	card2, _ := tr.Find("reader pane")
	if ok {
		t.Logf("S3 expanded thin bar: bar=%s workcard=%s delta=%.1f", pRect(barRect), pRect(card2), barRect.X-card2.X)
	} else {
		t.Logf("S3 expanded thin bar: Terminal bar absent")
	}
	app.sidebarCollapsed = true
	app.invalidate()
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

func TestFinderZoom(t *testing.T) {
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	app.termOpen = true
	app.invalidate()
	app.termZoom = true
	app.invalidate()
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

// TestFinderMarkdown: the markdown reader face — does the band's
// surface flow into it without an ink break (the codeBg suspect is the
// editor's own theme, not the card).
func TestFinderMarkdown(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := filesDumpRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	app.openCodeTab(app.tab(), "docs/deep/book.md")
	pump(tr, 10)
	card := mustFind(t, tr, "reader pane")
	t.Logf("S1 md light: card=%s", pRect(card))
	colTransitions(t, tr, int(card.X)+220, int(card.Y)+30, int(card.Y)+60, "S1 md light band->face")
	_ = dir
}
