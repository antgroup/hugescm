package console

import (
	"strconv"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// vtfmt.go serializes the shared model back to VT: the wire form of an API-side repaint.

// appendStyleSGR appends the SGR sequence for a resolved style; a zero style falls back to attr under defaultAttr.
func appendStyleSGR(b []byte, style grid.Style, attr, defaultAttr Attr) []byte {
	if style == (grid.Style{}) {
		return appendAttrSGR(b, attr, defaultAttr)
	}
	// reset first so no facet leaks from the previous run; 24 slots cover every facet without heap growth.
	var scratch [24]int
	params := scratch[:1]
	params[0] = 0
	for _, f := range [...]struct {
		flag grid.CellFlags
		code int
	}{
		{grid.FlagBold, 1},
		{grid.FlagDim, 2},
		{grid.FlagItalic, 3},
		{grid.FlagUnderline, 4},
		{grid.FlagBlink, 5},
		{grid.FlagInverse, 7},
		{grid.FlagHide, 8},
		{grid.FlagStrikeout, 9},
	} {
		if style.Flags&f.flag != 0 {
			params = append(params, f.code)
		}
	}
	params = appendColorParams(params, style.FG, 30, 38)
	params = appendColorParams(params, style.BG, 40, 48)
	if style.UnderlineColor.Kind != grid.ColorDefault {
		params = append(params, 58)
		params = appendExtendedColor(params, style.UnderlineColor)
	}
	b = append(b, "\x1b["...)
	for i, p := range params {
		if i > 0 {
			b = append(b, ';')
		}
		b = strconv.AppendInt(b, int64(p), 10)
	}
	return append(b, 'm')
}

// appendAttrSGR appends the legacy 16-color SGR for attr, compared against defaultAttr.
func appendAttrSGR(b []byte, attr, defaultAttr Attr) []byte {
	const fgFacet = ForegroundBlue | ForegroundGreen | ForegroundRed | ForegroundIntensity
	const bgFacet = BackgroundBlue | BackgroundGreen | BackgroundRed | BackgroundIntensity
	if attr&(fgFacet|bgFacet) == defaultAttr&(fgFacet|bgFacet) && attr&CommonLvbReverseVideo == defaultAttr&CommonLvbReverseVideo {
		return append(b, "\x1b[m"...)
	}
	b = append(b, "\x1b["...)
	first := true
	add := func(code int) {
		if !first {
			b = append(b, ';')
		}
		first = false
		b = strconv.AppendInt(b, int64(code), 10)
	}
	if attr&fgFacet == defaultAttr&fgFacet {
		add(39)
	} else if idx := sgrColorInv[uint(attr)&0x7]; attr&ForegroundIntensity != 0 {
		add(90 + idx)
	} else {
		add(22)
		add(30 + idx)
	}
	if attr&bgFacet == defaultAttr&bgFacet {
		add(49)
	} else if idx := sgrColorInv[(uint(attr)>>4)&0x7]; attr&BackgroundIntensity != 0 {
		add(100 + idx)
	} else {
		add(40 + idx)
	}
	if attr&CommonLvbReverseVideo != 0 {
		add(7)
	} else {
		add(27)
	}
	return append(b, 'm')
}

// appendColorParams appends one fg/bg slot; base+0..7 and base+60..67 cover 16 colors, 5;n / 2;r;g;b the rest.
func appendColorParams(params []int, c grid.Color, base, extended int) []int {
	switch c.Kind {
	case grid.ColorNamed:
		if c.Named > 15 {
			return params
		}
		if c.Named < 8 {
			return append(params, base+int(c.Named))
		}
		return append(params, base+60+int(c.Named-8))
	case grid.ColorIndexed:
		switch {
		case c.Index < 8:
			return append(params, base+int(c.Index))
		case c.Index < 16:
			return append(params, base+60+int(c.Index-8))
		default:
			return append(append(params, extended, 5), int(c.Index))
		}
	case grid.ColorSpec:
		return append(append(params, extended), 2, int(c.R), int(c.G), int(c.B))
	}
	return params
}

// appendExtendedColor appends the 5;n / 2;r;g;b tail for the 58 underline-color slot.
func appendExtendedColor(params []int, c grid.Color) []int {
	if c.Kind == grid.ColorSpec {
		return append(params, 2, int(c.R), int(c.G), int(c.B))
	}
	if c.Kind == grid.ColorIndexed {
		return append(params, 5, int(c.Index))
	}
	return params
}

// RenderRect serializes an inclusive grid rect as explicit CUP + SGR runs + text, ending on the
// model cursor and pen. Wide tails are skipped; non-ASCII cells get their own CUP so runs cannot
// merge into one grapheme on the consuming parser.
func RenderRect(g *grid.Grid, rect Rect, defaultAttr Attr) []byte {
	return RenderRectAt(g, 0, rect, defaultAttr)
}

// RenderRectAt is RenderRect for a scrolled view: screen row r reads line topLine+r (negative lines
// are scrollback), so the console window can sit above the live bottom.
func RenderRectAt(g *grid.Grid, topLine grid.Line, rect Rect, defaultAttr Attr) []byte {
	cols, rows := g.Columns(), g.ScreenLines()
	x0, y0 := max(int(rect.Left), 0), max(int(rect.Top), 0)
	x1, y1 := min(int(rect.Right), cols-1), min(int(rect.Bottom), rows-1)
	var b []byte
	var lastStyle grid.Style
	var lastAttr Attr
	var lastLink *grid.Hyperlink
	have := false
	for y := y0; y <= y1; y++ {
		b = appendCUP(b, x0, y)
		col := x0
		row := g.Row(topLine + grid.Line(int32(y)))
		for x := x0; x <= x1; x++ {
			c := row.At(grid.Column(x))
			if c.Wide() == grid.WideSpacer {
				continue
			}
			if x != col {
				b = appendCUP(b, x, y)
				col = x
			}
			style := gridStyle(g, c)
			attr := ProjectAttr(style, defaultAttr)
			if !have || style != lastStyle || attr != lastAttr {
				b = appendStyleSGR(b, style, attr, defaultAttr)
				lastStyle, lastAttr, have = style, attr, true
			}
			var link *grid.Hyperlink
			if ex := g.ExtrasContent(c.ExtrasID()); ex != nil {
				link = ex.Hyperlink
			}
			if link != lastLink {
				b = appendHyperlinkOSC(b, link)
				lastLink = link
			}
			if !cellTextASCII(g, c) {
				b = appendCUP(b, x, y)
				col = x
			}
			b = appendCellText(b, g, c)
			if c.Wide() == grid.WideWide {
				col += 2
			} else {
				col++
			}
		}
	}
	if lastLink != nil {
		b = appendHyperlinkOSC(b, nil)
	}
	pos := g.CursorPos()
	parkRow, parkCol := int(pos.Row-topLine), int(pos.Col)
	if parkRow < 0 || parkRow >= rows {
		parkRow, parkCol = 0, 0
	}
	b = appendCUP(b, parkCol, parkRow)
	pen := g.PenStyle()
	return appendStyleSGR(b, pen, ProjectAttr(pen, defaultAttr), defaultAttr)
}

// appendHyperlinkOSC appends an OSC 8 open (nil closes) for the model→wire repaint.
func appendHyperlinkOSC(b []byte, link *grid.Hyperlink) []byte {
	if link == nil {
		return append(b, "\x1b]8;;\x1b\\"...)
	}
	b = append(b, "\x1b]8;id="...)
	b = append(b, link.ID()...)
	b = append(b, ';')
	b = append(b, link.URI()...)
	return append(b, "\x1b\\"...)
}

// appendCUP appends a 1-based cursor position.
func appendCUP(b []byte, col, row int) []byte {
	b = append(b, "\x1b["...)
	b = strconv.AppendInt(b, int64(row+1), 10)
	b = append(b, ';')
	b = strconv.AppendInt(b, int64(col+1), 10)
	return append(b, 'H')
}

// appendCellText appends a cell's glyph: base rune plus zero-width tail, blanks as a space.
func appendCellText(b []byte, g *grid.Grid, c grid.Cell) []byte {
	if c.Char() == 0 {
		b = append(b, ' ')
	} else {
		b = utf8.AppendRune(b, c.Char())
	}
	if ex := g.ExtrasContent(c.ExtrasID()); ex != nil {
		for _, r := range ex.Zerowidth {
			b = utf8.AppendRune(b, r)
		}
	}
	return b
}

// cellTextASCII reports whether a cell's glyph bytes stay 7-bit.
func cellTextASCII(g *grid.Grid, c grid.Cell) bool {
	if c.Char() >= 0x80 {
		return false
	}
	if ex := g.ExtrasContent(c.ExtrasID()); ex != nil {
		for _, r := range ex.Zerowidth {
			if r >= 0x80 {
				return false
			}
		}
	}
	return true
}
