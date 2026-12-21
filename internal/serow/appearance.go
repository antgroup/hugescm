package serow

// appearance.go resolves font stacks and size tiers.

import (
	"strings"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/palette"
	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// systemUIFont is the platform's UI font stack.
	systemUIFont = `-apple-system, BlinkMacSystemFont, "Segoe UI", "Noto Sans", "Noto Sans CJK SC", Cantarell, "DejaVu Sans", sans-serif`
	// systemMonoFont is the platform's monospace stack.
	systemMonoFont = `ui-monospace, "SF Mono", Menlo, Consolas, "Cascadia Mono", "DejaVu Sans Mono", "Noto Sans Mono", monospace`
)

// the resolved font stacks and type sizes
var (
	uiFontStack = ""
	diffFont    = systemMonoFont

	// uiPt and codePt are the type sizes the size sheet derives from,
	// in points; they start on the shipped defaults so a bare sizes()
	// call (a probe) still measures something.
	uiPt   float32 = float32(config.DefaultUIPt)
	codePt float32 = float32(config.DefaultCodePt)
	// uiZoom is the window's content zoom; 1 = designed size.
	uiZoom float32 = 1
)

// resolveFont puts the user's family in front of the platform stack.
func resolveFont(family, stack string) string {
	family = strings.TrimSpace(family)
	if family == "" {
		return stack
	}
	return family + ", " + stack
}

// applyAppearance refreshes the font globals from the config.
func (a *App) applyAppearance() {
	a.mu.Lock()
	ui, code := a.uiFont, a.codeFont
	uiSize, codeSize := a.uiSize, a.codeSize
	zoom := a.zoomPct
	a.mu.Unlock()
	uiFontStack = resolveFont(ui, systemUIFont)
	diffFont = resolveFont(code, systemMonoFont)
	uiPt = float32(uiSize)
	codePt = float32(codeSize)
	uiZoom = float32(config.ClampZoom(zoom)) / 100
}

// fontFamilyCache holds the platform font list once.
var fontFamilyCache []ui.FontFamily

func fontFamilies() []ui.FontFamily {
	if fontFamilyCache == nil {
		fontFamilyCache = ui.FontFamilies()
	}
	return fontFamilyCache
}

// uiFontOptions returns the font select's options.
func uiFontOptions(monoOnly bool) []string {
	out := []string{"System default"}
	seen := map[string]bool{"System default": true}
	for _, f := range fontFamilies() {
		if monoOnly && !f.Monospaced {
			continue
		}
		if f.Name == "" || seen[f.Name] {
			continue
		}
		seen[f.Name] = true
		out = append(out, f.Name)
	}
	return out
}

// terminalThemeName resolves the terminal theme name.
func (a *App) terminalThemeName() string {
	a.mu.Lock()
	word, dark := a.termTheme, a.dark
	a.mu.Unlock()
	if word == "" {
		word = "default"
	}
	if word == "default" {
		if dark {
			return "zeta-dark"
		}
		return "zeta-light"
	}
	return word
}

// glassEnabled reports whether the window material is on.
func (a *App) glassEnabled() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.glassOn
}

// followSystemOn reports whether the window follows OS light/dark.
func (a *App) followSystemOn() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.followSystem
}

// pinnedDark reports the fixed appearance while followSystem is off: the
// named theme's own polarity when one is chosen, else the pinned flag.
func (a *App) pinnedDark() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.followSystem {
		return a.dark
	}
	if a.termTheme != "" && a.termTheme != "default" && palette.Known(a.termTheme) {
		return palette.ByName(a.termTheme).IsDark()
	}
	return a.fixedDark
}

// applyWindowTheme aims the window's mygo palettes at the configured
// appearance: system-following or pinned.
func (a *App) applyWindowTheme(c *ui.Context) {
	light, dark := appTheme(false), appTheme(true)
	if a.glassEnabled() {
		// The window material shows only where the view draws no opaque
		// background; clear the engine's default floor so the surface's
		// own translucent plate is what composites over it.
		light.Background = style.Transparent
		dark.Background = style.Transparent
	}
	if a.followSystemOn() {
		c.SetThemes(light, dark)
		return
	}
	if a.pinnedDark() {
		c.SetTheme(dark)
	} else {
		c.SetTheme(light)
	}
}

// terminalPreviewTheme returns the theme a settings row previews.
func (a *App) terminalPreviewTheme(name string) palette.Theme {
	if name == "default" {
		name = a.terminalThemeName()
	}
	return term.ThemeByName(name)
}
