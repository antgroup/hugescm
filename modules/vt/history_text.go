package vt

// history_text.go — the plain-text readback of the whole grid, the
// terminal's crash-restore payload. It is the copy payload's shape
// without a selection: hard rows end lines, soft wraps join, trailing
// blanks trim.

import "github.com/antgroup/hugescm/modules/vt/crosswords/grid"

// HistoryText returns the grid's text, oldest line first, up to maxLines
// lines (0 = all) and maxBytes bytes (0 = no cap); the cap stops at a
// line boundary, never mid-line. Trailing blank lines drop, as do the
// blanks at each line's end, so an idle screen does not restore as pages
// of spaces.
func (s *Surface) HistoryText(maxLines, maxBytes int) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	g := s.term.Grid()
	cols := g.Columns()
	if cols <= 0 {
		return ""
	}
	top, bot := g.TopmostLine(), g.BottommostLine()
	// The cursor rests on blank lines below the display; find the last
	// line carrying text before the line cap counts anything.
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
	var b []byte
	var rowScratch []byte
	// kept is b's length through the LAST non-empty line; trailing blank
	// lines drop at the end.
	kept := 0
	prev := (*grid.Row)(nil)
	for line := top; line <= bot; line++ {
		row := g.Row(line)
		sep := 0
		if line > top && (row == nil || prev == nil || !rowContinuesToNext(prev, cols)) {
			// A hard row ends its line; a soft wrap joins the next.
			sep = 1
		}
		var seg []byte
		if row != nil {
			seg, rowScratch = appendSelectionRow(nil, rowScratch, g, row, 0, cols-1)
		}
		if maxBytes > 0 && len(b)+sep+len(seg) > maxBytes {
			break
		}
		if sep == 1 {
			b = append(b, '\n')
		}
		b = append(b, seg...)
		if len(seg) > 0 {
			kept = len(b)
		}
		prev = row
	}
	return string(b[:kept])
}
