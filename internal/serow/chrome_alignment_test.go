package serow

import (
	"image/color"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
	app.invalidate()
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
	app.invalidate()
	pump(tr, 4)
	commits := wt.commitsSnapshot()
	if len(commits) == 0 {
		t.Fatalf("pins: the history never landed")
	}
	wt.selCommit = commits[0].Hash
	app.invalidate()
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
	app.branchPicker.open.Set(false) // the branch float's scene closed
	app.invalidate()
	app.mu.Lock()
	app.recentRepos = []string{dir}
	app.mu.Unlock()
	app.invalidate()
	app.recents.open.Set(true)
	app.invalidate()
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
	rowEl, ok := tr.AccessNamed("Recent " + dir)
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
	app.recents.query.Set("zz")
	app.invalidate()
	pump(tr, 4)
	if e, ok := tr.Find("No repositories match"); ok {
		if d := e.X - (inputRect.X + sz.Gap); d < -1 || d > 2 {
			t.Errorf("recents: the empty line %.1f off the column line %.1f+%v", e.X, inputRect.X, sz.Gap)
		}
	} else {
		t.Errorf("recents: the empty line missing for the filtered-out menu: %v", tr.Texts())
	}
	app.recents.query.Set("")

	// WELCOME (rule 4): the centered cluster's mid is the PARENT pane's
	// geometric mid, not the window's half (the file column stands
	// beside it).
	resetAppState()
	tr2 := ui.NewTester(app.view, float32(1100), float32(720))
	tr2.SetDark(true)
	pump(tr2, 8)
	wordmark, ok := tr2.Find("Serow")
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
	app.invalidate()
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
	if r, ok := tr.Find("1 of 3 staged"); ok {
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
	app.invalidate()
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
	app.invalidate()
	pump(tr, 4)
	rows := wt.commitsSnapshot()
	if len(rows) > 0 {
		wt.selCommit = rows[0].Hash
		app.invalidate()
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
		tr.Key(ui.Modifiers(0), ui.KeyEscape)
		pump(tr, 2)
	}

	t.Logf("== S7 welcome face ==")
	resetAppState()
	tr2 := ui.NewTester(app.view, float32(1100), float32(720))
	tr2.SetDark(true)
	pump(tr2, 8)
	img2 := tr2.Image()
	parentMid := (float32(int(sz.Rail+sz.List)) + float32(img2.Bounds().Dx())) / 2
	if r, ok := tr2.Find("Serow"); ok {
		t.Logf("welcome wordmark mid %.1f vs parent(main pane) mid %.1f", r.X+r.W/2, parentMid)
	}
	if r, ok := tr2.Find("Open repository…"); ok {
		t.Logf("welcome CTA mid %.1f vs parent mid %.1f", r.X+r.W/2, parentMid)
	}
}
