package term

// colors.go bridges the terminal palette package to the view.

import (
	"github.com/antgroup/hugescm/internal/palette"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords"
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
	"github.com/egoist/mygo/ui"
)

// terminalTheme is the terminal palette.
type terminalTheme = palette.Theme

// ThemeByName resolves a theme name, falling back to default.
func ThemeByName(name string) palette.Theme { return palette.ByName(name) }

// ThemeNames lists the embedded catalog names.
func ThemeNames() []string { return palette.Names() }

// the search-match washes
var (
	termSearchFill = ui.RGBA(0xff, 0xc2, 0x5e, 0.35)
	// The active hit is a solid, deeper amber: no lighter middle and no
	// contrasting outline, just a heavier block that reads at a glance.
	termSearchActiveFill = ui.RGBA(0xd8, 0x8a, 0x0a, 0.85)
)

// PaletteSpecial resolves a dynamic-color slot, falling back to the theme.
func PaletteSpecial(rs *vt.RenderState, fallback ui.Color, slot grid.NamedColor) ui.Color {
	return palette.PaletteSpecial(rs, fallback, slot)
}

// ResolveColorTh resolves a grid color against a terminal theme.
func ResolveColorTh(th terminalTheme, c grid.Color, isFG bool, rs *vt.RenderState) ui.Color {
	return palette.ResolveColorTh(th, c, isFG, rs)
}

// ResolveColor resolves against the shell's own theme instance.
func (tv *TermView) ResolveColor(c grid.Color, isFG bool, rs *vt.RenderState) ui.Color {
	return tv.Theme.ResolveColor(c, isFG, rs)
}

// ColorSlotResolver answers OSC 4/10/11/12 color queries.
func (tv *TermView) ColorSlotResolver(slot int) *crosswords.ColorRGB {
	return tv.Theme.ColorSlot(slot)
}

// specialColorResolver answers OSC 5/13..19 color queries.
func (tv *TermView) specialColorResolver(kind crosswords.SpecialColor) *crosswords.ColorRGB {
	return tv.Theme.SpecialColor(kind)
}
