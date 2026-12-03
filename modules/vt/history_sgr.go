package vt

// history_sgr.go — the styled readback of the whole grid. It is
// HistoryText's shape (soft wraps joined, trailing blanks trimmed, caps at
// a line boundary) with the cells' SGR state re-emitted as ANSI escapes,
// so a restored scrollback keeps its prompt and program colors.

import (
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// sgrStyle is the subset of a cell style the replay writes.
type sgrStyle struct {
	fg, bg grid.Color
	flags  grid.CellFlags
}

func (s sgrStyle) zero() bool { return s == sgrStyle{} }

// HistorySGR returns the grid's display as ANSI text, oldest line first,
// up to maxLines lines and maxBytes output bytes (0 = no cap). It emits
// only newlines and a whitelist of SGR sequences; OSC, CSI cursor moves
// and every other control sequence stay out.
func (s *Surface) HistorySGR(maxLines, maxBytes int) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	g := s.term.Grid()
	cols := g.Columns()
	if cols <= 0 {
		return ""
	}
	top, bot := g.TopmostLine(), g.BottommostLine()
	last := bot
	found := false
	for ; last >= top; last-- {
		row := g.Row(last)
		if row == nil {
			continue
		}
		seg, _ := appendSelectionRow(nil, nil, g, row, 0, cols-1)
		if len(seg) > 0 {
			found = true
			break
		}
	}
	if !found {
		return ""
	}
	if maxLines > 0 && int(last-top+1) > maxLines {
		top = last - grid.Line(maxLines) + 1
	}
	bot = last
	var b strings.Builder
	var row strings.Builder
	prev := sgrStyle{}
	prevRow := (*grid.Row)(nil)
	for line := top; line <= bot; line++ {
		row.Reset()
		prev = sgrStyle{}
		appendSGRRow(&row, g, g.Row(line), cols, &prev)
		// A hard row ends its line; a soft wrap joins the next.
		sep := ""
		if line > top && (g.Row(line) == nil || prevRow == nil || !rowContinuesToNext(prevRow, cols)) {
			sep = "\n"
		}
		if maxBytes > 0 && b.Len()+row.Len()+len(sep) > maxBytes {
			break
		}
		if sep != "" {
			if !prev.zero() {
				b.WriteString("\x1b[0m")
			}
			b.WriteString(sep)
		}
		b.WriteString(row.String())
		prevRow = g.Row(line)
	}
	return b.String()
}

// appendSGRRow writes one grid row's glyphs, trimming trailing default
// blanks and resetting the pen at the row's end.
func appendSGRRow(b *strings.Builder, g *grid.Grid, row *grid.Row, cols int, prev *sgrStyle) {
	if row == nil {
		return
	}
	last := -1
	for c := 0; c < cols && c < len(row.Inner); c++ {
		cell := row.At(grid.Column(c))
		if cell.IsSpacer() || cell.IsLeadingSpacer() {
			continue
		}
		ch := cell.Char()
		st := sgrStyle{}
		if cell.IsBGOnly() {
			st.bg = cell.BGOnlyColor()
			ch = ' '
		} else {
			style := g.StyleContent(cell.StyleID())
			st = sgrStyle{fg: style.FG, bg: style.BG, flags: style.Flags}
		}
		if ch != ' ' || !st.bg.IsDefault() {
			last = c
		}
	}
	if last < 0 {
		return
	}
	for c := 0; c <= last && c < cols && c < len(row.Inner); c++ {
		cell := row.At(grid.Column(c))
		if cell.IsSpacer() || cell.IsLeadingSpacer() {
			continue
		}
		ch, st := cell.Char(), sgrStyle{}
		if cell.IsBGOnly() {
			st.bg = cell.BGOnlyColor()
			ch = ' '
		} else {
			style := g.StyleContent(cell.StyleID())
			st = sgrStyle{fg: style.FG, bg: style.BG, flags: style.Flags}
		}
		if *prev != st {
			if !prev.zero() {
				b.WriteString("\x1b[0m")
			}
			if !st.zero() {
				b.WriteString(sgrSequence(st))
			}
			*prev = st
		}
		if ch == 0 {
			ch = ' '
		}
		b.WriteRune(ch)
	}
	if !prev.zero() {
		b.WriteString("\x1b[0m")
		*prev = sgrStyle{}
	}
}

// sgrSequence builds the whitelist SGR for one style.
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
	params = append(params, sgrColor(st.fg, true))
	params = append(params, sgrColor(st.bg, false))
	return "\x1b[" + strings.Join(params, ";") + "m"
}

// sgrColor maps a grid color onto an ANSI SGR parameter.
func sgrColor(c grid.Color, fg bool) string {
	def := "49"
	if fg {
		def = "39"
	}
	switch c.Kind {
	case grid.ColorNamed:
		n := c.Named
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
			return "38;5;" + strconv.Itoa(int(c.Index))
		}
		return "48;5;" + strconv.Itoa(int(c.Index))
	case grid.ColorSpec:
		if fg {
			return "38;2;" + strconv.Itoa(int(c.R)) + ";" + strconv.Itoa(int(c.G)) + ";" + strconv.Itoa(int(c.B))
		}
		return "48;2;" + strconv.Itoa(int(c.R)) + ";" + strconv.Itoa(int(c.G)) + ";" + strconv.Itoa(int(c.B))
	}
	return def
}
