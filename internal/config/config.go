package config

// config.go defines the user preferences schema.

import (
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/internal/palette"
)

// Config is the whole file as the app reads it.
type Config struct {
	Terminal   TerminalOptions  `toml:"terminal"`
	Appearance AppearanceConfig `toml:"appearance"`
	// Window is the startup grid for the terminal form's window.
	Window WindowConfig `toml:"window"`
	// Keymap overrides the shipped chords by action id; an empty value
	// disables the action.
	Keymap map[string]string `toml:"keymap,omitempty"`
}

// WindowConfig is the terminal form's startup grid.
type WindowConfig struct {
	Cols int `toml:"cols,omitempty"`
	Rows int `toml:"rows,omitempty"`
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
	// Minimap shows the code minimap beside the editor. Off by default.
	Minimap bool `toml:"minimap"`
	// FollowSystem lets the window and the default terminal theme follow
	// the system light/dark appearance; false pins Dark.
	FollowSystem bool `toml:"follow_system"`
	// Dark is the pinned appearance while FollowSystem is off.
	Dark bool `toml:"dark,omitempty"`
	// Glass shows the window's material behind translucent surfaces.
	Glass bool `toml:"glass,omitempty"`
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
	CWD   string   `toml:"cwd,omitempty"`   // "" = the [terminal] cwd policy
	Env   []string `toml:"env,omitempty"`   // KEY=VALUE pairs appended at spawn
	// Icon names a persona glyph shown while the shell itself is in front;
	// "" = the shell's own glyph. Color tints its tab tile and head glyph.
	Icon  string `toml:"icon,omitempty"`
	Color string `toml:"color,omitempty"`
}

// TerminalOptions mirrors the [terminal] table.
type TerminalOptions struct {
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
	// RememberSessions restores the --terminal window's tabs and splits
	// on launch (saved in terminal-session.json beside session.json).
	RememberSessions bool `toml:"remember_sessions,omitempty"`
	// LightOpt enables the light-theme contrast pass; nil means on.
	LightOpt *bool `toml:"light_opt,omitempty"`
	// Shell is the executable a new shell runs; "" = $SHELL / COMSPEC.
	Shell string   `toml:"shell"`
	Args  []string `toml:"args,omitempty"`
	// Pipeless selects conosta's in-process Windows console engine over
	// the default sidecar conhost; ignored on other platforms.
	Pipeless bool `toml:"pipeless,omitempty"`
	// CodepointMap overrides the fallback family for terminal codepoint
	// ranges (Nerd Font symbols and the like), consulted before auto
	// fallback.
	CodepointMap []CodepointMapEntry `toml:"codepoint_map,omitempty"`
	// ClipboardOSC52 gates the OSC 52 / 5522 clipboard channel: "off",
	// "read", "write" (the default) or "rw".
	ClipboardOSC52 string `toml:"clipboard_osc52,omitempty"`
	// ProgramResume enables the OSC 7577 Program Resume Protocol: a per-PTY
	// token lands in the first process's environment, accepted reports are
	// recorded, and surviving programs are restored at the next launch.
	ProgramResume bool `toml:"program_resume,omitempty"`
	// CWD: "" / "repo" = the repository root, "home", "inherit", or a path.
	CWD string `toml:"cwd"`
	// SplitCWD: "" / "inherited" = the split pane's current directory,
	// "initial" = the shell's starting directory, "repo" = repository root.
	SplitCWD string `toml:"split_cwd,omitempty"`
	// DefaultProfile names the profile a new shell uses; "" = the first.
	// Keep this scalar ahead of Profiles: go-toml emits in field order.
	DefaultProfile string          `toml:"default_profile,omitempty"`
	Profiles       []ProfileConfig `toml:"profiles,omitempty"`
}

// CodepointMapEntry maps a codepoint range to a fallback family.
type CodepointMapEntry struct {
	Range  string `toml:"range"`
	Family string `toml:"family"`
}

// ParseCodepointRange parses "U+E000" or "U+E000-U+E0FF"; miss fails.
func ParseCodepointRange(s string) (lo, hi rune, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, 0, false
	}
	left, rest, span := strings.Cut(s, "-")
	lo, ok = ParseCodepoint(left)
	if !ok {
		return 0, 0, false
	}
	if hi = lo; span {
		if hi, ok = ParseCodepoint(rest); !ok {
			return 0, 0, false
		}
	}
	if lo > hi {
		return 0, 0, false
	}
	return lo, hi, true
}

// ParseCodepoint parses one range half: optional U+/u+ prefix, 1-6 digits.
func ParseCodepoint(s string) (rune, bool) {
	s = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "U+"), "u+")
	if s == "" || len(s) > 6 {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil || v > 0x10FFFF {
		return 0, false
	}
	return rune(v), true
}

// NormalizeCodepointMap drops malformed entries and trims the rest.
func NormalizeCodepointMap(list []CodepointMapEntry) []CodepointMapEntry {
	if len(list) == 0 {
		return nil
	}
	out := make([]CodepointMapEntry, 0, len(list))
	for _, e := range list {
		lo, hi, ok := ParseCodepointRange(e.Range)
		family := strings.TrimSpace(e.Family)
		if !ok || family == "" {
			continue
		}
		out = append(out, CodepointMapEntry{Range: formatCodepointRange(lo, hi), Family: family})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// formatCodepointRange renders the canonical U+XXXX or U+XXXX-U+YYYY.
func formatCodepointRange(lo, hi rune) string {
	if lo == hi {
		return "U+" + strings.ToUpper(strconv.FormatInt(int64(lo), 16))
	}
	return "U+" + strings.ToUpper(strconv.FormatInt(int64(lo), 16)) + "-U+" + strings.ToUpper(strconv.FormatInt(int64(hi), 16))
}

// OSC 52 clipboard-permission spellings for [TerminalOptions.ClipboardOSC52].
const (
	OSC52Off   = "off"
	OSC52Read  = "read"
	OSC52Write = "write"
	OSC52RW    = "rw"

	// DefaultClipboardOSC52 keeps writes open and reads closed.
	DefaultClipboardOSC52 = OSC52Write
)

// NormalizeClipboardOSC52 answers the canonical spelling ("" = default write).
func NormalizeClipboardOSC52(word string) string {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "", "write":
		return OSC52Write
	case "read":
		return OSC52Read
	case "rw", "readwrite", "read-write", "read_write":
		return OSC52RW
	case "off":
		return OSC52Off
	}
	return OSC52Off
}

// OSC52Access resolves the effective (read, write) clipboard permissions.
func (c *Config) OSC52Access() (read, write bool) {
	mode := ""
	if c != nil {
		mode = c.Terminal.ClipboardOSC52
	}
	return OSC52AccessFor(mode)
}

// OSC52AccessFor resolves a policy word to its (read, write) permissions;
// "" reads the shipped default (write only), unknown denies both.
func OSC52AccessFor(word string) (read, write bool) {
	mode := DefaultClipboardOSC52
	if strings.TrimSpace(word) != "" {
		mode = NormalizeClipboardOSC52(word)
	}
	switch mode {
	case OSC52Read:
		read = true
	case OSC52Write:
		write = true
	case OSC52RW:
		read, write = true, true
	}
	return read, write
}

// Startup window grid defaults and bounds.
const (
	DefaultWindowCols = 120
	DefaultWindowRows = 30
	MinWindowCols     = 20
	MaxWindowCols     = 400
	MinWindowRows     = 5
	MaxWindowRows     = 200
)

// WindowGrid resolves the effective startup grid: configured values when
// set (>0), else the 120x30 default.
func (c *Config) WindowGrid() (cols, rows int) {
	cols, rows = DefaultWindowCols, DefaultWindowRows
	if c == nil {
		return cols, rows
	}
	if c.Window.Cols > 0 {
		cols = ClampWindowCols(c.Window.Cols)
	}
	if c.Window.Rows > 0 {
		rows = ClampWindowRows(c.Window.Rows)
	}
	return cols, rows
}

// ClampWindowCols bounds columns; 0 stays 0 (default).
func ClampWindowCols(n int) int {
	if n <= 0 {
		return 0
	}
	if n < MinWindowCols {
		return MinWindowCols
	}
	if n > MaxWindowCols {
		return MaxWindowCols
	}
	return n
}

// ClampWindowRows bounds rows; 0 stays 0 (default).
func ClampWindowRows(n int) int {
	if n <= 0 {
		return 0
	}
	if n < MinWindowRows {
		return MinWindowRows
	}
	if n > MaxWindowRows {
		return MaxWindowRows
	}
	return n
}

// the scrollback bounds
const (
	DefaultScrollback = 10000
	MaxScrollback     = 1000000
)

// Default is the zero-config baseline.
func Default() Config {
	return Config{
		Terminal: TerminalOptions{
			Cursor:         "beam",
			Theme:          "default",
			FontSize:       DefaultFontPt,
			LineHeight:     1.0,
			Scrollback:     DefaultScrollback,
			ClipboardOSC52: OSC52Write,
		},
		Appearance: AppearanceConfig{UISize: DefaultUIPt, CodeSize: DefaultCodePt, Zoom: 100, Language: "auto", ProcessReadout: true, FollowSystem: true},
	}
}

// Normalize clamps every word to its documented vocabulary.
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
	c.Terminal.CWD = NormalizeCWDWord(c.Terminal.CWD)
	c.Terminal.SplitCWD = NormalizeSplitCWD(c.Terminal.SplitCWD)
	c.Terminal.DefaultProfile = strings.TrimSpace(c.Terminal.DefaultProfile)
	c.Terminal.CodepointMap = NormalizeCodepointMap(c.Terminal.CodepointMap)
	c.Terminal.ClipboardOSC52 = NormalizeClipboardOSC52(c.Terminal.ClipboardOSC52)
	c.Window.Cols = ClampWindowCols(c.Window.Cols)
	c.Window.Rows = ClampWindowRows(c.Window.Rows)
	for i := range c.Terminal.Profiles {
		p := &c.Terminal.Profiles[i]
		p.Name = strings.TrimSpace(p.Name)
		p.Shell = strings.TrimSpace(p.Shell)
		p.CWD = strings.TrimSpace(p.CWD)
		p.Icon = strings.TrimSpace(p.Icon)
		p.Color = NormalizeProfileColor(p.Color)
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

// NormalizeSplitCWD clamps split_cwd to inherited (""), initial or repo.
func NormalizeSplitCWD(word string) string {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "initial", "start":
		return "initial"
	case "repo", "root", "workspace", "workspaceroot":
		return "repo"
	}
	return ""
}

// NormalizeProfileColor keeps a #rgb/#rrggbb ink, dropping invalid input.
func NormalizeProfileColor(word string) string {
	w := strings.ToLower(strings.TrimSpace(word))
	if IsHexColor(w) {
		return w
	}
	return ""
}

// NormalizeCWDWord lowercases the two enum handles, keeps literals.
func NormalizeCWDWord(word string) string {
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
