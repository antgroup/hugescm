package keymap

// keymap.go is the configurable keyboard map: the catalog of actions the
// workbench and its forms register, the chord parser and printer behind
// the config's [keymap] table, and the resolution that turns a user's
// overrides into the bindings a frame registers. The cheat sheet reads
// the same table, so what it lists is what the keys do.

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// Action is one rebindable verb.
type Action struct {
	// ID is the config key under [keymap]; flat snake_case so a plain
	// TOML key stays plain (a dotted one would read as a nested table).
	ID string
	// Label is the action's English name, translated at paint time.
	Label string
	// Group places the row in the cheat sheet and the settings pane.
	Group string
	// Default is the shipped chord. "" means the action has no key.
	Default string
	// Scopes are the forms that register the action; two actions may
	// share a chord when no scope holds both (Ctrl+Tab cycles file tabs
	// in the workbench and terminal tabs in the terminal form).
	Scopes []string
	// Editor marks a verb the code editor owns: its binding rides
	// editor.State.Bindings instead of a window shortcut.
	Editor bool
}

// key scopes
const (
	ScopeWorkbench = "workbench"
	ScopeTerminal  = "terminal"
	ScopeEditor    = "editor"
)

// Cheat-sheet group names, in reading order.
const (
	GroupGlobal   = "Global"
	GroupFiles    = "Files and tabs"
	GroupEditor   = "Editor"
	GroupTerminal = "Terminal"
)

// Catalog is the catalog, grouped by the surface it acts on. Adding a
// verb here is what makes it configurable; registering it still lives at
// the surface that owns it.
var Catalog = []Action{
	{ID: "command_center", Label: "Command Center", Group: GroupGlobal, Default: "Cmd+P", Scopes: []string{ScopeWorkbench}},
	{ID: "command_palette", Label: "Command palette", Group: GroupGlobal, Default: "Cmd+Shift+P", Scopes: []string{ScopeWorkbench}},
	{ID: "search", Label: "Search the worktree", Group: GroupGlobal, Default: "Cmd+Shift+F", Scopes: []string{ScopeWorkbench}},
	{ID: "go_to_symbol", Label: "Go to symbol", Group: GroupGlobal, Default: "Cmd+Shift+O", Scopes: []string{ScopeWorkbench}},
	{ID: "workspace_symbols", Label: "Workspace symbols", Group: GroupGlobal, Default: "Cmd+T", Scopes: []string{ScopeWorkbench}},
	{ID: "shortcuts", Label: "Keyboard shortcuts", Group: GroupGlobal, Default: "Cmd+/", Scopes: []string{ScopeWorkbench, ScopeTerminal, ScopeEditor}},
	{ID: "settings", Label: "Settings", Group: GroupGlobal, Default: "Cmd+,", Scopes: []string{ScopeWorkbench}},
	{ID: "toggle_terminal", Label: "Toggle terminal panel", Group: GroupGlobal, Default: "Ctrl+`", Scopes: []string{ScopeWorkbench}},
	{ID: "new_window", Label: "New window", Group: GroupGlobal, Default: "Cmd+Shift+N", Scopes: []string{ScopeWorkbench}},

	{ID: "save", Label: "Save the active editor", Group: GroupFiles, Default: "Cmd+S", Scopes: []string{ScopeWorkbench, ScopeEditor}},
	{ID: "close_tab", Label: "Close the active file tab", Group: GroupFiles, Default: "Cmd+W", Scopes: []string{ScopeWorkbench, ScopeEditor}},
	{ID: "next_tab", Label: "Next file tab", Group: GroupFiles, Default: "Ctrl+Tab", Scopes: []string{ScopeWorkbench}},
	{ID: "prev_tab", Label: "Previous file tab", Group: GroupFiles, Default: "Ctrl+Shift+Tab", Scopes: []string{ScopeWorkbench}},
	{ID: "nav_back", Label: "Navigate back", Group: GroupFiles, Default: "Ctrl+-", Scopes: []string{ScopeWorkbench}},
	{ID: "nav_forward", Label: "Navigate forward", Group: GroupFiles, Default: "Ctrl+Shift+-", Scopes: []string{ScopeWorkbench}},

	{ID: "go_to_definition", Label: "Go to definition", Group: GroupEditor, Default: "F12", Scopes: []string{ScopeWorkbench, ScopeEditor}, Editor: true},
	{ID: "editor_hover", Label: "Hover", Group: GroupEditor, Default: "Cmd+K Cmd+I", Scopes: []string{ScopeWorkbench, ScopeEditor}, Editor: true},
	{ID: "completion", Label: "Completion", Group: GroupEditor, Default: "Ctrl+Space", Scopes: []string{ScopeWorkbench, ScopeEditor}, Editor: true},
	{ID: "find_references", Label: "Find references", Group: GroupEditor, Default: "Shift+F12", Scopes: []string{ScopeWorkbench, ScopeEditor}},
	{ID: "format_document", Label: "Format document", Group: GroupEditor, Default: "Shift+Alt+F", Scopes: []string{ScopeWorkbench, ScopeEditor}},
	{ID: "code_actions", Label: "Code actions", Group: GroupEditor, Default: "Cmd+.", Scopes: []string{ScopeWorkbench, ScopeEditor}},
	{ID: "rename_symbol", Label: "Rename symbol", Group: GroupEditor, Default: "F2", Scopes: []string{ScopeWorkbench, ScopeEditor}},
	{ID: "toggle_preview", Label: "Toggle the rendered preview", Group: GroupEditor, Default: "Cmd+Shift+V", Scopes: []string{ScopeWorkbench, ScopeEditor}},

	{ID: "new_terminal_tab", Label: "New terminal tab", Group: GroupTerminal, Default: "Cmd+Shift+T", Scopes: []string{ScopeTerminal}},
	{ID: "term_next_tab", Label: "Next terminal tab", Group: GroupTerminal, Default: "Ctrl+Tab", Scopes: []string{ScopeTerminal}},
	{ID: "term_prev_tab", Label: "Previous terminal tab", Group: GroupTerminal, Default: "Ctrl+Shift+Tab", Scopes: []string{ScopeTerminal}},
	{ID: "split_right", Label: "Split right", Group: GroupTerminal, Default: "Cmd+Shift+D", Scopes: []string{ScopeWorkbench, ScopeTerminal}},
	{ID: "split_down", Label: "Split down", Group: GroupTerminal, Default: "Cmd+Shift+E", Scopes: []string{ScopeWorkbench, ScopeTerminal}},
	{ID: "close_pane", Label: "Close the focused pane", Group: GroupTerminal, Default: "Cmd+Shift+W", Scopes: []string{ScopeWorkbench, ScopeTerminal}},
	{ID: "float_pane", Label: "Float the focused pane", Group: GroupTerminal, Default: "Cmd+Ctrl+Enter", Scopes: []string{ScopeWorkbench, ScopeTerminal}},
	{ID: "zoom_pane", Label: "Zoom Pane", Group: GroupTerminal, Default: "Cmd+Shift+Enter", Scopes: []string{ScopeWorkbench, ScopeTerminal}},
	{ID: "focus_left", Label: "Move pane focus left", Group: GroupTerminal, Default: "Cmd+Alt+Left", Scopes: []string{ScopeWorkbench, ScopeTerminal}},
	{ID: "focus_right", Label: "Move pane focus right", Group: GroupTerminal, Default: "Cmd+Alt+Right", Scopes: []string{ScopeWorkbench, ScopeTerminal}},
	{ID: "focus_up", Label: "Move pane focus up", Group: GroupTerminal, Default: "Cmd+Alt+Up", Scopes: []string{ScopeWorkbench, ScopeTerminal}},
	{ID: "focus_down", Label: "Move pane focus down", Group: GroupTerminal, Default: "Cmd+Alt+Down", Scopes: []string{ScopeWorkbench, ScopeTerminal}},
	{ID: "terminal_search", Label: "Find in the terminal", Group: GroupTerminal, Default: "Cmd+Shift+F", Scopes: []string{ScopeTerminal}},
	{ID: "term_prev_command", Label: "Scroll to previous command", Group: GroupTerminal, Default: "Cmd+Shift+Up", Scopes: []string{ScopeWorkbench, ScopeTerminal}},
	{ID: "term_next_command", Label: "Scroll to next command", Group: GroupTerminal, Default: "Cmd+Shift+Down", Scopes: []string{ScopeWorkbench, ScopeTerminal}},
}

// ByID returns the catalog entry.
func ByID(id string) (Action, bool) {
	for _, a := range Catalog {
		if a.ID == id {
			return a, true
		}
	}
	return Action{}, false
}

// Chord is one resolved binding: a key press, or a two-step chord
// (the editor's Cmd+K Cmd+I).
type Chord struct {
	Mods     ui.Modifiers
	Key      ui.Key
	ThenMods ui.Modifiers
	ThenKey  ui.Key
}

// HasSecond reports a two-step chord.
func (ch Chord) HasSecond() bool { return ch.ThenKey != 0 }

// entry is one action's resolved state.
type entry struct {
	chord   Chord // zero = the action is disabled
	enabled bool
}

// Table is an immutable resolved snapshot; a config change swaps
// the pointer so frames never read a half-built map.
type Table struct {
	entries map[string]entry
	// configured keeps the user's raw words for the settings pane.
	configured map[string]string
}

// Default resolves the shipped catalog.
func Default() *Table {
	t := &Table{entries: make(map[string]entry, len(Catalog)), configured: map[string]string{}}
	for _, a := range Catalog {
		ch, err := ParseChord(a.Default)
		if err != nil {
			panic("serow: bad default chord for " + a.ID + ": " + err.Error())
		}
		t.entries[a.ID] = entry{chord: ch, enabled: true}
	}
	return t
}

// Resolve applies the user's [keymap] words over the defaults. An
// empty word disables the action; a bad word keeps the default and is
// reported through the returned errors (the caller logs them).
func Resolve(overrides map[string]string) (*Table, []error) {
	t := Default()
	var errs []error
	for id, word := range overrides {
		a, ok := ByID(id)
		if !ok {
			errs = append(errs, fmt.Errorf("unknown keymap action %q", id))
			continue
		}
		t.configured[id] = word
		if strings.TrimSpace(word) == "" {
			if a.Editor {
				// The editor's own defaults are not ours to remove; an
				// empty word leaves the shipped chord in place.
				continue
			}
			t.entries[id] = entry{}
			continue
		}
		ch, err := ParseChord(word)
		if err != nil {
			errs = append(errs, fmt.Errorf("keymap %s: %w", id, err))
			continue
		}
		if ch.HasSecond() && !a.Editor {
			errs = append(errs, fmt.Errorf("keymap %s: two-step chords are editor-only", id))
			continue
		}
		t.entries[id] = entry{chord: ch, enabled: true}
	}
	errs = append(errs, conflicts(t)...)
	return t, errs
}

// conflicts lists two enabled actions that share a chord in a
// scope both use; the later catalog entry is reported.
func conflicts(t *Table) []error {
	var errs []error
	for i, a := range Catalog {
		ea := t.entries[a.ID]
		if !ea.enabled {
			continue
		}
		for _, b := range Catalog[:i] {
			eb := t.entries[b.ID]
			if !eb.enabled || !chordsEqual(ea.chord, eb.chord) {
				continue
			}
			if !scopesOverlap(a.Scopes, b.Scopes) {
				continue
			}
			errs = append(errs, fmt.Errorf("keymap: %s and %s share %s", a.ID, b.ID, ea.chord.String()))
		}
	}
	return errs
}

// scopesOverlap reports a form that registers both actions.
func scopesOverlap(a, b []string) bool {
	for _, x := range a {
		if slices.Contains(b, x) {
			return true
		}
	}
	return false
}

// chordsEqual compares every part, including the chord's second step.
func chordsEqual(a, b Chord) bool {
	return a.Mods == b.Mods && a.Key == b.Key && a.ThenMods == b.ThenMods && a.ThenKey == b.ThenKey
}

// ParseChord reads a chord such as "Cmd+Shift+P" or the editor's
// "Cmd+K Cmd+I". Modifier words are case-insensitive; the key may be a
// letter, a digit, F1–F12, a named key, or its literal punctuation.
func ParseChord(word string) (Chord, error) {
	steps := strings.Fields(strings.TrimSpace(word))
	switch len(steps) {
	case 0:
		return Chord{}, errors.New("empty chord")
	case 1:
		mods, key, err := parseKeyStep(steps[0])
		return Chord{Mods: mods, Key: key}, err
	case 2:
		m1, k1, err := parseKeyStep(steps[0])
		if err != nil {
			return Chord{}, err
		}
		m2, k2, err := parseKeyStep(steps[1])
		if err != nil {
			return Chord{}, err
		}
		return Chord{Mods: m1, Key: k1, ThenMods: m2, ThenKey: k2}, nil
	default:
		return Chord{}, errors.New("a chord holds at most two steps")
	}
}

// parseKeyStep reads one "Mod+Mod+Key" step.
func parseKeyStep(step string) (ui.Modifiers, ui.Key, error) {
	tokens := strings.Split(step, "+")
	if len(tokens) == 0 {
		return 0, 0, errors.New("empty chord")
	}
	var mods ui.Modifiers
	for _, tok := range tokens[:len(tokens)-1] {
		m, ok := keyModifier(tok)
		if !ok {
			return 0, 0, fmt.Errorf("unknown modifier %q", tok)
		}
		mods |= m
	}
	keyWord := tokens[len(tokens)-1]
	key, ok := keyByName(keyWord)
	if !ok {
		return 0, 0, fmt.Errorf("unknown key %q", keyWord)
	}
	return mods, key, nil
}

// keyModifier maps a config word to its modifier. "Cmd" is the platform's
// shortcut modifier (Command on macOS, Control elsewhere).
func keyModifier(word string) (ui.Modifiers, bool) {
	switch strings.ToLower(word) {
	case "cmd", "command", "mod":
		return ui.Cmd, true
	case "ctrl", "control":
		return ui.Ctrl, true
	case "shift":
		return ui.Shift, true
	case "alt", "option", "opt":
		return ui.Alt, true
	case "super", "meta", "win", "windows":
		return ui.Super, true
	}
	return 0, false
}

// namedKeys maps spelled keys to mygo's constants.
var namedKeys = map[string]ui.Key{
	"enter":        ui.KeyEnter,
	"return":       ui.KeyEnter,
	"esc":          ui.KeyEscape,
	"escape":       ui.KeyEscape,
	"tab":          ui.KeyTab,
	"space":        ui.KeySpace,
	"backspace":    ui.KeyBackspace,
	"delete":       ui.KeyDelete,
	"del":          ui.KeyDelete,
	"insert":       ui.KeyInsert,
	"ins":          ui.KeyInsert,
	"home":         ui.KeyHome,
	"end":          ui.KeyEnd,
	"pageup":       ui.KeyPageUp,
	"pgup":         ui.KeyPageUp,
	"pagedown":     ui.KeyPageDown,
	"pgdn":         ui.KeyPageDown,
	"left":         ui.KeyLeft,
	"right":        ui.KeyRight,
	"up":           ui.KeyUp,
	"down":         ui.KeyDown,
	"backquote":    ui.KeyBackquote,
	"minus":        ui.KeyMinus,
	"equal":        ui.KeyEqual,
	"equals":       ui.KeyEqual,
	"comma":        ui.KeyComma,
	"period":       ui.KeyPeriod,
	"dot":          ui.KeyPeriod,
	"slash":        ui.KeySlash,
	"semicolon":    ui.KeySemicolon,
	"quote":        ui.KeyQuote,
	"bracketleft":  ui.KeyBracketLeft,
	"bracketright": ui.KeyBracketRight,
	"backslash":    ui.KeyBackslash,
}

// keyByName resolves a key word.
func keyByName(word string) (ui.Key, bool) {
	w := strings.ToLower(word)
	if k, ok := namedKeys[w]; ok {
		return k, true
	}
	if k, ok := letterOrDigitKey(w); ok {
		return k, true
	}
	if k, ok := functionKey(w); ok {
		return k, true
	}
	return punctuationKey(word)
}

// letterOrDigitKey resolves a bare a–z or 0–9.
func letterOrDigitKey(w string) (ui.Key, bool) {
	if len(w) != 1 {
		return 0, false
	}
	switch c := w[0]; {
	case c >= 'a' && c <= 'z':
		return ui.KeyA + ui.Key(int(c-'a')), true
	case c >= '0' && c <= '9':
		return ui.Key0 + ui.Key(int(c-'0')), true
	}
	return 0, false
}

// functionKey resolves f1–f12; the named table covers the rest.
func functionKey(w string) (ui.Key, bool) {
	if len(w) < 2 || w[0] != 'f' {
		return 0, false
	}
	var n int
	if _, err := fmt.Sscanf(w[1:], "%d", &n); err != nil || n < 1 || n > 12 {
		return 0, false
	}
	return ui.KeyF1 + ui.Key(n-1), true
}

// punctuationKey resolves literal punctuation words.
func punctuationKey(word string) (ui.Key, bool) {
	switch word {
	case "`":
		return ui.KeyBackquote, true
	case "-":
		return ui.KeyMinus, true
	case "=":
		return ui.KeyEqual, true
	case ",":
		return ui.KeyComma, true
	case ".":
		return ui.KeyPeriod, true
	case "/":
		return ui.KeySlash, true
	case ";":
		return ui.KeySemicolon, true
	case "'":
		return ui.KeyQuote, true
	case "[":
		return ui.KeyBracketLeft, true
	case "]":
		return ui.KeyBracketRight, true
	case "\\":
		return ui.KeyBackslash, true
	}
	return 0, false
}

// keyNames is the display spelling of the printable/named keys.
var keyNames = map[ui.Key]string{
	ui.KeyEnter:        "Enter",
	ui.KeyEscape:       "Esc",
	ui.KeyTab:          "Tab",
	ui.KeySpace:        "Space",
	ui.KeyBackspace:    "Backspace",
	ui.KeyDelete:       "Delete",
	ui.KeyInsert:       "Insert",
	ui.KeyHome:         "Home",
	ui.KeyEnd:          "End",
	ui.KeyPageUp:       "PgUp",
	ui.KeyPageDown:     "PgDn",
	ui.KeyLeft:         "←",
	ui.KeyRight:        "→",
	ui.KeyUp:           "↑",
	ui.KeyDown:         "↓",
	ui.KeyBackquote:    "`",
	ui.KeyMinus:        "-",
	ui.KeyEqual:        "=",
	ui.KeyComma:        ",",
	ui.KeyPeriod:       ".",
	ui.KeySlash:        "/",
	ui.KeySemicolon:    ";",
	ui.KeyQuote:        "'",
	ui.KeyBracketLeft:  "[",
	ui.KeyBracketRight: "]",
	ui.KeyBackslash:    "\\",
}

// String prints a chord the cheat sheet and settings rows show.
func (ch Chord) String() string {
	s := keyStepString(ch.Mods, ch.Key)
	if ch.HasSecond() {
		s += " " + keyStepString(ch.ThenMods, ch.ThenKey)
	}
	return s
}

// keyStepString prints one step with the platform's modifier words.
func keyStepString(mods ui.Modifiers, key ui.Key) string {
	name := keyDisplayName(key)
	if runtime.GOOS == "darwin" {
		var b strings.Builder
		if mods&ui.Ctrl != 0 {
			b.WriteString("⌃")
		}
		if mods&ui.Alt != 0 {
			b.WriteString("⌥")
		}
		if mods&ui.Shift != 0 {
			b.WriteString("⇧")
		}
		if mods&ui.Super != 0 {
			b.WriteString("⌘")
		}
		b.WriteString(name)
		return b.String()
	}
	parts := make([]string, 0, 4)
	if mods&ui.Cmd != 0 {
		// On the PC ui.Cmd is Control; print it once.
		parts = append(parts, "Ctrl")
	}
	if mods&ui.Ctrl != 0 && ui.Cmd != ui.Ctrl {
		parts = append(parts, "Ctrl")
	}
	if mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	if mods&ui.Super != 0 && ui.Cmd != ui.Super {
		parts = append(parts, "Super")
	}
	parts = append(parts, name)
	return strings.Join(parts, "+")
}

// keyDisplayName spells the key.
func keyDisplayName(k ui.Key) string {
	if n, ok := keyNames[k]; ok {
		return n
	}
	switch {
	case k >= ui.KeyA && k <= ui.KeyZ:
		return string(rune('A' + int(k-ui.KeyA)))
	case k >= ui.Key0 && k <= ui.Key9:
		return string(rune('0' + int(k-ui.Key0)))
	case k >= ui.KeyF1 && k <= ui.KeyF12:
		return fmt.Sprintf("F%d", int(k-ui.KeyF1)+1)
	}
	return "?"
}

// ChordsEqualConfig compares chords through their printed form so a
// config word and its canonical spelling are one binding.
func ChordsEqualConfig(word, canonical string) bool {
	a, err := ParseChord(word)
	if err != nil {
		return false
	}
	b, err := ParseChord(canonical)
	return err == nil && chordsEqual(a, b)
}

// Chord answers one action's binding; a disabled action reports false.
func (t *Table) Chord(id string) (Chord, bool) {
	e, ok := t.entries[id]
	return e.chord, ok && e.enabled
}

// EditorBindings returns the editor-owned actions as mygo bindings. A
// disabled action keeps its default (the editor falls back to its own
// command, not a hole), because the editor's defaults are not the
// workbench's to remove.
func EditorBindings(t *Table) []editor.Binding {
	var out []editor.Binding
	for _, act := range Catalog {
		if !act.Editor {
			continue
		}
		var cmd editor.Command
		switch act.ID {
		case "go_to_definition":
			cmd = editor.GoToDefinition
		case "editor_hover":
			cmd = editor.ShowHover
		case "completion":
			cmd = editor.ShowCompletions
		default:
			continue
		}
		ch, ok := t.Chord(act.ID)
		if !ok {
			ch, _ = ParseChord(act.Default)
		}
		out = append(out, editor.Binding{
			Mods: ch.Mods, Key: ch.Key,
			ThenMods: ch.ThenMods, ThenKey: ch.ThenKey,
			Command: cmd,
		})
	}
	return out
}
