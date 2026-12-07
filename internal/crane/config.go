package crane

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
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/keymap"
	toml "github.com/pelletier/go-toml/v2"
)

// config type aliases
type (
	Config           = config.Config
	AppearanceConfig = config.AppearanceConfig
	FontPt           = config.FontPt
	ProfileConfig    = config.ProfileConfig
	TerminalConfig   = config.TerminalConfig
	UIPt             = config.UIPt
	CodePt           = config.CodePt
)

// config constants
const (
	MinFontPt         = config.MinFontPt
	MaxFontPt         = config.MaxFontPt
	DefaultFontPt     = config.DefaultFontPt
	MinUIPt           = config.MinUIPt
	MaxUIPt           = config.MaxUIPt
	DefaultUIPt       = config.DefaultUIPt
	MinCodePt         = config.MinCodePt
	MaxCodePt         = config.MaxCodePt
	DefaultCodePt     = config.DefaultCodePt
	DefaultScrollback = config.DefaultScrollback
	MaxScrollback     = config.MaxScrollback
	MinZoomPct        = config.MinZoomPct
	MaxZoomPct        = config.MaxZoomPct
	DefaultZoomPct    = config.DefaultZoomPct
)

// defaultConfig returns the zero-config baseline.
func defaultConfig() Config { return config.Default() }

// normalizeCwdWord clamps the cwd policy word.
func normalizeCwdWord(word string) string { return config.NormalizeCwdWord(word) }

// clampUIPt snaps an interface size to the HIG ladder.
func clampUIPt(pt UIPt) UIPt { return config.ClampUIPt(pt) }

// stepUIPt walks the HIG ladder one rung.
func stepUIPt(pt UIPt, dir int) UIPt { return config.StepUIPt(pt, dir) }

// clampCodePt clamps a code size to its free range.
func clampCodePt(pt CodePt) CodePt { return config.ClampCodePt(pt) }

// clampZoom clamps the window zoom.
func clampZoom(pct int) int { return config.ClampZoom(pct) }

// clampLineHeight clamps the line-height multiplier.
func clampLineHeight(v float64) float64 { return config.ClampLineHeight(v) }

// clampScrollback clamps the history-line cap.
func clampScrollback(n int) int { return config.ClampScrollback(n) }

// configSample is what first run writes. Its values are the defaults
// the app also applies when the file is missing or unreadable.
const configSample = `# Crane user preferences. Written once with the defaults;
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
# The light-theme contrast pass; false bakes every theme raw.
light_opt = true
# The executable a new shell runs; "" = $SHELL.
shell = ""
# "" / "repo" = the repository root, "home" = $HOME, "inherit" = the
# launch directory, anything else a literal path.
cwd = ""
# The default profile's name; "" = the first profile.
default_profile = ""

# With no [[terminal.profiles]], the installed shells are discovered at
# launch (zsh/bash/fish/sh; on Windows PowerShell/cmd, Git Bash and WSL
# distributions). The list becomes authoritative once saved here.

# Named shell presets, uncomment to add one:
# [[terminal.profiles]]
# name = "Zsh"
# shell = "/bin/zsh"
# args = ["-l"]
# cwd = "home"
# env = ["EDITOR=vim"]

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

// configFilePath returns the path of crane.toml.
var configFilePath = func() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "zeta", "crane.toml"), nil
}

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
		return seededConfig(defaultConfig()), err
	}
	body, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return seededConfig(defaultConfig()), err
		}
		if mkErr := os.MkdirAll(filepath.Dir(path), 0o755); mkErr == nil {
			configWriteMu.Lock()
			_ = writeConfigFile(path, []byte(configSample))
			configWriteMu.Unlock()
		}
		return seededConfig(defaultConfig()), nil
	}
	// Start from the shipped defaults so a partial file keeps them for
	// every key it never spells.
	c := defaultConfig()
	if err := toml.Unmarshal(body, &c); err != nil {
		return seededConfig(defaultConfig()), err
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
		c = defaultConfig()
	}
	a.mu.Lock()
	a.termCursor, a.termCursorBlink, a.termTheme = c.Terminal.Cursor, c.Terminal.Blink, c.Terminal.Theme
	a.termFontPt = int(c.Terminal.FontSize)
	a.termFontFamily, a.termLineHeight, a.termLigatures = c.Terminal.FontFamily, c.Terminal.LineHeight, c.Terminal.Ligatures
	a.termBoldColor = c.Terminal.BoldColor
	a.termScrollback, a.termShell, a.termCwd = c.Terminal.Scrollback, c.Terminal.Shell, c.Terminal.Cwd
	a.termDefaultProfile = c.Terminal.DefaultProfile
	a.uiFont, a.codeFont = c.Appearance.UIFont, c.Appearance.CodeFont
	a.uiSize, a.codeSize = clampUIPt(c.Appearance.UISize), clampCodePt(c.Appearance.CodeSize)
	a.zoomPct = clampZoom(c.Appearance.Zoom)
	a.language = config.NormalizeLanguage(c.Appearance.Language)
	a.processReadout = c.Appearance.ProcessReadout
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

// saveConfig writes the preferences back to crane.toml. Scalar values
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
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".crane-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // a no-op once the rename lands
	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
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
	d := defaultConfig()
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
		add("terminal", "cursor", tap.Cursor, dtap.Cursor),
		add("terminal", "blink", tap.Blink, dtap.Blink),
		add("terminal", "theme", tap.Theme, dtap.Theme),
		add("terminal", "font_size", tap.FontSize, dtap.FontSize),
		add("terminal", "font_family", tap.FontFamily, dtap.FontFamily),
		add("terminal", "line_height", tap.LineHeight, dtap.LineHeight),
		add("terminal", "ligatures", tap.Ligatures, dtap.Ligatures),
		add("terminal", "bold_color", tap.BoldColor, dtap.BoldColor),
		add("terminal", "scrollback", tap.Scrollback, dtap.Scrollback),
		add("terminal", "shell", tap.Shell, dtap.Shell),
		add("terminal", "args", tap.Args, dtap.Args),
		add("terminal", "cwd", tap.Cwd, dtap.Cwd),
		add("terminal", "default_profile", tap.DefaultProfile, dtap.DefaultProfile),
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
	profilesChanged := true
	var existing Config
	if err := toml.Unmarshal(body, &existing); err == nil {
		config.Normalize(&existing)
		profilesChanged = !sameProfiles(existing.Terminal.Profiles, c.Terminal.Profiles)
	}
	profilesText := ""
	if profilesChanged {
		if profilesText, err = marshaledProfiles(c); err != nil {
			return nil, err
		}
	}

	lines := strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")
	out := make([]string, 0, len(lines)+8)
	seen := make(map[string]bool, len(keys))
	sectionSeen := map[string]bool{}
	section := ""
	splicing := false // dropping the old profile region
	profilesIn := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if hdr, ok := tomlSection(trimmed); ok {
			if splicing && hdr != "terminal.profiles" {
				splicing = false
			}
			// Plain keys of the section before profiles must land before
			// the first [[terminal.profiles]] header, or TOML would read
			// them as profile fields.
			if ownedConfigSection(section) {
				out = append(out, missingConfigKeys(section, keys, seen)...)
			}
			if hdr == "terminal.profiles" {
				if profilesChanged {
					if !profilesIn {
						out = appendLines(out, profilesText)
						profilesIn = true
					}
					splicing = true
					section = hdr
					continue // drop this old block; its body follows
				}
				// Unchanged: keep the hand-written region byte for byte.
				out = append(out, line)
				section = hdr
				sectionSeen[hdr] = true
				continue
			}
			section = hdr
			sectionSeen[hdr] = true
			out = append(out, line)
			continue
		}
		if splicing {
			continue // the profile body follows its header
		}
		if ownedConfigSection(section) {
			if key, ok := configKeyOf(line); ok {
				if sc, ok := findConfigScalar(keys, section, key); ok {
					// A keymap entry back on its shipped chord leaves the
					// table instead of spelling the default.
					if section == "keymap" && sc.def {
						seen[section+"\x00"+key] = true
						continue
					}
					eq := strings.IndexByte(line, '=')
					raw, _ := splitTOMLComment(line[eq+1:])
					if configValueEqual(strings.TrimSpace(raw), sc.value) {
						out = append(out, line)
					} else {
						out = append(out, replaceConfigValue(line, sc.value))
					}
					seen[section+"\x00"+key] = true
					continue
				}
			}
		}
		out = append(out, line)
	}
	if ownedConfigSection(section) {
		out = append(out, missingConfigKeys(section, keys, seen)...)
	}
	// A section the file never had still takes its non-default values.
	for _, name := range []string{"appearance", "terminal", "keymap"} {
		if sectionSeen[name] {
			continue
		}
		missing := missingConfigKeys(name, keys, seen)
		if len(missing) == 0 {
			continue
		}
		out = append(out, "["+name+"]")
		out = append(out, missing...)
	}
	if profilesChanged && !profilesIn {
		out = appendLines(out, profilesText)
	}
	return []byte(strings.Join(out, "\n") + "\n"), nil
}

// ownedConfigSection reports a table the settings window writes keys
// into. Other tables are never touched.
func ownedConfigSection(name string) bool {
	switch name {
	case "appearance", "terminal", "keymap":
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

// appendLines adds a text block's lines, ignoring an empty block.
func appendLines(out []string, text string) []string {
	if strings.TrimSpace(text) == "" {
		return out
	}
	return append(out, strings.Split(strings.TrimSuffix(text, "\n"), "\n")...)
}
