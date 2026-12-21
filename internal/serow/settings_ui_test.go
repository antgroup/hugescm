package serow

import (
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/modules/vt"
)

func TestSettingsWriteBack(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.termCursor = "beam"
	app.invalidate()
	app.termCursorBlink = false
	app.invalidate()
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
	for _, want := range []string{`cursor = 'underline'`, `blink = true`, `theme = 'nord'`} {
		if !strings.Contains(text, want) {
			t.Errorf("the config file lost %s:\n%s", want, text)
		}
	}
	if got := term.ThemeByName("nonsense"); got.Name != "default" {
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 2)
	app.ensureTermView()
	pump(tr, 4)
	app.settingsPane.Set(1) // the Cursor card lives on the Terminal pane
	wt := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	pump(wt, 2)
	found := false
	var seg ui.Rect
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !found {
		pump(wt, 2)
		seg, found = wt.Find("Cursor shape Underline")
		if !found {
			wt.Scroll(ui.Point{X: float32(settingsWinW) - 80, Y: float32(settingsWinH)/2 + 20}, 0, 260)
		}
	}
	if found {
		seg = revealSettings(t, wt, "Cursor shape Underline")
	}
	if !found {
		t.Fatalf("the window never showed the segments: %v", wt.Texts())
	}
	wt.ClickAt(ui.Point{X: seg.X + seg.W/2, Y: seg.Y + seg.H/2})
	pump(wt, 4)
	pump(tr, 2)
	if app.termCursor != "underline" {
		t.Errorf("termCursor = %q, want underline", app.termCursor)
	}
	path, _ := configFilePath()
	if body, err := os.ReadFile(path); err != nil || !strings.Contains(string(body), `cursor = 'underline'`) {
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
		app.settingsPane.Set(1)
		tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
		tr.SetDark(dark)
		pump(tr, 4)
		revealSettings(t, tr, "Cursor shape Block")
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
		// The glyph ink follows the theme too: the chosen beam lifts to Ink,
		// the unchosen block stays Muted. The clock only moves on Advance,
		// so settle the theme flip before sampling.
		settleShot(tr)
		img = tr.Image()
		beamX, beamY := int(chosen.X+chosen.W/2), int(chosen.Y+chosen.H/2)
		if got := colorAt(dPixel(img, beamX, beamY)); !pxIs(got, tk.Ink) {
			t.Errorf("dark=%v: the chosen glyph reads %v, want Ink %v", dark, got, tk.Ink)
		}
		blockX, blockY := int(other.X+other.W/2), int(other.Y+other.H/2)
		if got := colorAt(dPixel(img, blockX, blockY)); !pxIs(got, tk.Muted) {
			t.Errorf("dark=%v: the unchosen glyph reads %v, want Muted %v", dark, got, tk.Muted)
		}
	}
}

// TestSettingsCursorThumbSlides pins the thumb's glide: a click lands the
// selection at once, while the plate walks to the new seat over the
// motion token instead of teleporting.
func TestSettingsCursorThumbSlides(t *testing.T) {
	for _, dark := range []bool{false, true} {
		resetAppState()
		app.settingsPane.Set(1)
		tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
		tr.SetDark(dark)
		pump(tr, 4)
		revealSettings(t, tr, "Cursor shape Block")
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
		tr.ClickAt(ui.Point{X: block.X + block.W/2, Y: block.Y + block.H/2})
		tr.Frame()
		// The click landed; the plate is still walking, not teleported.
		img := tr.Image()
		if got := colorAt(dPixel(img, int(block.X+block.W/2), blockMid)); pxIs(got, segPlate(tk)) {
			t.Errorf("dark=%v: the plate teleported to Block instead of walking", dark)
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 2)
	tv := app.ensureTermView()
	pump(tr, 4)
	tv.MeasureOnce(1)
	before := tv.CellDipH
	if before <= 0 {
		t.Fatalf("no cell metrics: %v", before)
	}
	want := int(config.MinFontPt) + 4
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
	app.settingsPane.Set(1)
	wt := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	wt.SetDark(true)
	pump(wt, 4)
	before := app.termFontPt
	inc, ok := wt.Find("+")
	if !ok {
		t.Fatalf("the pill never showed the + button: %v", wt.Texts())
	}
	wt.ClickAt(ui.Point{X: inc.X + inc.W/2, Y: inc.Y + inc.H/2})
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
	wt.ClickAt(ui.Point{X: val.X + val.W/2, Y: val.Y + val.H/2})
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
	wt.ClickAt(ui.Point{X: 40, Y: 40}) // the nav side takes the focus — the blur normalizes
	pump(wt, 3)
	if got := app.stepPtText.Text.Get(); got != "20" {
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
	app.settingsPane.Set(0)
	wt := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	wt.SetDark(true)
	pump(wt, 4)
	if app.uiSize != config.DefaultUIPt || app.codeSize != config.DefaultCodePt {
		t.Fatalf("sizes started at %v/%v, want %v/%v",
			app.uiSize, app.codeSize, config.DefaultUIPt, config.DefaultCodePt)
	}
	inc, ok := wt.Find("Increase UI size value")
	if !ok {
		t.Fatalf("no UI size stepper: %v", wt.Texts())
	}
	wt.ClickAt(ui.Point{X: inc.X + inc.W/2, Y: inc.Y + inc.H/2})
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
	wt.ClickAt(ui.Point{X: val.X + val.W/2, Y: val.Y + val.H/2})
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
	codeVal := revealSettings(t, wt, "Code size value")
	wt.ClickAt(ui.Point{X: codeVal.X + codeVal.W/2, Y: codeVal.Y + codeVal.H/2})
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
	app.profileName.Set("Work")
	app.profileShell.Set("/bin/bash")
	app.profileCWD.Set("home")
	app.profileArgsText.Set("-l -i")
	app.invalidate()
	app.profileEnvText.Set("EDITOR=vim\nPAGER=less")
	app.invalidate()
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
	app.profileName.Set("Work 2")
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
	app.settingsPane.Set(3)
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr.SetDark(true)
	pump(tr, 4)
	revealSettings(t, tr, "New profile")
	clickText(t, tr, "New profile")
	pump(tr, 3)
	if !app.profileEditOpen.Peek() || !tr.HasText("Edit profile") {
		t.Fatalf("the editor did not open: open=%v texts=%v", app.profileEditOpen.Peek(), tr.Texts())
	}
	clickText(t, tr, "Profile name")
	tr.Type("Work")
	pump(tr, 2)
	clickText(t, tr, "Save profile")
	pump(tr, 3)
	if len(app.cfg.Terminal.Profiles) != 1 || app.cfg.Terminal.Profiles[0].Name != "Work" {
		t.Fatalf("save did not commit: %+v", app.cfg.Terminal.Profiles)
	}
	if app.profileEditOpen.Peek() {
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
		{0, "appearance", []string{"Interface", "UI font", "UI size", "Code", "Code font", "Code size", "Minimap", "Preview", "Font preview", "Code preview", "Glass"}},
		{1, "terminal", []string{"Font", "Family", "Size (pt)", "Line height", "Bold color", "Cursor", "Blinking cursor", "Theme", "Follow System", "Light Theme Optimization", "Theme preview", "Codepoint Map"}},
		{2, "keyboard", []string{"Global", "Command Center", "How bindings work"}},
		{3, "startup", []string{"Startup", "Shell", "Startup dir", "Scrollback", "Clipboard (OSC 52)", "Program Resume", "Window", "Columns", "Rows", "Profiles", "New profile"}},
		{4, "about", []string{"About", "Version", "Go runtime"}},
	}
	for _, dark := range []bool{true, false} {
		for _, p := range panes {
			name := "settings-window-" + p.name
			if !dark {
				name += "-light"
			}
			resetAppState()
			app.settingsPane.Set(p.idx)
			tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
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
			if !shotsEnabled() {
				continue
			}
			settleShot(tr)
			f, err := os.Create("../../bin/serow/" + name + ".png")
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
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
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
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr.SetDark(true)
	pump(tr, 4)
	if !tr.HasText("Interface") {
		t.Fatalf("the window did not open on Appearance: %v", tr.Texts())
	}
	clickText(t, tr, "Settings section Terminal")
	pump(tr, 3)
	if app.settingsPane.Peek() != 1 || !tr.HasText("Font") {
		t.Fatalf("Terminal nav did not land: pane=%d texts=%v", app.settingsPane.Peek(), tr.Texts())
	}
	clickText(t, tr, "Settings section Keyboard")
	pump(tr, 3)
	if app.settingsPane.Peek() != 2 || !tr.HasText("Global") {
		t.Fatalf("Keyboard nav did not land: pane=%d texts=%v", app.settingsPane.Peek(), tr.Texts())
	}
	clickText(t, tr, "Settings section Startup")
	pump(tr, 3)
	if app.settingsPane.Peek() != 3 || !tr.HasText("Startup") {
		t.Fatalf("Startup nav did not land: pane=%d texts=%v", app.settingsPane.Peek(), tr.Texts())
	}
	clickText(t, tr, "Settings section About")
	pump(tr, 3)
	if app.settingsPane.Peek() != 4 || !tr.HasText("About") {
		t.Fatalf("About nav did not land: pane=%d texts=%v", app.settingsPane.Peek(), tr.Texts())
	}
}

// TestSettingsAnchorCard anchors each pane's last card to the bottom pad.
func TestSettingsIslandLayout(t *testing.T) {
	panes := []struct {
		pane int
		card string
	}{
		{0, "Interface card"}, {1, "Font card"}, {2, "Global card"}, {3, "Startup card"}, {4, "About card"},
	}
	for _, p := range panes {
		resetAppState()
		app.settingsPane.Set(p.pane)
		tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
		tr.SetDark(true)
		pump(tr, 4)
		island := mustFind(t, tr, "Settings island")
		if island.X <= settingsNavW || island.X+island.W > float32(settingsWinW)-1 {
			t.Errorf("pane %d: island %v outside the content column (nav %d)", p.pane, island, settingsNavW)
		}
		card := mustFind(t, tr, p.card)
		if card.X < island.X+16 || card.X+card.W > island.X+island.W-1 {
			t.Errorf("pane %d: card %v not inset inside island %v", p.pane, card, island)
		}
		if card.Y < island.Y+72 {
			t.Errorf("pane %d: card top %.1f sits inside the page heading", p.pane, card.Y)
		}
	}
}

// TestSettingsKeyboardSheetScrolls pins the Keyboard pane inside the
// book: its catalog outgrows the sheet, so the cards ride their own
// scroll region above the explanation card, which stays at the page's
// bottom pad and does not drift with the wheel.
func TestSettingsKeyboardSheetScrolls(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	app.settingsPane.Set(2)
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr.SetDark(true)
	pump(tr, 6)
	tail := revealSettings(t, tr, "Find in the terminal")
	if tail.H <= 0 {
		t.Fatalf("the last binding never surfaced: %v", tail)
	}
	card := revealSettings(t, tr, "How bindings work card")
	if card.H <= 0 || card.Y+card.H > float32(settingsWinH)-11 {
		t.Fatalf("the explanation card never surfaced inside the window: %v", card)
	}
}

// TestSettingsPanesLeaveNoUntrackedReads pins every settings pane clean
// of dev reports: the page peeks the window's size, title bar and the
// selected section, and the two derived writes (the stepper text and the
// save conflict's flag) are owned by the frame.
func TestSettingsPanesLeaveNoUntrackedReads(t *testing.T) {
	for pane := 0; pane <= 4; pane++ {
		resetAppState()
		app.settingsPane.Set(pane)
		tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
		tr.SetDark(true)
		pump(tr, 8)
		if u := tr.Untracked(); len(u) > 0 {
			t.Errorf("pane %d reads signals outside a binding: %v", pane, u)
		}
		if w := tr.OwnedWrites(); len(w) > 0 {
			t.Errorf("pane %d writes signals in an owned scope: %v", pane, w)
		}
	}
	resetAppState()
}

// TestSettingsNavLightPin checks the selected nav row's ink bar.
func TestSettingsNavLightPin(t *testing.T) {
	for _, dark := range []bool{true, false} {
		resetAppState()
		app.settingsPane.Set(0)
		tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
		tr.SetDark(dark)
		pump(tr, 4)
		row, ok := tr.Find("Settings section Appearance")
		if !ok {
			t.Fatalf("dark=%v: the nav row missing: %v", dark, tr.Texts())
		}
		tk := tokens(dark)
		img := tr.Image()
		if got := colorAt(dPixel(img, int(row.X+row.W)-12, int(row.Y+row.H/2))); !pxIs(got, tk.Sunken) {
			t.Errorf("dark=%v: the selected pill %v, want the shelf %v", dark, got, tk.Sunken)
		}
		other, ok := tr.Find("Settings section Terminal")
		if !ok {
			t.Fatalf("dark=%v: the inactive nav row missing", dark)
		}
		if got := colorAt(dPixel(img, int(other.X+other.W)-12, int(other.Y+other.H/2))); !pxIs(got, tk.Floor) {
			t.Errorf("dark=%v: the inactive row %v, want the floor %v", dark, got, tk.Floor)
		}
		if row.H != settingsNavRowH {
			t.Errorf("dark=%v: nav row height %.1f, want %d", dark, row.H, settingsNavRowH)
		}
	}
}

// TestSettingsContentColumn pins the sheet's max width: the shipped
// window is narrower than the cap (the cards fill), while a wide window
// centres the column in the pane instead of stretching the rows.
func TestSettingsContentColumn(t *testing.T) {
	resetAppState()
	app.settingsPane.Set(0)
	sz := sizes()
	const islandGap = float32(12)
	const cardPad = float32(16)
	for _, width := range []int{settingsWinW, 1040} {
		tr := ui.NewTester(app.settingsWindowView, float32(width), float32(settingsWinH))
		tr.SetDark(true)
		pump(tr, 4)
		card := mustFind(t, tr, "Interface card")
		wantW := float32(width) - settingsNavW - 2*islandGap - 2*sz.HairlineW - 2*cardPad
		if d := card.W - wantW; d > 1 || d < -1 {
			t.Errorf("width %d: the card width %.1f, want the island column %.1f", width, card.W, wantW)
		}
		if card.X <= settingsNavW {
			t.Errorf("width %d: card starts at %.1f, inside the %dpx nav", width, card.X, settingsNavW)
		}
	}
}

// TestSettingsWindowProfilesDump gives the Profiles card and the edit
// modal their pixel records: two named profiles, one pinned default,
// and the editor's field stack.
func TestSettingsWindowProfilesDump(t *testing.T) {
	for _, dark := range []bool{true, false} {
		resetAppState()
		app.cfg.Terminal.Profiles = []ProfileConfig{
			{Name: "Work", Shell: "/bin/bash", Args: []string{"-l"}, Env: []string{"EDITOR=vim"}},
			{Name: "Scratch", Shell: "/bin/zsh", CWD: "home"},
		}
		app.termDefaultProfile = "Work"
		app.invalidate()
		app.settingsPane.Set(3)
		name := "settings-window-profiles"
		if !dark {
			name += "-light"
		}
		tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
		tr.SetDark(dark)
		pump(tr, 6)
		if !tr.HasText("Work") || !tr.HasText("Scratch") || !tr.HasText("default") {
			t.Fatalf("%s: profiles missing: %v", name, tr.Texts())
		}
		// The Edit and Delete chips rest invisible until intent.
		writePNG(t, name+"-rest", tr)
		if r, ok := tr.Find("Edit"); ok {
			tr.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
			pump(tr, 2)
		}
		writePNG(t, name, tr)
	}
	resetAppState()
	app.settingsPane.Set(3)
	app.invalidate()
	app.profileEditOpen.Set(true)
	app.invalidate()
	app.profileEditIdx = 0
	app.invalidate()
	app.profileName.Set("Work")
	app.profileShell.Set("/bin/bash")
	app.profileCWD.Set("home")
	app.invalidate()
	app.profileArgsText.Set("-l -i")
	app.invalidate()
	app.profileEnvText.Set("EDITOR=vim\nPAGER=less")
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr.SetDark(true)
	pump(tr, 6)
	if !tr.HasText("Edit profile") || !tr.HasText("Environment (KEY=VALUE, one per line)") {
		t.Fatalf("editor missing: %v", tr.Texts())
	}
	writePNG(t, "settings-window-profile-editor", tr)
}

// TestSettingsWindowBoldCustomDump records the Custom bold-ink row: the
// value turns the select to Custom and reveals the hex field.
func TestSettingsWindowBoldCustomDump(t *testing.T) {
	resetAppState()
	app.settingsPane.Set(1)
	app.invalidate()
	app.termBoldColor.Set("#FC0")
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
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
	app.termScrollback = config.DefaultScrollback
	app.invalidate()
	app.settingsPane.Set(3) // Startup
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr.SetDark(true)
	pump(tr, 6)
	val, ok := tr.Find("10000") // the trigger's own value text
	if !ok {
		t.Fatalf("the Scrollback trigger never showed: %v", tr.Texts())
	}
	// The hover face: the pointer away vs over the trigger, sampled in
	// the fill left of the value (clear of glyphs).
	tr.MoveTo(ui.Point{X: 5, Y: 5})
	pump(tr, 2)
	rest := tr.Image().RGBAAt(int(val.X)-4, int(val.Y+val.H/2))
	tr.MoveTo(ui.Point{X: val.X + val.W/2, Y: val.Y + val.H/2})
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
		0: config.DefaultUIPt, 9: 10, 10: 10, 11: 11, 12: 12, 13: 13,
		14: 15, 15: 15, 16: 17, 18: 17,
	} {
		if got := config.ClampUIPt(in); got != want {
			t.Errorf("config.ClampUIPt(%v) = %v, want %v", in, got, want)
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
		if got := config.StepUIPt(s.from, s.dir); got != s.want {
			t.Errorf("config.StepUIPt(%v, %d) = %v, want %v", s.from, s.dir, got, s.want)
		}
	}
}

// TestClampCodePt pins the free code range: 8–32, silence reads 11.
func TestClampCodePt(t *testing.T) {
	for in, want := range map[CodePt]CodePt{
		0: config.DefaultCodePt, 7: 8, 8: 8, 14: 14, 32: 32, 33: 32,
	} {
		if got := config.ClampCodePt(in); got != want {
			t.Errorf("config.ClampCodePt(%v) = %v, want %v", in, got, want)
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
	app.settingsPane.Set(0)
	wt := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	wt.SetDark(true)
	pump(wt, 4)
	if app.zoomPct != config.DefaultZoomPct {
		t.Fatalf("the zoom started at %d, want %d", app.zoomPct, config.DefaultZoomPct)
	}
	inc, ok := wt.Find("Increase UI zoom")
	if !ok {
		t.Fatalf("the zoom stepper never showed: %v", wt.Texts())
	}
	wt.ClickAt(ui.Point{X: inc.X + inc.W/2, Y: inc.Y + inc.H/2})
	pump(wt, 4)
	if app.zoomPct != config.DefaultZoomPct+5 {
		t.Fatalf("the + click left zoom %d, want %d", app.zoomPct, config.DefaultZoomPct+5)
	}
	path, _ := configFilePath()
	body, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(body), "zoom = 105") {
		t.Errorf("the config file lost the zoom: %v\n%s", err, body)
	}
	// The out-of-range type clamps at 200, and the display normalizes.
	// (The stepper's pill shares the terminal rows' entry semantics.)
	app.setSettingZoom(500)
	if app.zoomPct != config.MaxZoomPct {
		t.Errorf("an over-range zoom wrote %d, want the %d clamp", app.zoomPct, config.MaxZoomPct)
	}
	app.setSettingZoom(10)
	if app.zoomPct != config.MinZoomPct {
		t.Errorf("an under-range zoom wrote %d, want the %d clamp", app.zoomPct, config.MinZoomPct)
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
	app.toggleMarkdownPreview(tab, "LEGAL.md") // the rendered sibling sits after the source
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
	app.invalidate()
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	app.termOpen = true
	app.invalidate()
	app.termZoom = true
	app.invalidate()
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
	app.invalidate()
	pump(tr, 10)
	r, ok := tr.Find("Switch repository")
	if !ok {
		t.Fatalf("status bar did not return on unzoom")
	}
	t.Logf("unzoom: 'Switch repository' back at %s", pRect(r))
	_ = dir
}

// TestProcessReadoutConfigRoundTrip pins the status readout's preference: it
// defaults on, and an explicit off/on survives a write and reload.
func TestProcessReadoutConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatalf("load: %v", err)
	}
	if !app.processReadoutOn() {
		t.Fatal("process_readout defaults off")
	}
	app.setSettingProcessReadout(false)
	c, err := loadConfig()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if c.Appearance.ProcessReadout {
		t.Fatal("process_readout=false did not survive the write")
	}
	body, err := os.ReadFile(filepath.Join(dir, "serow.toml"))
	if err != nil || !strings.Contains(string(body), "process_readout = false") {
		t.Fatalf("the config lacks process_readout=false: %v\n%s", err, body)
	}
	app.setSettingProcessReadout(true)
	c, err = loadConfig()
	if err != nil || !c.Appearance.ProcessReadout {
		t.Fatalf("process_readout=true did not survive the write: %v %+v", err, c.Appearance)
	}
}

// TestMinimapConfigRoundTrip pins the minimap preference: it defaults
// off, and an explicit on/off survives a write and reload.
func TestMinimapConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatalf("load: %v", err)
	}
	if app.minimap {
		t.Fatal("minimap defaults on")
	}
	app.setSettingMinimap(true)
	c, err := loadConfig()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !c.Appearance.Minimap {
		t.Fatal("minimap=true did not survive the write")
	}
	body, err := os.ReadFile(filepath.Join(dir, "serow.toml"))
	if err != nil || !strings.Contains(string(body), "minimap = true") {
		t.Fatalf("the config lacks minimap=true: %v\n%s", err, body)
	}
	app.setSettingMinimap(false)
	c, err = loadConfig()
	if err != nil || c.Appearance.Minimap {
		t.Fatalf("minimap=false did not survive the write: %v %+v", err, c.Appearance)
	}
}

// TestSettingsTitleBand pins the hidden title bar's band: it paints the
// settings floor (one color with the page), carries the title, and the
// cards start below it.
func TestSettingsTitleBand(t *testing.T) {
	resetAppState()
	app.settingsPane.Set(0)
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWindowBook()))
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
	// The first card clears the band, the island gap, heading and pad.
	wantTop := bandH + 12 + sz.HairlineW + 72 + sz.HairlineW + 16
	if card := mustFind(t, tr, "Interface card"); card.Y != wantTop {
		t.Errorf("first card top %.1f, want %v", card.Y, wantTop)
	}
}

// TestSettingsTerminalSheetFitsWindow pins the Terminal sheet inside the
// page: the theme list's content used to sit in the page's intrinsic
// height, pushing the card past the bottom pad so the window edge cut it.
// A title band takes its rent without taking the sheet's breathing.
func TestSettingsTerminalScrolls(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	app.settingsPane.Set(1)
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr.SetDark(true)
	pump(tr, 6)
	preview := revealSettings(t, tr, "Theme preview")
	if preview.H <= 0 {
		t.Fatalf("theme preview never surfaced: %v", preview)
	}
	if preview.Y < settingsIslandBodyTop || preview.Y+preview.H > float32(settingsWinH)-11 {
		t.Errorf("theme preview %v not fully inside the page body", preview)
	}
	writePNG(t, "settings-window-terminal-scrolled", tr)
}

// segPlate mirrors the settings package's selected-segment thumb: the
// sunken raise in dark, the paper face in light.
func segPlate(tk theme) style.Color {
	if tk.Dark {
		return tk.Sunken2
	}
	return tk.Surface
}
