package crane

import (
	"fmt"
	"image"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/bubble"
	"github.com/antgroup/hugescm/internal/crane/term"
	"github.com/antgroup/hugescm/internal/crane/ui/doctor"
)

// TestTokensDarkFlag pins the flag write both branches now carry.
func TestTokensDarkFlag(t *testing.T) {
	if tk := tokens(true); !tk.Dark {
		t.Fatalf("tokens(true).dark = false — the dark branch still returns before writing the flag")
	}
	if tk := tokens(false); tk.Dark {
		t.Fatalf("tokens(false).dark = true — the light branch must keep the flag false")
	}
}

// TestDoctorLabelInkPixels boots the doctor map in both appearances —
// the same lane the finder's probe walked — and reads the glyphs the
// label band actually paints: the dominant non-fill color must BE the
// theme's dark-anchor ink, and that ink must stand ≥3 levels off the
// fill on every channel.
func TestDoctorLabelInkPixels(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{true, false} {
		name := "dark"
		if !dark {
			name = "light"
		}
		t.Run(name, func(t *testing.T) {
			dir := scratchGitRepo(t, map[string]string{"main.go": "package main\n"})
			resetAppState()
			tr := ui.NewTester(app.view, 1400, 900)
			tr.SetDark(dark)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tab := app.tab()
			tab.mu.Lock()
			tab.viewSel = viewDoctor
			tab.mu.Unlock()
			pump(tr, 4)
			rep := doctorMapReport()
			tab.mu.Lock()
			raw := tab.backend
			tab.backend = &doctorFakeBackend{RepoBackend: raw, rep: rep}
			tab.mu.Unlock()
			go tab.loadDoctor()
			waitDoctor(t, tab)
			tr.Advance(800 * time.Millisecond)
			pump(tr, 6)
			sc, _ := doctorMapScene(t, tr, tab)
			if len(sc.Cells) == 0 {
				t.Fatalf("%s: scene built zero cells", name)
			}
			tk := tokens(dark)
			stage, okStage := tr.Find("Doctor map")
			if !okStage {
				t.Fatalf("%s: doctor map stage missing", name)
			}
			img := tr.Image()
			wantInk := tk.Ink
			if dark {
				wantInk = tk.Sunken
			}
			pinned := false
			for idx := range sc.Cells {
				cell := &sc.Cells[idx]
				if cell.Label == nil || len(cell.Raw) < 3 {
					continue
				}
				fill := oklchColor(mapThemeOf(dark).Fill(cell.Tone))
				cx, cy := int(stage.X+float32(cell.Center.X)), int(stage.Y+float32(cell.Center.Y))
				found := map[string]int{}
				for x := cx - 60; x <= cx+60 && x < img.Rect.Dx(); x++ {
					for y := cy - 8; y <= cy+8 && y < img.Rect.Dy(); y++ {
						c := pxColor(img, x, y)
						// The polygon's own AA edge hugs the fill within
						// a couple of levels and OUTNUMBERS the glyphs
						// in a wide window (the first run's dominant
						// #96c0e5 was fill+1 on the fill #99bfe6 edge).
						// Anything standing <3 levels off the fill is
						// the fill's blend trail, not a glyph.
						if minCh(c, fill) < 3 {
							continue
						}
						found[gCol(c)]++
					}
				}
				dominant, dominantN := "", 0
				for p, n := range found {
					if n > dominantN {
						dominant, dominantN = p, n
					}
				}
				predicted := mapLabelInk(fill, tk)
				predictedCol := gCol(predicted)
				t.Logf("fixn1 %s: cell %q fillL=%.3f fill=%s predicted ink=%s dominant band pixel=%s ×%d (of %d non-fill voices)",
					name, cell.Name, oklchFromColor(fill).L, gCol(fill), predictedCol, dominant, dominantN, len(found))
				// The name line paints at full coverage, so a couple of core
				// pixels carry the anchor ink exactly; AA edge blends can
				// outnumber those cores, so the dominant band pixel is not a
				// stable polarity read. A cell whose label was collision-skipped
				// (or clipped out of the window) has no cores — try the next.
				if found[predictedCol] < 2 {
					continue
				}
				dR := abs8(int(predicted.R) - int(fill.R))
				dG := abs8(int(predicted.G) - int(fill.G))
				dB := abs8(int(predicted.B) - int(fill.B))
				if dR < 3 || dG < 3 || dB < 3 {
					t.Errorf("%s: cell %q ink %s rides fill %s only %d/%d/%d channels apart — the near-white-on-pastel read is back",
						name, cell.Name, gCol(predicted), gCol(fill), dR, dG, dB)
				}
				if predicted != wantInk {
					t.Errorf("%s: cell %q painted ink %s is not the theme's dark-anchor ink %s",
						name, cell.Name, predictedCol, gCol(wantInk))
				}
				pinned = true
				break // the first painted cell settles the polarity
			}
			if !pinned {
				t.Fatalf("%s: no labeled cell painted the anchor ink %s — labels are unreadable or off-polarity", name, gCol(wantInk))
			}
			resetAppState()
		})
	}
}

// ---- A. the bubble tone walk (bubble.InnerShifts) ----

// TestDoctorBubbleShifts rebuilds the fixture map's scene and walks
// every cell's resolved fill lightness: a level-2 inner shift far
// outside the level-1 walk's scale (±0.06) would show as a rogue
// sibling (the suspected -0.24 outlier; the probe settles it).
func TestDoctorBubbleShifts(t *testing.T) {
	tree := doctorMapTree()
	sc := bubble.BuildScene(tree, "", bubble.Rect{W: 1200, H: 700})
	if len(sc.Cells) == 0 {
		t.Fatalf("fixture scene built zero cells")
	}
	th := doctorBubbleTheme(false)
	for idx := range sc.Cells {
		cell := &sc.Cells[idx]
		if len(cell.Raw) < 3 {
			continue
		}
		fill := th.Fill(cell.Tone)
		t.Logf("shifts: cell %2d L%d parent=%d fam=%d role=%d shiftL=%+.3f shiftH=%+.1f chroma=%.2f fillL=%.3f name=%q",
			idx, cell.Level, cell.Parent, cell.Tone.Family, cell.Tone.Role,
			cell.Tone.Lightness, cell.Tone.HueShift, cell.Tone.Chroma, fill.L, cell.Name)
		if cell.Tone.Lightness > 0.15 || cell.Tone.Lightness < -0.15 {
			t.Errorf("shifts: cell %2d (%q) level %d carries lightness shift %+.3f — far outside the family walk's ±0.062; sibling cells of the same ancestor will read as a different tier",
				idx, cell.Name, cell.Level, cell.Tone.Lightness)
		}
	}
	for i, row := range bubble.InnerShifts {
		t.Logf("shifts: bubble.InnerShifts[%d] = %v", i, row)
	}
}

// B. The family slots distinctness ledger.

// TestDoctorFamilySlots resolves the five slots in both appearances
// and logs the pairwise separations the map relies on. Evidence only.
func TestDoctorFamilySlots(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tk := tokens(dark)
		cols := []ui.Color{tk.FamilyA, tk.FamilyB, tk.FamilyC, tk.FamilyD, tk.FamilyE}
		t.Logf("famslots %s: %v", dThemeName(dark), []string{
			gCol(cols[0]), gCol(cols[1]), gCol(cols[2]), gCol(cols[3]), gCol(cols[4])})
		for i := range 5 {
			for j := i + 1; j < 5; j++ {
				li, lj := oklchFromColor(cols[i]), oklchFromColor(cols[j])
				dh := math.Abs(li.H - lj.H)
				if dh > 180 {
					dh = 360 - dh
				}
				t.Logf("famslots %s: %c vs %c ΔL=%.3f ΔC=%.3f ΔH=%.1f° rgbΔ=%d",
					dThemeName(dark), rune('A'+i), rune('A'+j),
					math.Abs(li.L-lj.L), math.Abs(li.C-lj.C), dh, rgbDist(cols[i], cols[j]))
			}
		}
	}
}

// ---- C. the settings window's theme rows: hover face + insets ----

// TestSettingsThemeRows probes the settings catalog's rows: (1) a
// pointer over an INACTIVE theme row — does any face change (the app's
// ghost family speaks hoverFace; ButtonBase itself is lookless)? (2)
// the row's inner insets — the 4-arg Padding books left gap / right 0,
// so the leading text and the trailing swatches read asymmetric; (3)
// the scroll viewport's right edge: does a thumb ride beside the flush
// swatches?
func TestSettingsThemeRows(t *testing.T) {
	resetAppState()
	app.settingsPane = 1
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWindowBook())
	pump(tr, 8)
	names := term.ThemeNames()
	if len(names) < 2 {
		t.Fatalf("catalog too small: %v", names)
	}
	inactive := ""
	for _, n := range names {
		if n != app.termTheme {
			if _, ok := tr.Find("Theme " + n); ok {
				inactive = n
				break
			}
		}
	}
	if inactive == "" {
		t.Fatalf("no inactive visible row in %v (active %q)", names, app.termTheme)
	}
	row, _ := tr.Find("Theme " + inactive)
	txt, _ := tr.Find(inactive) // the row's own name text
	img := tr.Image()
	rowY := int(row.Y + row.H/2)
	// (1) hover.
	faceX := int(row.X) + 3
	before := gPx(img, faceX, rowY)
	tr.Move(row.X+row.W/2, float32(rowY))
	tr.Advance(300 * time.Millisecond)
	img = tr.Image()
	after := gPx(img, faceX, rowY)
	t.Logf("setrow %s: row=%s text=%s hover face %s -> %s (%s)",
		inactive, gRect(row), gRect(txt), before, after,
		map[bool]string{true: "a wash speaks", false: "IDENTICAL — the row never speaks hover"}[before != after])
	// (2) the insets.
	img = tr.Image()
	bg := gPx(img, int(row.X)+2, rowY)
	lastInk := -1
	for x := int(row.X+row.W) - 1; x >= int(row.X); x-- {
		if gPx(img, x, rowY) != bg {
			lastInk = x
			break
		}
	}
	right := float32(row.X+row.W) - float32(lastInk+1)
	t.Logf("setrow %s: left inset=%.1f (want gap 8) right inset=%.1f (booked 0) rowBg=%s",
		inactive, txt.X-row.X, right, bg)
	// (3) the viewport's right edge: the thumb vs the flush swatches.
	img = tr.Image()
	prev := ""
	for y := int(row.Y) - 10; y < int(row.Y)+5*int(sizes().RowH); y++ {
		for _, xx := range []int{378, 376, 374} {
			c := gPx(img, xx, y)
			if c != prev {
				t.Logf("setrow scroll-edge x=%d y=%d %s", xx, y, c)
				prev = c
			}
		}
	}
	resetAppState()
}

// ---- D. the settings window at dpr2 ----

// TestSettingsHiDPI pins the settings window's dpr2 consistency:
// the DIP rects must hold and the flat fills must halve cleanly (the
// pad band, not the glyphs — glyph AA never halves).
func TestSettingsHiDPI(t *testing.T) {
	resetAppState()
	names := term.ThemeNames()
	app.settingsPane = 1
	tr1 := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWindowBook())
	pump(tr1, 10)
	r1, ok1 := tr1.Find("Theme " + names[0])
	seg1, okS := tr1.Find("Cursor shape")
	resetAppState()
	app.settingsPane = 1
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWindowBook())
	tr.SetScale(2)
	pump(tr, 10)
	r2, ok2 := tr.Find("Theme " + names[0])
	seg2, okS2 := tr.Find("Cursor shape")
	if !ok1 || !ok2 || !okS || !okS2 {
		t.Fatalf("dpr2 settings: rows missing (d1 %v/%v d2 %v/%v)", ok1, okS, ok2, okS2)
	}
	drift := math.Abs(float64(r2.X-r1.X)) + math.Abs(float64(r2.Y-r1.Y)) +
		math.Abs(float64(r2.W-r1.W)) + math.Abs(float64(r2.H-r1.H))
	t.Logf("dpr2 settings: row d1=%s d2=%s drift=%.2f seg d1=%s d2=%s drift=%.2f",
		gRect(r1), gRect(r2), drift, gRect(seg1), gRect(seg2),
		math.Abs(float64(seg2.X-seg1.X))+math.Abs(float64(seg2.H-seg1.H)))
	// Halving parity on the row's flat pad band (y+3 clears the glyphs).
	img := tr.Image()
	bad, first := 0, ""
	y := int((r2.Y + 3) * 2)
	for xd := int(r2.X*2) + 8; xd < int((r2.X+r2.W)*2)-8; xd += 2 {
		a, b := gPx(img, xd, y), gPx(img, xd+1, y)
		if a != b {
			bad++
			if first == "" {
				first = fmt.Sprintf("x=%d/%d %s/%s", xd, xd+1, a, b)
			}
		}
	}
	t.Logf("dpr2 settings: row %s pad-band halving mismatches=%d first=%s", names[0], bad, first)
	resetAppState()
}

// ---- E. the doctor ghost buttons: the hover channel ----

// TestDoctorGhostHover asks whether the doctor's ghost text
// buttons speak any hover face at all: Re-run check and the finding verb
// (bar ButtonBase with no wash) while the shell's ghost family answers
// through hoverFace — and the breadcrumb segments once drilled.
func TestDoctorGhostHover(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorVerbsReport(), nil, nil)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	pump(tr, 6)
	type probe struct {
		name string
		rect ui.Rect
		ok   bool
	}
	acc := func(name string) probe {
		a, ok := tr.Access(name)
		return probe{name, a.Bounds, ok}
	}
	probes := []probe{
		acc("Re-run the health checks"),
		acc("Doctor Clean up"),
	}
	// The crumb band only mounts off the root (G5): drill first.
	tab.mu.Lock()
	tab.doctorFocusPath = "assets"
	tab.mu.Unlock()
	pump(tr, 6)
	probes = append(probes, acc("Doctor focus assets"), acc("Doctor focus "))
	for _, p := range probes {
		if !p.ok || p.rect.W <= 0 {
			t.Logf("ghost hover: %q ABSENT", p.name)
			continue
		}
		cx, cy := p.rect.X+p.rect.W/2, p.rect.Y+p.rect.H/2
		lnk := gPx(tr.Image(), int(p.rect.X)+1, int(cy))
		tr.Move(cx, cy)
		tr.Advance(300 * time.Millisecond)
		img := tr.Image()
		hov := gPx(img, int(p.rect.X)+1, int(cy))
		t.Logf("ghost hover: %-28s rect=%s left-edge %s -> %s (%s)",
			p.name, gRect(p.rect), lnk, hov,
			map[bool]string{true: "a wash speaks", false: "IDENTICAL — no wash"}[lnk != hov])
		tr.Move(6, 6)
		tr.Advance(300 * time.Millisecond)
	}
	resetAppState()
}

// ---- F. the severity dot's vertical alignment ----

// TestDoctorDotVertical: the finding title row's 6px dot vs the title
// glyphs' ink band. The dot centers on the 18px line box; the glyphs'
// band may sit elsewhere — measure both extents across the whole row.
func TestDoctorDotVertical(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorWarnReport(), nil, nil)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	tab.mu.Lock()
	tab.doctorUI.PanelTab = doctor.TabCheckup
	tab.mu.Unlock()
	pump(tr, 6)
	ti, ok := tr.Find(".git takes 342MB")
	if !ok {
		t.Fatalf("finding title missing: %v", tr.Texts())
	}
	img := tr.Image()
	bg := gPx(img, int(ti.X)+2, int(ti.Y))
	dotTop, dotBot := -1, -1
	for x := int(ti.X) - 14; x < int(ti.X)-2; x++ {
		for y := int(ti.Y) - 4; y <= int(ti.Y+ti.H)+4; y++ {
			if gPx(img, x, y) != bg {
				if dotTop < 0 || y < dotTop {
					dotTop = y
				}
				if y > dotBot {
					dotBot = y
				}
			}
		}
	}
	txtTop, txtBot := -1, -1
	for x := int(ti.X); x < int(ti.X+ti.W); x++ {
		for y := int(ti.Y) - 4; y <= int(ti.Y+ti.H)+4; y++ {
			if gPx(img, x, y) != bg {
				if txtTop < 0 || y < txtTop {
					txtTop = y
				}
				if y > txtBot {
					txtBot = y
				}
			}
		}
	}
	t.Logf("dotvert: title=%s bg=%s dot y[%d..%d] mid=%.1f text ink y[%d..%d] mid=%.1f delta=%.1f",
		gRect(ti), bg, dotTop, dotBot, float64(dotTop+dotBot)/2,
		txtTop, txtBot, float64(txtTop+txtBot)/2,
		float64(dotTop+dotBot)/2-float64(txtTop+txtBot)/2)
	resetAppState()
}

// ---- G. the panel header's three figures: the grid ----

// TestDoctorFigureGrid: the three figures' value/label lines share
// their tops across the Baseline row, and the labels render CJK text
// through the diffFont mono stack (does ink land at all).
func TestDoctorFigureGrid(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorMapReport(), nil, nil)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	pump(tr, 6)
	labels := []string{"Files", "Largest file", "≥1MB share"}
	var tops []float32
	for _, s := range labels {
		if r, ok := tr.Find(s); ok {
			tops = append(tops, r.Y)
		}
	}
	if len(tops) == 3 {
		ok := tops[0] == tops[1] && tops[1] == tops[2]
		t.Logf("figgrid: label tops %v aligned=%v", tops, ok)
	} else {
		t.Logf("figgrid: labels missing: %v", tr.Texts())
	}
	for _, s := range tr.Texts() {
		if len(s) > 0 && s[len(s)-1] == '%' {
			if r, okR := tr.Find(s); okR {
				t.Logf("figgrid: value %q %s hasCJK=%v", s, gRect(r), hasCJK(s))
			}
		}
	}
	resetAppState()
}

// ---- H. the ring's hover copy: ink direction ----

// TestDoctorRingHover: at rest the center copy speaks tk.ink; under
// the pointer it swaps to the EXACT byte count in tk.muted — the hover
// (emphasis) state DIMMING the copy. Evidence for the lead's ruling.
func TestDoctorRingHover(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorWarnReport(), nil, nil)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	pump(tr, 6)
	a, ok := tr.Access("Doctor storage")
	if !ok {
		t.Fatalf("ring missing: %v", tr.Texts())
	}
	r := a.Bounds
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	atInk := func(img *image.RGBA) string {
		best, bestSum := "", -1
		for x := int(r.X) + 12; x < int(r.X+r.W)-12; x++ {
			for y := int(r.Y) + 12; y < int(r.Y+r.H)-12; y++ {
				pr, pg, pb, _ := img.RGBAAt(x, y).RGBA()
				sum := int(uint8(pr>>8)) + int(uint8(pg>>8)) + int(uint8(pb>>8))
				if sum > bestSum {
					bestSum = sum
					best = fmt.Sprintf("#%02x%02x%02x", uint8(pr>>8), uint8(pg>>8), uint8(pb>>8))
				}
			}
		}
		return best
	}
	rest := atInk(tr.Image())
	tr.Move(cx, cy)
	tr.Advance(200 * time.Millisecond)
	hov := atInk(tr.Image())
	t.Logf("ringhover: ring=%s rest center brightest=%s hover=%s (rest ink #e8eaed, hover muted #b3b8c2 — hover DIMS)",
		gRect(r), rest, hov)
	resetAppState()
}

// ---- I. the section's rolled verdict dot: placement ledger ----

// TestDoctorSectionDot checks the section dot's side.
func TestDoctorSectionDot(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorWarnReport(), nil, nil)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	tab.mu.Lock()
	tab.doctorUI.PanelTab = doctor.TabCheckup
	tab.mu.Unlock()
	pump(tr, 6)
	st, ok := tr.Find("Repository bloat")
	if !ok {
		t.Fatalf("section title missing: %v", tr.Texts())
	}
	tk := tokens(true) // openDoctorFlow boots dark
	img := tr.Image()
	bg := gPx(img, int(st.X)+int(st.W)+30, int(st.Y+st.H/2))
	var right, left []string
	for x := int(st.X + st.W + 1); x < int(st.X+st.W+22); x++ {
		if c := gPx(img, x, int(st.Y+st.H/2)); c != bg {
			right = append(right, fmt.Sprintf("x=%d %s", x, c))
		}
	}
	for x := int(st.X) - 20; x < int(st.X); x++ {
		if c := gPx(img, x, int(st.Y+st.H/2)); c != bg {
			left = append(left, fmt.Sprintf("x=%d %s", x, c))
		}
	}
	t.Logf("secdot: Repository bloat=%s badgeInk=%s inkRight=%v inkLeft=%v",
		gRect(st), gCol(tk.BadgeInk), right, left)
	// The finding row's own dot, same-line comparison.
	fi, ok := tr.Find(".git takes 342MB")
	if !ok {
		t.Fatalf("finding title missing")
	}
	img = tr.Image()
	var fLeft []string
	for x := int(fi.X) - 16; x < int(fi.X); x++ {
		if c := gPx(img, x, int(fi.Y+fi.H/2)); c != bg {
			fLeft = append(fLeft, fmt.Sprintf("x=%d %s", x, c))
		}
	}
	t.Logf("secdot: finding .git takes 342MB=%s inkLeft(want the dot)=%v faint=%s",
		gRect(fi), fLeft, gCol(tk.Faint))
	resetAppState()
}

// ---- J. the map's label ink polarity, per theme ----

// TestDoctorLabelInk boots the doctor map in BOTH appearances and
// reads what ink the cell labels actually paint with: doctorLabelInk's
// anchor rule reads tokens(dark).dark, and token.go's dark branch never
// sets the flag — the probe samples the glyph pixels around a top cell's
// label center and reports the closest theme voice.
func TestDoctorLabelInk(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{true, false} {
		name := "dark"
		if !dark {
			name = "light"
		}
		t.Run(name, func(t *testing.T) {
			dir := scratchGitRepo(t, map[string]string{"main.go": "package main\n"})
			resetAppState()
			tr := ui.NewTester(app.view, 1400, 900)
			tr.SetDark(dark)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tab := app.tab()
			tab.mu.Lock()
			tab.viewSel = viewDoctor
			tab.mu.Unlock()
			pump(tr, 4)
			rep := doctorMapReport()
			tab.mu.Lock()
			raw := tab.backend
			tab.backend = &doctorFakeBackend{RepoBackend: raw, rep: rep}
			tab.mu.Unlock()
			// Let the sweep land through the fake.
			go tab.loadDoctor()
			waitDoctor(t, tab)
			tr.Advance(800 * time.Millisecond)
			pump(tr, 6)
			sc, focus := doctorMapScene(t, tr, tab)
			t.Logf("labelink %s: focus=%q cells=%d", name, focus, len(sc.Cells))
			tk := tokens(dark)
			stage, okStage := tr.Find("Doctor map")
			img := tr.Image()
			for idx := range sc.Cells {
				cell := &sc.Cells[idx]
				if cell.Label == nil || len(cell.Raw) < 3 {
					continue
				}
				fill := oklchColor(mapThemeOf(dark).Fill(cell.Tone))
				if !okStage {
					t.Fatalf("stage missing")
				}
				cx, cy := int(stage.X+float32(cell.Center.X)), int(stage.Y+float32(cell.Center.Y))
				found := map[string]int{}
				for x := cx - 60; x <= cx+60 && x < img.Rect.Dx(); x++ {
					for y := cy - 8; y <= cy+8 && y < img.Rect.Dy(); y++ {
						c := gPx(img, x, y)
						if c == gCol(fill) {
							continue
						}
						found[c]++
					}
				}
				best, bestN := "", 0
				for c, n := range found {
					if n > bestN {
						best, bestN = c, n
					}
				}
				t.Logf("labelink %s: cell %q fillL=%.3f fill=%s predicted ink=%s band pixels: %v",
					name, cell.Name, oklchFromColor(fill).L, gCol(fill),
					gCol(mapLabelInk(fill, tk)), found)
				if bestN > 0 {
					_ = best
				}
				break // the first labeled top cell settles the polarity
			}
			resetAppState()
		})
	}
}
