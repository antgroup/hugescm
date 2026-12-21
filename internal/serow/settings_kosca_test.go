package serow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

func TestSettingsKoscaItemsRender(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	cases := []struct {
		pane int
		want []string
	}{
		{0, []string{"Interface", "Glass", "Code", "Minimap", "Preview"}},
		{1, []string{"Font", "Codepoint Map", "Theme", "Follow System", "Light Theme Optimization", "Theme preview"}},
		{2, []string{"Global", "How bindings work"}},
		{3, []string{"Startup", "Clipboard (OSC 52)", "Program Resume", "Window", "Columns", "Rows", "Profiles"}},
		{4, []string{"About", "Version", "Go runtime"}},
	}
	for _, tc := range cases {
		app.settingsPane.Set(tc.pane)
		tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
		tr.SetDark(true)
		pump(tr, 4)
		for _, w := range tc.want {
			if !tr.HasText(w) {
				t.Errorf("pane %d: %q missing: %v", tc.pane, w, tr.Texts())
			}
		}
	}
}

func TestConfigKoscaFieldsWriteBack(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	path := filepath.Join(dir, "serow.toml")
	body := "# banner\n[appearance]\n# ui voice\nzoom = 100\n\n[terminal]\ncursor = \"beam\"\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	c.Appearance.FollowSystem = false
	c.Appearance.Dark = true
	c.Appearance.Glass = true
	c.Terminal.ClipboardOSC52 = config.OSC52Off
	c.Terminal.ProgramResume = true
	c.Terminal.CodepointMap = []config.CodepointMapEntry{
		{Range: "U+E000-U+E0FF", Family: "Symbols Nerd Font"},
		{Range: "u+1f300", Family: "Emoji"},
	}
	c.Window.Cols = 100
	c.Window.Rows = 28
	if err := saveConfig(c); err != nil {
		t.Fatalf("save: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	for _, want := range []string{
		"# banner", "# ui voice",
		"follow_system = false", "dark = true", "glass = true",
		"clipboard_osc52 = 'off'", "program_resume = true",
		"[[terminal.codepoint_map]]", "range = 'U+E000-U+E0FF'", "family = 'Symbols Nerd Font'",
		"range = 'U+1F300'", "[window]", "cols = 100", "rows = 28",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("write-back missing %q:\n%s", want, got)
		}
	}
	back, err := loadConfig()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if back.Appearance.FollowSystem || !back.Appearance.Dark || !back.Appearance.Glass {
		t.Errorf("appearance = %+v", back.Appearance)
	}
	if back.Terminal.ClipboardOSC52 != config.OSC52Off || !back.Terminal.ProgramResume {
		t.Errorf("terminal flags = %q/%v", back.Terminal.ClipboardOSC52, back.Terminal.ProgramResume)
	}
	if len(back.Terminal.CodepointMap) != 2 || back.Terminal.CodepointMap[0].Range != "U+E000-U+E0FF" ||
		back.Terminal.CodepointMap[1].Range != "U+1F300" || back.Terminal.CodepointMap[1].Family != "Emoji" {
		t.Errorf("codepoint map = %+v", back.Terminal.CodepointMap)
	}
	if back.Window.Cols != 100 || back.Window.Rows != 28 {
		t.Errorf("window = %+v", back.Window)
	}
}

func TestSettingsFollowSystemPinsAppearance(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	if !app.followSystem {
		t.Fatal("default should follow the system")
	}
	app.dark = true
	app.setSettingFollowSystem(false)
	if app.followSystem || !app.fixedDark {
		t.Fatalf("pinned state = follow %v fixedDark %v", app.followSystem, app.fixedDark)
	}
	if !app.pinnedDark() {
		t.Fatal("pinned dark lost")
	}
	// A system-light desktop still paints the pinned dark surface.
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr.SetDark(false)
	pump(tr, 4)
	if got := colorAt(dPixel(tr.Image(), 4, 4)); !pxIs(got, tokens(true).Floor) {
		t.Errorf("pinned dark floor = %v, want %v", got, tokens(true).Floor)
	}
	app.setSettingFollowSystem(true)
	tr2 := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr2.SetDark(false)
	pump(tr2, 4)
	if got := colorAt(dPixel(tr2.Image(), 4, 4)); !pxIs(got, tokens(false).Floor) {
		t.Errorf("restored follow-system floor = %v, want %v", got, tokens(false).Floor)
	}
}

func TestSettingsFollowSystemLiveFlip(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.dark = true
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr.SetDark(true)
	pump(tr, 4)
	app.setSettingFollowSystem(false)
	pump(tr, 4)
	// The desktop turns light; the pinned dark mode holds.
	tr.SetDark(false)
	pump(tr, 4)
	if got := colorAt(dPixel(tr.Image(), 4, 4)); !pxIs(got, tokens(true).Floor) {
		t.Errorf("live pinned dark floor = %v, want %v", got, tokens(true).Floor)
	}
	app.setSettingFollowSystem(true)
	pump(tr, 4)
	if got := colorAt(dPixel(tr.Image(), 4, 4)); !pxIs(got, tokens(false).Floor) {
		t.Errorf("live follow-system floor = %v, want %v", got, tokens(false).Floor)
	}
}

func TestSettingsNewControlWiring(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.settingsPane.Set(3)
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr.SetDark(true)
	pump(tr, 4)
	reveal(t, tr, "Increase Window columns")
	inc, ok := tr.Find("Increase Window columns")
	if !ok {
		t.Fatalf("window columns stepper missing: %v", tr.Texts())
	}
	tr.ClickAt(ui.Point{X: inc.X + inc.W/2, Y: inc.Y + inc.H/2})
	pump(tr, 3)
	if app.windowCols != 121 {
		t.Errorf("windowCols = %d, want 121", app.windowCols)
	}
	if body, err := os.ReadFile(filepath.Join(dir, "serow.toml")); err != nil || !strings.Contains(string(body), "cols = 121") {
		t.Errorf("window columns not persisted: %v\n%s", err, body)
	}

	app.settingsPane.Set(1)
	tr = ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr.SetDark(true)
	pump(tr, 4)
	reveal(t, tr, "Edit codepoint map")
	clickText(t, tr, "Edit codepoint map")
	pump(tr, 4)
	if !tr.HasText("Font Fallback Map") || !app.codeMapOpen.Peek() {
		t.Fatalf("codepoint modal did not open from the row: %v", tr.Texts())
	}
	clickText(t, tr, "Cancel codepoint map edit")
	pump(tr, 4)
	if app.codeMapOpen.Peek() {
		t.Errorf("codepoint modal stayed open")
	}
}

func TestSettingsGlassAndWindowGrid(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.setSettingGlass(true)
	opts := app.windowOptions()
	if !opts.Transparent || opts.Vibrancy != mygo.VibrancyGlass {
		t.Errorf("main window options glass = transparent %v vibrancy %q", opts.Transparent, opts.Vibrancy)
	}
	sopts := app.settingsWindowOptions()
	if !sopts.Transparent || sopts.Vibrancy != mygo.VibrancyGlass {
		t.Errorf("settings window options glass = transparent %v vibrancy %q", sopts.Transparent, sopts.Vibrancy)
	}
	app.surface = surfaceTerminal
	app.setSettingWindowCols(100)
	app.setSettingWindowRows(28)
	topts := app.windowOptions()
	if topts.Width != 100*8+24 || topts.Height != 28*18+56 {
		t.Errorf("terminal window grid size = %dx%d", topts.Width, topts.Height)
	}
}

func TestSettingsClipboardPolicy(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.setSettingClipboardPolicy(config.OSC52Off)
	if got := app.termLook().ClipboardOSC52; got != config.OSC52Off {
		t.Errorf("term look policy = %q", got)
	}
	path, _ := configFilePath()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "clipboard_osc52 = 'off'") {
		t.Errorf("policy not persisted:\n%s", body)
	}
}

func TestSettingsCodepointMapEditor(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.openCodeMapEditor()
	if len(app.codeMapRows) != 1 {
		t.Fatalf("open rows = %d", len(app.codeMapRows))
	}
	app.codeMapRows[0].rangeText.Set("bad-range")
	app.codeMapRows[0].family.Set("Some Font")
	app.saveCodeMapEditor()
	if app.codeMapErr == "" || !app.codeMapOpen.Peek() {
		t.Fatalf("invalid range accepted: err=%q open=%v", app.codeMapErr, app.codeMapOpen.Peek())
	}
	app.codeMapRows[0].rangeText.Set("U+E000-U+E0FF")
	app.addCodeMapRow()
	app.codeMapRows[1].rangeText.Set("U+1F300")
	app.codeMapRows[1].family.Set("Emoji")
	app.saveCodeMapEditor()
	if app.codeMapErr != "" || app.codeMapOpen.Peek() {
		t.Fatalf("save failed: err=%q open=%v", app.codeMapErr, app.codeMapOpen.Peek())
	}
	if len(app.termCodepointMap) != 2 || app.termCodepointMap[0].Family != "Some Font" {
		t.Fatalf("saved map = %+v", app.termCodepointMap)
	}
	back, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Terminal.CodepointMap) != 2 || back.Terminal.CodepointMap[1].Family != "Emoji" {
		t.Errorf("reloaded map = %+v", back.Terminal.CodepointMap)
	}
}

func TestSettingsCodepointMapModal(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.settingsPane.Set(1)
	app.openCodeMapEditor()
	app.codeMapRows[0].rangeText.Set("U+E000-U+E0FF")
	app.codeMapRows[0].family.Set("Symbols Nerd Font")
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr.SetDark(true)
	pump(tr, 6)
	for _, want := range []string{"Font Fallback Map", "Range", "Family", "+ Add mapping", "Cancel", "Save"} {
		if !tr.HasText(want) {
			t.Errorf("codepoint modal missing %q: %v", want, tr.Texts())
		}
	}
	writePNG(t, "settings-window-codemap-editor", tr)
	// Cancel closes and discards.
	clickText(t, tr, "Cancel codepoint map edit")
	pump(tr, 4)
	if app.codeMapOpen.Peek() {
		t.Errorf("cancel left the modal open")
	}
	if len(app.termCodepointMap) != 0 {
		t.Errorf("cancel wrote the map: %+v", app.termCodepointMap)
	}
}

func TestResumeStorePersistPendingAndDrop(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.termProgramResume = true
	s := newResumeStore()
	s.mu.Lock()
	s.records[42] = &resumeRecord{Pid: 42, Time: 100, Argv: []string{"/bin/sh", "-c", "echo hi"}, Cwd: dir, UID: s.uid, Session: "sess-a"}
	s.order = append(s.order, 42)
	s.records[43] = &resumeRecord{Pid: 43, Time: 101, Argv: []string{"vim", "a.go"}, UID: s.uid, Session: "sess-b"}
	s.order = append(s.order, 43)
	s.persistLocked()
	s.mu.Unlock()
	app.mu.Lock()
	app.resume = s
	app.mu.Unlock()
	recs := app.resumePending()
	if len(recs) != 2 {
		t.Fatalf("pending = %+v", recs)
	}
	loaded := newResumeStore()
	loaded.mu.Lock()
	if len(loaded.records) != 2 {
		t.Errorf("reloaded records = %d", len(loaded.records))
	}
	loaded.mu.Unlock()
	app.resumeDrop("sess-a")
	recs = app.resumePending()
	if len(recs) != 1 || recs[0].Pid != 43 {
		t.Errorf("after drop pending = %+v", recs)
	}
	path := filepath.Join(dir, "program-resume.json")
	if _, err := os.Stat(path); err != nil {
		// withConfigFile redirects the config dir; the store lands beside it
		t.Logf("store path %s: %v", path, err)
	}
}

func TestResumeDeliverStoresAndDrops(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	if hostElevated() {
		t.Skip("elevated hosts do not restore programs")
	}
	app.termProgramResume = true
	s := newResumeStore()
	app.mu.Lock()
	app.resume = s
	app.mu.Unlock()
	read := crosswords.ProgramResumeRead{
		Verdict: crosswords.ProgramResumeAccept,
		Report: crosswords.ProgramResumeReport{
			Pid: int64(os.Getpid()), Time: time.Now().Unix(), Argv: []string{"sh", "-c", "echo hi"}, Cwd: dir,
		},
	}
	app.resumeDeliver("sess-a", read)
	recs := app.resumePending()
	if len(recs) != 1 || recs[0].Pid != int64(os.Getpid()) || len(recs[0].Argv) != 3 {
		t.Fatalf("delivered records = %+v", recs)
	}
	// A clear drops the owning session's record.
	clearRec := crosswords.ProgramResumeRead{
		Verdict: crosswords.ProgramResumeAccept,
		Report:  crosswords.ProgramResumeReport{Pid: int64(os.Getpid()), Time: time.Now().Unix(), Clear: true},
	}
	app.resumeDeliver("sess-a", clearRec)
	if got := app.resumePending(); len(got) != 0 {
		t.Fatalf("clear left records: %+v", got)
	}
}

func TestResumeRestoreTabsAndWorkbench(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.termProgramResume = true
	s := newResumeStore()
	s.mu.Lock()
	s.records[77] = &resumeRecord{Pid: 77, Time: 11, Argv: []string{"vim", "a.go"}, Cwd: dir, UID: s.uid}
	s.order = append(s.order, 77)
	s.mu.Unlock()
	app.mu.Lock()
	app.resume = s
	app.mu.Unlock()
	app.termTabSet = []*termTabState{{label: "Terminal 1"}}
	app.termTabSeq = 1
	app.appendResumeTabs()
	if len(app.termTabSet) != 2 || app.termTabSet[1].root == nil || app.termTabSet[1].root.resume == nil ||
		app.termTabSet[1].root.resume.Pid != 77 {
		t.Fatalf("resume tabs = %+v", app.termTabSet)
	}
	// The workbench parks records as terminal-panel leaves.
	app.termTabSet = nil
	app.termRoot, app.termFloats = nil, nil
	app.restoreWorkbenchResumes()
	if app.termRoot == nil || len(termLeaves(app.termRoot)) != 1 || termLeaves(app.termRoot)[0].resume == nil {
		t.Fatalf("workbench resume tree = %+v", app.termRoot)
	}
}

func TestResumeSpawnHelper(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.termProgramResume = true
	token := app.resumeToken()
	if hostElevated() {
		if token != "" {
			t.Errorf("elevated host minted token %q", token)
		}
	} else if len(token) < 22 {
		t.Errorf("token too short: %q", token)
	}
	rec := resumeRecord{Pid: 99, Time: 7, Argv: []string{"/bin/echo", "resumed"}, Cwd: dir, UID: os.Getuid()}
	sp := app.termSpawnSpec()
	line, err := app.prepareResumeSpawn(&sp, rec)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if strings.TrimSpace(line) == "" {
		t.Fatalf("prepare produced no reader line: %+v", sp)
	}
	if sp.Dir != dir {
		t.Errorf("cwd = %q, want %q", sp.Dir, dir)
	}
	var hasFile bool
	for _, e := range sp.Env {
		if strings.HasPrefix(e, "OSC7577_RESUME_FILE=") {
			hasFile = true
		}
	}
	if !hasFile {
		t.Errorf("env missing resume file: %v", sp.Env)
	}
	_ = term.Look{}
}

func TestSettingsScrollSurvivesControlChange(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.settingsPane.Set(1)
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr.SetDark(true)
	pump(tr, 6)
	before := reveal(t, tr, "Theme preview")
	if before.Y < settingsIslandBodyTop {
		t.Fatalf("theme preview never scrolled into the body: %v", before)
	}
	// A control change remounts the page; the card stack must hold
	// where the user left it instead of jumping back to the head.
	app.setSettingProgramResume(!app.termProgramResume)
	pump(tr, 6)
	after, ok := tr.Find("Theme preview")
	if !ok || after.Y < settingsIslandBodyTop || after.Y+after.H > float32(settingsWinH)-11 {
		t.Errorf("scroll jumped after a control change: preview %v (was %v)", after, before)
	}
	// Switching sections opens the new one at its head.
	clickText(t, tr, "Settings section Appearance")
	pump(tr, 6)
	card := mustFind(t, tr, "Interface card")
	if card.Y != settingsIslandBodyTop+16 {
		t.Errorf("appearance opened scrolled: first card y=%.1f, want %d", card.Y, settingsIslandBodyTop+16)
	}
}
