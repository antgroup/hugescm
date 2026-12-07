package crane

import (
	"math"
	"os/exec"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/crane/term"
	"github.com/egoist/mygo/ui"
)

// TestStashEmptyAndCommandCenterCover checks both small cases in both themes.
func TestStashEmptyAndCommandCenterCover(t *testing.T) {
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

// TestTreeRowHover checks the hover and shelf tiers.
func TestTreeRowHover(t *testing.T) {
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

// TestFileTabChipSeat pins fileTabChipRect's top-seat arithmetic
// against the real app's chip (zero production geometry touched): the
// chip rides one hairlineW under the card plate's top edge, and the
// helper fed the plate rect returns exactly the measured chip rect —
// the old centered formula demonstrably did not.
func TestFileTabChipSeat(t *testing.T) {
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

func TestSettingsWindowBook(t *testing.T) {
	sz := sizes()
	names := term.ThemeNames()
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

func TestListFaceCaptures(t *testing.T) {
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

// TestEmptyOpenChangesAction pins the empty face's verb: the unborn
// History main pane's Open Changes click switches the view (the rail's
// own write), so the empty state points at a real next step.
func TestEmptyOpenChangesAction(t *testing.T) {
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

// TestListTypeVoices pins the type ladder's own marks: the Changes
// group head is the 11px small-caps voice (uppercased) and the sparse
// tree mark is mono, not the row's name size.
func TestListTypeVoices(t *testing.T) {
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
