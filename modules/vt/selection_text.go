package vt

import (
	"log/slog"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// selection_text.go — the host copy payload with soft-wrapped rows rejoined; block = per-row ranges.

// selectionTextCap is the copy payload ceiling: truncation logs and stops.
const selectionTextCap = 16 << 20 // 16 MiB

// SelectionText returns the selection's full-range text, or "" when none; runs under [Surface.mu].
func (s *Surface) SelectionText() string {
	if s.reent.detect("SelectionText") {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	sr := s.term.SelectionRange()
	if sr == nil {
		return ""
	}
	g := s.term.Grid()
	cols := g.Columns()
	if cols <= 0 {
		return ""
	}
	// Clamp the range into the ring (a stale range can point past evicted history after a ring reuse).
	startLine := max(sr.Start.Row, g.TopmostLine())
	endLine := min(sr.End.Row, g.BottommostLine())
	if startLine > endLine {
		return ""
	}
	startCol, endCol := int(sr.Start.Col), int(sr.End.Col)
	if startLine == endLine && startCol > endCol {
		startCol, endCol = endCol, startCol
	}
	visibleOnly := s.copyVisibleOnly.Load()

	var b []byte
	// kept is b's length through the LAST non-empty line; trailing blank lines drop at the end.
	var rowScratch []byte
	kept := 0
	var prev grid.RowRef
	for line := startLine; ; line++ {
		row := g.Row(line)
		if line > startLine && (sr.IsBlock || !rowContinuesToNext(prev, cols)) {
			// A hard row ends its line; a soft wrap joins (block rows never join).
			b = append(b, '\n')
		}
		mark := len(b)
		if row.Valid() {
			lo, hi := 0, cols-1
			if sr.IsBlock || line == startLine {
				lo = startCol
			}
			if sr.IsBlock || line == endLine {
				hi = endCol
			}
			cells := row.All()
			// Glyph-atomic row windows, the same snap the paint side's selRowFor runs.
			if lo > 0 && lo < len(cells) && cells[lo].IsSpacer() {
				lo--
			}
			if hi >= 0 && hi < cols-1 && hi < len(cells) && cells[hi].IsWide() {
				hi++
			}
			b, rowScratch = appendSelectionRow(b, rowScratch, g, row, lo, hi, visibleOnly)
		}
		if len(b) > mark {
			kept = len(b) // a line with content extends the kept prefix
		}
		if len(b) >= selectionTextCap {
			slog.Warn("serow: selection copy truncated at the cap", "cap", selectionTextCap)
			return string(b[:kept])
		}
		if line == endLine {
			return string(b[:kept])
		}
		prev = row
	}
}

// rowContinuesToNext reports whether `row` soft-wraps into the next grid line (last cell's FlagWrapLine).
func rowContinuesToNext(row grid.RowRef, cols int) bool {
	if !row.Valid() || cols <= 0 {
		return false
	}
	cells := row.All()
	return cols <= len(cells) && cells[cols-1].WrapLine()
}

// appendSelectionRow appends row's [lo..hi] text: spacers fold, trailing blanks trim, a block lead exports its stored text, placeholders emit nothing; visibleOnly omits SGR 8 concealed cells.
func appendSelectionRow(b, line []byte, g *grid.Grid, row grid.RowRef, lo, hi int, visibleOnly bool) ([]byte, []byte) {
	line = line[:0]
	cells := row.All()
	for c := max(lo, 0); c <= hi && c < len(cells); c++ {
		cell := cells[c]
		if cell.IsSpacer() || cell.IsLeadingSpacer() {
			continue
		}
		if visibleOnly && g.StyleContent(cell.StyleID()).Flags.Has(grid.FlagHide) {
			continue
		}
		// A bg-only cell's extras field is the BgRgb blue byte, never a table id (same gate as copyRow).
		extrasID := cell.ExtrasID()
		if cell.IsBGOnly() {
			extrasID = 0
		}
		if ex := g.ExtrasContent(extrasID); ex != nil && ex.Block().Scale != 0 {
			// A block lead exports the block's own text; its placeholder cells never appear.
			line = append(line, ex.Block().Text...)
			for _, zr := range ex.ZeroWidth {
				line = utf8.AppendRune(line, zr)
			}
			continue
		}
		if cell.HasTextBlockRow() || cell.HasTextBlockBelow() {
			continue
		}
		if r := cell.Char(); r == 0 {
			line = append(line, ' ')
		} else {
			line = utf8.AppendRune(line, r)
		}
		if ex := g.ExtrasContent(extrasID); ex != nil {
			for _, zr := range ex.ZeroWidth {
				line = utf8.AppendRune(line, zr)
			}
		}
	}
	return append(b, trimRightWhiteSpace(line)...), line
}

// isWhiteSpaceRune mirrors the Unicode White_Space set used for copy trimming.
func isWhiteSpaceRune(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\v', '\f', '\r', 0x85, 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// trimRightWhiteSpace drops trailing Unicode whitespace while preserving interior text.
func trimRightWhiteSpace(b []byte) []byte {
	n := len(b)
	for n > 0 {
		r, sz := utf8.DecodeLastRune(b[:n])
		if sz == 0 || !isWhiteSpaceRune(r) {
			break
		}
		n -= sz
	}
	return b[:n]
}
