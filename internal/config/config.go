package config

// config.go defines the user preferences schema.

import (
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/internal/palette"
)

// Config is the whole file as the app reads it.
type Config struct {
	Terminal   TerminalConfig   `toml:"terminal"`
	Appearance AppearanceConfig `toml:"appearance"`
	// Keymap overrides the shipped chords by action id; an empty value
	// disables the action.
	Keymap map[string]string `toml:"keymap,omitempty"`
}

// AppearanceConfig holds the user's font families and type sizes.
type AppearanceConfig struct {
	UIFont   string `toml:"ui_font"`
	CodeFont string `toml:"code_font"`
	// Language is the interface language: "auto" follows the system,
	// "en" and "zh-CN" pin one.
	Language string `toml:"language"`
	// UISize is the interface type size in points, riding the Apple HIG
	// ladder (10/11/12/13/15/17; Body 13 is the default).
	UISize UIPt `toml:"ui_size"`
	// CodeSize is the code voice's size in points: any integer in range,
	// because an editor scale is not an interface scale.
	CodeSize CodePt `toml:"code_size"`
	// Zoom is the whole window's content zoom in percent.
	// 100 is the designed size; the range is 75..200 in 5% steps.
	Zoom int `toml:"zoom"`
	// ProcessReadout keeps the process readout (CPU and memory) in the status
	// bar's far edge. Off hides it; the sampler then idles.
	ProcessReadout bool `toml:"process_readout"`
}

// UIPt is the interface type size: the Apple HIG ladder's rungs.
type UIPt int

// CodePt is the code voice's size in points, free within its bounds.
type CodePt int

// the interface scale: Apple HIG's macOS ladder, Body 13 as the base
const (
	MinUIPt     UIPt = 10
	MaxUIPt     UIPt = 17
	DefaultUIPt UIPt = 13
)

// the code scale: free points, mirroring the terminal's own range
const (
	MinCodePt     CodePt = 8
	MaxCodePt     CodePt = 32
	DefaultCodePt CodePt = 11
)

// UILadder is the HIG rung set, ascending. The UI stepper walks it and
// a typed number snaps to it; the code size never does.
var UILadder = [...]UIPt{10, 11, 12, 13, 15, 17}

// ClampUIPt answers a ladder rung: the nearest one, ties upward; the
// zero config's silence reads the default.
func ClampUIPt(p UIPt) UIPt {
	if p == 0 {
		return DefaultUIPt
	}
	if p <= MinUIPt {
		return MinUIPt
	}
	if p >= MaxUIPt {
		return MaxUIPt
	}
	best := UILadder[0]
	for _, rung := range UILadder {
		if uiAbs(int(p)-int(rung)) <= uiAbs(int(p)-int(best)) {
			best = rung
		}
	}
	return best
}

// StepUIPt answers the ladder rung dir places away; the ends hold.
func StepUIPt(p UIPt, dir int) UIPt {
	cur := ClampUIPt(p)
	at := 0
	for i, rung := range UILadder {
		if rung == cur {
			at = i
			break
		}
	}
	at += dir
	if at < 0 {
		at = 0
	}
	if at >= len(UILadder) {
		at = len(UILadder) - 1
	}
	return UILadder[at]
}

// ClampCodePt answers 8–32; the zero config's silence reads the default
// and an out-of-range number holds the nearest end.
func ClampCodePt(p CodePt) CodePt {
	if p < MinCodePt || p > MaxCodePt {
		if p == 0 {
			return DefaultCodePt
		}
		if p < MinCodePt {
			return MinCodePt
		}
		return MaxCodePt
	}
	return p
}

// uiAbs is the ladder's distance helper.
func uiAbs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// FontPt is the terminal font size, 8 to 32.
type FontPt int

// the terminal type scale
const (
	MinFontPt FontPt = 8
	MaxFontPt FontPt = 32
	// DefaultFontPt is the shipped terminal size.
	DefaultFontPt FontPt = 11
)

// ProfileConfig is one named shell preset.
type ProfileConfig struct {
	Name  string   `toml:"name"`
	Shell string   `toml:"shell,omitempty"` // "" = the [terminal] shell / $SHELL
	Args  []string `toml:"args,omitempty"`  // empty = the shell's default
	Cwd   string   `toml:"cwd,omitempty"`   // "" = the [terminal] cwd policy
	Env   []string `toml:"env,omitempty"`   // KEY=VALUE pairs appended at spawn
}

// TerminalConfig mirrors the [terminal] table.
type TerminalConfig struct {
	Cursor     string `toml:"cursor"`      // beam | block | underline
	Blink      bool   `toml:"blink"`       // renderer-paced cursor blink
	Theme      string `toml:"theme"`       // a themes/*.toml stem
	FontSize   FontPt `toml:"font_size"`   // 8..32
	FontFamily string `toml:"font_family"` // "" = the system monospace stack
	// LineHeight scales the font's natural row height, 1.0..2.0.
	LineHeight float64 `toml:"line_height"`
	// Ligatures enables programming ligatures on fonts that ship them.
	Ligatures bool `toml:"ligatures"`
	// BoldColor: "" = Auto, "bright" = the 8..15 siblings, or a hex ink.
	BoldColor string `toml:"bold_color"`
	// Scrollback is the history-line cap; 0 = unlimited, else the default.
	Scrollback int `toml:"scrollback"`
	// LightOpt enables the light-theme contrast pass; nil means on.
	LightOpt *bool `toml:"light_opt,omitempty"`
	// Shell is the executable a new shell runs; "" = $SHELL / COMSPEC.
	Shell string   `toml:"shell"`
	Args  []string `toml:"args,omitempty"`
	// Cwd: "" / "repo" = the repository root, "home", "inherit", or a path.
	Cwd string `toml:"cwd"`
	// DefaultProfile names the profile a new shell uses; "" = the first.
	// Keep this scalar ahead of Profiles: go-toml emits in field order.
	DefaultProfile string          `toml:"default_profile,omitempty"`
	Profiles       []ProfileConfig `toml:"profiles,omitempty"`
}

// the scrollback bounds
const (
	DefaultScrollback = 10000
	MaxScrollback     = 1000000
)

// Default is the zero-config baseline.
func Default() Config {
	return Config{
		Terminal: TerminalConfig{
			Cursor:     "beam",
			Theme:      "default",
			FontSize:   DefaultFontPt,
			LineHeight: 1.0,
			Scrollback: DefaultScrollback,
		},
		Appearance: AppearanceConfig{UISize: DefaultUIPt, CodeSize: DefaultCodePt, Zoom: 100, Language: "auto", ProcessReadout: true},
	}
}

// normalize clamps every word to its documented vocabulary.
func Normalize(c *Config) {
	switch c.Terminal.Cursor {
	case "beam", "block", "underline":
	default:
		c.Terminal.Cursor = "beam"
	}
	if !palette.Known(c.Terminal.Theme) {
		c.Terminal.Theme = "default"
	}
	c.Terminal.FontSize = ClampFontPt(c.Terminal.FontSize)
	c.Terminal.LineHeight = ClampLineHeight(c.Terminal.LineHeight)
	c.Terminal.Scrollback = ClampScrollback(c.Terminal.Scrollback)
	c.Terminal.FontFamily = strings.TrimSpace(c.Terminal.FontFamily)
	c.Appearance.UISize = ClampUIPt(c.Appearance.UISize)
	c.Appearance.CodeSize = ClampCodePt(c.Appearance.CodeSize)
	c.Appearance.Language = NormalizeLanguage(c.Appearance.Language)
	c.Terminal.BoldColor = NormalizeBoldColor(c.Terminal.BoldColor)
	c.Terminal.Shell = strings.TrimSpace(c.Terminal.Shell)
	c.Terminal.Cwd = NormalizeCwdWord(c.Terminal.Cwd)
	c.Terminal.DefaultProfile = strings.TrimSpace(c.Terminal.DefaultProfile)
	for i := range c.Terminal.Profiles {
		p := &c.Terminal.Profiles[i]
		p.Name = strings.TrimSpace(p.Name)
		p.Shell = strings.TrimSpace(p.Shell)
		p.Cwd = strings.TrimSpace(p.Cwd)
		for j := range p.Args {
			p.Args[j] = strings.TrimSpace(p.Args[j])
		}
		p.Args = DropEmpty(p.Args)
		for j := range p.Env {
			p.Env[j] = strings.TrimSpace(p.Env[j])
		}
		p.Env = DropEmpty(p.Env)
	}
	// A default name that names no profile falls back to the first one.
	if len(c.Terminal.Profiles) == 0 {
		c.Terminal.DefaultProfile = ""
	} else {
		found := false
		for i := range c.Terminal.Profiles {
			if c.Terminal.Profiles[i].Name == c.Terminal.DefaultProfile {
				found = true
				break
			}
		}
		if !found {
			c.Terminal.DefaultProfile = ""
		}
	}
}

// ClampFontPt answers 8–32; anything else reads the default.
func ClampFontPt(f FontPt) FontPt {
	if f < MinFontPt || f > MaxFontPt {
		return DefaultFontPt
	}
	return f
}

// ClampLineHeight answers [1.0, 2.0]; 0 and out-of-range read natural.
func ClampLineHeight(v float64) float64 {
	if v < 1.0 || v > 2.0 {
		return 1.0
	}
	return v
}

// ClampScrollback answers the ring cap: negative = the default, 0 =
// unlimited (the practical ceiling), above the ceiling clamps.
func ClampScrollback(n int) int {
	switch {
	case n < 0:
		return DefaultScrollback
	case n == 0:
		return 0
	case n > MaxScrollback:
		return MaxScrollback
	}
	return n
}

// NormalizeLanguage clamps the interface language to its vocabulary:
// auto, en, zh-CN.
func NormalizeLanguage(word string) string {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "", "auto", "system":
		return "auto"
	case "en", "en-us", "en-gb", "english":
		return "en"
	case "zh", "zh-cn", "zh-hans", "zh-sg", "chinese":
		return "zh-CN"
	}
	return "auto"
}

// NormalizeBoldColor answers "" (Auto), "bright", or a #rgb/#rrggbb
// literal; anything else falls back to Auto.
func NormalizeBoldColor(word string) string {
	w := strings.ToLower(strings.TrimSpace(word))
	switch w {
	case "", "auto":
		return ""
	case "bright":
		return "bright"
	}
	if IsHexColor(w) {
		return w
	}
	return ""
}

// IsHexColor accepts #rgb and #rrggbb.
func IsHexColor(s string) bool {
	if len(s) != 4 && len(s) != 7 {
		return false
	}
	if s[0] != '#' {
		return false
	}
	_, err := strconv.ParseUint(s[1:], 16, 32)
	return err == nil
}

// NormalizeCwdWord lowercases the two enum handles, keeps literals.
func NormalizeCwdWord(word string) string {
	w := strings.TrimSpace(word)
	switch strings.ToLower(w) {
	case "", "repo", "root":
		return ""
	case "home":
		return "home"
	case "inherit":
		return "inherit"
	}
	return w
}

// DropEmpty trims nil entries out of a TOML list.
func DropEmpty(in []string) []string {
	out := in[:0]
	for _, s := range in {
		if s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// The UI zoom's range (percent). 0 is the zero config's silence and
// reads 100, like a missing key.
const (
	MinZoomPct     = 75
	MaxZoomPct     = 200
	DefaultZoomPct = 100
)

// ClampZoom keeps the zoom in its 5%-step range.
func ClampZoom(pct int) int {
	if pct == 0 {
		return DefaultZoomPct
	}
	if pct < MinZoomPct {
		return MinZoomPct
	}
	if pct > MaxZoomPct {
		return MaxZoomPct
	}
	return pct
}
