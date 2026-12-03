package crosswords

import "github.com/antgroup/hugescm/modules/vt/crosswords/grid"

// DECRQCRA (CSI Pi;Pg;Pt;Pl;Pb;Pr*y) + XTCHECKSUM (CSI Ps#y) checksums, gated behind [SetXTChecksumReport] (default off — checksumming leaks content cell-by-cell; closed keeps the pre-feature drain): `*y` takes <=6 params (Pi echoed, Pg ignored, 1-based rectangle with 0 = screen edge), `#y` 0 restores the DEC checksum else carries the flag bits positionally. Reply = `DCS Pi !~ XXXX ST` (zero-padded), written even for an empty rectangle; RIS and DECSTR restore [SetXTChecksumDefault], and the CSI leaves only the live flags.

// xtChecksumFlags carries the CSI Ps#y option bits in their positional order.
type xtChecksumFlags uint8

const (
	xtChecksumPositive     xtChecksumFlags = 1 << 0 // don't negate the result
	xtChecksumNoAttributes xtChecksumFlags = 1 << 1 // skip the video-attribute adds
	xtChecksumNoTrim       xtChecksumFlags = 1 << 2 // count blanks too
	xtChecksumUndrawn      xtChecksumFlags = 1 << 3 // never-written cells count as spaces
	xtChecksumFull         xtChecksumFlags = 1 << 4 // raw codepoints instead of the DEC 8-bit fold
)

// xtChecksumMaxFlagBits caps XTCHECKSUM parameter bits at the five known options.
const xtChecksumMaxFlagBits = 0x1F

// SetXTChecksumReport opens the session permission for DECRQCRA/XTCHECKSUM; with it closed the sequences drain (an unknown-seq observation) instead of replying.
func (t *Crosswords) SetXTChecksumReport(on bool) { t.xtChecksumReport = on }

// xtChecksumExtension answers XTCHECKSUM (`CSI Ps#y`): 0 restores the DEC checksum, otherwise the parameter bits land positionally; silent without the report permission.
func (t *Crosswords) xtChecksumExtension(ps int) {
	if !t.xtChecksumReport {
		return
	}
	t.xtChecksumFlags = xtChecksumFlags(ps) & xtChecksumMaxFlagBits
}

// SetXTChecksumDefault seeds the variant RIS/DECSTR restore (ghostty's default_xt_checksum); it takes live effect like the CSI.
func (t *Crosswords) SetXTChecksumDefault(flags uint32) {
	f := xtChecksumFlags(flags) & xtChecksumMaxFlagBits
	t.xtChecksumFlagsDefault = f
	t.xtChecksumFlags = f
}

// requestXtChecksum answers DECRQCRA: compute the clamped rectangle's checksum and write `DCS Pi !~ XXXX ST`; silent without the report permission.
func (t *Crosswords) requestXtChecksum(id, top, left, bottom, right int) {
	if !t.xtChecksumReport {
		return
	}
	rows := int(t.grid.ScreenLines())
	cols := int(t.grid.Columns())
	// DECOM offsets the rectangle by the scroll region's top-left; the DECSLRM left margin is the column offset (under DECOM the origin is the whole scrolling region).
	tm, lm := 0, 0
	if t.mode.Has(ModeOrigin) {
		tm = int(t.scrollStart)
		lm = int(t.marginLeft)
	}
	r0 := xtChecksumLimit(top, 1, tm, rows)
	c0 := xtChecksumLimit(left, 1, lm, cols)
	r1 := xtChecksumLimit(bottom, rows, tm, rows)
	c1 := xtChecksumLimit(right, cols, lm, cols)
	var sum uint16
	if r0 <= r1 && c0 <= c1 {
		sum = t.xtChecksumRect(r0-1, c0-1, r1-1, c1-1)
	}
	t.writeTTYf("\x1bP%d!~%04X\x1b\\", id, sum)
}

// xtChecksumLimit resolves one 1-based coordinate: 0 = the default (screen edge), then the DECOM margin folds in and it clamps into [1, max].
func xtChecksumLimit(v, def, margin, max int) int {
	n := v
	if n == 0 {
		n = def
	}
	n += margin
	if n > max {
		n = max
	}
	if n < 1 {
		n = 1
	}
	return n
}

// xtChecksumRect folds the rectangle cells (0-based inclusive corners) into a 16-bit checksum: spacer-tails count as ESC unless --full skips them, never-written/bg-only cells skip unless no-trim or undrawn (then spaces), DEC mode folds the codepoint to xtermCharSetDec's 8-bit value, hide/underline/inverse/bold add unless no-attributes (no SGR blink → the 0x40 leg stays 0; the protected addend rides the per-cell FlagProtected), spaces trim unless the first counted cell or an extended attribute, combining marks only in the untrimmed sum, and the sum negates unless positive.
func (t *Crosswords) xtChecksumRect(r0, c0, r1, c1 int) uint16 {
	f := t.xtChecksumFlags
	noTrim := f&xtChecksumNoTrim != 0
	noAttr := f&xtChecksumNoAttributes != 0
	full := f&xtChecksumFull != 0
	undrawn := f&xtChecksumUndrawn != 0
	positive := f&xtChecksumPositive != 0

	sum := uint16(0)
	first := true
	for row := r0; row <= r1; row++ {
		for col := c0; col <= c1; col++ {
			cell := t.grid.Cell(grid.NewPos(grid.Line(int32(row)), grid.Column(col)))
			ch, counted := xtChecksumCellValue(cell, full, noTrim, undrawn)
			if !counted {
				continue
			}
			st := t.grid.StyleContent(cell.StyleID())
			if !noAttr {
				ch += xtChecksumAttributes(st)
				// DECSCA's protected addend — per-CELL, not style.
				if cell.HasProtected() {
					ch += 0x04
				}
			}
			if noTrim {
				sum += ch
				// Combining marks ride the untrimmed sum only, and only in DEC mode (not --full).
				if !full && cell.HasGrapheme() {
					if ex := t.grid.ExtrasContent(cell.ExtrasID()); ex != nil {
						for _, cp := range ex.Zerowidth {
							sum += uint16(cp) & 0xFFFF
						}
					}
				}
			} else if first || ch != ' ' || xtChecksumExtended(st) {
				sum += ch
			}
			// xterm's first-cell logic: "first counted cell" stops being first after one cell (the row-tail reset mirrors the loop structure).
			first = noTrim
		}
		if !noTrim {
			first = false
		}
	}
	if positive {
		return sum
	}
	return uint16(0 - sum)
}

// xtChecksumCellValue classifies one cell into a counted value; ok=false means "skip" (no contribution).
func xtChecksumCellValue(cell grid.Cell, full, noTrim, undrawnAsSpace bool) (ch uint16, counted bool) {
	if cell.Wide() == grid.WideSpacer {
		// The right half of a wide pair: the placeholder counts as ESC.
		if full {
			return 0, false
		}
		return 0x1B, true
	}
	if cell.IsBGOnly() || cell.Char() == 0 {
		// No text: the undrawn class (bg-only erase blanks and never-written cells alike).
		if noTrim || undrawnAsSpace {
			return ' ', true
		}
		return 0, false
	}
	cp := uint32(cell.Char())
	if full {
		return uint16(cp), true
	}
	switch {
	case cp == 0x7F || cp == 0xFF:
		return 0, true
	case cp >= 0x20 && cp <= 0x7E, cp >= 0x80 && cp <= 0x9F, cp >= 0xA1 && cp <= 0xFE:
		return uint16(cp & 0x7F), true
	default:
		return 0x1B, true
	}
}

// xtChecksumAttributes is the VT100 video-attribute addend (the per-cell +0x04 protected leg wires from xtChecksumRect; +0x40 blink has no flag to model).
func xtChecksumAttributes(st grid.Style) uint16 {
	var res uint16
	if st.Flags&(grid.FlagUnderline|grid.FlagDoubleUnderline|grid.FlagUndercurl|grid.FlagDottedUnderline|grid.FlagDashedUnderline) != 0 {
		res += 0x10
	}
	if st.Flags&grid.FlagInverse != 0 {
		res += 0x20
	}
	if st.Flags&grid.FlagBold != 0 {
		res += 0x80
	}
	if st.Flags&grid.FlagHide != 0 {
		res += 0x08
	}
	return res
}

// xtChecksumExtended reports the attributes xterm does not add to the sum but that still keep a space from being trimmed.
func xtChecksumExtended(st grid.Style) bool {
	return st.Flags&(grid.FlagDim|grid.FlagItalic|grid.FlagStrikeout|grid.FlagDoubleUnderline) != 0
}
