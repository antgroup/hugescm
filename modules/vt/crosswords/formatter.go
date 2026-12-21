package crosswords

import (
	"fmt"
	"strconv"
	"strings"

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
			out = append(out, ex.Zerowidth...)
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

// styleOf projects a cell's SGR style; bg-only carries original-form bg.
func (t *Crosswords) styleOf(c grid.Cell) styleSnapshot {
	if c.IsBGOnly() {
		bg := c.BGOnlyColor()
		return styleSnapshot{bg: bg}
	}
	st := t.grid.StyleContent(c.StyleID())
	return styleSnapshot{
		flags:          st.Flags & grid.SgrFlagsMask(),
		fg:             st.FG,
		bg:             st.BG,
		underlineColor: st.UnderlineColor,
	}
}

func (t *Crosswords) formatVt(opts FormatOptions) string {
	rows := t.grid.ScreenLines()
	cols := t.grid.Columns()
	if rows == 0 || cols == 0 {
		return ""
	}

	out := make([]byte, 0, rows*cols)
	// Reset, clear, home so the snapshot renders on a fresh client.
	out = append(out, "\x1b[0m\x1b[2J\x1b[H"...)
	// Style in effect on client (from reset above); SGR emits on change.
	current := styleSnapshot{}

	// Find the last non-blank row so we can drop trailing blank rows.
	lastRow := -1
	if opts.Trim {
		for line := rows - 1; line >= 0; line-- {
			if t.rowHasContent(line, cols) {
				lastRow = line
				break
			}
		}
	} else {
		lastRow = rows - 1
	}
	if lastRow < 0 {
		// Blank screen; still restore the cursor.
		out = t.pushCursor(out)
		return string(out)
	}

	for line := 0; line <= lastRow; line++ {
		lastCol := t.rowLastContentCol(line, cols, opts.Trim)
		for col := 0; col <= lastCol; {
			cell := t.grid.Row(grid.Line(line)).At(grid.Column(col))
			if cell.IsSpacer() {
				col++
				continue
			}
			style := t.styleOf(cell)
			if style != current {
				out = writeSgr(out, style)
				current = style
			}
			c := cell.Char()
			if c == 0 {
				c = ' '
			}
			out = append(out, []byte(string(c))...)
			if cell.IsWide() {
				col += 2
			} else {
				col++
			}
		}
		if line < lastRow {
			out = append(out, "\r\n"...)
		}
	}

	out = append(out, "\x1b[0m"...)
	out = t.pushCursor(out)
	return string(out)
}

func (t *Crosswords) pushCursor(out []byte) []byte {
	pos := t.grid.CursorPos()
	row := max(int(pos.Row), 0)
	row++
	col := int(pos.Col) + 1
	out = append(out, "\x1b["...)
	out = strconv.AppendInt(out, int64(row), 10)
	out = append(out, ';')
	out = strconv.AppendInt(out, int64(col), 10)
	out = append(out, 'H')
	// Restore cursor visibility (DECTCEM); hidden cursor must not linger.
	if t.mode.Has(ModeShowCursor) {
		out = append(out, "\x1b[?25h"...)
	} else {
		out = append(out, "\x1b[?25l"...)
	}
	return out
}

func (t *Crosswords) rowHasContent(line, cols int) bool {
	return t.rowLastContentCol(line, cols, true) >= 0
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

// rowLastContentCol: rightmost non-blank glyph or style-on-blank column, -1 = blank row.
func (t *Crosswords) rowLastContentCol(line, cols int, trim bool) int {
	if !trim {
		return cols - 1
	}
	row := t.grid.Row(grid.Line(line))
	for col := cols - 1; col >= 0; col-- {
		cell := row.At(grid.Column(col))
		if c := cell.Char(); c != ' ' && c != 0 {
			return col
		}
		if t.rendersOnBlank(cell) {
			return col
		}
	}
	return -1
}

// rendersOnBlank reports whether a blank cell still paints: a background,
// underline, strikeout, or inverse shows on the space (rio's trim rule).
func (t *Crosswords) rendersOnBlank(cell grid.Cell) bool {
	if cell.IsBGOnly() {
		return colorRendersOnBlank(cell.BGOnlyColor())
	}
	st := t.grid.StyleContent(cell.StyleID())
	return colorRendersOnBlank(st.BG) ||
		st.Flags&(grid.FlagStrikeout|grid.FlagInverse|grid.AllUnderlinesMask()) != 0
}

// colorRendersOnBlank: the default background paints nothing (a named theme
// background resolves to the same pixels) — rio's sentinel comparison.
func colorRendersOnBlank(c grid.Color) bool {
	return c.Kind != grid.ColorDefault && (c.Kind != grid.ColorNamed || c.Named != grid.NamedBackground)
}

// writeSgr appends reset+reapply SGR in original form; call on change.
func writeSgr(out []byte, style styleSnapshot) []byte {
	out = append(out, "\x1b[0"...)
	if style.flags.Has(grid.FlagBold) {
		out = append(out, ";1"...)
	}
	if style.flags.Has(grid.FlagDim) {
		out = append(out, ";2"...)
	}
	if style.flags.Has(grid.FlagItalic) {
		out = append(out, ";3"...)
	}
	if style.flags.Has(grid.FlagUnderline) {
		out = append(out, ";4"...)
	}
	if style.flags.Has(grid.FlagInverse) {
		out = append(out, ";7"...)
	}
	if style.flags.Has(grid.FlagHide) {
		out = append(out, ";8"...)
	}
	if style.flags.Has(grid.FlagStrikeout) {
		out = append(out, ";9"...)
	}
	out = pushColor(out, style.fg, true)
	out = pushColor(out, style.bg, false)
	out = append(out, 'm')
	return out
}

// pushColor appends fg/bg color params in original form; default: none.
func pushColor(out []byte, color grid.Color, fg bool) []byte {
	switch color.Kind {
	case grid.ColorDefault:
		// Covered by the leading 0 reset.
	case grid.ColorNamed:
		n := uint16(color.Named)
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
		// Named default fg/bg (256/257), specials: covered by leading 0 reset.
	case grid.ColorIndexed:
		intro := "38"
		if !fg {
			intro = "48"
		}
		out = append(out, ';')
		out = append(out, intro...)
		out = append(out, ";5;"...)
		out = strconv.AppendInt(out, int64(color.Index), 10)
	case grid.ColorSpec:
		intro := "38"
		if !fg {
			intro = "48"
		}
		out = append(out, ';')
		out = append(out, intro...)
		out = append(out, ";2;"...)
		out = strconv.AppendInt(out, int64(color.R), 10)
		out = append(out, ';')
		out = strconv.AppendInt(out, int64(color.G), 10)
		out = append(out, ';')
		out = strconv.AppendInt(out, int64(color.B), 10)
	}
	return out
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
			if ex := t.grid.ExtrasContent(cell.ExtrasID()); ex != nil && len(ex.Zerowidth) > 0 {
				var cp strings.Builder
				for i, z := range ex.Zerowidth {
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
			if ex := t.grid.ExtrasContent(cell.ExtrasID()); ex != nil && !cell.IsBGOnly() && ex.TextBlock.Text != "" && cell.Marks()&(grid.FlagTextBlockRow|grid.FlagTextBlockBelow) == 0 {
				tb := ex.TextBlock
				toks = append(toks, fmt.Sprintf("tb[%d]=s%dw%dn%dd%dv%dh%d:%s", col, tb.Scale, tb.Width, tb.Numerator, tb.Denominator, tb.VAlign, tb.HAlign, tb.Text))
			}
			if cell.Marks().Has(grid.FlagWrapLine) {
				wrap = true
			}
		}
		flushLink(cols - 1)
		switch cRow.SemanticPrompt {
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
