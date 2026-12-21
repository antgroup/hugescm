package serow

// config.go loads and saves the user preferences.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/serow/fsutil"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/keymap"
	toml "github.com/pelletier/go-toml/v2"
)

// config type aliases
type (
	Config            = config.Config
	AppearanceConfig  = config.AppearanceConfig
	FontPt            = config.FontPt
	ProfileConfig     = config.ProfileConfig
	TerminalOptions   = config.TerminalOptions
	WindowConfig      = config.WindowConfig
	CodepointMapEntry = config.CodepointMapEntry
	UIPt              = config.UIPt
	CodePt            = config.CodePt
)

// configSample is what first run writes. Its values are the defaults
// the app also applies when the file is missing or unreadable.
const configSample = `# Serow user preferences. Written once with the defaults;
# delete the file to regenerate it.
#
# Appearance changes reach the shells already running; the spawn policy
# (shell, cwd, scrollback, profiles) applies to the next shell — the
# settings window's "Restart shell" applies it now.

[appearance]
# "" = the system's own family; any installed family name otherwise.
ui_font = ""
code_font = ""
# "auto" follows the system locale; "en" and "zh-CN" pin a language.
language = "auto"
# Apple HIG rungs: 10 | 11 | 12 | 13 | 15 | 17 (Body 13 is the default).
# A hand-edited number snaps to the nearest rung.
ui_size = 13
# The code voice in points, 8–32; free, not on the HIG ladder.
code_size = 11
# 100 = the designed size; 75..200 in 5% steps. Zoom scales the whole
# window (text, icons, geometry) together.
zoom = 100
# Keep the process readout (CPU · memory) in the status bar's far edge.
process_readout = true
# Show the code minimap beside the editor.
minimap = false
# Follow the system light/dark appearance; false pins the mode below.
follow_system = true
# The pinned dark/light mode while follow_system is false.
# dark = false
# Show the window material behind translucent surfaces.
# glass = false

[terminal]
# beam | block | underline — the cursor shape the shells start with;
# a change reaches the shells that are already running.
cursor = "beam"
# The cursor blinks (renderer-paced; false keeps it steady).
blink = false
# A theme name from themes/*.toml; "default" follows the window's
# light/dark appearance.
theme = "default"
# 8–32 — the shell's font size in points.
font_size = 11
# "" = the platform's monospace stack; any installed monospace family
# otherwise.
font_family = ""
# 1.0 = the font's natural line height; up to 2.0 adds inter-line
# breathing below each line.
line_height = 1.0
# Programming ligatures (liga/calt) on families that ship them.
ligatures = false
# Bold cells: "" = Auto (weight only), "bright" = bump named 0–7 to
# 8–15, or a #rgb/#rrggbb fixed ink.
bold_color = ""
# History lines: 0 = unlimited, negative/unset = 10000.
scrollback = 10000
# Remember the --terminal window's tabs, split layout and displays
# across launches (terminal-session.json beside session.json).
remember_sessions = false
# The light-theme contrast pass; false bakes every theme raw.
light_opt = true
# The executable a new shell runs; "" = $SHELL.
shell = ""
# "" / "repo" = the repository root, "home" = $HOME, "inherit" = the
# launch directory, anything else a literal path.
cwd = ""
# The default profile's name; "" = the first profile.
default_profile = ""
# Where a split terminal starts: "" / "inherited" = the current
# directory, "initial" = the shell's start directory, "repo" = repository
# root.
split_cwd = ""
# OSC 52 / 5522 clipboard policy: off | read | write (default) | rw.
clipboard_osc52 = "write"
# Restore programs that reported over OSC 7577 at the next launch.
program_resume = false

# Font fallback overrides: [[terminal.codepoint_map]] range = "U+E000-U+E0FF"
# maps to a family tried before the automatic fallback.

# With no [[terminal.profiles]], the installed shells are discovered at
# launch (zsh/bash/fish/sh; on Windows PowerShell/cmd, Git Bash and WSL
# distributions). The list becomes authoritative once saved here.

# Terminal form startup grid; omitted = 120x30.
# [window]
# cols = 120
# rows = 30

# Named shell presets, uncomment to add one:
# [[terminal.profiles]]
# name = "Zsh"
# shell = "/bin/zsh"
# args = ["-l"]
# cwd = "home"
# env = ["EDITOR=vim"]
# icon = "terminal"
# color = "#5FD38D"

# Keyboard overrides. Action ids are the ones the settings window's
# Keyboard pane lists; an empty value disables the action. Modifiers are
# Cmd (the platform's shortcut key), Ctrl, Shift and Alt; the key is a
# letter, digit, F1–F12, a name (tab, space, left, minus, comma, slash,
# backquote…) or its literal punctuation.
#
# [keymap]
# command_center = "Cmd+P"
# toggle_terminal = "Ctrl+backquote"
# close_tab = ""
`

// configWriteMu serializes the whole read-patch-write cycle. Settings
// snapshot the config under App.mu and then patch the file here; without
// this lock two writers could read the same base and drop each other's
// changes.
var configWriteMu sync.Mutex

// seedProfiles discovers the installed shells when a config names none.
// A variable so tests that assert exact profile sets can turn it off.
var seedProfiles = config.SeedProfiles

// loadConfig reads the preferences, falling back to defaults.
func loadConfig() (Config, error) {
	path, err := configFilePath()
	if err != nil {
		return seededConfig(config.Default()), err
	}
	body, err := os.ReadFile(path)
	migrated := false
	if err != nil && os.IsNotExist(err) {
		for _, legacy := range legacyConfigPaths(path) {
			if old, lerr := os.ReadFile(legacy); lerr == nil {
				body, err, migrated = old, nil, true
				break
			}
		}
	}
	if err != nil {
		if !os.IsNotExist(err) {
			return seededConfig(config.Default()), err
		}
		if mkErr := os.MkdirAll(filepath.Dir(path), 0o755); mkErr == nil {
			configWriteMu.Lock()
			_ = writeConfigFile(path, []byte(configSample))
			configWriteMu.Unlock()
		}
		return seededConfig(config.Default()), nil
	}
	if migrated {
		if mkErr := os.MkdirAll(filepath.Dir(path), 0o755); mkErr == nil {
			configWriteMu.Lock()
			_ = writeConfigFile(path, body)
			configWriteMu.Unlock()
		}
	}
	// Start from the shipped defaults so a partial file keeps them for
	// every key it never spells.
	c := config.Default()
	if err := toml.Unmarshal(body, &c); err != nil {
		return seededConfig(config.Default()), err
	}
	config.Normalize(&c)
	// No [[terminal.profiles]] on disk: discover the installed shells so
	// the terminal has a profile set to pick from (kosca's first-run seed).
	// An explicit list is authoritative and never merged.
	seedProfiles(&c)
	return c, nil
}

// seededConfig applies the first-run profile discovery to a fallback.
func seededConfig(c Config) Config {
	seedProfiles(&c)
	return c
}

// loadConfig applies the file's preferences to the app's scalars.
func (a *App) loadConfig() error {
	c, err := loadConfig()
	if err != nil {
		// The GUI defaults ride out the breakage; the error still
		// surfaces to main's log line.
		c = config.Default()
	}
	a.mu.Lock()
	a.termCursor, a.termCursorBlink, a.termTheme = c.Terminal.Cursor, c.Terminal.Blink, c.Terminal.Theme
	a.termFontPt = int(c.Terminal.FontSize)
	a.termFontFamily, a.termLineHeight, a.termLigatures = c.Terminal.FontFamily, c.Terminal.LineHeight, c.Terminal.Ligatures
	a.ensureSettingsSignals()
	a.termBoldColor.Set(c.Terminal.BoldColor)
	a.termScrollback, a.termShell, a.termCWD = c.Terminal.Scrollback, c.Terminal.Shell, c.Terminal.CWD
	a.termSplitCWD = c.Terminal.SplitCWD
	a.termRememberSessions = c.Terminal.RememberSessions
	a.termDefaultProfile = c.Terminal.DefaultProfile
	a.uiFont, a.codeFont = c.Appearance.UIFont, c.Appearance.CodeFont
	a.uiSize, a.codeSize = config.ClampUIPt(c.Appearance.UISize), config.ClampCodePt(c.Appearance.CodeSize)
	a.zoomPct = config.ClampZoom(c.Appearance.Zoom)
	a.language = config.NormalizeLanguage(c.Appearance.Language)
	a.processReadout = c.Appearance.ProcessReadout
	a.minimap = c.Appearance.Minimap
	a.followSystem = c.Appearance.FollowSystem
	a.fixedDark = c.Appearance.Dark
	a.glassOn = c.Appearance.Glass
	a.termClipboardPolicy = config.NormalizeClipboardOSC52(c.Terminal.ClipboardOSC52)
	a.termProgramResume = c.Terminal.ProgramResume
	a.termCodepointMap = append([]CodepointMapEntry(nil), c.Terminal.CodepointMap...)
	a.windowCols, a.windowRows = c.Window.Cols, c.Window.Rows
	a.cfg = c // the settings' write-back base: marshal-whole keeps every table
	a.mu.Unlock()
	// The keymap and the catalog are global to the process; resolve them
	// once here. Bad chords keep their defaults and surface in the log.
	km, keyErrs := keymap.Resolve(c.Keymap)
	a.setKeymap(km)
	if len(keyErrs) > 0 {
		debugLog("keymap: %v", errors.Join(keyErrs...))
	}
	i18n.SetLanguage(a.language)
	a.applyAppearance()
	return err
}

// saveConfig writes the preferences back to serow.toml. Scalar values
// are patched in place so hand-written comments, blank lines and unknown
// keys survive the write; the [[terminal.profiles]] region is re-rendered
// only when the profile set actually changed. A missing file gets the
// canonical marshaled form.
func saveConfig(c Config) error {
	configWriteMu.Lock()
	defer configWriteMu.Unlock()

	path, err := configFilePath()
	if err != nil {
		return err
	}
	body, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		body, merr := toml.Marshal(c)
		if merr != nil {
			return merr
		}
		return writeConfigFile(path, body)
	}
	next, err := patchConfig(body, c)
	if err != nil {
		return err
	}
	return writeConfigFile(path, next)
}

// writeConfigFile replaces path atomically: a temp file in the same
// directory, flushed and closed, then renamed over the target. An
// interrupted save leaves the previous file intact instead of truncating
// it. An existing file keeps its permission bits.
func writeConfigFile(path string, body []byte) error {
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	return fsutil.WriteFileAtomic(path, body, mode)
}

// configScalar is one writable key: its section, its TOML key, the
// encoded value, and whether that value equals the shipped default (the
// latter keeps a missing key from being added just to spell a default).
type configScalar struct {
	section string
	key     string
	value   string
	def     bool
}

// configScalars lists the keys the settings window can change, in the
// struct's field order. Profiles ride the section splice instead.
func configScalars(c Config) ([]configScalar, error) {
	d := config.Default()
	var out []configScalar
	add := func(section, key string, cur, def any) error {
		v, err := encodeConfigValue(cur)
		if err != nil {
			return err
		}
		out = append(out, configScalar{section, key, v, reflect.DeepEqual(cur, def)})
		return nil
	}
	app, tap := c.Appearance, c.Terminal
	dapp, dtap := d.Appearance, d.Terminal
	steps := []error{
		add("appearance", "ui_font", app.UIFont, dapp.UIFont),
		add("appearance", "code_font", app.CodeFont, dapp.CodeFont),
		add("appearance", "language", app.Language, dapp.Language),
		add("appearance", "ui_size", app.UISize, dapp.UISize),
		add("appearance", "code_size", app.CodeSize, dapp.CodeSize),
		add("appearance", "zoom", app.Zoom, dapp.Zoom),
		add("appearance", "process_readout", app.ProcessReadout, dapp.ProcessReadout),
		add("appearance", "minimap", app.Minimap, dapp.Minimap),
		add("appearance", "follow_system", app.FollowSystem, dapp.FollowSystem),
		add("appearance", "dark", app.Dark, dapp.Dark),
		add("appearance", "glass", app.Glass, dapp.Glass),
		add("terminal", "cursor", tap.Cursor, dtap.Cursor),
		add("terminal", "blink", tap.Blink, dtap.Blink),
		add("terminal", "theme", tap.Theme, dtap.Theme),
		add("terminal", "font_size", tap.FontSize, dtap.FontSize),
		add("terminal", "font_family", tap.FontFamily, dtap.FontFamily),
		add("terminal", "line_height", tap.LineHeight, dtap.LineHeight),
		add("terminal", "ligatures", tap.Ligatures, dtap.Ligatures),
		add("terminal", "bold_color", tap.BoldColor, dtap.BoldColor),
		add("terminal", "scrollback", tap.Scrollback, dtap.Scrollback),
		add("terminal", "remember_sessions", tap.RememberSessions, dtap.RememberSessions),
		add("terminal", "shell", tap.Shell, dtap.Shell),
		add("terminal", "args", tap.Args, dtap.Args),
		add("terminal", "cwd", tap.CWD, dtap.CWD),
		add("terminal", "split_cwd", tap.SplitCWD, dtap.SplitCWD),
		add("terminal", "default_profile", tap.DefaultProfile, dtap.DefaultProfile),
		add("terminal", "clipboard_osc52", tap.ClipboardOSC52, dtap.ClipboardOSC52),
		add("terminal", "program_resume", tap.ProgramResume, dtap.ProgramResume),
		add("window", "cols", c.Window.Cols, d.Window.Cols),
		add("window", "rows", c.Window.Rows, d.Window.Rows),
	}
	for _, err := range steps {
		if err != nil {
			return nil, err
		}
	}
	// light_opt is a tri-state pointer: nil means the key is absent and
	// stays absent; a set value is written.
	if tap.LightOpt != nil {
		if err := add("terminal", "light_opt", *tap.LightOpt, true); err != nil {
			return nil, err
		}
	}
	// Keymap overrides: a missing key means the shipped chord, so only
	// real deviations (a rebind or an explicit disable) are written.
	for _, act := range keymap.Catalog {
		cur, ok := c.Keymap[act.ID]
		if !ok {
			cur = act.Default
		}
		if err := add("keymap", act.ID, cur, act.Default); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// encodeConfigValue renders one value through the TOML encoder, so
// escaping, numbers and arrays follow the TOML rules instead of a
// hand-written quoting scheme. The "v = " wrapper frames a bare value
// that the caller splices after a key.
func encodeConfigValue(v any) (string, error) {
	body, err := toml.Marshal(struct {
		V any `toml:"v"`
	}{v})
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(body))
	value, ok := strings.CutPrefix(line, "v = ")
	if !ok {
		return "", fmt.Errorf("config: cannot encode %T as a TOML value", v)
	}
	return value, nil
}

// configValueEqual compares a line's current TOML value with the encoded
// replacement, so an unchanged key keeps its original bytes (quote
// style, spacing) instead of churning on every save.
func configValueEqual(current, encoded string) bool {
	var a, b any
	if toml.Unmarshal([]byte("v = "+current), &a) != nil {
		return false
	}
	if toml.Unmarshal([]byte("v = "+encoded), &b) != nil {
		return false
	}
	return reflect.DeepEqual(a, b)
}

// patchConfig rewrites only the values the settings own. The input is
// split on newlines and rejoined, so every original comment line and
// blank line survives verbatim.
func patchConfig(body []byte, c Config) ([]byte, error) {
	keys, err := configScalars(c)
	if err != nil {
		return nil, err
	}
	profilesChanged, profilesText, err := patchProfilesText(body, c)
	if err != nil {
		return nil, err
	}
	codeMapChanged, codeMapText, err := patchCodepointMapText(body, c)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")
	p := configPatch{
		keys: keys, out: make([]string, 0, len(lines)+8),
		seen: make(map[string]bool, len(keys)), sectionSeen: map[string]bool{},
		profilesChanged: profilesChanged, profilesText: profilesText,
		codeMapChanged: codeMapChanged, codeMapText: codeMapText,
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if hdr, ok := tomlSection(trimmed); ok {
			p.header(hdr, line)
			continue
		}
		if p.splicingHeader != "" {
			continue // the array-table body follows its header
		}
		if !p.keyLine(line) {
			p.out = append(p.out, line)
		}
	}
	p.appendMissingSections()
	return []byte(strings.Join(p.out, "\n") + "\n"), nil
}

// configPatch carries one patch pass's accumulating state.
type configPatch struct {
	keys            []configScalar
	out             []string
	seen            map[string]bool
	sectionSeen     map[string]bool
	section         string
	splicingHeader  string // array-table region being dropped
	profilesIn      bool
	profilesChanged bool
	profilesText    string
	codeMapIn       bool
	codeMapChanged  bool
	codeMapText     string
}

// patchCodepointMapText reports whether the codepoint-map block changed
// and renders its replacement text when it did.
func patchCodepointMapText(body []byte, c Config) (bool, string, error) {
	next := append([]config.CodepointMapEntry(nil), c.Terminal.CodepointMap...)
	next = config.NormalizeCodepointMap(next)
	changed := true
	var existing Config
	if err := toml.Unmarshal(body, &existing); err == nil {
		config.Normalize(&existing)
		changed = !sameCodepointMap(existing.Terminal.CodepointMap, next)
	}
	if !changed {
		return false, "", nil
	}
	c.Terminal.CodepointMap = next
	text, err := marshaledCodepointMap(c)
	return true, text, err
}

// patchProfilesText reports whether the profiles block changed and
// renders its replacement text when it did.
func patchProfilesText(body []byte, c Config) (bool, string, error) {
	changed := true
	var existing Config
	if err := toml.Unmarshal(body, &existing); err == nil {
		config.Normalize(&existing)
		changed = !sameProfiles(existing.Terminal.Profiles, c.Terminal.Profiles)
	}
	if !changed {
		return false, "", nil
	}
	text, err := marshaledProfiles(c)
	return true, text, err
}

// header handles one table header line, splicing the array-table regions
// when they changed and closing out the previous section's missing keys.
func (p *configPatch) header(hdr, line string) {
	if p.splicingHeader != "" && hdr != p.splicingHeader {
		p.splicingHeader = ""
	}
	// Plain keys of the section before an array table must land before
	// the first [[...]] header, or TOML would read them as row fields.
	if ownedConfigSection(p.section) {
		p.out = append(p.out, missingConfigKeys(p.section, p.keys, p.seen)...)
	}
	switch hdr {
	case "terminal.profiles":
		if p.profilesChanged {
			if !p.profilesIn {
				p.out = appendLines(p.out, p.profilesText)
				p.profilesIn = true
			}
			p.splicingHeader = hdr
			p.section = hdr
			return // drop this old block; its body follows
		}
		p.out = append(p.out, line)
		p.section = hdr
		p.sectionSeen[hdr] = true
		return
	case "terminal.codepoint_map":
		if p.codeMapChanged {
			if !p.codeMapIn {
				p.out = appendLines(p.out, p.codeMapText)
				p.codeMapIn = true
			}
			p.splicingHeader = hdr
			p.section = hdr
			return
		}
		p.out = append(p.out, line)
		p.section = hdr
		p.sectionSeen[hdr] = true
		return
	}
	p.section = hdr
	p.sectionSeen[hdr] = true
	p.out = append(p.out, line)
}

// keyLine handles one key line inside an owned section, replacing only a
// value that changed; false leaves the line untouched.
func (p *configPatch) keyLine(line string) bool {
	if !ownedConfigSection(p.section) {
		return false
	}
	key, ok := configKeyOf(line)
	if !ok {
		return false
	}
	sc, ok := findConfigScalar(p.keys, p.section, key)
	if !ok {
		return false
	}
	// A keymap entry back on its shipped chord leaves the
	// table instead of spelling the default.
	if p.section == "keymap" && sc.def {
		p.seen[p.section+"\x00"+key] = true
		return true
	}
	eq := strings.IndexByte(line, '=')
	raw, _ := splitTOMLComment(line[eq+1:])
	if configValueEqual(strings.TrimSpace(raw), sc.value) {
		p.out = append(p.out, line)
	} else {
		p.out = append(p.out, replaceConfigValue(line, sc.value))
	}
	p.seen[p.section+"\x00"+key] = true
	return true
}

// appendMissingSections writes the owned keys the file never spelled,
// closing the last section and appending missing tables.
func (p *configPatch) appendMissingSections() {
	if ownedConfigSection(p.section) {
		p.out = append(p.out, missingConfigKeys(p.section, p.keys, p.seen)...)
	}
	// A section the file never had still takes its non-default values.
	for _, name := range []string{"appearance", "terminal", "window", "keymap"} {
		if p.sectionSeen[name] {
			continue
		}
		missing := missingConfigKeys(name, p.keys, p.seen)
		if len(missing) == 0 {
			continue
		}
		p.out = append(p.out, "["+name+"]")
		p.out = append(p.out, missing...)
	}
	if p.profilesChanged && !p.profilesIn {
		p.out = appendLines(p.out, p.profilesText)
	}
	if p.codeMapChanged && !p.codeMapIn {
		p.out = appendLines(p.out, p.codeMapText)
	}
}

// ownedConfigSection reports a table the settings window writes keys
// into. Other tables are never touched.
func ownedConfigSection(name string) bool {
	switch name {
	case "appearance", "terminal", "window", "keymap":
		return true
	}
	return false
}

// tomlSection reads a table header line and returns its dotted name.
func tomlSection(trimmed string) (string, bool) {
	if !strings.HasPrefix(trimmed, "[") {
		return "", false
	}
	end := strings.IndexByte(trimmed, ']')
	if end < 0 {
		return "", false
	}
	name := strings.TrimSpace(trimmed[1:end])
	if after, ok := strings.CutPrefix(name, "["); ok {
		name = strings.TrimSpace(after)
	}
	return name, name != ""
}

// configKeyOf reads a plain key from a key-value line.
func configKeyOf(line string) (string, bool) {
	t := strings.TrimSpace(line)
	if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "[") {
		return "", false
	}
	eq := strings.IndexByte(t, '=')
	if eq <= 0 {
		return "", false
	}
	key := strings.TrimSpace(t[:eq])
	if key == "" || strings.ContainsAny(key, " \t\"'.") {
		return "", false
	}
	return key, true
}

// findConfigScalar looks a key up inside one section.
func findConfigScalar(keys []configScalar, section, key string) (configScalar, bool) {
	for _, k := range keys {
		if k.section == section && k.key == key {
			return k, true
		}
	}
	return configScalar{}, false
}

// missingConfigKeys lists the section's non-default keys the file never
// spelled, in struct order.
func missingConfigKeys(section string, keys []configScalar, seen map[string]bool) []string {
	var out []string
	for _, k := range keys {
		if k.section != section || k.def || seen[section+"\x00"+k.key] {
			continue
		}
		out = append(out, k.key+" = "+k.value)
		seen[section+"\x00"+k.key] = true
	}
	return out
}

// replaceConfigValue swaps one line's value and keeps its inline comment.
func replaceConfigValue(line, value string) string {
	indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	eq := strings.IndexByte(line, '=')
	key := strings.TrimSpace(line[len(indent):eq])
	_, comment := splitTOMLComment(line[eq+1:])
	out := indent + key + " = " + value
	if comment != "" {
		out += " " + strings.TrimSpace(comment)
	}
	return out
}

// splitTOMLComment splits a value tail at a # outside quoted strings.
func splitTOMLComment(s string) (value, comment string) {
	basic, literal, escaped := false, false, false
	for i, r := range s {
		switch {
		case escaped:
			escaped = false
		case r == '\\' && basic:
			escaped = true
		case r == '"' && !literal:
			basic = !basic
		case r == '\'' && !basic:
			literal = !literal
		case r == '#' && !basic && !literal:
			return s[:i], s[i:]
		}
	}
	return s, ""
}

// sameProfiles compares profile sets, treating nil and empty alike.
func sameProfiles(a, b []ProfileConfig) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !reflect.DeepEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

// marshaledProfiles renders the profile tables through the TOML encoder,
// following the struct's field order and omitempty rules.
func marshaledProfiles(c Config) (string, error) {
	if len(c.Terminal.Profiles) == 0 {
		return "", nil
	}
	doc := struct {
		Terminal struct {
			Profiles []ProfileConfig `toml:"profiles"`
		} `toml:"terminal"`
	}{}
	doc.Terminal.Profiles = c.Terminal.Profiles
	body, err := toml.Marshal(doc)
	if err != nil {
		return "", err
	}
	// The region splices into an existing [terminal] table, so drop the
	// parent header the encoder wrote for the standalone document.
	_, tables, ok := strings.Cut(string(body), "[[terminal.profiles]]")
	if !ok {
		return "", errors.New("config: profiles did not encode as tables")
	}
	return "[[terminal.profiles]]" + tables, nil
}

// sameCodepointMap compares entry sets, treating nil and empty alike.
func sameCodepointMap(a, b []config.CodepointMapEntry) bool {
	return reflect.DeepEqual(a, b) || (len(a) == 0 && len(b) == 0)
}

// marshaledCodepointMap renders the codepoint-map tables through the TOML
// encoder, following struct field order and omitempty rules.
func marshaledCodepointMap(c Config) (string, error) {
	if len(c.Terminal.CodepointMap) == 0 {
		return "", nil
	}
	doc := struct {
		Terminal struct {
			CodepointMap []config.CodepointMapEntry `toml:"codepoint_map"`
		} `toml:"terminal"`
	}{}
	doc.Terminal.CodepointMap = c.Terminal.CodepointMap
	body, err := toml.Marshal(doc)
	if err != nil {
		return "", err
	}
	_, tables, ok := strings.Cut(string(body), "[[terminal.codepoint_map]]")
	if !ok {
		return "", errors.New("config: codepoint map did not encode as tables")
	}
	return "[[terminal.codepoint_map]]" + tables, nil
}

// appendLines adds a text block's lines, ignoring an empty block.
func appendLines(out []string, text string) []string {
	if strings.TrimSpace(text) == "" {
		return out
	}
	return append(out, strings.Split(strings.TrimSuffix(text, "\n"), "\n")...)
}
