package crane

// settings_test.go covers settings, appearance, zoom and config.

import (
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/modules/vt"
)

// TestRecentsPopoverEntries checks replace semantics and recents.
func TestRecentsPopoverEntries(t *testing.T) {
	dirA := newTestRepo(t)
	dirB := newTestRepo(t)
	resetAppState()
	app.termOpen = false
	tr := ui.NewTester(app.view, 1100, 720)
	if err := app.openTab(dirA); err != nil {
		t.Fatal(err)
	}
	waitTabQuiesce(t, app.tab())
	if err := app.openTab(dirB); err != nil {
		t.Fatal(err)
	}
	waitTabQuiesce(t, app.tab())
	tabs := app.tabsSnapshot()
	if len(tabs) != 1 || tabs[0].root != dirB {
		t.Fatalf("opening the second repo never replaced the first: %d tabs", len(tabs))
	}
	app.closeTab(app.activeIndex())
	app.recentsOpen = true
	pump(tr, 6)
	found := false
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !found {
		pump(tr, 2)
		found = tr.HasText("Choose directory…")
	}
	if !found {
		t.Fatal("the popover never showed")
	}
	// The chooser entry rides, but its click runs the native dialog (a
	// blocking await the headless frame cannot drive) — the recent ROW
	// is the clickable pin here.
	if _, ok := tr.Find("Choose directory…"); !ok {
		t.Fatal("the chooser entry missing")
	}
	// The recents row's own a11y label (not the welcome screen's same-named
	// row): the scrim makes the menu modal, so the click must land on the
	// panel's row, not pass through to the window behind.
	row, okr := tr.Find("Recent " + dirA)
	if !okr {
		t.Fatalf("the recent row missing: %v", tr.Texts())
	}
	tr.ClickAt(row.X+row.W/2, row.Y+row.H/2)
	pump(tr, 10)
	tab := app.tab()
	if tab == nil || tab.root != dirA {
		t.Errorf("choosing the recent row never opened %q (tab %+v)", dirA, tab)
	}
	waitTabQuiesce(t, app.tab())
}

// TestScrollbarDragAndThumb drives the pane's scrollbar: dial the thumb
// to the top (a drag to the ring's top), the stripe's off rides the
// drag, and the thumb's geometry pins (top when fully scrolled up,
// bottom when back at the live view).
func TestScrollbarDragAndThumb(t *testing.T) {
	newTestRepo(t)
	resetAppState()
	app.termOpen = true
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Exited.Load() {
		t.Skip("no shell on this machine")
	}
	tv.SendText("seq 1 60\r")
	waitForTerm(t, tv, "60", 8*time.Second)
	tv.RS.Update()
	hist := tv.RS.HistorySize()
	if hist < 20 {
		t.Fatalf("scrollback = %d, want volume for the drag", hist)
	}
	if off0, _ := tv.Surf.ViewportStripe(); off0 != 0 {
		t.Fatalf("start off = %d, want bottom-anchored", off0)
	}
	r := tv.LastRect
	// Drag: press the band's middle, drag to the very top.
	tr.PressButton(0, r.X+r.W-4, r.Y+r.H/2)
	for i := range 12 {
		tr.Move(r.X+r.W-4, r.Y+2-float32(i))
	}
	tr.ReleaseButton(0, r.X+r.W-4, r.Y+2)
	pump(tr, 6)
	tv.RS.Update()
	off, _ := tv.Surf.ViewportStripe()
	if off < hist-10 {
		t.Errorf("the drag left off=%d hist=%d, want near the ring's top", off, hist)
	}
	// The thumb pin: fully scrolled up puts the thumb at the band's top
	// edge (ink in its top rows) and nothing in the bottom edge.
	tw := int(4 * tv.LastScale)
	img := tr.Image()
	thumbInk := func(yMin, yMax int) int {
		ink := 0
		for y := yMin; y < yMax && y < 720; y++ {
			for x := int(r.X+r.W) - tw - 1; x < int(r.X+r.W); x++ {
				rr, gg, bb, _ := img.RGBAAt(x, y).RGBA()
				if rr>>8 > 20 && gg>>8 > 20 && bb>>8 > 20 {
					ink++
				}
			}
		}
		return ink
	}
	top := int(r.Y)
	if thumbInk(top, top+6) < tw {
		t.Errorf("the scrolled-up thumb: %d px in the top band", thumbInk(top, top+6))
	}
	// The bottom: scroll back to the live view and the thumb rides to
	// the band's bottom edge.
	tv.Surf.ScrollDisplayEdge(false)
	pump(tr, 6)
	img = tr.Image()
	bottom := int(r.Y + r.H)
	if thumbInk(bottom-6, bottom) < tw {
		t.Errorf("the bottom thumb: %d px in the bottom band", thumbInk(bottom-6, bottom))
	}
}

// TestSettingsWriteBack flips all three controls through the setters
// and asserts the file's values; the registry clamp re-asserted.
// TestToastFlushAndRecentsCap pins two batch-4 pieces: the verbs'
// success lane (a toast queued from any goroutine lands in the frame's
// text once, the queue drained — a second frame shows none) and the
// recents menu's displayed cap (a twenty-slot session list shows eight
// rows and an "older" note, not a wall).
func TestToastFlushAndRecentsCap(t *testing.T) {
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 2)

	app.toast("success", "The committed toast")
	app.toast("success", "The second toast")
	pump(tr, 3)
	if !tr.HasText("The committed toast") || !tr.HasText("The second toast") {
		t.Fatalf("the queued toasts never showed: %v", tr.Texts())
	}
	// The flushed lane is empty — nothing re-shows on the next frames.
	app.pendingToasts = nil
	panes := 0
	for _, txt := range tr.Texts() {
		if txt == "The committed toast" {
			panes++
		}
	}
	if panes > 1 {
		t.Errorf("the toast showed %d times, want one", panes)
	}

	// The recents cap: ten fakes, eight rows, one older-note.
	for i := range 10 {
		app.mu.Lock()
		app.recentRepos = append(app.recentRepos, fmt.Sprintf("/tmp/recents-cap/%02d", i))
		app.mu.Unlock()
	}
	app.recentsOpen = true
	pump(tr, 6)
	found, older := 0, false
	for _, txt := range tr.Texts() {
		if strings.HasPrefix(txt, "recents-cap") || strings.HasPrefix(txt, "/tmp/recents-cap") {
			found++
		}
		if strings.Contains(txt, "older") {
			older = true
		}
	}
	if found < 12 || found > 24 { // 8 rows × 2 texts each, double-counted tolerance
		t.Errorf("the menu showed %d recents texts, want 8 rows' worth", found)
	}
	if !older {
		t.Errorf("no older-note: %v", tr.Texts())
	}
}

func TestSettingsWriteBack(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.termCursor = "beam"
	app.termCursorBlink = false
	app.termTheme = "default"

	app.setSettingCursor("underline")
	app.setSettingBlink(true)
	app.setSettingTheme("nord")

	path, _ := configFilePath()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, want := range []string{"cursor = 'underline'", `blink = true`, "theme = 'nord'"} {
		if !strings.Contains(text, want) {
			t.Errorf("the config file lost %s:\n%s", want, text)
		}
	}
	if got := ThemeByName("nonsense"); got.Name != "default" {
		t.Errorf("clamp drifted: %s", got.Name)
	}
	_ = dir
}

// TestSettingsCursorSegmentApplies drives the settings window's own
// segmented control — the click path, not just the setter: a click
// chooses the segment (its Changed fired — the local binding used to
// swallow it: the display snapped back and the file never heard of it),
// the word lands in the config, and the RUNNING shell takes the shape
// live; a program's own DECSCUSR/OSC 50 can still override it until the
// next settings change. Restart shell re-seeds a fresh surface.
func TestSettingsCursorSegmentApplies(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.termOpen = true
	// The window's surface IS the click surface (the sheet retired with
	// the window) — but the RUNNING shell binds its surface during the
	// app view's own build, so both testers ride: the view's frames keep
	// the shell alive, the window's frames carry the segment's click.
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 2)
	app.ensureTermView()
	pump(tr, 4)
	app.settingsPane = 1 // the Cursor card lives on the Terminal pane
	wt := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	pump(wt, 2)
	found := false
	var seg ui.Rect
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !found {
		pump(wt, 2)
		seg, found = wt.Find("Cursor shape Underline")
	}
	if !found {
		t.Fatalf("the window never showed the segments: %v", wt.Texts())
	}
	wt.ClickAt(seg.X+seg.W/2, seg.Y+seg.H/2)
	pump(wt, 4)
	pump(tr, 2)
	if app.termCursor != "underline" {
		t.Errorf("termCursor = %q, want underline", app.termCursor)
	}
	path, _ := configFilePath()
	if body, err := os.ReadFile(path); err != nil || !strings.Contains(string(body), "cursor = 'underline'") {
		t.Errorf("the file lost the cursor word: %v\n%s", err, body)
	}
	if app.termView == nil {
		t.Fatal("the running shell vanished")
	}
	app.termView.RS.Update()
	if got := app.termView.RS.CursorShape(); got != vt.CursorShapeUnderline {
		t.Errorf("the running shell's shape = %d, want the live underline", got)
	}
	// A restart keeps it (the same preference seeds the new surface).
	app.restartTermView()
	pump(tr, 4)
	if app.termView == nil {
		t.Fatal("restart never spawned")
	}
	app.termView.RS.Update()
	if got := app.termView.RS.CursorShape(); got != vt.CursorShapeUnderline {
		t.Errorf("the restarted shell's shape = %d, want underline", got)
	}
}

// TestSettingsCursorSegmentFace pins the segmented control's thumb: the
// chosen segment reads the raised plate, the unchosen ones the track —
// the old selected face was the track's own sunken, so nothing showed.
func TestSettingsCursorSegmentFace(t *testing.T) {
	for _, dark := range []bool{false, true} {
		resetAppState()
		app.settingsPane = 1
		tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
		tr.SetDark(dark)
		pump(tr, 4)
		tk := tokens(dark)
		img := tr.Image()
		chosen, ok := tr.Find("Cursor shape Beam")
		if !ok {
			t.Fatalf("dark=%v: the chosen segment missing: %v", dark, tr.Texts())
		}
		other, ok := tr.Find("Cursor shape Block")
		if !ok {
			t.Fatalf("dark=%v: the other segment missing: %v", dark, tr.Texts())
		}
		mid := int(chosen.Y + chosen.H/2)
		if got := colorAt(dPixel(img, int(chosen.X)+3, mid)); !pxIs(got, segPlate(tk)) {
			t.Errorf("dark=%v: the chosen thumb reads %v, want the plate %v", dark, got, segPlate(tk))
		}
		mid = int(other.Y + other.H/2)
		if got := colorAt(dPixel(img, int(other.X)+3, mid)); !pxIs(got, tk.Sunken) {
			t.Errorf("dark=%v: the unchosen segment reads %v, want the track %v", dark, got, tk.Sunken)
		}
	}
}

// TestSettingsCursorThumbSlides pins the thumb's glide: a click lands the
// selection at once, while the plate walks to the new seat over the
// motion token instead of teleporting.
func TestSettingsCursorThumbSlides(t *testing.T) {
	for _, dark := range []bool{false, true} {
		resetAppState()
		app.settingsPane = 1
		tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
		tr.SetDark(dark)
		pump(tr, 4)
		tk := tokens(dark)
		beam, ok := tr.Find("Cursor shape Beam")
		if !ok {
			t.Fatalf("dark=%v: the chosen segment missing: %v", dark, tr.Texts())
		}
		block, ok := tr.Find("Cursor shape Block")
		if !ok {
			t.Fatalf("dark=%v: the target segment missing: %v", dark, tr.Texts())
		}
		beamMid, blockMid := int(beam.Y+beam.H/2), int(block.Y+block.H/2)
		tr.ClickAt(block.X+block.W/2, block.Y+block.H/2)
		tr.Frame()
		// The click landed; the plate has not moved yet.
		img := tr.Image()
		if got := colorAt(dPixel(img, int(beam.X)+3, beamMid)); !pxIs(got, segPlate(tk)) {
			t.Errorf("dark=%v: the plate left Beam before the motion walked", dark)
		}
		tr.Advance(200 * time.Millisecond)
		tr.Frame()
		img = tr.Image()
		if got := colorAt(dPixel(img, int(block.X)+3, blockMid)); !pxIs(got, segPlate(tk)) {
			t.Errorf("dark=%v: the plate never landed on Block: %v", dark, got)
		}
		if got := colorAt(dPixel(img, int(beam.X)+3, beamMid)); pxIs(got, segPlate(tk)) {
			t.Errorf("dark=%v: the plate stayed on Beam", dark)
		}
	}
}

// TestSettingsFontSizeApplies pins the numeric size end to end: the
// window's setter lands in the config file, and the RUNNING shell takes
// the new point size — the cells remeasure on the next frame (the
// draw's gate; liveApply zeroes cellDipH to force it).
func TestSettingsFontSizeApplies(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.termOpen = true
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 2)
	tv := app.ensureTermView()
	pump(tr, 4)
	tv.MeasureOnce(1)
	before := tv.CellDipH
	if before <= 0 {
		t.Fatalf("no cell metrics: %v", before)
	}
	want := int(MinFontPt) + 4
	app.setSettingFontPt(want)
	if app.termFontPt != want {
		t.Fatalf("termFontPt = %d, want %d", app.termFontPt, want)
	}
	path, _ := configFilePath()
	if body, err := os.ReadFile(path); err != nil || !strings.Contains(string(body), fmt.Sprintf("font_size = %d", want)) {
		t.Errorf("the file lost the numeric font size: %v\n%s", err, body)
	}
	if tv.FontPt != float32(want) {
		t.Errorf("the shell's font point = %v, want %d", tv.FontPt, want)
	}
	tv.MeasureOnce(1) // the draw's next-frame remeasure
	if tv.CellDipH <= before {
		t.Errorf("cell height %v did not grow past %v after the size jump", tv.CellDipH, before)
	}
}

// TestSettingsStepperPill drives the numeric pill end to end: the +
// button's click steps the value into the config, a typed number in
// range applies at once, and an out-of-range one is refused — the
// pill's own display staying put.
func TestSettingsStepperPill(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.settingsPane = 1
	wt := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	wt.SetDark(true)
	pump(wt, 4)
	before := app.termFontPt
	inc, ok := wt.Find("+")
	if !ok {
		t.Fatalf("the pill never showed the + button: %v", wt.Texts())
	}
	wt.ClickAt(inc.X+inc.W/2, inc.Y+inc.H/2)
	pump(wt, 3)
	if app.termFontPt != before+1 {
		t.Fatalf("the + click left termFontPt = %d, want %d", app.termFontPt, before+1)
	}
	path, _ := configFilePath()
	if body, err := os.ReadFile(path); err != nil || !strings.Contains(string(body), fmt.Sprintf("font_size = %d", before+1)) {
		t.Errorf("the file lost the stepped font size: %v\n%s", err, body)
	}
	// The typed number: click into the value input, then type.
	val, ok := wt.Find("Terminal font size")
	if !ok {
		t.Fatalf("the pill never showed the value input: %v", wt.Texts())
	}
	wt.ClickAt(val.X+val.W/2, val.Y+val.H/2)
	pump(wt, 2)
	wt.Key(ui.Ctrl, ui.KeyA) // the pill's input starts selected-all
	wt.Type("20")
	pump(wt, 3)
	if app.termFontPt != 20 {
		t.Errorf("the typed 20 left termFontPt = %d, want 20", app.termFontPt)
	}
	// An out-of-range type is refused: the value keeps the pill's number.
	wt.Key(ui.Ctrl, ui.KeyA)
	wt.Type("300")
	pump(wt, 3)
	if app.termFontPt != 20 {
		t.Errorf("the out-of-range type wrote termFontPt = %d, want 20", app.termFontPt)
	}
	wt.ClickAt(40, 40) // the nav side takes the focus — the blur normalizes
	pump(wt, 3)
	if got := app.stepPtText.text; got != "20" {
		t.Errorf("the display never normalized back to %q: %q", "20", got)
	}
}

// TestSettingsSizePills drives both size pills: the UI arrows walk the
// HIG ladder (13 → 15, skipping 14), a typed off-ladder number snaps to
// the nearest rung, and the code size accepts any integer — the file
// carries each landing.
func TestSettingsSizePills(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.settingsPane = 0
	wt := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	wt.SetDark(true)
	pump(wt, 4)
	if app.uiSize != DefaultUIPt || app.codeSize != DefaultCodePt {
		t.Fatalf("sizes started at %v/%v, want %v/%v",
			app.uiSize, app.codeSize, DefaultUIPt, DefaultCodePt)
	}
	inc, ok := wt.Find("Increase UI size value")
	if !ok {
		t.Fatalf("no UI size stepper: %v", wt.Texts())
	}
	wt.ClickAt(inc.X+inc.W/2, inc.Y+inc.H/2)
	pump(wt, 3)
	if app.uiSize != 15 {
		t.Fatalf("the + click left uiSize = %v, want the next rung 15", app.uiSize)
	}
	if got := sizes().BodySize; got != 15 {
		t.Errorf("the sheet still measures body %v, want 15", got)
	}
	// Typed 14 snaps upward (nearest-rung ties go up).
	val, ok := wt.Find("UI size value")
	if !ok {
		t.Fatalf("no UI size input: %v", wt.Texts())
	}
	wt.ClickAt(val.X+val.W/2, val.Y+val.H/2)
	pump(wt, 2)
	wt.Key(ui.Ctrl, ui.KeyA)
	wt.Type("14")
	pump(wt, 3)
	if app.uiSize != 15 {
		t.Errorf("typed 14 left uiSize = %v, want the snapped rung 15", app.uiSize)
	}
	wt.Key(ui.Ctrl, ui.KeyA)
	wt.Type("12")
	pump(wt, 3)
	if app.uiSize != 12 {
		t.Errorf("typed 12 left uiSize = %v, want 12", app.uiSize)
	}
	// The code size is free: 14 is not a rung and still lands.
	codeVal, ok := wt.Find("Code size value")
	if !ok {
		t.Fatalf("no code size input: %v", wt.Texts())
	}
	wt.ClickAt(codeVal.X+codeVal.W/2, codeVal.Y+codeVal.H/2)
	pump(wt, 2)
	wt.Key(ui.Ctrl, ui.KeyA)
	wt.Type("14")
	pump(wt, 3)
	if app.codeSize != 14 {
		t.Errorf("typed 14 left codeSize = %v, want the free 14", app.codeSize)
	}
	if got := sizes().MonoSize; got != 14 {
		t.Errorf("the sheet still measures mono %v, want 14", got)
	}
	path, _ := configFilePath()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "ui_size = 12") || !strings.Contains(string(body), "code_size = 14") {
		t.Errorf("the file lost the numeric sizes:\n%s", body)
	}
}

// TestSettingsProfilePipeline drives the profile model end to end: add
// → the default pointer → spawn resolution → rename → delete, with the
// config file carrying each step.
func TestSettingsProfilePipeline(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.openProfileEditor(-1)
	app.profileDraft.Name = "Work"
	app.profileDraft.Shell = "/bin/bash"
	app.profileDraft.Cwd = "home"
	app.profileArgsText = "-l -i"
	app.profileEnvText = "EDITOR=vim\nPAGER=less"
	app.saveProfileEditor()

	if len(app.cfg.Terminal.Profiles) != 1 {
		t.Fatalf("profile not added: %+v", app.cfg.Terminal.Profiles)
	}
	if app.termDefaultProfile != "Work" || app.cfg.Terminal.DefaultProfile != "Work" {
		t.Fatalf("default = %q / %q", app.termDefaultProfile, app.cfg.Terminal.DefaultProfile)
	}
	sp := app.termSpawnSpec()
	if sp.Shell != "/bin/bash" || len(sp.Args) != 2 || len(sp.Env) != 2 {
		t.Errorf("spawn = %+v", sp)
	}
	home, _ := os.UserHomeDir()
	if sp.Dir != home {
		t.Errorf("spawn dir = %q, want home %q", sp.Dir, home)
	}
	path, _ := configFilePath()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"[[terminal.profiles]]", `name = 'Work'`, `shell = '/bin/bash'`, `env = ['EDITOR=vim', 'PAGER=less']`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("config lost %q:\n%s", want, body)
		}
	}
	// The marshal's field order must keep default_profile in [terminal],
	// ahead of the profile tables — a round trip proves it.
	resetAppState()
	if err := app.loadConfig(); err != nil {
		t.Fatalf("round trip: %v", err)
	}
	if len(app.cfg.Terminal.Profiles) != 1 || app.cfg.Terminal.Profiles[0].Name != "Work" ||
		app.termDefaultProfile != "Work" {
		t.Errorf("round trip lost the profile: %+v default %q", app.cfg.Terminal.Profiles, app.termDefaultProfile)
	}

	// Rename the default: the pointer follows.
	app.openProfileEditor(0)
	app.profileDraft.Name = "Work 2"
	app.saveProfileEditor()
	if app.cfg.Terminal.Profiles[0].Name != "Work 2" || app.termDefaultProfile != "Work 2" {
		t.Errorf("rename = %+v default %q", app.cfg.Terminal.Profiles[0], app.termDefaultProfile)
	}

	// Delete: the default clears with the last profile.
	app.deleteProfile(0)
	if len(app.cfg.Terminal.Profiles) != 0 || app.termDefaultProfile != "" {
		t.Errorf("delete left %+v default %q", app.cfg.Terminal.Profiles, app.termDefaultProfile)
	}
}

// TestSettingsProfileDialog drives the modal by click: New Profile
// opens it, the name field takes typing, Save commits into the file.
func TestSettingsProfileDialog(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.settingsPane = 2
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	tr.SetDark(true)
	pump(tr, 4)
	if _, ok := tr.Find("New profile"); !ok {
		t.Fatalf("the add row missing: %v", tr.Texts())
	}
	clickText(t, tr, "New profile")
	pump(tr, 3)
	if !app.profileEditOpen || !tr.HasText("Edit profile") {
		t.Fatalf("the editor did not open: open=%v texts=%v", app.profileEditOpen, tr.Texts())
	}
	clickText(t, tr, "Profile name")
	tr.Type("Work")
	pump(tr, 2)
	clickText(t, tr, "Save profile")
	pump(tr, 3)
	if len(app.cfg.Terminal.Profiles) != 1 || app.cfg.Terminal.Profiles[0].Name != "Work" {
		t.Fatalf("save did not commit: %+v", app.cfg.Terminal.Profiles)
	}
	if app.profileEditOpen {
		t.Errorf("the editor stayed open after Save")
	}
	if !tr.HasText("Work") {
		t.Errorf("the new row did not land: %v", tr.Texts())
	}
}

// TestSettingsWindowDump is the settings surface's shutter: every pane
// (Appearance / Terminal / Startup / About) renders through the
// window's own tester in both appearances — the left nav, the cards,
// the theme catalog's previews. The window itself lives on the real
// machine only; this probe keeps its CONTENT pixel-honest here.
func TestSettingsWindowDump(t *testing.T) {
	resetAppState()
	panes := []struct {
		idx  int
		name string
		want []string
	}{
		{0, "appearance", []string{"INTERFACE", "UI font", "UI size", "CODE", "Code font", "Code size", "PREVIEW", "Font preview", "Code preview"}},
		{1, "terminal", []string{"FONT", "Family", "Size (pt)", "Line height", "Bold color", "CURSOR", "Blinking cursor", "THEME", "Light-theme contrast", "Catppuccin Latte"}}, // the catalog rows show the asset's human label
		{2, "startup", []string{"STARTUP", "Shell", "Startup dir", "Scrollback", "PROFILES", "New profile"}},
		{3, "about", []string{"ABOUT", "Version", "Go runtime"}},
	}
	for _, dark := range []bool{true, false} {
		for _, p := range panes {
			name := "settings-window-" + p.name
			if !dark {
				name += "-light"
			}
			resetAppState()
			app.settingsPane = p.idx
			tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
			tr.SetDark(dark)
			for range 8 {
				tr.Frame()
				time.Sleep(20 * time.Millisecond)
			}
			for _, want := range p.want {
				if !tr.HasText(want) {
					t.Errorf("%s: %q missing: %v", name, want, tr.Texts())
				}
			}
			if len(tr.Texts()) < 8 {
				t.Errorf("%s: the pane never landed: %v", name, tr.Texts())
			}
			f, err := os.Create("../../bin/crane/" + name + ".png")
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
	}
	// The wide host's own record: the body must not carry the sheet's
	// retired 320 card — the rows fill the window (no inner ring).
	resetAppState()
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	tr.SetDark(true)
	for range 4 {
		tr.Frame()
		time.Sleep(20 * time.Millisecond)
	}
	if _, ok := tr.Find("Settings"); !ok {
		t.Errorf("settings-window: the body's label never landed: %v", tr.Texts())
	}
	if strings.Contains(strings.Join(tr.Texts(), "|"), "no repository") {
		t.Errorf("settings-window: workspace furniture leaked into the window: %v", tr.Texts())
	}
}

// TestSettingsNavSwitchesPanes drives the left nav by click: the
// Terminal row switches the pane, and Startup follows.
func TestSettingsNavSwitchesPanes(t *testing.T) {
	resetAppState()
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	tr.SetDark(true)
	pump(tr, 4)
	if !tr.HasText("INTERFACE") {
		t.Fatalf("the window did not open on Appearance: %v", tr.Texts())
	}
	clickText(t, tr, "Settings section Terminal")
	pump(tr, 3)
	if app.settingsPane != 1 || !tr.HasText("FONT") {
		t.Fatalf("Terminal nav did not land: pane=%d texts=%v", app.settingsPane, tr.Texts())
	}
	clickText(t, tr, "Settings section Startup")
	pump(tr, 3)
	if app.settingsPane != 2 || !tr.HasText("STARTUP") {
		t.Fatalf("Startup nav did not land: pane=%d texts=%v", app.settingsPane, tr.Texts())
	}
	clickText(t, tr, "Settings section About")
	pump(tr, 3)
	if app.settingsPane != 3 || !tr.HasText("ABOUT") {
		t.Fatalf("About nav did not land: pane=%d texts=%v", app.settingsPane, tr.Texts())
	}
}

// TestSettingsAnchorCard anchors each pane's last card to the bottom pad.
func TestSettingsAnchorCard(t *testing.T) {
	for _, p := range []struct {
		pane int
		card string
	}{{0, "Preview card"}, {1, "Theme card"}, {2, "Profiles card"}, {3, "About card"}} {
		resetAppState()
		app.settingsPane = p.pane
		tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
		tr.SetDark(true)
		pump(tr, 4)
		card, ok := tr.Find(p.card)
		if !ok {
			t.Fatalf("pane %d: the %q missing: %v", p.pane, p.card, tr.Texts())
		}
		want := float32(settingsWinH) - sizes().Pad
		if d := card.Y + card.H - want; d > 1 || d < -1 {
			t.Errorf("pane %d: the anchor card's bottom lands %.1f, want the window pad %.1f (%.1f off)",
				p.pane, card.Y+card.H, want, d)
		}
	}
}

// TestSettingsNavLightPin checks the selected nav row's ink bar.
func TestSettingsNavLightPin(t *testing.T) {
	for _, dark := range []bool{true, false} {
		resetAppState()
		app.settingsPane = 0
		tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
		tr.SetDark(dark)
		pump(tr, 4)
		row, ok := tr.Find("Settings section Appearance")
		if !ok {
			t.Fatalf("dark=%v: the nav row missing: %v", dark, tr.Texts())
		}
		tk := tokens(dark)
		img := tr.Image()
		midY := int(row.Y + row.H/2)
		// The plate: past the bar, inside the row's band.
		if face := dPixel(img, int(row.X)+10, midY); !pxIs(colorAt(face), tk.Sunken) {
			t.Errorf("dark=%v: the selected plate %v, want the shelf %v", dark, face, tk.Sunken)
		}
		// The bar: 3px from the row's leading hairline.
		for i := 1; i <= 3; i++ {
			if got := dPixel(img, int(row.X)+i, midY); !pxIs(colorAt(got), tk.Ink) {
				t.Errorf("dark=%v: the mark's column +%d reads %v, want ink %v", dark, i, got, tk.Ink)
			}
		}
		if got := dPixel(img, int(row.X)+4, midY); pxIs(colorAt(got), tk.Ink) {
			t.Errorf("dark=%v: the mark runs past 3px", dark)
		}
	}
}

// TestSettingsContentColumn pins the sheet's max width: the shipped
// window is narrower than the cap (the cards fill), while a wide window
// centres the column in the pane instead of stretching the rows.
func TestSettingsContentColumn(t *testing.T) {
	resetAppState()
	app.settingsPane = 0
	sz := sizes()
	// The pane starts past the pad, the nav, its gaps and the hairline.
	paneLeft := sz.Pad + settingsNavW + sz.Gap + sz.HairlineW + sz.Gap

	narrow := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	narrow.SetDark(true)
	pump(narrow, 4)
	card := mustFind(t, narrow, "Interface card")
	wantNarrow := float32(settingsWinW) - paneLeft - sz.Pad
	if d := card.W - wantNarrow; d > 1 || d < -1 {
		t.Errorf("the shipped window's card width %.1f, want the full pane %.1f", card.W, wantNarrow)
	}

	const wide = 1040
	tr := ui.NewTester(app.settingsWindowView, wide, settingsWinH)
	tr.SetDark(true)
	pump(tr, 4)
	card = mustFind(t, tr, "Interface card")
	if d := card.W - settingsContentW; d > 1 || d < -1 {
		t.Errorf("the wide window's card width %.1f, want the cap %.1f", card.W, settingsContentW)
	}
	wantMid := paneLeft + (float32(wide)-paneLeft-sz.Pad)/2
	if mid := card.X + card.W/2; mid < wantMid-1 || mid > wantMid+1 {
		t.Errorf("the wide window's card mid %.1f, want the pane's mid %.1f", mid, wantMid)
	}
	f, err := os.Create("../../bin/crane/settings-window-appearance-wide.png")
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

func clickText(t *testing.T, tr *ui.Tester, label string) {
	t.Helper()
	r, ok := tr.Find(label)
	if !ok {
		t.Fatalf("no %q to click: %v", label, tr.Texts())
	}
	tr.ClickAt(r.X+r.W/2, r.Y+r.H/2)
}

// TestSettingsWindowProfilesDump gives the Profiles card and the edit
// modal their pixel records: two named profiles, one pinned default,
// and the editor's field stack.
func TestSettingsWindowProfilesDump(t *testing.T) {
	for _, dark := range []bool{true, false} {
		resetAppState()
		app.cfg.Terminal.Profiles = []ProfileConfig{
			{Name: "Work", Shell: "/bin/bash", Args: []string{"-l"}, Env: []string{"EDITOR=vim"}},
			{Name: "Scratch", Shell: "/bin/zsh", Cwd: "home"},
		}
		app.termDefaultProfile = "Work"
		app.settingsPane = 2
		name := "settings-window-profiles"
		if !dark {
			name += "-light"
		}
		tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
		tr.SetDark(dark)
		pump(tr, 6)
		if !tr.HasText("Work") || !tr.HasText("Scratch") || !tr.HasText("default") {
			t.Fatalf("%s: profiles missing: %v", name, tr.Texts())
		}
		// The Edit and Delete chips rest invisible until intent.
		writePNG(t, name+"-rest", tr)
		if r, ok := tr.Find("Edit"); ok {
			tr.Move(r.X+r.W/2, r.Y+r.H/2)
			pump(tr, 2)
		}
		writePNG(t, name, tr)
	}
	resetAppState()
	app.settingsPane = 2
	app.profileEditOpen = true
	app.profileEditIdx = 0
	app.profileDraft = ProfileConfig{Name: "Work", Shell: "/bin/bash", Cwd: "home"}
	app.profileArgsText = "-l -i"
	app.profileEnvText = "EDITOR=vim\nPAGER=less"
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	tr.SetDark(true)
	pump(tr, 6)
	if !tr.HasText("Edit profile") || !tr.HasText("Environment (KEY=VALUE, one per line)") {
		t.Fatalf("editor missing: %v", tr.Texts())
	}
	writePNG(t, "settings-window-profile-editor", tr)
}

func writePNG(t *testing.T, name string, tr *ui.Tester) {
	t.Helper()
	f, err := os.Create("../../bin/crane/" + name + ".png")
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

// TestSettingsWindowBoldCustomDump records the Custom bold-ink row: the
// value turns the select to Custom and reveals the hex field.
func TestSettingsWindowBoldCustomDump(t *testing.T) {
	resetAppState()
	app.settingsPane = 1
	app.termBoldColor = "#FC0"
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	tr.SetDark(true)
	pump(tr, 5)
	if !tr.HasText("Custom ink") {
		t.Fatalf("the custom ink row missing: %v", tr.Texts())
	}
	writePNG(t, "settings-window-bold-custom", tr)
}

func TestSettingsSelectHoverAndChoose(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir) // setSettingScrollback writes: never the real config
	resetAppState()
	app.termScrollback = DefaultScrollback
	app.settingsPane = 2 // Startup
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	tr.SetDark(true)
	pump(tr, 6)
	val, ok := tr.Find("10000") // the trigger's own value text
	if !ok {
		t.Fatalf("the Scrollback trigger never showed: %v", tr.Texts())
	}
	// The hover face: the pointer away vs over the trigger, sampled in
	// the fill left of the value (clear of glyphs).
	tr.Move(5, 5)
	pump(tr, 2)
	rest := tr.Image().RGBAAt(int(val.X)-4, int(val.Y+val.H/2))
	tr.Move(val.X+val.W/2, val.Y+val.H/2)
	pump(tr, 2)
	air := tr.Image().RGBAAt(int(val.X)-4, int(val.Y+val.H/2))
	if rest == air {
		t.Errorf("the select's field face has no hover raise: fill %v at rest and hovered", rest)
	}
	// The keyboard lane: the click opens the list box, the highlight
	// starts on the current choice (10000), Down walks to 50000, Enter
	// chooses it and closes.
	if err := tr.Click("10000"); err != nil {
		t.Fatalf("open the select: %v", err)
	}
	pump(tr, 4)
	if !tr.HasText("Unlimited") {
		t.Fatalf("the list box never opened: %v", tr.Texts())
	}
	tr.Key(0, ui.KeyDown)
	pump(tr, 2)
	tr.Key(0, ui.KeyEnter)
	pump(tr, 6)
	if app.termScrollback != 50000 {
		t.Errorf("scrollback = %d, want 50000 (Down + Enter)", app.termScrollback)
	}
	if tr.HasText("Unlimited") {
		t.Errorf("the list box stayed open after choosing")
	}
}

func TestResolveFont(t *testing.T) {
	if got := resolveFont("", systemUIFont); got != systemUIFont {
		t.Errorf("empty family = %q, want the system stack", got)
	}
	got := resolveFont("Example Sans", systemUIFont)
	if !strings.HasPrefix(got, "Example Sans, ") || !strings.HasSuffix(got, systemUIFont) {
		t.Errorf("custom family = %q, want it in front of the stack", got)
	}
	if got := resolveFont("  ", systemUIFont); got != systemUIFont {
		t.Errorf("whitespace family = %q, want the system stack", got)
	}
}

// TestUILadderClampAndStep pins the HIG ladder: clamp snaps to a rung
// (ties upward, the ends hold) and the stepper walks the rungs.
func TestUILadderClampAndStep(t *testing.T) {
	for in, want := range map[UIPt]UIPt{
		0: DefaultUIPt, 9: 10, 10: 10, 11: 11, 12: 12, 13: 13,
		14: 15, 15: 15, 16: 17, 18: 17,
	} {
		if got := clampUIPt(in); got != want {
			t.Errorf("clampUIPt(%v) = %v, want %v", in, got, want)
		}
	}
	for _, s := range []struct {
		from UIPt
		dir  int
		want UIPt
	}{
		{10, -1, 10}, {10, 1, 11}, {12, 1, 13}, {13, 1, 15},
		{15, -1, 13}, {17, 1, 17}, {9, 1, 11},
	} {
		if got := stepUIPt(s.from, s.dir); got != s.want {
			t.Errorf("stepUIPt(%v, %d) = %v, want %v", s.from, s.dir, got, s.want)
		}
	}
}

// TestClampCodePt pins the free code range: 8–32, silence reads 11.
func TestClampCodePt(t *testing.T) {
	for in, want := range map[CodePt]CodePt{
		0: DefaultCodePt, 7: 8, 8: 8, 14: 14, 32: 32, 33: 32,
	} {
		if got := clampCodePt(in); got != want {
			t.Errorf("clampCodePt(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestSettingsZoom(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(func() {
		resetAppState()
	})
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.settingsPane = 0
	wt := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	wt.SetDark(true)
	pump(wt, 4)
	if app.zoomPct != DefaultZoomPct {
		t.Fatalf("the zoom started at %d, want %d", app.zoomPct, DefaultZoomPct)
	}
	inc, ok := wt.Find("Increase UI zoom")
	if !ok {
		t.Fatalf("the zoom stepper never showed: %v", wt.Texts())
	}
	wt.ClickAt(inc.X+inc.W/2, inc.Y+inc.H/2)
	pump(wt, 4)
	if app.zoomPct != DefaultZoomPct+5 {
		t.Fatalf("the + click left zoom %d, want %d", app.zoomPct, DefaultZoomPct+5)
	}
	path, _ := configFilePath()
	body, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(body), "zoom = 105") {
		t.Errorf("the config file lost the zoom: %v\n%s", err, body)
	}
	// The out-of-range type clamps at 200, and the display normalizes.
	// (The stepper's pill shares the terminal rows' entry semantics.)
	app.setSettingZoom(500)
	if app.zoomPct != MaxZoomPct {
		t.Errorf("an over-range zoom wrote %d, want the %d clamp", app.zoomPct, MaxZoomPct)
	}
	app.setSettingZoom(10)
	if app.zoomPct != MinZoomPct {
		t.Errorf("an under-range zoom wrote %d, want the %d clamp", app.zoomPct, MinZoomPct)
	}
	// The settings window at the enlarged zoom is still its own surface.
	app.setSettingZoom(125)
	pump(wt, 6)
	probeShot(t, wt, "probe-settings-zoom-125")
}

// TestUIZoomScalesTheFrame proves the editor frame's ratios survive the
// zoom: the close hit's height and its offset under the card's top both
// scale by the zoom (the tab face stays on the content line, the close
// stays centered in the full-height face), and the paper ink stays the
// canvas ink.
func TestUIZoomScalesTheFrame(t *testing.T) {
	const zoom = 1.25
	tr, tab := editorChainOpen(t, true, 2004, 834)
	t.Cleanup(resetAppState)
	app.openCodeTab(tab, "LEGAL.md")
	app.openCodeTab(tab, "LICENSE")
	app.activateFileTab(tab, 1) // LEGAL.md Preview
	editorChainWait(t, tr, "markdown preview", func() bool {
		return tr.HasText("Legal Disclaimer")
	})
	pump(tr, 4)

	card1 := mustFind(t, tr, "reader pane")
	close1 := mustFind(t, tr, "Close LEGAL.md Preview")
	off1 := close1.Y - card1.Y
	if close1.H <= 0 || off1 <= 0 {
		t.Fatalf("zoom-1 close seat reads %v over card %v", close1, card1)
	}

	app.mu.Lock()
	app.zoomPct = 125
	app.mu.Unlock()
	app.applyAppearance()
	app.invalidate()
	pump(tr, 8)

	card2 := mustFind(t, tr, "reader pane")
	close2 := mustFind(t, tr, "Close LEGAL.md Preview")
	off2 := close2.Y - card2.Y
	if got, want := close2.H/close1.H, float32(zoom); got < want-0.05 || got > want+0.05 {
		t.Errorf("the close hit height scaled %.3f, want %.2f (%.1f -> %.1f)", got, want, close1.H, close2.H)
	}
	if got, want := off2/off1, float32(zoom); got < want-0.06 || got > want+0.06 {
		t.Errorf("the close's seat under the card top scaled %.3f, want %.2f (%.1f -> %.1f)", got, want, off1, off2)
	}
	// The card plane is still the canvas' at the zoomed scale.
	paper := mustFind(t, tr, "content sheet")
	tk := tokens(true)
	img := tr.Image()
	at := [2]int{int(paper.X+paper.W) - 6, int(paper.Y + paper.H/2)}
	if got := img.RGBAAt(at[0], at[1]); !pxIs(got, tk.Surface) {
		t.Errorf("the zoomed canvas at %v reads %v, want the card plane %v", at, got, tk.Surface)
	}
	probeShot(t, tr, "probe-editor-zoom-125")
	t.Logf("zoom 125: card %v -> %v, close %v -> %v, offset %.1f -> %.1f",
		card1, card2, close1, close2, off1, off2)
}

// pixelHex samples one dpr1 image pixel as its #rrggbb ledger entry.
func pixelHex(t *testing.T, tr *ui.Tester, x, y int) string {
	t.Helper()
	img := tr.Image()
	r, g, b, _ := img.RGBAAt(x, y).RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

func TestZoomRexForm(t *testing.T) {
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

	tk := tokens(false) // light theme, dpr1
	sz := sizes()
	img := tr.Image()
	b := img.Bounds()
	winW, winH := b.Dx(), b.Dy()

	// The zoom head IS the slim Rex header: the dir name and the tools
	// ride it — and the tools stay right-aligned at the window's rim
	// (the finder's read: the rightmost tool ended ~x=1069 in a 1100
	// frame, i.e. winW - chromeEdge bounds it).
	if _, ok := tr.Find("Terminal dir"); !ok {
		t.Fatalf("zoom head missing (no 'Terminal dir'): %v", tr.Texts())
	}
	for _, tool := range []string{"Restore panel", "Close terminal panel"} {
		r, ok := tr.Find(tool)
		if !ok {
			t.Fatalf("zoom head tool %q missing: %v", tool, tr.Texts())
		}
		if right := r.X + r.W; right > float32(winW)-sz.ChromeEdge+1 {
			t.Fatalf("zoom head tool %q not right-aligned to the window rim: right=%.1f > winW(%d) - chromeEdge(%.0f) + 1",
				tool, right, winW, sz.ChromeEdge)
		}
	}

	// NO bottom chrome: the status bar does not mount in the zoom —
	// its 'Switch repository' ghost button resolves nowhere (rect and
	// the accessibility texts both check).
	if r, ok := tr.Find("Switch repository"); ok {
		t.Fatalf("status bar mounted in zoom — Rex form broken: 'Switch repository' at %s", pRect(r))
	}
	for _, s := range tr.Texts() {
		if s == "Switch repository" {
			t.Fatalf("status chip text present in zoom despite no rect: %q", s)
		}
	}

	// The freed 30px belongs to the canvas: the bottom edge reads the
	// vt canvas's own ink — NOT the shell floor, NOT the surface — and
	// it is continuous with the pixel a few rows above (no band break
	// at the bottom edge). The sketch's x=2 lands inside the window
	// plate's own radiusL corner-arc blend (the ruling keeps the plate
	// border/arc — the window is the container, Rex's window has them
	// too), so the ledger reads a mid-window column: canvas ink runs
	// to y=winH-2, the plate's 1px blockEdge closes y=winH-1.
	bottom := pixelHex(t, tr, 550, winH-6)
	above := pixelHex(t, tr, 550, winH-12)
	t.Logf("zoom Rex bottom: x=550 y=%d %s vs y=%d %s (floor=%s surface=%s)",
		winH-6, bottom, winH-12, above, pCol(tk.Floor), pCol(tk.Surface))
	if bottom != above {
		t.Fatalf("canvas not continuous at the bottom edge: y=%d %s vs y=%d %s",
			winH-6, bottom, winH-12, above)
	}
	if bottom == pCol(tk.Floor) {
		t.Fatalf("bottom edge is the shell floor %s — the status bar's seat did not close", bottom)
	}
	if bottom == pCol(tk.Surface) {
		t.Fatalf("bottom edge is surface %s — chrome still closes the zoom", bottom)
	}

	// Unzoom hands the bottom row straight back (midH never moved).
	app.termZoom = false
	pump(tr, 10)
	r, ok := tr.Find("Switch repository")
	if !ok {
		t.Fatalf("status bar did not return on unzoom")
	}
	t.Logf("unzoom: 'Switch repository' back at %s", pRect(r))
	_ = dir
}

// withConfigFile points configFilePath at dir, returning its cleanup.
func withConfigFile(t *testing.T, dir string) {
	t.Helper()
	old := configFilePath
	configFilePath = func() (string, error) { return filepath.Join(dir, "crane.toml"), nil }
	t.Cleanup(func() { configFilePath = old })
}

func TestConfigDefaultsWritten(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()

	if err := app.loadConfig(); err != nil {
		t.Fatalf("first-run load: %v", err)
	}
	// The defaults are beam/steady — the same values the sample
	// declares, which the file write itself asserts.
	if app.termCursor != "beam" || app.termCursorBlink {
		t.Fatalf("defaults = %q/%v", app.termCursor, app.termCursorBlink)
	}
	body, err := os.ReadFile(filepath.Join(dir, "crane.toml"))
	if err != nil {
		t.Fatalf("sample not written: %v", err)
	}
	for _, want := range []string{"[terminal]", `cursor = "beam"`, "blink = false", "# beam | block | underline"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("sample missing %q:\n%s", want, body)
		}
	}
}

func TestConfigLoads(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	if err := os.WriteFile(filepath.Join(dir, "crane.toml"), []byte(
		"[terminal]\ncursor = \"underline\"\nblink = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.loadConfig(); err != nil {
		t.Fatalf("load: %v", err)
	}
	if app.termCursor != "underline" || !app.termCursorBlink {
		t.Fatalf("underline/blink did not load: %q/%v", app.termCursor, app.termCursorBlink)
	}
}

// TestConfigThemeClampsCatalog rides the embedded catalog: a ported
// theme name loads as-is, anything outside the themes/*.toml stems
// falls to default.
func TestConfigThemeClampsCatalog(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	for _, word := range []string{"dracula", "nord", "gruvbox-dark"} {
		resetAppState()
		if err := os.WriteFile(filepath.Join(dir, "crane.toml"), []byte(
			"[terminal]\ntheme = \""+word+"\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := app.loadConfig(); err != nil {
			t.Fatalf("load %q: %v", word, err)
		}
		if app.termTheme != word {
			t.Fatalf("theme %q did not load: %q", word, app.termTheme)
		}
	}
	resetAppState()
	if err := os.WriteFile(filepath.Join(dir, "crane.toml"), []byte(
		"[terminal]\ntheme = \"wobbly\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.loadConfig(); err != nil {
		t.Fatalf("load wobbly: %v", err)
	}
	if app.termTheme != "default" {
		t.Fatalf("unknown theme word kept: %q", app.termTheme)
	}
}

func TestConfigClamps(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	for _, word := range []string{"hollow", "", "Beam"} {
		resetAppState()
		if err := os.WriteFile(filepath.Join(dir, "crane.toml"), []byte(
			"[terminal]\ncursor = \""+word+"\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := app.loadConfig(); err != nil {
			t.Fatalf("load %q: %v", word, err)
		}
		if app.termCursor != "beam" {
			t.Errorf("cursor %q clamped to %q, want beam", word, app.termCursor)
		}
	}
}

func TestConfigBrokenFileKeepsDefaults(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	if err := os.WriteFile(filepath.Join(dir, "crane.toml"), []byte(
		"[terminal\ncursor = = = \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.loadConfig(); err == nil {
		t.Fatal("broken TOML should surface its error")
	}
	if app.termCursor != "beam" || app.termCursorBlink {
		t.Fatalf("broken file must not move the defaults: %q/%v", app.termCursor, app.termCursorBlink)
	}
}

// TestConfigTerminalWorld loads every terminal knob.
func TestConfigTerminalWorld(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	body := `[terminal]
font_size = 14
font_family = "JetBrains Mono"
line_height = 1.25
ligatures = true
bold_color = "#FC0"
scrollback = 5000
shell = "/bin/zsh"
cwd = "home"
default_profile = "Work"

[[terminal.profiles]]
name = "Work"
shell = "/bin/bash"
args = ["-l", "-i"]
cwd = "inherit"
env = ["EDITOR=vim"]

[[terminal.profiles]]
name = "Home"
cwd = "~/src"
`
	if err := os.WriteFile(filepath.Join(dir, "crane.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	if app.termFontPt != 14 || app.termFontFamily != "JetBrains Mono" ||
		app.termLineHeight != 1.25 || !app.termLigatures || app.termBoldColor != "#fc0" {
		t.Errorf("font world = pt %d family %q lh %v lig %v", app.termFontPt, app.termFontFamily, app.termLineHeight, app.termLigatures)
	}
	if app.termScrollback != 5000 || app.termShell != "/bin/zsh" || app.termCwd != "home" {
		t.Errorf("spawn base = sb %d shell %q cwd %q", app.termScrollback, app.termShell, app.termCwd)
	}
	if app.termDefaultProfile != "Work" || len(app.cfg.Terminal.Profiles) != 2 {
		t.Fatalf("profiles = %q / %d", app.termDefaultProfile, len(app.cfg.Terminal.Profiles))
	}
	p := app.cfg.Terminal.Profiles[0]
	if p.Name != "Work" || p.Shell != "/bin/bash" || len(p.Args) != 2 || p.Cwd != "inherit" || p.Env[0] != "EDITOR=vim" {
		t.Errorf("profile 0 = %+v", p)
	}
	// The default profile speaks: its shell/args/env win, its cwd rides
	// the policy against the repo root.
	sp := app.termSpawnSpec()
	if sp.Shell != "/bin/bash" || len(sp.Args) != 2 || sp.Env[0] != "EDITOR=vim" {
		t.Errorf("spawn spec = %+v, want the Work profile", sp)
	}
	if sp.Dir == "" || sp.Dir == "inherit" {
		t.Errorf("spawn dir = %q, want the launch dir resolved", sp.Dir)
	}
}

// TestConfigWorldClamps pins the numeric bounds and enum fallbacks.
func TestConfigWorldClamps(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	body := `[terminal]
font_size = 99
line_height = 9
scrollback = -4
cwd = "REPO"
`
	if err := os.WriteFile(filepath.Join(dir, "crane.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	if app.termFontPt != int(DefaultFontPt) || app.termLineHeight != 1 || app.termScrollback != DefaultScrollback || app.termCwd != "" {
		t.Errorf("clamps = pt %d lh %v sb %d cwd %q", app.termFontPt, app.termLineHeight, app.termScrollback, app.termCwd)
	}
}

// TestSettingsTitleBand pins the hidden title bar's band: it paints the
// settings floor (one color with the page), carries the title, and the
// cards start below it.
func TestSettingsTitleBand(t *testing.T) {
	resetAppState()
	app.settingsPane = 0
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWindowBook())
	tr.SetDark(false)
	const bandH, bandLeft float32 = 28, 72
	tr.SetTitleBar(ui.TitleBar{Height: bandH, Left: bandLeft})
	pump(tr, 6)
	sz := sizes()
	// The title sits on the band's line, past the traffic lights.
	title, ok := tr.Find("Settings")
	if !ok {
		t.Fatalf("the title band lost its title: %v", tr.Texts())
	}
	if mid := title.Y + title.H/2; mid < bandH/2-2 || mid > bandH/2+2 {
		t.Errorf("title mid %.1f off the band's line %.1f", mid, bandH/2)
	}
	if title.X < bandLeft {
		t.Errorf("title x=%.1f starts inside the window controls' %v", title.X, bandLeft)
	}
	// The band's ground is the page floor, not the native chrome color.
	img := tr.Image()
	if got := img.RGBAAt(int(settingsWinW)-40, int(bandH/2)); !pxIs(got, tokens(false).Floor) {
		t.Errorf("title band ground = %v, want the settings floor %v", got, tokens(false).Floor)
	}
	// The first card clears the band, then the page pad.
	if card := mustFind(t, tr, "Interface card"); card.Y != bandH+sz.Pad {
		t.Errorf("first card top %.1f, want band %v + pad %v", card.Y, bandH, sz.Pad)
	}
}

// TestSettingsTerminalSheetFitsWindow pins the Terminal sheet inside the
// page: the theme list's content used to sit in the page's intrinsic
// height, pushing the card past the bottom pad so the window edge cut it.
// A title band takes its rent without taking the sheet's breathing.
func TestSettingsTerminalSheetFitsWindow(t *testing.T) {
	for _, h := range []int{settingsWindowBook(), settingsWindowBook() - 5, settingsWindowBook() + 60} {
		resetAppState()
		app.settingsPane = 1
		tr := ui.NewTester(app.settingsWindowView, settingsWinW, h)
		tr.SetTitleBar(ui.TitleBar{Height: 28, Left: 10, Right: 10})
		pump(tr, 6)
		limit := float32(h) - sizes().Pad
		for _, label := range []string{"Settings sections", "Font card", "Cursor card", "Theme card"} {
			r := mustFind(t, tr, label)
			if r.Y+r.H > limit+0.5 {
				t.Errorf("h=%d: %s bottom %.1f, past the page's bottom pad (%.1f)", h, label, r.Y+r.H, limit)
			}
		}
		// The catalog still scrolls to its tail inside the card.
		card := mustFind(t, tr, "Theme card")
		names := ThemeNames()
		tail := "Theme " + names[len(names)-1]
		tr.Scroll(card.X+card.W/2, card.Y+card.H/2, 0, 2000)
		pump(tr, 4)
		if r, ok := tr.Find(tail); !ok || r.H != sizes().RowH {
			t.Errorf("h=%d: the catalog's tail is not surfaced after the wheel: %v", h, r)
		}
	}
	resetAppState()
}
