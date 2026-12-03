package crane

// config.go loads and saves the user preferences.

import (
	"os"
	"path/filepath"

	"github.com/antgroup/hugescm/internal/config"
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

// isHexColor accepts #rgb and #rrggbb.
func isHexColor(s string) bool { return config.IsHexColor(s) }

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
# Apple HIG rungs: 10 | 11 | 12 | 13 | 15 | 17 (Body 13 is the default).
# A hand-edited number snaps to the nearest rung.
ui_size = 13
# The code voice in points, 8–32; free, not on the HIG ladder.
code_size = 11
# 100 = the designed size; 75..200 in 5% steps. Zoom scales the whole
# window (text, icons, geometry) together.
zoom = 100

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

# Named shell presets, uncomment to add one:
# [[terminal.profiles]]
# name = "Zsh"
# shell = "/bin/zsh"
# args = ["-l"]
# cwd = "home"
# env = ["EDITOR=vim"]
`

// configFilePath returns the path of crane.toml.
var configFilePath = func() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "zeta", "crane.toml"), nil
}

// loadConfig reads the preferences, falling back to defaults.
func loadConfig() (Config, error) {
	path, err := configFilePath()
	if err != nil {
		return defaultConfig(), err
	}
	body, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return defaultConfig(), err
		}
		if mkErr := os.MkdirAll(filepath.Dir(path), 0o755); mkErr == nil {
			_ = os.WriteFile(path, []byte(configSample), 0o644)
		}
		return defaultConfig(), nil
	}
	// Start from the shipped defaults so a partial file keeps them for
	// every key it never spells.
	c := defaultConfig()
	if err := toml.Unmarshal(body, &c); err != nil {
		return defaultConfig(), err
	}
	config.Normalize(&c)
	return c, nil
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
	a.cfg = c // the settings' write-back base: marshal-whole keeps every table
	a.mu.Unlock()
	a.applyAppearance()
	return err
}

// saveConfig writes the whole config file.
func saveConfig(c Config) error {
	path, err := configFilePath()
	if err != nil {
		return err
	}
	body, err := toml.Marshal(c)
	if err != nil {
		return err
	}
	return os.WriteFile(path, body, 0o644)
}
