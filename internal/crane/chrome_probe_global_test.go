package crane

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/term"
	"github.com/antgroup/hugescm/internal/crane/ui/doctor"
)

// ---- welcome (the no-repo empty state) ----

func TestWelcomeLayout(t *testing.T) {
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
			wm, okW := tr.Find("Crane")
			sent, okS := tr.Find("Open repository…")
			t.Logf("welcome %s: pane=%v wordmark=%v sentence=%v", name, gRect(pane), gRect(wm), gRect(sent))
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

func TestSettingsLayout(t *testing.T) {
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
				names := term.ThemeNames()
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

func TestCommandCenterLayout(t *testing.T) {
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

func TestLayoutWidths(t *testing.T) {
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

func TestThemeFlipHover(t *testing.T) {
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

func TestDoctorLayout(t *testing.T) {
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
		tab.doctorUI.PanelTab = doctor.TabCheckup
		tab.mu.Unlock()
		pump(tr, 6)
		det, okD := tr.Find("packfiles 12 · loose objects 310")
		ti, okT := tr.Find(".git takes 342MB")
		if okD && okT {
			t.Logf("doctor: finding title=%s detail=%s indent=%.1f (pad %v+%v+%v)",
				gRect(ti), gRect(det), det.X-ti.X, smallOf(), 6, xsOf())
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

func TestHiDPILayout(t *testing.T) {
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetScale(2)
	for range 6 {
		tr.Frame()
		time.Sleep(20 * time.Millisecond)
	}
	wm, _ := gFind(t, tr, "Crane")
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

// TestCommandCenterCover pins the covering pairing's pixel truth: the
// panel's top edge vs the strip field's top edge (the 2px sliver case).
func TestCommandCenterCover(t *testing.T) {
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

// TestDoctorIndent pins the finding payload's indent: the Detail
// voice's Padding(0,0,0, small+dot+xs) claim vs the ink the row paints.
func TestDoctorIndent(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorVerbsReport(), nil, nil)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	tab.mu.Lock()
	tab.doctorUI.PanelTab = doctor.TabCheckup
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

// TestSettingsWindowFit pins the window's content fit (the 440 host vs
// the 329-px content), the theme rows' ledger and the toggle geometry.
func TestSettingsWindowFit(t *testing.T) {
	resetAppState()
	app.settingsPane = 1
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWindowBook())
	for range 6 {
		tr.Frame()
		time.Sleep(20 * time.Millisecond)
	}
	// The last theme row's bottom: does the plate's content leave the
	// claimed content-hugging height slack?
	names := term.ThemeNames()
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

// TestSettingsBottomInk measures the window's lowest painted ink and
// the floor's dead sheet under the settings window at its production 440.
func TestSettingsBottomInk(t *testing.T) {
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

// TestLayoutWidthsLabels re-runs the extreme widths with the right labels:
// a code tab open, the real branch name, and the badge on.
func TestLayoutWidthsLabels(t *testing.T) {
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

// TestHiDPIWelcome: rect(DIP) vs ink(device px) at scale 2 —
// every 2x2 device block of a flat fill reads one color, the color the
// DIP pixel reads at dpr1, and the wordmark's device ink stays inside
// its DIP rect doubled. Glyphs are rasterized at device resolution, so
// their edges need not halve; the sentence row must NOT halve whole,
// or the text would be a 1x upscale.
func TestHiDPIWelcome(t *testing.T) {
	resetAppState()
	d1 := ui.NewTester(app.view, 1100, 720)
	pump(d1, 6)
	wm1, ok1 := d1.Find("Crane")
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
	wm, okW := tr.Find("Crane")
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

// TestHiDPICommandCenter: the Command Center overlay at dpr2 — the plate's
// left border line lands on even/odd px cleanly and the row wash stays
// inside the plate (shot 12's regression).
func TestHiDPICommandCenter(t *testing.T) {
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

// TestWelcomeRecents checks recents geometry and hover ink.
func TestWelcomeRecents(t *testing.T) {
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

// TestWelcomeNarrow: the no-repo empty state in a 700px window —
// the pane's width, the cluster's centering and the strip field's fit.
func TestWelcomeNarrow(t *testing.T) {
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
				wm, okW := tr.Find("Crane")
				t.Logf("welcome%d: pane=%s wordmark=%v paneMid=%.1f", w, gRect(pane), gRect(wm), mid)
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

// TestDoctorSeverityDots: the severity voices on the finding rows —
// warn rows carry the badgeInk dot, info rows the faint dot, ok rows none.
func TestDoctorSeverityDots(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorVerbsReport(), nil, nil)
	tkD := tokens(true)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	tab.mu.Lock()
	tab.doctorUI.PanelTab = doctor.TabCheckup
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

// TestAttachOffset: is the CC's 2px offset a one-off or the
// systematic AttachTo spill? The branch picker attaches the other way
// (bottom-start -> top-start, panel above the item) — measure its plate
// against the item.
func TestAttachOffset(t *testing.T) {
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
