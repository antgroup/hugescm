package palette

// theme.go defines the terminal palette and its color resolvers.

import (
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords"
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
	"github.com/egoist/mygo/ui"
)

// Theme is one complete terminal palette.
type Theme struct {
	Name         string
	Label        string
	BG, FG       ui.Color
	Cursor       ui.Color
	Sel          ui.Color
	SelDeclared  bool // the theme declared its own selection alpha
	ANSI         [16]ui.Color
	CursorAccent ui.Color

	// light-theme optimizer state; the cache is per shell
	trueOptOn        bool
	trueOptThr       float64
	trueOptDire      float64
	trueOptReduceSat bool
	trueOptKeepExact bool
	trueOptCache     map[uint64]ui.Color
	trueOptCachePrev map[uint64]ui.Color
}

// ResolveColor resolves a grid color against the theme.
func (t Theme) ResolveColor(c grid.Color, isFG bool, rs *vt.RenderState) ui.Color {
	return ResolveColorTh(t, c, isFG, rs)
}

// PaletteSpecial resolves a dynamic-color slot, falling back to the theme.
func PaletteSpecial(rs *vt.RenderState, fallback ui.Color, slot grid.NamedColor) ui.Color {
	if rs == nil {
		return fallback
	}
	if c, ok := rs.PaletteColor(int(slot)); ok {
		return ui.RGB(c.R, c.G, c.B)
	}
	return fallback
}

// ResolveColorTh resolves a grid color against a terminal theme.
func ResolveColorTh(th Theme, c grid.Color, isFG bool, rs *vt.RenderState) ui.Color {
	defaulted := PaletteSpecial(rs, th.FG, grid.NamedForeground)
	if !isFG {
		defaulted = PaletteSpecial(rs, th.BG, grid.NamedBackground)
	}
	switch c.Kind {
	case grid.ColorDefault:
		return defaulted
	case grid.ColorIndexed:
		if rgb, ok := rs.PaletteColor(int(c.Index)); ok {
			return ui.RGB(rgb.R, rgb.G, rgb.B)
		}
		return IndexedColor(th, int(c.Index))
	case grid.ColorSpec:
		return ui.RGB(c.R, c.G, c.B)
	case grid.ColorNamed:
		switch {
		case c.Named == grid.NamedForeground:
			return PaletteSpecial(rs, th.FG, grid.NamedForeground)
		case c.Named == grid.NamedBackground:
			return PaletteSpecial(rs, th.BG, grid.NamedBackground)
		case c.Named == grid.NamedLightForeground:
			return th.ANSI[15]
		case c.Named >= grid.NamedLightBlack && c.Named <= grid.NamedLightWhite:
			return th.ANSI[8+int(c.Named-grid.NamedLightBlack)]
		case c.Named < 16:
			return th.ANSI[int(c.Named)]
		}
		return defaulted
	}
	return defaulted
}

// ColorSlot answers OSC 4/10/11/12 color queries.
func (t Theme) ColorSlot(slot int) *crosswords.ColorRGB {
	var c ui.Color
	switch {
	case slot >= 0 && slot < 16:
		c = t.ANSI[slot]
	case slot == int(grid.NamedForeground):
		c = t.FG
	case slot == int(grid.NamedBackground):
		c = t.BG
	case slot == int(grid.NamedCursor):
		c = t.Cursor
	case slot == int(grid.NamedLightForeground):
		c = t.ANSI[15]
	case slot >= int(grid.NamedLightBlack) && slot <= int(grid.NamedLightWhite):
		c = t.ANSI[8+slot-int(grid.NamedLightBlack)]
	case slot >= 16 && slot < 256:
		c = IndexedColor(t, slot)
	default:
		return nil
	}
	cc := crosswords.ColorRGB{R: c.R, G: c.G, B: c.B}
	return &cc
}

// SpecialColor answers OSC 5/13..19 color queries.
func (t Theme) SpecialColor(kind crosswords.SpecialColor) *crosswords.ColorRGB {
	var c ui.Color
	switch kind {
	case crosswords.SpecialHighlightBackground:
		c = t.Sel
	case crosswords.SpecialHighlightForeground:
		c = t.FG
	default:
		return nil
	}
	cc := crosswords.ColorRGB{R: c.R, G: c.G, B: c.B}
	return &cc
}

// IndexedColor expands the xterm 256-color cube and gray ramp.
func IndexedColor(th Theme, i int) ui.Color {
	switch {
	case i < 16:
		return th.ANSI[i]
	case i < 232:
		c := i - 16
		s := [3]int{c / 36, (c / 6) % 6, c % 6}
		step := func(v int) uint8 {
			if v == 0 {
				return 0
			}
			return uint8(55 + v*40)
		}
		return ui.RGB(step(s[0]), step(s[1]), step(s[2]))
	default:
		v := uint8(i-232)*10 + 8
		return ui.RGB(v, v, v)
	}
}
