package vt

// history_sgr.go — the styled whole-grid readback: soft wraps joined, trailing blanks trimmed, cells re-emitted as ANSI escapes.

import (
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// sgrStyle is the cell state a replay emits; zero is the default pen.
type sgrStyle struct {
	fg, bg grid.Color
	flags  grid.CellFlags
}

func (s sgrStyle) zero() bool { return s == sgrStyle{} }

// historyPen reads one cell's replay pen; bg-only cells carry their color inline.
func historyPen(g *grid.Grid, cell grid.Cell) sgrStyle {
	if cell.IsBGOnly() {
		return sgrStyle{bg: cell.BGOnlyColor()}
	}
	st := g.StyleContent(cell.StyleID())
	return sgrStyle{fg: st.FG, bg: st.BG, flags: st.Flags}
}

// historyCellSkipped reports cells that render no glyph of their own: wide spacers and text-block followers.
func historyCellSkipped(cell grid.Cell) bool {
	return cell.IsSpacer() || cell.IsLeadingSpacer() || cell.HasTextBlockRow() || cell.HasTextBlockBelow()
}

// historyCellHasText reports whether a cell survives trailing-blank trimming.
func historyCellHasText(g *grid.Grid, cell grid.Cell) bool {
	if cell.IsBGOnly() {
		return !cell.BGOnlyColor().IsDefault()
	}
	ex := g.ExtrasContent(cell.ExtrasID())
	if ex != nil && ex.Block().Scale != 0 {
		return ex.Block().Text != ""
	}
	if ch := cell.Char(); ch != 0 && ch != ' ' {
		return true
	}
	if ex != nil && len(ex.ZeroWidth) > 0 {
		return true
	}
	pen := historyPen(g, cell)
	return !pen.bg.IsDefault() ||
		pen.flags&(grid.AllUnderlinesMask()|grid.FlagInverse|grid.FlagStrikeout) != 0
}

// appendHistoryCell appends a cell's glyphs, a block lead exporting its payload and every cell its combining tail.
func appendHistoryCell(b *strings.Builder, g *grid.Grid, cell grid.Cell) {
	if cell.IsBGOnly() {
		b.WriteByte(' ')
		return
	}
	ex := g.ExtrasContent(cell.ExtrasID())
	if ex != nil && ex.Block().Scale != 0 {
		b.WriteString(ex.Block().Text)
		for _, zr := range ex.ZeroWidth {
			b.WriteRune(zr)
		}
		return
	}
	if r := cell.Char(); r == 0 {
		b.WriteByte(' ')
	} else {
		b.WriteRune(r)
	}
	if ex != nil {
		for _, zr := range ex.ZeroWidth {
			b.WriteRune(zr)
		}
	}
}

// appendHistoryRow writes one row's glyphs, trimming trailing blanks and returning to the default pen.
func appendHistoryRow(b *strings.Builder, g *grid.Grid, row grid.RowRef, cols int) {
	if !row.Valid() {
		return
	}
	last := -1
	for c := 0; c < cols && c < row.Len(); c++ {
		cell := row.At(grid.Column(c))
		if historyCellSkipped(cell) {
			continue
		}
		if historyCellHasText(g, cell) {
			last = c
		}
	}
	if last < 0 {
		return
	}
	pen := sgrStyle{}
	for c := 0; c <= last && c < cols && c < row.Len(); c++ {
		cell := row.At(grid.Column(c))
		if historyCellSkipped(cell) {
			continue
		}
		if st := historyPen(g, cell); st != pen {
			if !pen.zero() {
				b.WriteString("\x1b[0m")
			}
			if !st.zero() {
				b.WriteString(sgrSequence(st))
			}
			pen = st
		}
		appendHistoryCell(b, g, cell)
	}
	if !pen.zero() {
		b.WriteString("\x1b[0m")
	}
}

// sgrSequence builds the whitelisted SGR for one style.
func sgrSequence(st sgrStyle) string {
	var params []string
	if st.flags.Has(grid.FlagBold) {
		params = append(params, "1")
	}
	if st.flags.Has(grid.FlagDim) {
		params = append(params, "2")
	}
	if st.flags.Has(grid.FlagItalic) {
		params = append(params, "3")
	}
	if st.flags&grid.AllUnderlinesMask() != 0 {
		params = append(params, "4")
	}
	if st.flags.Has(grid.FlagInverse) {
		params = append(params, "7")
	}
	if st.flags.Has(grid.FlagHide) {
		params = append(params, "8")
	}
	if st.flags.Has(grid.FlagStrikeout) {
		params = append(params, "9")
	}
	params = append(params, sgrColor(st.fg, true), sgrColor(st.bg, false))
	return "\x1b[" + strings.Join(params, ";") + "m"
}

// sgrColor maps a grid color onto an SGR parameter, defaulting theme slots the ANSI palette cannot name.
func sgrColor(c grid.Color, fg bool) string {
	def := "49"
	if fg {
		def = "39"
	}
	switch c.Kind() {
	case grid.ColorNamed:
		n := c.Named()
		if n <= 7 {
			if fg {
				return strconv.Itoa(30 + int(n))
			}
			return strconv.Itoa(40 + int(n))
		}
		if n <= 15 {
			if fg {
				return strconv.Itoa(90 + int(n) - 8)
			}
			return strconv.Itoa(100 + int(n) - 8)
		}
		if fg && n == grid.NamedLightForeground {
			return "97"
		}
		return def
	case grid.ColorIndexed:
		if fg {
			return "38;5;" + strconv.Itoa(int(c.Index()))
		}
		return "48;5;" + strconv.Itoa(int(c.Index()))
	case grid.ColorSpec:
		if fg {
			return "38;2;" + strconv.Itoa(int(c.R())) + ";" + strconv.Itoa(int(c.G())) + ";" + strconv.Itoa(int(c.B()))
		}
		return "48;2;" + strconv.Itoa(int(c.R())) + ";" + strconv.Itoa(int(c.G())) + ";" + strconv.Itoa(int(c.B()))
	}
	return def
}

// HistorySGR returns the grid's display as ANSI text, oldest line first, up to maxLines lines and maxBytes bytes (0 = no cap); only newlines and SGR escapes are emitted.
func (s *Surface) HistorySGR(maxLines, maxBytes int) string {
	if s.reent.detect("HistorySGR") {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	g := s.term.Grid()
	cols := g.Columns()
	if cols <= 0 {
		return ""
	}
	top, bot := g.TopmostLine(), g.BottommostLine()
	last := bot
	for ; last >= top; last-- {
		if historyRowHasText(g, g.Row(last), cols) {
			break
		}
	}
	if last < top {
		return ""
	}
	if maxLines > 0 && int(last-top+1) > maxLines {
		top = last - grid.Line(maxLines) + 1
	}
	bot = last
	var b strings.Builder
	var row strings.Builder
	var prevRow grid.RowRef
	for line := top; line <= bot; line++ {
		row.Reset()
		histRow := g.Row(line)
		appendHistoryRow(&row, g, histRow, cols)
		// A hard row ends its line; a soft wrap joins the next.
		sep := ""
		if line > top && (!histRow.Valid() || !prevRow.Valid() || !rowContinuesToNext(prevRow, cols)) {
			sep = "\n"
		}
		if maxBytes > 0 && b.Len()+row.Len()+len(sep) > maxBytes {
			break
		}
		b.WriteString(sep)
		b.WriteString(row.String())
		prevRow = histRow
	}
	return b.String()
}

// historyRowHasText reports whether a row replays any bytes.
func historyRowHasText(g *grid.Grid, row grid.RowRef, cols int) bool {
	var b strings.Builder
	appendHistoryRow(&b, g, row, cols)
	return b.Len() > 0
}
