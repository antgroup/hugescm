package crosswords

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/displaywidth"
	"github.com/antgroup/hugescm/modules/graphemes"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

// Screen serialization: plain text or VT snapshots; colors emit in original named/indexed/rgb form.

// Emit is a serialization target.
type Emit uint8

const (
	// EmitPlain is plain UTF-8 text, no attributes.
	EmitPlain Emit = iota
	// EmitVt is VT/ANSI escapes (SGR + positioning): a restore snapshot.
	EmitVt
)

// FormatOptions are options for [Crosswords.Format].
type FormatOptions struct {
	Emit Emit
	// Trim trims trailing whitespace per row and drops trailing blank rows.
	Trim bool
}

// FormatOptionsPlain is the plain-text serialization option (trim on).
func FormatOptionsPlain() FormatOptions { return FormatOptions{Emit: EmitPlain, Trim: true} }

// FormatOptionsVt is the VT/ANSI snapshot serialization option (trim on).
func FormatOptionsVt() FormatOptions { return FormatOptions{Emit: EmitVt, Trim: true} }

// Format serializes the visible screen using opts.
func (t *Crosswords) Format(opts FormatOptions) string {
	switch opts.Emit {
	case EmitPlain:
		return t.formatPlain()
	case EmitVt:
		return t.formatVt(opts)
	}
	return ""
}

// ContentsFormatted is screen as VT byte blob: clear+home, SGR, cursor.
func (t *Crosswords) ContentsFormatted() []byte {
	return []byte(t.Format(FormatOptionsVt()))
}

func (t *Crosswords) formatPlain() string {
	rows := t.grid.ScreenLines()
	cols := t.grid.Columns()
	if rows == 0 || cols == 0 {
		return ""
	}
	// Plain walk: trailing blanks and blank rows dropped, no trailing newline.
	lines := make([]string, 0, rows)
	lastRow := -1
	for line := range rows {
		if t.rowHasGlyph(line, cols) {
			lastRow = line
		}
	}
	for line := 0; line <= lastRow; line++ {
		lines = append(lines, t.rowTextTrimmed(line, cols))
	}
	return joinPlain(lines)
}

// rowTextTrimmed returns one row's text: trailing blanks dropped, spacers skipped, zero-widths kept.
func (t *Crosswords) rowTextTrimmed(line, cols int) string {
	row := t.grid.Row(grid.Line(line))
	limit := t.rowLastGlyphCol(line, cols)
	out := make([]rune, 0, limit+2)
	for col := 0; col <= limit; col++ {
		cell := row.At(grid.Column(col))
		if cell.IsSpacer() {
			continue
		}
		c := cell.Char()
		if c == 0 {
			c = ' '
		}
		out = append(out, c)
		if ex := t.grid.ExtrasContent(cell.ExtrasID()); ex != nil {
			for _, z := range ex.ZeroWidth {
				out = append(out, z)
			}
		}
		if cell.IsWide() {
			col++ // the wide lead occupies this cell + the skipped spacer
		}
	}
	return string(out)
}

// joinPlain joins rows with newline; the output never ends in a newline, an empty screen yields "".
func joinPlain(rows []string) string {
	out := make([]byte, 0, len(rows)*8)
	for i, r := range rows {
		if i > 0 {
			out = append(out, '\n')
		}
		out = append(out, r...)
	}
	return string(out)
}

// styleSnapshot is the SGR projection for diffing; underline color is compared but never emitted.
type styleSnapshot struct {
	flags          grid.CellFlags // pre-masked to grid.SgrFlagsMask() by callers
	fg             grid.Color
	bg             grid.Color
	underlineColor grid.Color
}

func styleOfCell(g *grid.Grid, c grid.Cell) styleSnapshot {
	if c.IsBGOnly() {
		bg := c.BGOnlyColor()
		if bg.Kind() == grid.ColorNamed {
			switch n := bg.Named(); {
			case n == grid.NamedBackground:
				bg = 0
			case n < 16:
				// rio encodes named ANSI backgrounds as palette indices in bg-only cells.
				bg = grid.IndexedColor(uint8(n))
			}
		}
		return styleSnapshot{bg: bg}
	}
	st := g.StyleContent(c.StyleID())
	fg := st.FG
	if fg.Kind() == grid.ColorNamed && fg.Named() == grid.NamedForeground {
		fg = 0
	}
	bg := st.BG
	if bg.Kind() == grid.ColorNamed && bg.Named() == grid.NamedBackground {
		bg = 0
	}
	return styleSnapshot{
		flags:          st.Flags & grid.SgrFlagsMask(),
		fg:             fg,
		bg:             bg,
		underlineColor: st.UnderlineColor,
	}
}

// fmtOut accumulates a VT snapshot and tracks the client's pen.
type fmtOut struct {
	b             []byte
	style         styleSnapshot
	styleKnown    bool
	styleID       uint32
	protected     bool
	protectedMode protectedModeClass
	clustering    bool
	scratch       []byte
}

// formatVt writes the visible screen like rio 0.6.0's FormatOptions::vt().
func (t *Crosswords) formatVt(opts FormatOptions) string {
	rows := t.grid.ScreenLines()
	cols := t.grid.Columns()
	if rows == 0 || cols == 0 {
		return ""
	}
	out := fmtOut{b: make([]byte, 0, rows*cols), clustering: true}
	out.b = append(out.b, "\x1b[0m\x1b[H\x1b[J"...)
	out.enter(t.protectedMode)
	out.writeRows(t.grid, opts)
	out.plain()
	out.pushCursor(t)
	return string(out.b)
}

// writeRows emits the visible rows up to the last content row.
func (o *fmtOut) writeRows(g *grid.Grid, opts FormatOptions) {
	rows := g.ScreenLines()
	cols := g.Columns()
	last := rows - 1
	if opts.Trim {
		last = -1
		for line := rows - 1; line >= 0; line-- {
			if lastContentCol(g, line, cols, true) >= 0 {
				last = line
				break
			}
		}
	}
	if last < 0 {
		return
	}
	for line := 0; line <= last; line++ {
		end := lastContentCol(g, line, cols, opts.Trim)
		if end >= 0 {
			o.writeCells(g, line, end)
		}
		if line < last {
			if o.style.rendersOnBlank() {
				o.unstyled()
			}
			o.b = append(o.b, '\r', '\n')
		}
	}
}

// lastContentCol is the rightmost cell carrying a glyph or a style that paints on a blank.
func lastContentCol(g *grid.Grid, line, cols int, trim bool) int {
	if !trim {
		return cols - 1
	}
	row := g.Row(grid.Line(line))
	cells := row.All()
	lim := min(cols, len(cells))
	for col := lim - 1; col >= 0; col-- {
		cell := cells[col]
		if cell == 0 {
			continue
		}
		if cell.Char() != 0 {
			return col
		}
		if styleOfCell(g, cell).rendersOnBlank() {
			return col
		}
		if cell.HasGrapheme() {
			return col
		}
	}
	return -1
}

func (s styleSnapshot) rendersOnBlank() bool {
	return s.bg.Kind() != grid.ColorDefault ||
		s.flags&(grid.FlagStrikeout|grid.FlagInverse|grid.AllUnderlinesMask()) != 0
}

// writeCells serializes row cells up to end.
func (o *fmtOut) writeCells(g *grid.Grid, line, end int) {
	row := g.Row(grid.Line(line))
	cells := row.All()
	if end >= len(cells) {
		end = len(cells) - 1
	}
	cells = cells[:end+1]
	for col := 0; col < len(cells); {
		if run := o.asciiRun(cells[col:]); run > 0 {
			col += run
			continue
		}
		if cells[col] == 0 {
			n := 0
			for col+n < len(cells) && cells[col+n] == 0 {
				n++
			}
			if col+n < len(cells) {
				o.stepOver(n)
				col += n
				continue
			}
		}
		if cells[col].Wide() == grid.WideLeadingSpacer && line+1 < g.ScreenLines() {
			if nextCols, ok := cellColumns(g, grid.NewPos(grid.Line(line+1), 0)); ok && nextCols == 2 {
				col++
				continue
			}
		}
		pos := grid.NewPos(grid.Line(line), grid.Column(col))
		if run := o.textRun(g, pos, end); run > 0 {
			col += run
			continue
		}
		col += o.cell(g, pos)
	}
}

// asciiRun writes a run of plain ASCII cells in the current pen.
func (o *fmtOut) asciiRun(cells []grid.Cell) int {
	if o.protected || !o.styleKnown {
		return 0
	}
	n := 0
	for _, c := range cells {
		if c == 0 {
			break
		}
		b, ok := asciiIn(c, o.styleID)
		if !ok {
			break
		}
		o.b = append(o.b, b)
		n++
	}
	return n
}

// asciiIn reports a cell's byte when it is narrow ASCII in styleID.
func asciiIn(c grid.Cell, styleID uint32) (byte, bool) {
	if c.IsBGOnly() || c.ExtrasID() != 0 || c.Wide() != grid.WideNarrow || c.StyleID() != styleID {
		return 0, false
	}
	if c.Marks()&^grid.FlagWrapLine != 0 {
		return 0, false
	}
	switch ch := c.Char(); {
	case ch == 0:
		return ' ', true
	case ch >= 0x20 && ch <= 0x7e:
		return byte(ch), true
	}
	return 0, false
}

// isTextIn reports a cell belonging to the current style's text run.
func isTextIn(c grid.Cell, styleID uint32) bool {
	if c == 0 || c.IsBGOnly() || c.StyleID() != styleID {
		return false
	}
	if c.Marks()&^(grid.FlagWrapLine|grid.FlagGrapheme) != 0 {
		return false
	}
	return true
}

// stepOver moves the client's cursor past n never-written cells.
func (o *fmtOut) stepOver(n int) {
	if n == 1 {
		o.b = append(o.b, "\x1b[C"...)
		return
	}
	o.b = append(o.b, "\x1b["...)
	o.b = strconv.AppendInt(o.b, int64(n), 10)
	o.b = append(o.b, 'C')
}

// textRun writes a run of cells in the current pen; returns columns written.
func (o *fmtOut) textRun(g *grid.Grid, pos grid.Pos, end int) int {
	if o.protected || !o.styleKnown {
		return 0
	}
	row := g.Row(pos.Row)
	cells := row.All()
	from := int(pos.Col)
	if from >= len(cells) || !isTextIn(cells[from], o.styleID) || cells[from].ExtrasID() != 0 && !onlyZeroWidthExtras(g, cells[from]) {
		return 0
	}
	styleID := o.styleID
	var left clusterState
	hasLeft := false
	if lp, ok := leftOf(g, pos); ok {
		left = clusterOfCell(g, lp)
		hasLeft = true
	}
	col := from
	for col <= end && col < len(cells) {
		sq := cells[col]
		if !isTextIn(sq, styleID) || (sq.ExtrasID() != 0 && !onlyZeroWidthExtras(g, sq)) {
			break
		}
		var cols int
		switch sq.Wide() {
		case grid.WideNarrow:
			cols = 1
		case grid.WideWide:
			if col+1 < len(cells) && cells[col+1].Wide() == grid.WideSpacer {
				cols = 2
			} else {
				return col - from
			}
		default:
			return col - from
		}
		first := visibleChar(sq.Char())
		if o.clustering && hasLeft && o.clusterAccepts(left.runes, first) {
			break
		}
		var marks []rune
		if sq.HasGrapheme() {
			marks = zeroWidthRunes(g, sq)
		}
		cl, ok := clusterWhole(first, marks, o.clustering, cols)
		if !ok {
			break
		}
		o.b = utf8.AppendRune(o.b, first)
		for _, m := range marks {
			o.b = utf8.AppendRune(o.b, m)
		}
		left = cl
		hasLeft = true
		col += cols
	}
	return col - from
}

// onlyZeroWidthExtras reports extras carrying only combining marks (no link/block).
func onlyZeroWidthExtras(g *grid.Grid, c grid.Cell) bool {
	ex := g.ExtrasContent(c.ExtrasID())
	return ex != nil && ex.Hyperlink == nil && ex.Block().Scale == 0
}

// cell writes one cell and returns the columns its cursor advances.
func (o *fmtOut) cell(g *grid.Grid, pos grid.Pos) int {
	sq := g.Cell(pos)
	o.protect(sq.HasProtected())
	idKnown := !sq.IsBGOnly()
	var id uint32
	if idKnown {
		id = sq.StyleID()
	}
	if !idKnown || !o.styleKnown || o.styleID != id {
		style := styleOfCell(g, sq)
		if o.styleKnown && idKnown {
			o.writeSGRChange(o.style, style)
			o.style = style
		} else {
			o.styleKnown = false
			if style != o.style {
				o.writeSGRChange(o.style, style)
				o.style = style
			}
		}
		o.styleKnown = idKnown
		o.styleID = id
	}
	if sq.Char() <= 0xFF && sq.Wide() == grid.WideNarrow && !sq.HasGrapheme() {
		o.b = utf8.AppendRune(o.b, visibleChar(sq.Char()))
		return 1
	}
	cols, ok := cellColumns(g, pos)
	if !ok {
		o.b = append(o.b, ' ')
		return 1
	}
	o.text(g, pos)
	return cols
}

// text writes the cell's characters, toggling grapheme clustering where needed.
func (o *fmtOut) text(g *grid.Grid, pos grid.Pos) {
	sq := g.Cell(pos)
	first := visibleChar(sq.Char())
	on := o.clustering
	if on {
		if lp, ok := leftOf(g, pos); ok {
			left := clusterOfCell(g, lp)
			if o.clusterAccepts(left.runes, first) {
				on = o.switchClustering(false)
			}
		}
	}
	o.b = utf8.AppendRune(o.b, first)
	cl := newClusterState(first)
	marks := zeroWidthRunes(g, sq)
	room := g.Columns() > 1
	wide := isWideChar(first)
	for i, mark := range marks {
		mayWiden := sq.IsWide() || containsRune(marks[i+1:], 0xFE0E)
		bestMode, bestWide, bestPref, found := false, false, false, false
		for _, mode := range [2]bool{o.clustering, !o.clustering} {
			nw, ok := cl.wideWith(mark, mode, wide)
			if !ok || !room || (nw && !mayWiden) {
				continue
			}
			pref := nw != sq.IsWide()
			if !found || (!pref && bestPref) {
				bestMode, bestWide, bestPref, found = mode, nw, pref, true
			}
		}
		if !found {
			continue
		}
		wide = bestWide
		if bestMode != on {
			on = o.switchClustering(bestMode)
		}
		o.b = utf8.AppendRune(o.b, mark)
		cl.add(mark)
	}
	if on != o.clustering {
		o.switchClustering(o.clustering)
	}
}

func (o *fmtOut) switchClustering(on bool) bool {
	if on {
		o.b = append(o.b, "\x1b[?2027h"...)
	} else {
		o.b = append(o.b, "\x1b[?2027l"...)
	}
	return on
}

func (o *fmtOut) protect(on bool) {
	if on == o.protected {
		return
	}
	if o.protectedMode == protectedModeISO {
		if on {
			o.b = append(o.b, "\x1bV"...)
		} else {
			o.b = append(o.b, "\x1bW"...)
		}
	} else {
		if on {
			o.b = append(o.b, "\x1b[1\"q"...)
		} else {
			o.b = append(o.b, "\x1b[0\"q"...)
		}
	}
	o.protected = on
}

func (o *fmtOut) enter(mode protectedModeClass) {
	o.protectedMode = mode
	if mode == protectedModeISO {
		o.b = append(o.b, "\x1bV\x1bW"...)
		o.protected = false
	}
}

func (o *fmtOut) plain() { o.unstyled() }

func (o *fmtOut) unstyled() {
	o.protect(false)
	o.styleKnown = false
	if o.style != (styleSnapshot{}) {
		o.b = append(o.b, "\x1b[0m"...)
		o.style = styleSnapshot{}
	}
}

func (o *fmtOut) pushCursor(t *Crosswords) {
	pos := t.grid.CursorPos()
	row := max(int(pos.Row), 0) + 1
	col := int(pos.Col) + 1
	o.b = append(o.b, "\x1b["...)
	o.b = strconv.AppendInt(o.b, int64(row), 10)
	o.b = append(o.b, ';')
	o.b = strconv.AppendInt(o.b, int64(col), 10)
	o.b = append(o.b, 'H')
	if t.mode.Has(ModeShowCursor) {
		o.b = append(o.b, "\x1b[?25h"...)
	} else {
		o.b = append(o.b, "\x1b[?25l"...)
	}
}

// --- widths, clusters, and grapheme helpers ---

func visibleChar(c rune) rune {
	if c < 0x20 || (c >= 0x7f && c < 0xa0) {
		return ' '
	}
	return c
}

func isWideChar(c rune) bool {
	return c >= 0x80 && displaywidth.Rune(c) == 2
}

func containsRune(rs []rune, want rune) bool {
	return slices.Contains(rs, want)
}

func zeroWidthRunes(g *grid.Grid, c grid.Cell) []rune {
	ex := g.ExtrasContent(c.ExtrasID())
	if ex == nil || ex.ZeroWidth == "" {
		return nil
	}
	return []rune(ex.ZeroWidth)
}

// narrowedAt reports a narrow cell the client would make wide before VS15 narrows it.
func narrowedAt(g *grid.Grid, pos grid.Pos) bool {
	sq := g.Cell(pos)
	marks := zeroWidthRunes(g, sq)
	if !containsRune(marks, 0xFE0E) || g.Columns() <= 1 {
		return false
	}
	if isWideChar(sq.Char()) {
		return true
	}
	return slices.ContainsFunc(marks, isWideChar)
}

// cellColumns reports how many columns the client gives the cell, or false if it can't make it.
func cellColumns(g *grid.Grid, pos grid.Pos) (int, bool) {
	row := g.Row(pos.Row)
	cells := row.All()
	at := int(pos.Col)
	if at >= len(cells) {
		return 0, false
	}
	pair := func() (int, bool) {
		if at+1 < len(cells) && cells[at+1].Wide() == grid.WideSpacer {
			return 2, true
		}
		return 0, false
	}
	sq := cells[at]
	switch sq.Wide() {
	case grid.WideWide:
		return pair()
	case grid.WideSpacer, grid.WideLeadingSpacer:
		return 0, false
	case grid.WideNarrow:
		if narrowedAt(g, pos) {
			if at+1 < len(cells) {
				return 1, true
			}
			return 0, false
		}
		if isWideChar(sq.Char()) {
			return pair()
		}
		return 1, true
	}
	return 0, false
}

// leftOf returns the cell the client's cursor comes from, walking over spacers and soft wraps.
func leftOf(g *grid.Grid, pos grid.Pos) (grid.Pos, bool) {
	line := pos.Row
	col := int(pos.Col)
	if col > 0 {
		col--
	} else {
		last := g.Columns() - 1
		above := pos.Row - 1
		if above < g.TopmostLine() {
			return grid.Pos{}, false
		}
		arow := g.Row(above)
		acells := arow.All()
		if last < 0 || last >= len(acells) || !acells[last].WrapLine() {
			return grid.Pos{}, false
		}
		line = above
		col = last
	}
	cells := g.Row(line).All()
	col = min(col, len(cells)-1)
	for col > 0 && (cells[col].Wide() == grid.WideSpacer || cells[col].Wide() == grid.WideLeadingSpacer) {
		col--
	}
	return grid.NewPos(line, grid.Column(col)), true
}

// clusterState is the runes of one grapheme cell for break tests.
type clusterState struct {
	runes []rune
}

func newClusterState(first rune) clusterState {
	return clusterState{runes: []rune{first}}
}

func (c *clusterState) add(r rune) { c.runes = append(c.runes, r) }

func (c *clusterState) last() rune {
	if len(c.runes) == 0 {
		return 0
	}
	return c.runes[len(c.runes)-1]
}

func clusterOfCell(g *grid.Grid, pos grid.Pos) clusterState {
	sq := g.Cell(pos)
	cl := newClusterState(visibleChar(sq.Char()))
	for _, m := range zeroWidthRunes(g, sq) {
		cl.add(m)
	}
	return cl
}

// clusterWhole builds a cluster whose marks all join under clustering mode on.
func clusterWhole(first rune, marks []rune, on bool, columns int) (clusterState, bool) {
	cl := newClusterState(first)
	wide := isWideChar(first)
	for _, mark := range marks {
		if wide && columns == 1 {
			return clusterState{}, false
		}
		nw, ok := cl.wideWith(mark, on, wide)
		if !ok {
			return clusterState{}, false
		}
		wide = nw
		cl.add(mark)
	}
	if wide != (columns == 2) {
		return clusterState{}, false
	}
	return cl, true
}

// clusterAccepts reports whether UAX #29 keeps next in the cluster of runes.
func (o *fmtOut) clusterAccepts(runes []rune, next rune) bool {
	if next <= 0xFF {
		return false
	}
	o.scratch = o.scratch[:0]
	for _, r := range runes {
		o.scratch = utf8.AppendRune(o.scratch, r)
	}
	o.scratch = utf8.AppendRune(o.scratch, next)
	it := graphemes.FromBytes(o.scratch)
	if !it.Next() {
		return false
	}
	return len(it.Value()) == len(o.scratch)
}

// wideWith reports the cell's width after c, or false where c doesn't join or is dropped.
func (c *clusterState) wideWith(mark rune, on, wide bool) (bool, bool) {
	noWidth := displaywidth.Rune(mark) == 0
	selector := mark == 0xFE0E || mark == 0xFE0F
	if !on {
		emoji := len(c.runes) > 0 && graphemes.ExtendedPictographic(c.runes[0])
		if noWidth && (emoji || !selector) {
			return wide, true
		}
		return false, false
	}
	joins := mark > 0xFF
	if joins {
		buf := make([]byte, 0, 16)
		for _, r := range c.runes {
			buf = utf8.AppendRune(buf, r)
		}
		buf = utf8.AppendRune(buf, mark)
		it := graphemes.FromBytes(buf)
		joins = it.Next() && len(it.Value()) == len(buf)
	}
	if !joins || (selector && !displaywidth.EmojiVSBase(c.last())) {
		return false, false
	}
	switch mark {
	case 0xFE0E:
		return false, true
	case 0xFE0F:
		return true, true
	}
	if !noWidth {
		return true, true
	}
	return wide, true
}

// --- SGR emission (rio 0.6.0 formatter) ---

func isDefaultColor(c grid.Color) bool {
	if c.Kind() == grid.ColorDefault {
		return true
	}
	return c.Kind() == grid.ColorNamed && c.Named() > grid.NamedLightWhite
}

// writeSGRChange emits the SGR taking the client from from to to.
func (o *fmtOut) writeSGRChange(from, to styleSnapshot) {
	if to == from {
		return
	}
	colorsOnly := to.flags == from.flags && to.underlineColor == from.underlineColor
	plain := to.flags == 0 && to.underlineColor.Kind() == grid.ColorDefault &&
		isDefaultColor(to.fg) && isDefaultColor(to.bg)
	if !colorsOnly || plain {
		o.appendStyleFull(to)
		return
	}
	start := len(o.b)
	o.b = append(o.b, 0x1b)
	if to.fg != from.fg {
		o.appendColorChange(to.fg, true)
	}
	if to.bg != from.bg {
		o.appendColorChange(to.bg, false)
	}
	if len(o.b) == start+1 {
		// Nothing changed after all: keep a harmless reset.
		o.appendStyleFull(to)
		return
	}
	o.b[start+1] = '['
	o.b = append(o.b, 'm')
}

func (o *fmtOut) appendStyleFull(s styleSnapshot) {
	o.b = append(o.b, "\x1b[0"...)
	if s.flags.Has(grid.FlagBold) {
		o.b = append(o.b, ";1"...)
	}
	if s.flags.Has(grid.FlagDim) {
		o.b = append(o.b, ";2"...)
	}
	if s.flags.Has(grid.FlagItalic) {
		o.b = append(o.b, ";3"...)
	}
	switch {
	case s.flags.Has(grid.FlagUnderline):
		o.b = append(o.b, ";4"...)
	case s.flags.Has(grid.FlagDoubleUnderline):
		o.b = append(o.b, ";4:2"...)
	case s.flags.Has(grid.FlagUndercurl):
		o.b = append(o.b, ";4:3"...)
	case s.flags.Has(grid.FlagDottedUnderline):
		o.b = append(o.b, ";4:4"...)
	case s.flags.Has(grid.FlagDashedUnderline):
		o.b = append(o.b, ";4:5"...)
	}
	if s.flags.Has(grid.FlagBlink) {
		o.b = append(o.b, ";5"...)
	}
	if s.flags.Has(grid.FlagInverse) {
		o.b = append(o.b, ";7"...)
	}
	if s.flags.Has(grid.FlagHide) {
		o.b = append(o.b, ";8"...)
	}
	if s.flags.Has(grid.FlagStrikeout) {
		o.b = append(o.b, ";9"...)
	}
	o.b = appendColorFull(o.b, s.fg, true)
	o.b = appendColorFull(o.b, s.bg, false)
	o.b = append(o.b, 'm')
	if s.underlineColor.Kind() != grid.ColorDefault {
		switch s.underlineColor.Kind() {
		case grid.ColorIndexed:
			o.b = append(o.b, "\x1b[58;5;"...)
			o.b = strconv.AppendInt(o.b, int64(s.underlineColor.Index()), 10)
			o.b = append(o.b, 'm')
		case grid.ColorSpec:
			o.b = append(o.b, "\x1b[58;2;"...)
			o.b = strconv.AppendInt(o.b, int64(s.underlineColor.R()), 10)
			o.b = append(o.b, ';')
			o.b = strconv.AppendInt(o.b, int64(s.underlineColor.G()), 10)
			o.b = append(o.b, ';')
			o.b = strconv.AppendInt(o.b, int64(s.underlineColor.B()), 10)
			o.b = append(o.b, 'm')
		case grid.ColorNamed:
			if n := s.underlineColor.Named(); n <= 255 {
				o.b = append(o.b, "\x1b[58;5;"...)
				o.b = strconv.AppendInt(o.b, int64(n), 10)
				o.b = append(o.b, 'm')
			}
		}
	}
}

func (o *fmtOut) appendColorChange(c grid.Color, fg bool) {
	if isDefaultColor(c) {
		if fg {
			o.b = append(o.b, ";39"...)
		} else {
			o.b = append(o.b, ";49"...)
		}
		return
	}
	o.b = appendColorFull(o.b, c, fg)
}

func appendColorFull(out []byte, color grid.Color, fg bool) []byte {
	switch color.Kind() {
	case grid.ColorDefault:
		// Covered by the leading 0 reset.
	case grid.ColorNamed:
		n := uint16(color.Named())
		if n <= 7 {
			base := 30
			if !fg {
				base = 40
			}
			out = append(out, ';')
			out = strconv.AppendInt(out, int64(base+int(n)), 10)
		} else if n <= 15 {
			base := 90
			if !fg {
				base = 100
			}
			out = append(out, ';')
			out = strconv.AppendInt(out, int64(base+int(n-8)), 10)
		}
	case grid.ColorIndexed:
		intro := ";38;5;"
		if !fg {
			intro = ";48;5;"
		}
		out = append(out, intro...)
		out = strconv.AppendInt(out, int64(color.Index()), 10)
	case grid.ColorSpec:
		intro := ";38;2;"
		if !fg {
			intro = ";48;2;"
		}
		out = append(out, intro...)
		out = strconv.AppendInt(out, int64(color.R()), 10)
		out = append(out, ';')
		out = strconv.AppendInt(out, int64(color.G()), 10)
		out = append(out, ';')
		out = strconv.AppendInt(out, int64(color.B()), 10)
	}
	return out
}

// writeSgr appends reset+reapply SGR in original form; call on change.
func writeSgr(out []byte, style styleSnapshot) []byte {
	var o fmtOut
	o.b = out
	o.appendStyleFull(style)
	return o.b
}

// pushColor appends fg/bg color params in original form; default: none.
func pushColor(out []byte, color grid.Color, fg bool) []byte {
	return appendColorFull(out, color, fg)
}

// rowHasGlyph reports whether a row carries a non-blank character (plain text ignores style-on-blank).
func (t *Crosswords) rowHasGlyph(line, cols int) bool {
	return t.rowLastGlyphCol(line, cols) >= 0
}

// rowLastGlyphCol: rightmost non-blank character column, -1 = blank row.
func (t *Crosswords) rowLastGlyphCol(line, cols int) int {
	row := t.grid.Row(grid.Line(line))
	for col := cols - 1; col >= 0; col-- {
		if c := row.At(grid.Column(col)).Char(); c != ' ' && c != 0 {
			return col
		}
	}
	return -1
}

// ContentsExtras returns a deterministic ledger of links, zero-widths, wide layout, prompt marks.
func (t *Crosswords) ContentsExtras() []byte {
	rows := t.grid.ScreenLines()
	cols := t.grid.Columns()
	var b strings.Builder
	for row := range rows {
		cRow := t.grid.Row(grid.Line(int32(row)))
		var toks []string
		// OSC 8 hyperlink runs; wrap-spanning link emits two records, one URI.
		runStart, runURI := -1, ""
		flushLink := func(endCol int) {
			if runStart >= 0 {
				toks = append(toks, fmt.Sprintf("link[%d-%d]=%s", runStart, endCol, runURI))
			}
			runStart, runURI = -1, ""
		}
		wrap := false
		for col := range cols {
			cell := cRow.At(grid.Column(col))
			uri := ""
			if ex := t.grid.ExtrasContent(cell.ExtrasID()); ex != nil && ex.Hyperlink != nil {
				uri = ex.Hyperlink.URI()
			}
			switch {
			case uri != "" && uri == runURI:
				// extend the run
			case uri != "":
				flushLink(col - 1)
				runStart = col
				runURI = uri
			default:
				flushLink(col - 1)
			}
			if ex := t.grid.ExtrasContent(cell.ExtrasID()); ex != nil && len(ex.ZeroWidth) > 0 {
				var cp strings.Builder
				for i, z := range ex.ZeroWidth {
					if i > 0 {
						cp.WriteByte(',')
					}
					_, _ = fmt.Fprintf(&cp, "U+%04X", z)
				}
				toks = append(toks, fmt.Sprintf("zw[%d]=%s", col, cp.String()))
			}
			switch cell.Wide() {
			case grid.WideWide:
				toks = append(toks, fmt.Sprintf("ww[%d]", col))
			case grid.WideLeadingSpacer:
				toks = append(toks, fmt.Sprintf("ls[%d]", col))
			}
			if cell.Marks().Has(grid.FlagTextBlockRow) {
				toks = append(toks, fmt.Sprintf("tbrow[%d]", col))
			}
			if cell.Marks().Has(grid.FlagTextBlockBelow) {
				toks = append(toks, fmt.Sprintf("tbbelow[%d]", col))
			}
			if ex := t.grid.ExtrasContent(cell.ExtrasID()); ex != nil && !cell.IsBGOnly() && ex.Block().Text != "" && cell.Marks()&(grid.FlagTextBlockRow|grid.FlagTextBlockBelow) == 0 {
				tb := ex.Block()
				toks = append(toks, fmt.Sprintf("tb[%d]=s%dw%dn%dd%dv%dh%d:%s", col, tb.Scale, tb.Width, tb.Numerator, tb.Denominator, tb.VAlign, tb.HAlign, tb.Text))
			}
			if cell.Marks().Has(grid.FlagWrapLine) {
				wrap = true
			}
		}
		flushLink(cols - 1)
		switch cRow.SemanticPrompt() {
		case grid.SemanticPromptPrompt:
			toks = append(toks, "sem=prompt")
		case grid.SemanticPromptContinuation:
			toks = append(toks, "sem=cont")
		}
		if wrap {
			toks = append(toks, "wrap=1")
		}
		_, _ = fmt.Fprintf(&b, "row %d:", row)
		if len(toks) == 0 {
			b.WriteString(" -")
		} else {
			for _, tok := range toks {
				b.WriteByte(' ')
				b.WriteString(tok)
			}
		}
		b.WriteByte('\n')
	}
	return []byte(b.String())
}
