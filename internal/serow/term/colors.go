package term

// colors.go bridges the terminal palette package to the view.

import (
	"github.com/antgroup/hugescm/internal/palette"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords"
	"github.com/antgroup/hugescm/modules/vt/grid"
	s "github.com/egoist/mygo/style"
)

// terminalTheme is the terminal palette.
type terminalTheme = palette.Theme

// ThemeByName resolves a theme name, falling back to default.
func ThemeByName(name string) palette.Theme { return palette.ByName(name) }

// ThemeNames lists the embedded catalog names.
func ThemeNames() []string { return palette.Names() }

// the search-match washes
var (
	termSearchFill = s.RGBA(0xff, 0xc2, 0x5e, 0.35)
	// The active hit is a solid, deeper amber: no lighter middle and no
	// contrasting outline, just a heavier block that reads at a glance.
	termSearchActiveFill = s.RGBA(0xd8, 0x8a, 0x0a, 0.85)
)

// PaletteSpecial resolves a dynamic-color slot, falling back to the theme.
func PaletteSpecial(rs *vt.RenderState, fallback s.Color, slot grid.NamedColor) s.Color {
	return palette.PaletteSpecial(rs, fallback, slot)
}

// ResolveColor resolves against the shell's own theme instance.
func (tv *View) ResolveColor(c grid.Color, isFG bool, rs *vt.RenderState) s.Color {
	return tv.Theme.ResolveColor(c, isFG, rs)
}

// ColorSlotResolver answers OSC 4/10/11/12 color queries.
func (tv *View) ColorSlotResolver(slot int) *crosswords.ColorRGB {
	return tv.Theme.ColorSlot(slot)
}

// specialColorResolver answers OSC 5/13..19 and OSC 21 special color queries.
func (tv *View) specialColorResolver(kind crosswords.SpecialColor) *crosswords.ColorRGB {
	if kind == crosswords.SpecialVisualBell {
		c := tv.BellColor()
		if c.A == 0 {
			c = tv.Theme.ANSI[1]
		}
		return &crosswords.ColorRGB{R: c.R, G: c.G, B: c.B}
	}
	return tv.Theme.SpecialColor(kind)
}
