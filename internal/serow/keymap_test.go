package serow

// keymap_test.go pins the chord parser, the override/disable resolution,
// the conflict gate, the config round trip and the cheat sheet's
// fidelity to the resolved table.

import (
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/keymap"
)

func TestKeymapConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}

	app.keyEditID = "command_center"
	app.invalidate()
	app.keyEditText.Set("Ctrl+Alt+K")
	app.invalidate()
	app.saveKeyEdit(false)
	if ch, ok := app.keyOf("command_center"); !ok || ch.Key != ui.KeyK || ch.Mods != ui.Ctrl|ui.Alt {
		t.Fatalf("binding did not land: %v %+v", ok, ch)
	}

	// Disable another action.
	app.keyEditID = "close_tab"
	app.invalidate()
	app.keyEditText.Set("")
	app.invalidate()
	app.saveKeyEdit(false)
	if _, ok := app.keyOf("close_tab"); ok {
		t.Fatal("empty binding did not disable close_tab")
	}

	path, _ := configFilePath()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if !strings.Contains(text, "[keymap]") || !strings.Contains(text, `command_center = 'Ctrl+Alt+K'`) {
		t.Errorf("config lost the override:\n%s", text)
	}
	if !strings.Contains(text, `close_tab = ''`) {
		t.Errorf("config lost the disable:\n%s", text)
	}

	// A reload resolves the same table.
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	if ch, ok := app.keyOf("command_center"); !ok || ch.Key != ui.KeyK {
		t.Errorf("reload lost the override: %v %+v", ok, ch)
	}
	if _, ok := app.keyOf("close_tab"); ok {
		t.Error("reload lost the disable")
	}

	// Restoring the shipped chord removes the override from the file.
	app.keyEditID = "command_center"
	app.invalidate()
	app.keyEditText.Set("Cmd+P")
	app.invalidate()
	app.saveKeyEdit(false)
	body, _ = os.ReadFile(path)
	for line := range strings.SplitSeq(string(body), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "command_center") {
			t.Errorf("restoring the default left a stale key: %q\n%s", line, body)
		}
	}
}

func TestKeymapRejectsInvalidAndConflictInEditor(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.keyEditID = "command_center"
	app.invalidate()
	app.keyEditText.Set("Cmd+Banana")
	app.invalidate()
	app.saveKeyEdit(false)
	if app.keyEditErr == "" {
		t.Fatalf("invalid chord was accepted")
	}
	if ch, _ := app.keyOf("command_center"); ch.Key != ui.KeyP {
		t.Error("invalid chord changed the binding")
	}

	app.keyEditText.Set("Ctrl+Shift+Tab") // prev_tab's chord
	app.invalidate()
	app.saveKeyEdit(false)
	if app.keyEditErr == "" {
		t.Fatal("conflicting chord was accepted")
	}
}

func TestKeymapDisabledActionStopsFiring(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	km, errs := keymap.Resolve(map[string]string{"toggle_terminal": ""})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	app.setKeymap(km)
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 6)
	if app.termOpen {
		app.termOpen = false
		app.invalidate()
		pump(tr, 2)
	}
	tr.Key(ui.Ctrl, ui.KeyBackquote)
	pump(tr, 3)
	if app.termOpen {
		t.Fatal("a disabled action still fired")
	}

	// Rebound, the new chord fires and the old one stays dead.
	km, _ = keymap.Resolve(map[string]string{"toggle_terminal": "Ctrl+Alt+T"})
	app.setKeymap(km)
	pump(tr, 2)
	tr.Key(ui.Ctrl, ui.KeyBackquote)
	pump(tr, 2)
	if app.termOpen {
		t.Fatal("the old chord still fired after a rebind")
	}
	tr.Key(ui.Ctrl|ui.Alt, ui.KeyT)
	pump(tr, 4)
	if !app.termOpen {
		t.Fatalf("the rebound chord did not fire: %v", tr.Texts())
	}
}

func TestShortcutSheetShowsResolvedChords(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	km, _ := keymap.Resolve(map[string]string{"command_center": "Ctrl+Alt+K"})
	app.setKeymap(km)
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 6)
	tr.Key(ui.Cmd, ui.KeySlash)
	pump(tr, 3)
	if !app.help.open.Peek() {
		t.Fatal("cheat sheet did not open")
	}
	want := app.keyLabel("command_center")
	if !tr.HasText(want) {
		t.Errorf("cheat sheet lacks the rebound chord %q: %v", want, tr.Texts())
	}
}

func TestEditorBindingsFollowKeymap(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	bs := app.editorBindings()
	if len(bs) != 3 {
		t.Fatalf("editor bindings = %d, want the three editor actions", len(bs))
	}
	byKey := map[ui.Key]editor.Command{}
	for _, b := range bs {
		byKey[b.Key] = b.Command
	}
	if byKey[ui.KeyF12] != editor.GoToDefinition {
		t.Errorf("shipped goto key = %+v", bs)
	}
	km, _ := keymap.Resolve(map[string]string{"go_to_definition": "Ctrl+G"})
	app.setKeymap(km)
	bs = app.editorBindings()
	found := false
	for _, b := range bs {
		if b.Command == editor.GoToDefinition {
			found = b.Key == ui.KeyG && b.Mods == ui.Ctrl
		}
	}
	if !found {
		t.Errorf("goto definition did not follow the keymap: %+v", bs)
	}
	// The two-step hover chord survives as a chord.
	for _, b := range bs {
		if b.Command == editor.ShowHover && (b.Key != ui.KeyK || b.ThenKey != ui.KeyI) {
			t.Errorf("hover chord = %+v", b)
		}
	}
}

// TestSettingsKeyboardRowEditsChord drives the settings row itself: the
// chord button opens the editor, the field takes a new chord, Save
// installs it live and into serow.toml.
func TestSettingsKeyboardRowEditsChord(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.settingsPane.Set(2) // Keyboard
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr.SetDark(true)
	pump(tr, 5)
	clickText(t, tr, app.keyLabel("command_center"))
	pump(tr, 3)
	if !app.keyEditOpen.Peek() {
		t.Fatalf("the chord editor did not open: %v", tr.Texts())
	}
	app.keyEditText.Set("Ctrl+Alt+K")
	app.invalidateSettings()
	pump(tr, 2)
	clickText(t, tr, "Save shortcut")
	pump(tr, 3)
	if app.keyEditOpen.Peek() {
		t.Fatal("the editor stayed open after Save")
	}
	if ch, ok := app.keyOf("command_center"); !ok || ch.Key != ui.KeyK || ch.Mods != ui.Ctrl|ui.Alt {
		t.Fatalf("binding = %v %+v", ok, ch)
	}
	if !tr.HasText(app.keyLabel("command_center")) {
		t.Errorf("the row did not repaint: %v", tr.Texts())
	}
	path, _ := configFilePath()
	body, _ := os.ReadFile(path)
	if !strings.Contains(string(body), `command_center = 'Ctrl+Alt+K'`) {
		t.Errorf("settings did not persist the chord:\n%s", body)
	}
}

func TestShortcutsCatalogIsTranslated(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	i18n.SetLanguage("zh-CN")
	for _, act := range keymap.Catalog {
		if !i18n.Has(act.Label) {
			t.Errorf("action %s label %q has no zh-CN entry", act.ID, act.Label)
		}
		if !i18n.Has(act.Group) {
			t.Errorf("group %q has no zh-CN entry", act.Group)
		}
	}
	if !i18n.Has("Unassigned") {
		t.Error("Unassigned has no zh-CN entry")
	}
}

func TestLanguageSettingSwitchesCatalogAndPersists(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	i18n.SetLanguage("en")
	app.setSettingLanguage("zh-CN")
	if i18n.Language() != "zh-CN" {
		t.Fatalf("language = %q", i18n.Language())
	}
	if got := i18n.T("Settings"); got != "设置" {
		t.Errorf("Settings translated to %q", got)
	}
	if got := i18n.T("nothing carries this key"); got != "nothing carries this key" {
		t.Errorf("unknown key did not fall back: %q", got)
	}
	path, _ := configFilePath()
	body, _ := os.ReadFile(path)
	if !strings.Contains(string(body), `language = 'zh-CN'`) {
		t.Errorf("language not saved:\n%s", body)
	}
	if app.language != "zh-CN" {
		t.Errorf("app.language = %q", app.language)
	}
	// A reload keeps it.
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	if i18n.Language() != "zh-CN" {
		t.Errorf("reload lost the language: %q", i18n.Language())
	}
	app.setSettingLanguage("en")
}
