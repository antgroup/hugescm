// Package console holds the console (Win32 CHAR_INFO) semantics over the shared
// modules/vt/grid storage: legacy 16-color attributes, their projection to and from
// grid styles, the arithmetic that turns console state mutations into VT bytes,
// and the console buffer operations that drive the same cells the VT ingress
// writes. It carries no Windows ABI types and does not import pkg/conosta; the
// Windows-facing adapter projects into this package.
package console

import "github.com/antgroup/hugescm/modules/vt/grid"

// Attr is a Win32 console cell attribute: foreground/background color bits plus the LVB flags.
type Attr uint16

// Win32 console attribute bits (wincon.h).
const (
	ForegroundBlue      Attr = 0x0001
	ForegroundGreen     Attr = 0x0002
	ForegroundRed       Attr = 0x0004
	ForegroundIntensity Attr = 0x0008
	BackgroundBlue      Attr = 0x0010
	BackgroundGreen     Attr = 0x0020
	BackgroundRed       Attr = 0x0040
	BackgroundIntensity Attr = 0x0080
	// CommonLvbReverseVideo is COMMON_LVB_REVERSE_VIDEO.
	CommonLvbReverseVideo Attr = 0x4000
	// CommonLvbUnderscore is COMMON_LVB_UNDERSCORE.
	CommonLvbUnderscore Attr = 0x8000
	// CommonLvbLeadingByte marks the lead half of a wide CHAR_INFO pair.
	CommonLvbLeadingByte Attr = 0x0100
	// CommonLvbTrailingByte marks the tail half of a wide CHAR_INFO pair.
	CommonLvbTrailingByte Attr = 0x0200

	fgAll = ForegroundBlue | ForegroundGreen | ForegroundRed | ForegroundIntensity
	bgAll = BackgroundBlue | BackgroundGreen | BackgroundRed | BackgroundIntensity
)

// sgrColor maps an ECMA-48 color index (0..7) to Win32 fg bits; the mapping is its own inverse.
var sgrColor = [8]Attr{
	0, ForegroundRed, ForegroundGreen, ForegroundRed | ForegroundGreen,
	ForegroundBlue, ForegroundRed | ForegroundBlue, ForegroundGreen | ForegroundBlue,
	ForegroundRed | ForegroundGreen | ForegroundBlue,
}

// sgrColorInv maps Win32 fg/bg color bits (0..7) back to the ECMA-48 color index.
var sgrColorInv = [8]int{0, 4, 2, 6, 1, 5, 3, 7}

// sgrPalette is the canonical 16-color palette in 0xRRGGBB order (0-7 normal, 8-15 bright).
var sgrPalette = [16]uint32{
	0x000000, 0x800000, 0x008000, 0x808000, 0x000080, 0x800080, 0x008080, 0xc0c0c0,
	0x808080, 0xff0000, 0x00ff00, 0xffff00, 0x0000ff, 0xff00ff, 0x00ffff, 0xffffff,
}

// StyleOf returns the minimal grid style whose legacy projection is attr under defaultAttr.
func StyleOf(attr, defaultAttr Attr) grid.Style {
	var st grid.Style
	if attr&fgAll != defaultAttr&fgAll {
		st.FG = grid.Color{Kind: grid.ColorIndexed, Index: uint8(sgrColor[attr&0x7])}
		if attr&ForegroundIntensity != 0 {
			st.Flags |= grid.FlagBold
		}
	}
	if attr&bgAll != defaultAttr&bgAll {
		idx := uint8(sgrColor[(attr>>4)&0x7])
		if attr&BackgroundIntensity != 0 {
			idx += 8
		}
		st.BG = grid.Color{Kind: grid.ColorIndexed, Index: idx}
	}
	if attr&CommonLvbReverseVideo != 0 && defaultAttr&CommonLvbReverseVideo == 0 {
		st.Flags |= grid.FlagInverse
	}
	if attr&CommonLvbUnderscore != 0 && defaultAttr&CommonLvbUnderscore == 0 {
		st.Flags |= grid.FlagUnderline
	}
	return st
}

// ProjectAttr maps style back onto the legacy 16-color attribute, preserving defaultAttr's non-color facets.
func ProjectAttr(style grid.Style, defaultAttr Attr) Attr {
	a := defaultAttr &^ (fgAll | bgAll)
	if style.FG.Kind == grid.ColorDefault {
		a |= defaultAttr & fgAll
	} else if bits, ok := legacyColorBits(style.FG); ok {
		a |= bits
	}
	if style.BG.Kind == grid.ColorDefault {
		a |= defaultAttr & bgAll
	} else if bits, ok := legacyColorBits(style.BG); ok {
		a |= bits << 4
	}
	if style.Flags&grid.FlagBold != 0 {
		a |= ForegroundIntensity
	}
	if style.Flags&grid.FlagInverse != 0 {
		a |= CommonLvbReverseVideo
	}
	if style.Flags&grid.FlagUnderline != 0 {
		a |= CommonLvbUnderscore
	}
	return a
}

// legacyColorBits maps a grid color to fg bits plus the intensity bit for the 8..15 half.
func legacyColorBits(c grid.Color) (Attr, bool) {
	var idx int
	switch c.Kind {
	case grid.ColorNamed:
		if c.Named > grid.NamedLightWhite {
			return 0, false
		}
		idx = int(c.Named)
	case grid.ColorIndexed:
		idx = int(c.Index)
		if idx >= 16 {
			idx = nearestLegacy(indexedRGB(idx))
		}
	case grid.ColorSpec:
		idx = nearestLegacy(uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B))
	default:
		return 0, false
	}
	bright := idx >= 8
	if bright {
		idx -= 8
	}
	bits := sgrColor[idx]
	if bright {
		bits |= ForegroundIntensity
	}
	return bits, true
}

// indexedRGB expands an xterm 256-color index to 0xRRGGBB.
func indexedRGB(v int) uint32 {
	if v < 16 {
		return sgrPalette[v]
	}
	if v < 232 {
		levels := [6]uint32{0, 95, 135, 175, 215, 255}
		v -= 16
		return levels[(v/36)%6]<<16 | levels[(v/6)%6]<<8 | levels[v%6]
	}
	g := uint32(8 + 10*(v-232))
	return g<<16 | g<<8 | g
}

// nearestLegacy returns the closest 16-color palette index to rgb.
func nearestLegacy(rgb uint32) int {
	r, g, b := int(rgb>>16&0xff), int(rgb>>8&0xff), int(rgb&0xff)
	best, bestD := 0, 1<<30
	for i, p := range sgrPalette {
		dr, dg, db := r-int(p>>16&0xff), g-int(p>>8&0xff), b-int(p&0xff)
		if d := dr*dr + dg*dg + db*db; d < bestD {
			best, bestD = i, d
		}
	}
	return best
}
