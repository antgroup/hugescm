package crane

import (
	"fmt"
	"image/color"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// ---- the floats' row hover ----

func TestFloatRowHover(t *testing.T) {
	resetAppState()
	// Control: the welcome page's recent row paints a hover chase.
	dir := flt2Repo(t, 0)
	app.mu.Lock()
	app.recentRepos = []string{dir}
	app.mu.Unlock()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 4)
	row, ok := tr.Find(dir)
	if !ok {
		t.Fatalf("welcome recent row missing")
	}
	img := tr.Image()
	cx, cy := int(row.X+row.W/2), int(row.Y+row.H/2)
	before := flt2Px(img, cx, cy)
	tr.Move(row.X+row.W/2, row.Y+row.H/2)
	pump(tr, 2)
	tr.Advance(150 * time.Millisecond)
	pump(tr, 2)
	img = tr.Image()
	after := flt2Px(img, cx, cy)
	t.Logf("control welcome row: before #%02x%02x%02x after #%02x%02x%02x changed=%v",
		before[0], before[1], before[2], after[0], after[1], after[2], before != after)
	resetAppState()

	// Case 1: the recents menu's rows (a plain recent + the chooser).
	resetAppState()
	other := filepath.Join(t.TempDir(), "second-repo")
	app.mu.Lock()
	app.recentRepos = []string{dir, other}
	app.mu.Unlock()
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	pump(tr, 6)
	if err := tr.Click("Switch repository"); err != nil {
		t.Fatalf("repo item missing")
	}
	pump(tr, 6)
	panel, _ := tr.Find("Recent repositories")
	t.Logf("recents panel %s", gRect(panel))
	rrowEl, okR := tr.Access("Recent " + other)
	rrow := rrowEl.Bounds
	chooser, okC := tr.Find("Choose directory…")
	for _, tc := range []struct {
		name  string
		rect  ui.Rect
		found bool
	}{{"recent row", rrow, okR}, {"chooser row", chooser, okC}} {
		if !tc.found {
			t.Logf("recents %s: ABSENT", tc.name)
			continue
		}
		cx, cy := int(tc.rect.X+tc.rect.W/2), int(tc.rect.Y+tc.rect.H/2)
		img := tr.Image()
		before := flt2Px(img, cx, cy)
		tr.Move(tc.rect.X+tc.rect.W/2, tc.rect.Y+tc.rect.H/2)
		pump(tr, 2)
		tr.Advance(150 * time.Millisecond)
		pump(tr, 2)
		img = tr.Image()
		after := flt2Px(img, cx, cy)
		t.Logf("recents %s: before #%02x%02x%02x after #%02x%02x%02x changed=%v",
			tc.name, before[0], before[1], before[2], after[0], after[1], after[2], before != after)
	}
	resetAppState()

	// Case 2: the branch picker's plain row (not current, not picked).
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 8)
	bp, _ := tr.Find("Branch picker")
	frow, okF := tr.Find("feature/lane")
	if okF {
		cx, cy := int(frow.X+frow.W/2), int(frow.Y+frow.H/2)
		img := tr.Image()
		before := flt2Px(img, cx, cy)
		tr.Move(frow.X+frow.W/2, frow.Y+frow.H/2)
		pump(tr, 2)
		tr.Advance(150 * time.Millisecond)
		pump(tr, 2)
		img = tr.Image()
		after := flt2Px(img, cx, cy)
		t.Logf("picker plain row: before #%02x%02x%02x after #%02x%02x%02x changed=%v",
			before[0], before[1], before[2], after[0], after[1], after[2], before != after)
	} else {
		t.Logf("picker feature/lane row ABSENT")
	}
	_ = bp
	resetAppState()

	// Case 3: the Command Center's plain row.
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	app.ccToggle()
	pump(tr, 2)
	rowDone := false
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !rowDone {
		pump(tr, 2)
		_, rowDone = tr.Find("code.go")
	}
	if !rowDone {
		t.Logf("CC walk never landed rows")
		return
	}
	crow, okE := tr.Find("code.go")
	if okE {
		cx, cy := int(crow.X+crow.W/2), int(crow.Y+crow.H/2)
		img := tr.Image()
		before := flt2Px(img, cx, cy)
		tr.Move(crow.X+crow.W/2, crow.Y+crow.H/2)
		pump(tr, 2)
		tr.Advance(150 * time.Millisecond)
		pump(tr, 2)
		img = tr.Image()
		after := flt2Px(img, cx, cy)
		t.Logf("CC plain row: before #%02x%02x%02x after #%02x%02x%02x changed=%v",
			before[0], before[1], before[2], after[0], after[1], after[2], before != after)
	}
	app.ccReset()
	resetAppState()
}

// ---- the Command Center's honest lines ----

func TestCommandCenterContentLine(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 4)
	app.ccToggle()
	pump(tr, 1)
	// The pre-walk honesty line rides the shell inset or the content
	// line?
	if idx, ok := tr.Find("indexing…"); ok {
		t.Logf("indexing… x=%.1f", idx.X)
	} else {
		t.Log("indexing… not visible (the walk was already done)")
	}
	// Wait for the walk, then the reference caps head (rides the row
	// content line: shell inset + gap; RECENTS is open code tabs' paths,
	// an untabbed dump repo has none — FILES is the head over rows).
	deadline := time.Now().Add(slowWait(6 * time.Second))
	ref, okRef := ui.Rect{}, false
	for time.Now().Before(deadline) && !okRef {
		pump(tr, 2)
		ref, okRef = tr.Find("FILES")
	}
	if !okRef {
		t.Fatalf("FILES head missing")
	}
	rowY := float32(0)
	for _, p := range []string{"code.go", "main.go", "untracked.txt"} {
		if r, ok := tr.Find(p); ok {
			t.Logf("row %s: x=%.1f y=%.1f h=%.1f", p, r.X, r.Y, r.H)
			rowY = r.Y
			break
		}
	}
	t.Logf("FILES head x=%.1f y=%.1f; first row y=%.1f (pitch vs rowH 22)",
		ref.X, ref.Y, rowY)
	// Type the no-match query: the input is auto-focused.
	tr.Type("zzz")
	pump(tr, 4)
	nm, okNm := ui.Rect{}, false
	deadline = time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !okNm {
		pump(tr, 2)
		nm, okNm = tr.Find("No matches")
	}
	if !okNm {
		t.Fatalf("No matches never showed")
	}
	t.Logf("No matches x=%.1f  FILES-head x=%.1f  delta=%.1f (rule-2: delta 0)",
		nm.X, ref.X, nm.X-ref.X)
	// The picker's twin for the contrast (it hangs the gap).
	resetAppState()
	dir2 := dumpGitRepo(t)
	if err := app.openTab(dir2); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 8)
	tr.Type("zzz")
	pump(tr, 4)
	head, okH := tr.Find("LOCAL BRANCHES")
	create, okC := tr.Find("Create branch")
	match, okM := tr.Find("No branches match")
	if okH {
		t.Logf("picker LOCAL BRANCHES x=%.1f", head.X)
	}
	if okC {
		t.Logf("picker Create-branch x=%.1f delta vs head=%.1f", create.X, create.X-head.X)
	}
	if okM {
		t.Logf("picker No-branches-match x=%.1f delta vs head=%.1f", match.X, match.X-head.X)
	}
	resetAppState()
}

// ---- the markdown reader's type ----

func TestFloatReaderType(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			// The pure truth first: what the app_THEME carries (the sheet
			// never overrides FontSize/Font) and what the reader's opts
			// inherit from it.
			th := appTheme(dark)
			mt := markdown.DefaultTheme(th)
			sz := sizes()
			t.Logf("ui.Theme FontSize=%v Font=%q | sheet bodySize=%v bodyLine=%v monoSize=%v monoLine=%v",
				th.FontSize, th.Font, sz.BodySize, sz.BodyLine, sz.MonoSize, sz.MonoLine)
			t.Logf("markdown opts: FontSize=%v LineHeight=%v CodeFont=%q CodeSize(em)=%v CodeLineHeight=%v",
				mt.FontSize, mt.LineHeight, mt.CodeFont, mt.CodeSize, mt.CodeLineHeight)
			t.Logf("markdown code block: bg=%v border=%v padding(em)=%v radius=%v | inline bg=%v",
				gCol(mt.CodeBlockBackground), gCol(mt.CodeBlockBorder), mt.CodeBlockPadding, mt.CodeBlockRadius,
				gCol(mt.CodeBackground))
			t.Logf("tokens: codeBg=%v surface=%v", gCol(tokens(dark).CodeBg), gCol(tokens(dark).Surface))

			resetAppState()
			dir := markdownReaderRepo(t)
			if err := app.openTab(dir); err != nil {
				t.Fatal(err)
			}
			tr := ui.NewTester(app.view, 1100, 720)
			tr.SetDark(dark)
			pump(tr, 6)
			if wt := app.tab(); wt == nil {
				t.Fatal("no tab")
			} else {
				wt.mu.Lock()
				wt.viewSel = viewFiles
				wt.treeOpenDirs = map[string]bool{"": true, "docs": true, "docs/rfcs": true}
				wt.selPath = "docs/rfcs/crane-files-spec.md"
				wt.mu.Unlock()
				pump(tr, 8)
			}
			pane, _ := tr.Find("reader pane")
			h1, okH := tr.Find("the files spec")
			para, okP := tr.Find("The reader renders CommonMark:")
			list, okL := tr.Find("headings and lists")
			block, okB := tr.Find("Code, go")
			if okH {
				t.Logf("%s h1: rect %s  dx-from-pane=%.1f dy-from-pane=%.1f",
					name, gRect(h1), h1.X-pane.X, h1.Y-pane.Y)
			}
			if okP {
				t.Logf("%s paragraph line: H=%.1f  dx=%.1f", name, para.H, para.X-pane.X)
			}
			if okL {
				t.Logf("%s list item: rect %s", name, gRect(list))
			}
			if okB {
				t.Logf("%s code block: rect %s", name, gRect(block))
				img := tr.Image()
				// A pixel in the block's gutter-ish area, right of the
				// label, past the head row: the block's background wash.
				bx := int(block.X + block.W - 8)
				by := int(block.Y + block.H/2)
				t.Logf("%s code block pixel %d,%d: %s  (token codeBg %v)",
					name, bx, by, flt2HexAt(img, bx, by), gCol(tokens(dark).CodeBg))
			}
			resetAppState()
		})
	}
}

// ---- the reader's code inks against the token pair ----

func TestFloatCodeInk(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		tk := tokens(dark)
		th := appTheme(dark)
		mt := markdown.DefaultTheme(th)
		over := func(top ui.Color, alpha float32, base ui.Color) ui.Color {
			r := float32(top.R)*alpha + float32(base.R)*(1-alpha)
			g := float32(top.G)*alpha + float32(base.G)*(1-alpha)
			b := float32(top.B)*alpha + float32(base.B)*(1-alpha)
			return ui.RGB(uint8(r+0.5), uint8(g+0.5), uint8(b+0.5))
		}
		surface := tk.Surface
		inlineA := float32(mt.CodeBackground.A) / 255
		blockA := float32(mt.CodeBlockBackground.A) / 255
		inline := over(th.Text, inlineA, surface)
		block := over(th.Text, blockA, surface)
		ink := func(c ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
		t.Logf("%s opt-derived alphas: inline %.3f block %.3f (CodeFont %q CodeSize %.3f)",
			name, inlineA, blockA, mt.CodeFont, mt.CodeSize)
		t.Logf("%s inline-code wash %s vs token codeBg %s (delta %+d/%+d/%+d)  block wash %s (delta %+d/%+d/%+d)  base surface %s",
			name, ink(inline), ink(tk.CodeBg),
			int(inline.R)-int(tk.CodeBg.R), int(inline.G)-int(tk.CodeBg.G), int(inline.B)-int(tk.CodeBg.B),
			ink(block),
			int(block.R)-int(tk.CodeBg.R), int(block.G)-int(tk.CodeBg.G), int(block.B)-int(tk.CodeBg.B),
			ink(surface))
	}
}

// TestCommandCenterEscLayer checks the Esc seat between overlay and alert.
func TestCommandCenterEscLayer(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, wt, _ := f2Setup(t, dark)
			st := fWantEditor(t, tr, wt, 4)
			st.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "dirty"})
			pump(tr, 6)
			app.requestCloseFileTab(wt, 4)
			pump(tr, 6)
			if !app.confirmDirty {
				t.Fatalf("%s: the dirty triad never opened", name)
			}
			tr.Key(ui.Ctrl, ui.KeyP)
			pump(tr, 6)
			if !app.ccOpen {
				t.Logf("%s: CC refuses to open over the triad — the modal wins the seat (record as disproof)", name)
				return
			}
			tr.Key(0, ui.KeyEscape)
			pump(tr, 6)
			t.Logf("%s: after Esc — ccOpen=%v confirmDirty=%v", name, app.ccOpen, app.confirmDirty)
			switch {
			case app.ccOpen && app.confirmDirty:
				t.Errorf("%s F4 CASE: Esc moved nothing (ccOpen AND confirmDirty both still true — some other layer ate the key)", name)
			case !app.ccOpen && !app.confirmDirty:
				t.Errorf("%s F4 CASE: Esc folded BOTH the overlay and the triad in one press (the layering is undivided)", name)
			default:
				t.Logf("%s: layered clean — CC=%v triad=%v (record as disproof)", name, app.ccOpen, app.confirmDirty)
			}
		})
	}
}

// TestClippedHoverWash echoes the strip's hover wash under the
// scroll: park the strip so the HEAD seat straddles the viewport's left
// edge (the seven-seat 900 rig pays the scroll room), hover the visible
// half, and sample both sides of the clip — the wash must stop at the
// clip (AA ±1): inside speaks the wash, outside reads the floor.
func TestClippedHoverWash(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			sz := sizes()
			tr, wt := fNarrowRestore(t, name, dark)
			pump(tr, 12)
			strip := fStripRect(t, tr)
			// Park a manual scroll so seat 0 straddles the viewport's LEFT
			// edge: it spans content 0..220, so X=110 shows its right half.
			wt.stripSc.X = 110
			wt.stripRevealed = wt.activeFile // park the one-shot
			pump(tr, 6)
			seat, ok := tr.Find(fBase(0))
			if !ok || seat.H != sz.TabRowH {
				t.Fatalf("%s: seat 0 not a visible seat under the park (%v)", name, seat)
			}
			// The label reads the CLIPPED rect (X==the viewport's content
			// line, W the visible half only): the seat straddles in
			// content, the pointer-side face the clip bounds.
			if seat.X != strip.X+1 || seat.W >= sz.TabMax || seat.W <= 0 {
				t.Fatalf("%s: expected the clipped face (X=viewport+hairline, W the visible half), got %v", name, seat)
			}
			// Unhovered reference first (pointer parked off the strip).
			tr.Move(5, 400)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)
			quiet := fPx(tr.Image(), 900, 720, strip.X+8, strip.Y+strip.H/2)
			// Hover the straddling half.
			tr.Move(strip.X+20, strip.Y+strip.H/2)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)
			img := tr.Image()
			midY := strip.Y + strip.H/2
			washIn := fPx(img, 900, 720, strip.X+8, midY)   // inside: the washed half
			floorOut := fPx(img, 900, 720, strip.X-4, midY) // outside: the floor/plate
			t.Logf("%s: seat %v quiet=%v washInside=%v floorOutside=%v",
				name, seat, quiet, washIn, floorOut)
			if d := dDelta(washIn, quiet); d == 0 {
				t.Errorf("%s F5 SEED: hover moved no ink at all inside the clip (%v) — the probe could not wash the straddling seat", name, washIn)
			}
			if d := dDelta(washIn, floorOut); d == 0 {
				t.Errorf("%s F5 CASE: the wash reads IDENTICAL across the clip edge (%v vs %v) — the wash bleeds past the viewport", name, washIn, floorOut)
			} else {
				t.Logf("%s: wash stops at the clip (inside vs outside delta %d) — record as disproof of the bleed",
					name, dDelta(washIn, floorOut))
			}
		})
	}
}

// TestCommandCenterPickReveal rides the CC-pick landing: with the strip
// manually parked hard right (the one-shot parked), the landing verb
// (ccPick → openCodeTab; the probe drives the shared verb) appends a new
// file and must still reveal THAT seat.
func TestCommandCenterPickReveal(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			sz := sizes()
			tr, wt, _ := f2Setup(t, dark)
			wt.stripSc.X = 1e6
			wt.stripRevealed = wt.activeFile
			pump(tr, 6)
			parked := wt.stripSc.X
			picked := "cc-picked-overflow-target-well-past-the-ceiling-chip.txt"
			app.openCodeTab(wt, picked)
			pump(tr, 8)
			strip := fStripRect(t, tr)
			seat, ok := tr.Find(picked)
			if !ok || seat.H != sz.TabRowH {
				t.Fatalf("%s F6: the picked seat never showed (found=%v)", name, ok)
			}
			t.Logf("%s: parked X was %.1f, seat %v strip %v stripX %.1f revealed %d",
				name, parked, seat, strip, wt.stripSc.X, wt.stripRevealed)
			if seat.X < strip.X-0.5 || seat.X+seat.W > strip.X+strip.W+0.5 {
				t.Errorf("%s F6 CONFIRMED: the picked seat %v rides outside the viewport %v — the landing reveal missed (parked X=%.1f, stripRevealed=%d)",
					name, seat, strip, parked, wt.stripRevealed)
			}
		})
	}
}

// TestCommandCenterTypingNoDoubleSend prevents double-sent keystrokes.
func TestCommandCenterTypingNoDoubleSend(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, wt, _ := f2Setup(t, dark)
			st := fWantEditor(t, tr, wt, 4)
			v0 := st.Buffer.Version()
			tr.Key(ui.Ctrl, ui.KeyP)
			pump(tr, 6)
			if !app.ccOpen {
				t.Fatalf("%s: the CC never opened", name)
			}
			tr.Type("overflow")
			pump(tr, 6)
			t.Logf("%s: ccQuery=%q bufferVer %d -> %d", name, app.ccQuery, v0, st.Buffer.Version())
			if app.ccQuery != "overflow" {
				t.Errorf("%s: the CC input missed the typing (query=%q) — the keyboard went somewhere else", name, app.ccQuery)
			}
			if st.Buffer.Version() != v0 {
				t.Errorf("%s K1 CASE: the overlay's typing reached the editor buffer too (ver %d -> %d) — the letters double-send", name, v0, st.Buffer.Version())
			}
			// Enter picks: the first match of "overflow" opens/activates its
			// code tab and the overlay stands down.
			tr.Key(0, ui.KeyEnter)
			pump(tr, 6)
			if app.ccOpen {
				t.Errorf("%s: the CC stood up after Enter — the pick never landed", name)
			}
			wt.mu.Lock()
			got := wt.activeFile
			wt.mu.Unlock()
			t.Logf("%s: after Enter activeFile=%d", name, got)
			if got < 0 {
				t.Errorf("%s: Enter picked nothing", name)
			}
		})
	}
}

func TestCommandCenterRow(t *testing.T) {
	dir := flt2Repo(t, 0)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	wt := app.tab()
	wt.mu.Lock()
	wt.viewSel = viewStashes
	wt.mu.Unlock()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 4)
	app.ccToggle()
	pump(tr, 2)
	rowDone := false
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !rowDone {
		pump(tr, 2)
		_, rowDone = tr.Find("feature.go")
	}
	if !rowDone {
		t.Fatalf("CC walk never landed rows")
	}
	// The reopen reset the pick to ccSel 0 — code.go IS the pick, and a
	// pick's standing sunken2 would rightly read identical under hover.
	// The wash seat is the PLAIN row beside it. (The view behind is the
	// stashes tab face: the files tree carries the same file texts and
	// a tree row behind the plate once stole both the label match and
	// the hover's pointer.)
	crow, ok := tr.Find("feature.go")
	if !ok {
		t.Fatalf("CC plain row missing")
	}
	px, py := int(crow.X)+3, int(crow.Y+crow.H/2)
	quiet, washed := r8HoverAt(t, tr, crow, px, py)
	r8WashSpeaks(t, "CC plain row", true, quiet, washed)
	t.Logf("R8 CC plain row: quiet=%v washed=%v", quiet, washed)
	// The pick keeps its standing shelf (the same hover ≤ pick
	// rule the picker pins): park the pointer, find the pick's one
	// sunken run BELOW the search frame (the field's inset face shares
	// the token), hover it — the pixel stays shelf byte-exact, one row
	// tall, and the 2px ink mark holds.
	tr.Move(2, 2)
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	panel, okP := tr.Find("Command center")
	if !okP {
		t.Fatalf("the CC plate missing: %v", tr.Texts())
	}
	tk := tokens(true)
	sz := sizes()
	sunken := func(p color.RGBA) bool { return pxIs(p, tk.Sunken) }
	cx := int(panel.X + panel.W/2)
	img := tr.Image()
	scanTop := int(panel.Y) + int(sz.Mid) + int(sz.FloatRowH) + 1
	runs := fx3Runs(img, cx, scanTop, int(panel.Y+panel.H), sunken)
	if len(runs) != 1 {
		t.Fatalf("sunken2 runs %v in the CC column — want exactly 1 (the pick)", runs)
	}
	if h := runs[0][1] - runs[0][0] + 1; h != int(szRowH()) {
		t.Errorf("the pick's run [%d,%d] is %dpx tall — want one %vDIP row", runs[0][0], runs[0][1], h, szRowH())
	}
	pickY := (runs[0][0] + runs[0][1]) / 2
	tr.Move(float32(cx), float32(pickY))
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	r8Exact(t, "CC picked row under hover", dPixel(tr.Image(), cx, pickY), tk.Sunken)
	app.ccReset()
	resetAppState()
}
