package crane

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestEditorTabOverflow(t *testing.T) {
	names := eOverflowNames()
	for _, dark := range []bool{false, true} {
		for _, w := range []int{1100, 900} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			t.Run(fmt.Sprintf("%s-w%d", theme, w), func(t *testing.T) {
				tr, tab := eSetup(t, w, 720, dark, eOverflowRepo(t))
				for _, n := range names {
					app.openCodeTab(tab, n)
				}
				pump(tr, 10)
				card := mustFind(t, tr, "reader pane")
				t.Logf("E1 %s w%d: card=%s (plate right inner x=%.0f)", theme, w, pRect(card), card.X+card.W-1)
				var chipMidY int
				for _, n := range names {
					chip, ok := tr.Find(n)
					hi, _ := tr.Find("Close " + n)
					if !ok {
						t.Logf("E1 %s w%d: chip %q NOT FOUND", theme, w, n)
						continue
					}
					t.Logf("E1 %s w%d: chip %-46s rect=%s close=%s right-overhang=%.1f",
						theme, w, n, pRect(chip), pRect(hi), chip.X+chip.W-(card.X+card.W-1))
					chipMidY = int(chip.Y + chip.H/2)
				}
				if chipMidY == 0 {
					return
				}
				img := tr.Image()
				plateRight := int(card.X+card.W) - 1
				lo := int(card.Y+card.H) - 30
				ink := 0
				for x := plateRight + 1; x < w; x++ {
					top := ePixel(img, x, chipMidY)
					bot := ePixel(img, x, lo)
					if eChanDelta(top, bot) > 25 {
						if ink == 0 {
							t.Logf("E1 %s w%d: first ink column past the plate: x=%d d=%d", theme, w, x, eChanDelta(top, bot))
						}
						ink++
					}
				}
				t.Logf("E1 %s w%d: ink columns beyond plate right edge: %d", theme, w, ink)
			})
		}
	}
}

func TestEditorChipSeat(t *testing.T) {
	for _, dark := range []bool{false, true} {
		theme := "light"
		if dark {
			theme = "dark"
		}
		t.Run(theme, func(t *testing.T) {
			tr, tab := eSetup(t, 1100, 720, dark, dumpGitRepo(t))
			app.openCodeTab(tab, "main.go")
			app.openCodeTab(tab, "feature.go")
			pump(tr, 10)
			card := mustFind(t, tr, "reader pane")
			chipUsed := false
			for _, n := range []string{"main.go", "feature.go"} {
				chip, ok := tr.Find(n)
				if !ok || chip.H != 28 {
					t.Logf("E2 %s: chip %q not found or not a chip: %v", theme, n, pRect(chip))
					continue
				}
				chipUsed = true
				t.Logf("E2 %s: card=%s chip %s: chipY-cardY=%.1f (top seat would read 1; centered would read 5) belowAir=%0.1f",
					theme, pRect(card), pRect(chip), chip.Y-card.Y, card.Y+37-(chip.Y+chip.H))
			}
			if !chipUsed {
				return
			}
			img := tr.Image()
			for _, dy := range []int{7, 14} {
				y := int(card.Y+1) + dy
				bg := ePixel(img, int(card.X+card.W)-30, y)
				runs := eRunSpan(img, y, int(card.X), int(card.X+card.W)-1, bg, 12, 2, "E2 band")
				for _, r := range runs {
					t.Logf("E2 %s: %s", theme, r)
				}
			}
		})
	}
}

func TestEditorCloseLabelEcho(t *testing.T) {
	names := eOverflowNames()
	tr, tab := eSetup(t, 1100, 720, false, eOverflowRepo(t))
	n := names[0]
	app.openCodeTab(tab, n)
	pump(tr, 10)
	ft := eWaitEd(t, tr, tab, n)
	card := mustFind(t, tr, "reader pane")
	chip := mustFind(t, tr, n)
	hit := mustFind(t, tr, "Close "+n)
	t.Logf("E3: card=%s chip=%s hit=%s (chip right %.0f, hit right %.0f, hit-chipRight=%.1f)",
		pRect(card), pRect(chip), pRect(hit), chip.X+chip.W, hit.X+hit.W, chip.X+chip.W-(hit.X+hit.W))
	img := tr.Image()
	bg := ePixel(img, int(card.X+card.W)-30, int(chip.Y+14))
	for _, r := range eRunSpan(img, int(chip.Y+14), int(chip.X), int(chip.X+chip.W)-1, bg, 12, 2, "E3 label band") {
		t.Logf("E3: %s", r)
	}
	for _, r := range eRunSpan(img, int(hit.Y+14), int(hit.X), int(hit.X+hit.W)-1, bg, 12, 0, "E3 x-hit") {
		t.Logf("E3: %s", r)
	}
	tr.Move(5, 700)
	pump(tr, 2)
	ft.ed.Buffer.Set(ft.ed.Buffer.String() + "\n// probe edit\n")
	pump(tr, 4)
	pump(tr, 4)
	t.Logf("E3: after edit dirty=%v", ft.dirty())
	img2 := tr.Image()
	bg2 := ePixel(img2, int(card.X+card.W)-30, int(chip.Y+14))
	for _, r := range eRunSpan(img2, int(hit.Y+14), int(hit.X)-2, int(hit.X+hit.W)+1, bg2, 12, 2, "E3 dot band") {
		t.Logf("E3: %s", r)
	}
}

func TestEditorTreeHover(t *testing.T) {
	tr, tab := eSetup(t, 1100, 720, false, filesDumpRepo(t))
	tab.viewSel = viewFiles
	pump(tr, 6)
	eWaitTreeListed(t, tr, tab, "")
	row, ok := tr.Find("code.go")
	if !ok {
		t.Fatalf("E4: tree row %q never showed: texts %v", "code.go", tr.Texts())
	}
	probeX, probeY := int(row.X)+3, int(row.Y+row.H/2)
	pump(tr, 2)
	img := tr.Image()
	before := ePixel(img, probeX, probeY)
	tr.Move(float32(probeX)+8, float32(probeY))
	pump(tr, 4)
	img = tr.Image()
	after := ePixel(img, probeX, probeY)
	verdict := "NO hover wash"
	if eChanDelta(before, after) > 4 {
		verdict = "hover wash paints"
	}
	t.Logf("E4: row=%s probe=(%d,%d) before=%v after=%v delta=%d -> %s",
		pRect(row), probeX, probeY, before, after, eChanDelta(before, after), verdict)
	tr.ClickAt(row.X+row.W/2, row.Y+row.H/2)
	pump(tr, 6)
	img = tr.Image()
	picked := ePixel(img, probeX, probeY)
	t.Logf("E4: picked wash=%v delta-vs-rest=%d (sunken2 claim)", picked, eChanDelta(picked, before))
}

func TestEditorTreeIndentGrid(t *testing.T) {
	tr, tab := eSetup(t, 1100, 720, false, filesDumpRepo(t))
	tab.viewSel = viewFiles
	pump(tr, 6)
	eWaitTreeListed(t, tr, tab, "")
	if src, ok := tr.Find("src"); ok {
		tr.ClickAt(src.X+src.W/2, src.Y+src.H/2)
		eWaitTreeListed(t, tr, tab, "src")
	} else {
		t.Fatalf("E5: the src row never showed")
	}
	pump(tr, 6)
	img := tr.Image()
	for _, name := range []string{"code.go", "src", "main.go", "highlight.go", "nihon.md"} {
		r, ok := tr.Find(name)
		if !ok {
			t.Logf("E5: row %q not found", name)
			continue
		}
		bg := ePixel(img, int(r.X)+2, int(r.Y+r.H/2))
		runs := eRunSpan(img, int(r.Y+r.H/2), int(r.X), int(r.X)+120, bg, 12, 3, "E5 level probe")
		first := "(no ink in 120px)"
		if len(runs) > 0 {
			first = runs[0]
		}
		t.Logf("E5: %-13s row=%s bg=%v %s", name, pRect(r), bg, first)
	}
}

func TestEditorGutterLedger(t *testing.T) {
	tr, tab := eSetup(t, 1100, 720, false, filesDumpRepo(t))
	code := "code.go"
	app.openCodeTab(tab, code)
	eWaitReaderDoc(t, tr, tab, code)
	pump(tr, 6)
	card := mustFind(t, tr, "reader pane")
	t.Logf("E8: card=%s", pRect(card))
	img := tr.Image()
	for y := int(card.Y) + 38; y < int(card.Y)+120; y++ {
		bg := ePixel(img, int(card.X)+2, y)
		runs := eRunSpan(img, y, int(card.X)+1, int(card.X)+400, bg, 12, 0, "E8")
		if len(runs) > 0 {
			for _, r := range runs {
				t.Logf("E8: %s", r)
			}
		}
	}
}

func TestEditorPaddingLedger(t *testing.T) {
	tr, tab := eSetup(t, 1100, 720, false, filesDumpRepo(t))
	md := "docs/deep/book.md"
	app.openCodeTab(tab, md)
	eWaitReaderDoc(t, tr, tab, md)
	pump(tr, 6)
	card := mustFind(t, tr, "reader pane")
	img := tr.Image()
	firstInkY := -1
	for y := int(card.Y) + 38; y < int(card.Y)+140; y++ {
		bg := ePixel(img, int(card.X)+2, y)
		runs := eRunSpan(img, y, int(card.X)+1, int(card.X)+260, bg, 12, 2, "E6 md")
		if len(runs) > 0 {
			firstInkY = y
			x := runsToX(runs[0])
			t.Logf("E6 markdown: first ink %s (leftInset=%.0f from plate inner %d; topInset=%.0f)",
				runs[0], float32(x)-(card.X+1), int(card.X)+1, float32(y)-card.Y)
			break
		}
	}
	if firstInkY < 0 {
		t.Logf("E6 markdown: no ink in the first 100px below the band (card=%s)", pRect(card))
	}
	code := "code.go"
	app.openCodeTab(tab, code)
	eWaitReaderDoc(t, tr, tab, code)
	pump(tr, 6)
	card = mustFind(t, tr, "reader pane")
	img = tr.Image()
	for y := int(card.Y) + 38; y < int(card.Y)+140; y++ {
		bg := ePixel(img, int(card.X)+2, y)
		runs := eRunSpan(img, y, int(card.X)+1, int(card.X)+260, bg, 12, 2, "E6 ed")
		if len(runs) > 0 {
			t.Logf("E6 editor: first ink %s (leftInset=%.0f from plate inner %d; topInset=%.0f)",
				runs[0], float32(runsToX(runs[0]))-(card.X+1), int(card.X)+1, float32(y)-card.Y)
			break
		}
	}
	empty := "empty.txt"
	app.openCodeTab(tab, empty)
	eWaitReaderDoc(t, tr, tab, empty)
	pump(tr, 6)
	card = mustFind(t, tr, "reader pane")
	img = tr.Image()
	for y := int(card.Y) + 38; y < int(card.Y)+140; y++ {
		bg := ePixel(img, int(card.X)+2, y)
		runs := eRunSpan(img, y, int(card.X)+1, int(card.X)+400, bg, 12, 2, "E6 note")
		if len(runs) > 0 {
			t.Logf("E6 empty note: first ink %s (leftInset=%.0f, bannerPad claim 16; topInset=%.0f)",
				runs[0], float32(runsToX(runs[0]))-(card.X+1), float32(y)-card.Y)
			break
		}
	}
}

func TestEditorHiDPIBand(t *testing.T) {
	tr, tab := eSetup(t, 1100, 720, false, dumpGitRepo(t))
	tr.SetScale(2)
	pump(tr, 8)
	ref, refOK := tr.Find("diff pane")
	app.openCodeTab(tab, "main.go")
	pump(tr, 10)
	card := mustFind(t, tr, "reader pane")
	img := tr.Image()
	sc := 2
	t.Logf("E7 dpr2: bandless ref=%v ok=%v card=%s", pRect(ref), refOK, pRect(card))
	for _, k := range []int{1, 2, 3, 4, 6, 8, 12, 16, 20} {
		d := k * sc
		banded := pH(img.RGBAAt(int(card.X*float32(sc))+d, int(card.Y*float32(sc))+sc))
		if refOK {
			ble := pH(img.RGBAAt(int(ref.X*float32(sc))+d, int(ref.Y*float32(sc))+sc))
			t.Logf("E7 dpr2: corner dx=%2ddev banded=%s bandless(ref)=%s parity=%v", k, banded, ble, banded == ble)
		} else {
			t.Logf("E7 dpr2: corner dx=%2ddev banded=%s", k, banded)
		}
	}
	tk := tokens(false)
	for _, dy := range []int{40, 44, 48} {
		hx := pH(img.RGBAAt(int(card.X*float32(sc))+2*sc, int(card.Y*float32(sc))+dy*sc))
		t.Logf("E7 dpr2: gutter col x+2dev y+%d: %s (surface=%s)", dy, hx, pCol(tk.Surface))
	}
}

// TestEditorChainMarkdown reproduces the report's first screenshot:
// LEGAL.md active (rendered preview) beside LICENSE inactive, at the
// real window's 2004×834. It logs the card/tab/paper rects and saves a
// 4× top-left crop of the active tab.
func TestEditorChainMarkdown(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(themeName(dark), func(t *testing.T) {
			tr, tab := editorChainOpen(t, dark, 2004, 834)
			app.openCodeTab(tab, "LEGAL.md")
			app.openCodeTab(tab, "LICENSE")
			app.toggleMarkdownPreview(tab, "LEGAL.md") // the rendered sibling takes the face
			editorChainWait(t, tr, "markdown preview", func() bool {
				return tr.HasText("Legal Disclaimer")
			})
			pump(tr, 4)
			name := "probe-editor-chain-md-" + themeName(dark)
			probeShot(t, tr, name)
			card := mustFind(t, tr, "reader pane")
			label := mustFind(t, tr, "LEGAL.md")
			closeX := mustFind(t, tr, "Close LEGAL.md Preview")
			paper := mustFind(t, tr, "content sheet")
			img := tr.Image()
			body := img.RGBAAt(int(paper.X+paper.W/2), int(paper.Y+paper.H/2))
			frame := img.RGBAAt(int(paper.X+2), int(paper.Y+2))
			t.Logf("%s card=%v label=%v close=%v paper=%v body=%v frame=%v surface=%v sunken=%v image=%v",
				themeName(dark), card, label, closeX, paper, body, frame, tokens(dark).Surface, tokens(dark).Sunken, img.Rect)
			// The active tab's top-left corner + the shelf band above it.
			corner := ui.Rect{X: card.X, Y: card.Y, W: 260, H: 60}
			editorChainCrop(t, tr, name+"-corner", corner, 4)
			// The close × at the chip's right edge.
			editorChainCrop(t, tr, name+"-close",
				ui.Rect{X: closeX.X - 40, Y: closeX.Y - 14, W: 90, H: 50}, 6)
			// The close's hover wash: a ghost control answers the pointer
			// with the 120ms hairline chase.
			tr.Move(closeX.X+closeX.W/2, closeX.Y+closeX.H/2)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 3)
			hi := tr.Image()
			wash := hi.RGBAAt(int(closeX.X)+2, int(closeX.Y)+2)
			t.Logf("%s close hover: tile=%v hairline=%v surface=%v",
				themeName(dark), wash, tokens(dark).Hairline, tokens(dark).Surface)
			editorChainCrop(t, tr, name+"-close-hover",
				ui.Rect{X: closeX.X - 40, Y: closeX.Y - 14, W: 90, H: 50}, 6)
		})
	}
}

// TestEditorChainSource reproduces the report's second screenshot:
// LICENSE active in the editable source face, with the paper/canvas
// gutter at the right edge and the scrollbar lane. It logs the paper and
// samples the gutter ink.
func TestEditorChainSource(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(themeName(dark), func(t *testing.T) {
			tr, tab := editorChainOpen(t, dark, 2004, 834)
			app.openCodeTab(tab, "LEGAL.md")
			app.openCodeTab(tab, "LICENSE")
			editorChainWait(t, tr, "LICENSE editor", func() bool {
				ft := &tab.openFiles[1]
				return ft.ed != nil && ft.ed.Buffer.Len() > 100
			})
			pump(tr, 4)
			paper := mustFind(t, tr, "content sheet")
			// Hover the editor's right side so mygo reveals the scrollbar
			// (the report's shot was taken with the pointer in the body).
			tr.Move(paper.X+paper.W-24, paper.Y+200)
			pump(tr, 3)
			name := "probe-editor-chain-src-" + themeName(dark)
			probeShot(t, tr, name)
			card := mustFind(t, tr, "reader pane")
			tk := tokens(dark)
			img := tr.Image()
			// The canvas' own right edge vs the paper's right edge: the
			// 8px band between them is the reported "shadow".
			xCanvas := int(paper.X + paper.W - 8)
			yMid := int(paper.Y + paper.H/2)
			canvas := img.RGBAAt(xCanvas-2, yMid)
			band := img.RGBAAt(xCanvas+2, yMid)
			paperPx := img.RGBAAt(int(paper.X+paper.W)-2, yMid)
			// The scrollbar lane's colors top to bottom (thumb vs track).
			var lane []string
			for dy := 20; dy < 160; dy += 20 {
				lane = append(lane, fmt.Sprintf("%d:%v", dy, img.RGBAAt(xCanvas-5, int(paper.Y)+dy)))
			}
			t.Logf("%s card=%v paper=%v canvas=%v(right-2) band=%v(right+2) paperEdge=%v surface=%v sunken=%v codeBg=%v lane=%v",
				themeName(dark), card, paper, canvas, band, paperPx, tk.Surface, tk.Sunken, tk.CodeBg, lane)
			right := ui.Rect{X: paper.X + paper.W - 80, Y: paper.Y, W: 80, H: 320}
			editorChainCrop(t, tr, name+"-right", right, 5)
		})
	}
}

// TestEditorFramePins checks the full-height tab face and close seat.
func TestEditorFramePins(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(themeName(dark), func(t *testing.T) {
			tk := tokens(dark)
			sz := sizes()
			tr, tab := editorChainOpen(t, dark, 2004, 834)
			app.openCodeTab(tab, "LEGAL.md")
			app.openCodeTab(tab, "LICENSE")
			app.activateFileTab(tab, 0) // the source seat, first seat active
			editorChainWait(t, tr, "source editor", func() bool {
				ft := &tab.openFiles[0]
				return ft.ed != nil && ft.ed.Buffer.Len() > 100
			})
			pump(tr, 4)

			card := mustFind(t, tr, "reader pane")
			closeX := mustFind(t, tr, "Close LEGAL.md")
			// The close hit centers in the full-height face: its top is
			// one card hairline + (39 − 22)/2 below the card's outer top.
			wantTop := card.Y + sz.HairlineW + (sz.TabRowH-sz.TabCloseHit)/2
			if d := closeX.Y - wantTop; d < -0.5 || d > 0.5 {
				t.Errorf("%s: close hit top %.1f, want %.1f (centered in the full-height face)",
					themeName(dark), closeX.Y, wantTop)
			}
			// The seat top is the card's content line; the face begins
			// there, not 8px lower.
			seatTop := closeX.Y - (sz.TabRowH-sz.TabCloseHit)/2
			if d := seatTop - (card.Y + sz.HairlineW); d < -0.5 || d > 0.5 {
				t.Errorf("%s: tab face top %.1f, want the card content line %.1f",
					themeName(dark), seatTop, card.Y+sz.HairlineW)
			}
			img := tr.Image()
			faceX := int(closeX.X) - 40
			if got := img.RGBAAt(faceX, int(card.Y)+2); !pxIs(got, tk.Surface) {
				t.Errorf("%s: the face's top row reads %v, want the plane %v (shelf band above it?)",
					themeName(dark), got, tk.Surface)
			}
			// The close's ghost hover wash: the tile leaves the plane's ink.
			tr.Move(closeX.X+closeX.W/2, closeX.Y+closeX.H/2)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 3)
			hi := tr.Image()
			if got := hi.RGBAAt(int(closeX.X)+3, int(closeX.Y)+11); pxIs(got, tk.Surface) {
				t.Errorf("%s: the close × shows no hover wash (tile reads the plane)", themeName(dark))
			}
			// The source face: the canvas paints the card plane now (the
			// active tab's surface continues), so the old 8px sunken
			// gutter beside the scrollbar is gone.
			app.activateFileTab(tab, 1) // LICENSE
			editorChainWait(t, tr, "LICENSE editor", func() bool {
				ft := &tab.openFiles[1]
				return ft.ed != nil && ft.ed.Buffer.Len() > 100
			})
			pump(tr, 4)
			paper := mustFind(t, tr, "content sheet")
			img = tr.Image()
			for _, at := range [][2]int{
				{int(paper.X+paper.W) - 6, int(paper.Y + paper.H/2)},
				{int(paper.X+paper.W) - 6, int(paper.Y) + 12},
			} {
				if got := img.RGBAAt(at[0], at[1]); !pxIs(got, tk.Surface) {
					t.Errorf("%s: canvas at %v reads %v, want the card plane %v (the tab/editor merge)",
						themeName(dark), at, got, tk.Surface)
				}
			}
		})
	}
}
