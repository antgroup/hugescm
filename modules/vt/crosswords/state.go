package crosswords

import (
	"fmt"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// FormatState serializes the full buffer and terminal modes as a VT replay blob.
func (t *Crosswords) FormatState() []byte {
	cols := t.grid.Columns()
	if cols == 0 || t.grid.ScreenLines() == 0 {
		return nil
	}
	var out []byte
	// Neutralize range/margin/origin state before painting with absolute addressing.
	out = append(out, "\x1b[0m\x1b[?6l\x1b[?69l\x1b[r\x1b[?7h\x1b[H\x1b[2J"...)
	out = t.appendPaletteVt(out)

	mainGrid, altGrid := t.mainGrid, t.inactiveGrid
	mainGraphics, altGraphics := &t.graphicsScreen, &t.inactiveGraphicsScreen
	altActive := t.activePage == grid.PageAlt
	var apiGraphics graphicsScreen
	switch {
	case altActive:
		mainGraphics, altGraphics = &t.inactiveGraphicsScreen, &t.graphicsScreen
	case isAPIPage(t.activePage):
		// The console buffer is presented on the wire as the alternate screen.
		altGrid = t.PageGrid(t.activePage)
		altGraphics = &apiGraphics
		mainGraphics = &t.inactiveGraphicsScreen
		if t.apiGraphics != nil && t.apiGraphicsPage == grid.PageMain {
			mainGraphics = t.apiGraphics
		}
		altActive = true
	}
	current := styleSnapshot{}
	var currentLink *grid.Hyperlink
	out = t.appendBufferVt(out, mainGrid, cols, &current, &currentLink, mainGraphics)
	if altActive {
		out = appendKeyboardStackVt(out, t.inactiveKeyboardModeStack, t.inactiveKeyboardModeIdx)
	} else {
		out = appendKeyboardStackVt(out, t.keyboardModeStack, t.keyboardModeIdx)
	}

	// Paint the parked alt screen too, so a later swap is faithful.
	out = append(out, "\x1b[0m\x1b[?1049h\x1b[H\x1b[2J"...)
	current = styleSnapshot{}
	currentLink = nil
	out = t.appendBufferVt(out, altGrid, cols, &current, &currentLink, altGraphics)
	if altActive {
		out = appendKeyboardStackVt(out, t.keyboardModeStack, t.keyboardModeIdx)
	} else {
		out = appendKeyboardStackVt(out, t.inactiveKeyboardModeStack, t.inactiveKeyboardModeIdx)
	}
	if !altActive {
		out = append(out, "\x1b[?1049l"...)
	}

	out = t.appendCharsetVt(out)
	out = t.appendTabsVt(out, cols)
	out = t.appendScrollRegionVt(out)
	out = t.appendModeVt(out)
	return t.appendCursorVt(out)
}

// appendKeyboardStackVt replays a screen's kitty keyboard-mode ring as pushes so a fresh terminal restores its top and pop order.
func appendKeyboardStackVt(out []byte, stack [keyboardModeStackMaxDepth]uint8, idx int) []byte {
	if idx < 0 || idx >= keyboardModeStackMaxDepth {
		idx = 0
	}
	nonzero := false
	for _, v := range stack {
		if v != 0 {
			nonzero = true
			break
		}
	}
	if !nonzero {
		return out
	}
	for step := 1; step <= keyboardModeStackMaxDepth; step++ {
		out = append(out, fmt.Sprintf("\x1b[>%du", stack[(idx+step)%keyboardModeStackMaxDepth])...)
	}
	return out
}

// appendBufferVt prints history then screen; CRLF between rows scrolls history into the client.
func (t *Crosswords) appendBufferVt(out []byte, g *grid.Grid, cols int, current *styleSnapshot, currentLink **grid.Hyperlink, gs *graphicsScreen) []byte {
	top := g.TopmostLine()
	bottom := g.BottommostLine()
	for line := top; line <= bottom; line++ {
		out = t.appendRowVt(out, g, line, cols, current, currentLink)
		out = t.appendRowGraphicsVt(out, gs, int(line))
		if line < bottom {
			out = append(out, '\r', '\n')
		}
	}
	out = appendHyperlinkVt(out, nil)
	*currentLink = nil
	return t.appendScreenGraphicsVt(out, gs)
}

// appendRowVt writes one row's cells up to the last non-default cell.
func (t *Crosswords) appendRowVt(out []byte, g *grid.Grid, line grid.Line, cols int, current *styleSnapshot, currentLink **grid.Hyperlink) []byte {
	out = append(out, "\x1b[0m\x1b[K"...)
	*current = styleSnapshot{}
	row := g.Row(line)
	last := t.stateLastContentCol(g, row, cols)
	for col := 0; col <= last; {
		cell := row.At(grid.Column(col))
		if cell.IsSpacer() {
			col++
			continue
		}
		style := t.styleOfGrid(g, cell)
		if style != *current {
			out = writeSgr(out, style)
			*current = style
		}
		var link *grid.Hyperlink
		if ex := g.ExtrasContent(cell.ExtrasID()); ex != nil {
			link = ex.Hyperlink
		}
		if link != *currentLink {
			out = appendHyperlinkVt(out, link)
			*currentLink = link
		}
		c := cell.Char()
		if c == 0 {
			c = ' '
		}
		out = append(out, []byte(string(c))...)
		if ex := g.ExtrasContent(cell.ExtrasID()); ex != nil {
			for _, z := range ex.ZeroWidth {
				out = append(out, []byte(string(z))...)
			}
		}
		if cell.IsWide() {
			col += 2
		} else {
			col++
		}
	}
	return out
}

func (t *Crosswords) stateLastContentCol(g *grid.Grid, row grid.RowRef, cols int) int {
	for col := cols - 1; col >= 0; col-- {
		cell := row.At(grid.Column(col))
		if cell.IsSpacer() {
			continue
		}
		c := cell.Char()
		if c != 0 {
			return col
		}
		if ex := g.ExtrasContent(cell.ExtrasID()); ex != nil && ex.Hyperlink != nil {
			return col
		}
		if t.styleOfGrid(g, cell) != (styleSnapshot{}) {
			return col
		}
	}
	return -1
}

// appendHyperlinkVt opens link (OSC 8 with its id) or closes the active one when nil.
func appendHyperlinkVt(out []byte, link *grid.Hyperlink) []byte {
	if link == nil {
		return append(out, "\x1b]8;;\x1b\\"...)
	}
	out = append(out, "\x1b]8;id="...)
	out = append(out, link.ID()...)
	out = append(out, ';')
	out = append(out, link.URI()...)
	return append(out, "\x1b\\"...)
}

func (t *Crosswords) styleOfGrid(g *grid.Grid, c grid.Cell) styleSnapshot {
	if c.IsBGOnly() {
		return styleSnapshot{bg: c.BGOnlyColor()}
	}
	st := g.StyleContent(c.StyleID())
	return styleSnapshot{
		flags:          st.Flags & grid.SgrFlagsMask(),
		fg:             st.FG,
		bg:             st.BG,
		underlineColor: st.UnderlineColor,
	}
}

func (t *Crosswords) appendPaletteVt(out []byte) []byte {
	if t.palette != nil {
		for index, color := range t.palette {
			if color == nil {
				continue
			}
			switch index {
			case int(grid.NamedForeground):
				out = append(out, fmt.Sprintf("\x1b]10;rgb:%02x/%02x/%02x\x1b\\", color.R, color.G, color.B)...)
			case int(grid.NamedBackground):
				out = append(out, fmt.Sprintf("\x1b]11;rgb:%02x/%02x/%02x\x1b\\", color.R, color.G, color.B)...)
			case int(grid.NamedCursor):
				out = append(out, fmt.Sprintf("\x1b]12;rgb:%02x/%02x/%02x\x1b\\", color.R, color.G, color.B)...)
			default:
				if index > 255 {
					continue
				}
				out = append(out, fmt.Sprintf("\x1b]4;%d;rgb:%02x/%02x/%02x\x1b\\", index, color.R, color.G, color.B)...)
			}
		}
	}
	for index, color := range t.specialColors {
		kind := SpecialColor(index)
		if color == nil || (kind > SpecialItalic && kind < SpecialMouseForeground) {
			continue
		}
		code := kind.oscSetCode()
		switch {
		case kind <= SpecialItalic:
			out = append(out, fmt.Sprintf("\x1b]5;%d;rgb:%02x/%02x/%02x\x1b\\", kind, color.R, color.G, color.B)...)
		case kind <= SpecialHighlightForeground:
			out = append(out, fmt.Sprintf("\x1b]%d;rgb:%02x/%02x/%02x\x1b\\", code, color.R, color.G, color.B)...)
		default:
			if special, ok := kittyColorSpecialFor(kind); ok {
				out = append(out, fmt.Sprintf("\x1b]21;%s=rgb:%02x/%02x/%02x\x1b\\", special.keyName(), color.R, color.G, color.B)...)
			}
		}
	}
	return out
}

func (t *Crosswords) appendCharsetVt(out []byte) []byte {
	designators := [4]byte{'(', ')', '*', '+'}
	for i, charset := range t.charsets {
		code := byte('B')
		switch charset {
		case StdSpecialCharacterAndLineDrawing:
			code = '0'
		case StdBritish:
			code = 'A'
		}
		out = append(out, 0x1b, designators[i], code)
	}
	if t.activeCharset == CharsetG1 {
		out = append(out, 0x0e)
	} else {
		out = append(out, 0x0f)
	}
	return out
}

func (t *Crosswords) appendTabsVt(out []byte, cols int) []byte {
	out = append(out, "\x1b[3g"...)
	for col := range cols {
		if t.tabs.at(col) {
			out = append(out, fmt.Sprintf("\x1b[1;%dH\x1bH", col+1)...)
		}
	}
	return out
}

func (t *Crosswords) appendScrollRegionVt(out []byte) []byte {
	top := int(t.scrollStart) + 1
	bottom := int(t.scrollEnd)
	if top < 1 {
		top = 1
	}
	if bottom < top {
		bottom = top
	}
	out = append(out, fmt.Sprintf("\x1b[%d;%dr", top, bottom)...)
	if t.mode.Has(ModeLeftRightMargin) {
		out = append(out, "\x1b[?69h"...)
		out = append(out, fmt.Sprintf("\x1b[%d;%ds", int(t.marginLeft)+1, int(t.marginRightEx))...)
	} else {
		out = append(out, "\x1b[?69l"...)
	}
	return out
}

func (t *Crosswords) appendModeVt(out []byte) []byte {
	set := func(private bool, code int, on bool) {
		prefix := "\x1b["
		if private {
			prefix = "\x1b[?"
		}
		if on {
			out = append(out, fmt.Sprintf("%s%dh", prefix, code)...)
			return
		}
		out = append(out, fmt.Sprintf("%s%dl", prefix, code)...)
	}
	set(false, int(NamedModeInsert), t.mode.Has(ModeInsert))
	set(false, int(NamedModeLineFeedNewLine), t.mode.Has(ModeLineFeedNewLine))
	set(true, int(PrivateCursorKeys), t.mode.Has(ModeAppCursor))
	set(true, int(PrivateOrigin), t.mode.Has(ModeOrigin))
	set(true, int(PrivateLineWrap), t.mode.Has(ModeLineWrap))
	set(true, int(PrivateShowCursor), t.mode.Has(ModeShowCursor))
	set(true, int(PrivateBlinkingCursor), t.blinkingCursor)
	set(true, int(PrivateAlternateScroll), t.mode.Has(ModeAlternateScroll))
	set(true, int(PrivateReportFocusInOut), t.mode.Has(ModeFocusInOut))
	set(true, int(PrivateBracketedPaste), t.mode.Has(ModeBracketedPaste))
	set(true, int(PrivatePasteEvents), t.mode.Has(ModePasteEvents))
	// Mouse event/encoding modes are mutually exclusive and each reset clears the family, so set the active one last.
	mouse := 0
	switch {
	case t.mode.Has(ModeMouseReportX10):
		mouse = int(PrivateReportX10MouseClicks)
	case t.mode.Has(ModeMouseReportClick):
		mouse = int(PrivateReportMouseClicks)
	case t.mode.Has(ModeMouseDrag):
		mouse = int(PrivateReportCellMouseMotion)
	case t.mode.Has(ModeMouseMotion):
		mouse = int(PrivateReportAllMouseMotion)
	}
	for _, code := range []int{
		int(PrivateReportX10MouseClicks), int(PrivateReportMouseClicks),
		int(PrivateReportCellMouseMotion), int(PrivateReportAllMouseMotion),
	} {
		if code != mouse {
			set(true, code, false)
		}
	}
	if mouse != 0 {
		set(true, mouse, true)
	}
	encoding := 0
	switch {
	case t.mode.Has(ModeUtf8Mouse):
		encoding = int(PrivateUtf8Mouse)
	case t.mode.Has(ModeSgrMouse):
		encoding = int(PrivateSgrMouse)
	case t.mode.Has(ModeUrxvtMouse):
		encoding = int(PrivateUrxvtMouse)
	}
	for _, code := range []int{int(PrivateUtf8Mouse), int(PrivateSgrMouse), int(PrivateUrxvtMouse)} {
		if code != encoding {
			set(true, code, false)
		}
	}
	if encoding != 0 {
		set(true, encoding, true)
	}
	set(true, int(PrivateGraphemeCluster), t.mode.Has(ModeGraphemeCluster))
	set(true, int(PrivateReverseWrap), t.mode.Has(ModeReverseWrap))
	set(true, int(PrivateReverseWrapExtended), t.mode.Has(ModeReverseWrapExtended))
	set(true, int(PrivateSixelDisplayMode), t.mode.Has(ModeSixelDisplay))
	set(true, int(PrivateSixelCursorRight), t.mode.Has(ModeSixelCursorRight))
	set(true, int(PrivateSixelPrivPalette), t.mode.Has(ModeSixelPrivPalette))
	set(true, int(PrivateReverseVideo), t.mode.Has(ModeReverseVideo))
	if t.mode.Has(ModeAppKeypad) {
		out = append(out, "\x1b="...)
	} else {
		out = append(out, "\x1b>"...)
	}
	out = append(out, fmt.Sprintf("\x1b[%c q", t.decscusrCode())...)
	if t.modifyOtherKeys != 0 {
		out = append(out, fmt.Sprintf("\x1b[>4;%dm", t.modifyOtherKeys)...)
	}
	return out
}

func (t *Crosswords) appendCursorVt(out []byte) []byte {
	pos := t.grid.CursorPos()
	row := int(pos.Row) + 1
	if t.mode.Has(ModeOrigin) {
		row = max(int(pos.Row)-int(t.scrollStart)+1, 1)
	}
	col := int(pos.Col) + 1
	out = append(out, fmt.Sprintf("\x1b[%d;%dH", row, col)...)
	return out
}
