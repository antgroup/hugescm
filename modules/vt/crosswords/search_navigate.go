package crosswords

import (
	"strings"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// Grid-scan navigation for selection: bracket-search, semantic-search, inline-search (the needle walker), row-search — read-only via [grid.Grid.IterFrom], advance-first Next/Prev (do NOT swap before searching).

// bracketPairs is the matched-pair table for bracketSearch.
var bracketPairs = [4][2]rune{
	{'(', ')'},
	{'[', ']'},
	{'{', '}'},
	{'<', '>'},
}

// semanticEscapeChars is the default semantic word-boundary set, built via a byte concat to dodge Go's backtick/quote literal ambiguity. The literal NUL is load-bearing: an empty grid cell (Cell.C == 0) counts as a boundary, so the empty-grid semantic_selection test passes without content — it MUST stay.
var semanticEscapeChars = string([]byte{
	',', 0xE2, 0x94, 0x82, // ',' + U+2502 BOX DRAWINGS LIGHT VERTICAL (│)
	'`', '|', ':', '"', '\'', ' ', '(', ')',
	'[', ']', '{', '}', '<', '>',
	'\t', 0, // tab + NUL
})

// bracketSearch finds the matching bracket for the one under `point` (nesting via a skip counter); nil if `point` isn't a bracket or no match.
func (t *Crosswords) bracketSearch(point Pos) *Pos {
	startChar := t.grid.Cell(point).Char()

	// Find the matching bracket we're looking for.
	forward := false
	var endChar rune
	found := false
	for _, pair := range bracketPairs {
		if pair[0] == startChar {
			forward, endChar, found = true, pair[1], true
			break
		}
		if pair[1] == startChar {
			forward, endChar, found = false, pair[0], true
			break
		}
	}
	if !found {
		return nil
	}

	iter := t.grid.IterFrom(point)

	// For every char equal to the STARTING bracket, ignore one of the opposite.
	skipPairs := 0
	for {
		var cell grid.IndexedCell
		var ok bool
		if forward {
			cell, ok = iter.Next()
		} else {
			cell, ok = iter.Prev()
		}
		if !ok {
			break
		}
		c := cell.Cell.Char()
		switch c {
		case endChar:
			if skipPairs == 0 {
				p := cell.Pos
				return &p
			}
			skipPairs--
		case startChar:
			skipPairs++
		}
	}
	return nil
}

// semanticSearchLeft walks left to the newest escape char, then reverses one cell (skipping wide spacers).
func (t *Crosswords) semanticSearchLeft(point Pos) Pos {
	got, err := t.inlineSearchLeft(point, semanticEscapeChars)
	if err == nil {
		// Found a match; reverse for at least one cell, skipping wide spacers.
		iter := t.grid.IterFrom(got)
		for {
			cell, ok := iter.Next()
			if !ok {
				return got
			}
			if w := cell.Cell.Wide(); w != grid.WideSpacer && w != grid.WideLeadingSpacer {
				return cell.Pos
			}
		}
	}
	// Err carries the leftmost walked point.
	return got
}

// semanticSearchRight returns the cell after the next word boundary right of `point`.
func (t *Crosswords) semanticSearchRight(point Pos) Pos {
	got, err := t.inlineSearchRight(point, semanticEscapeChars)
	if err == nil {
		iter := t.grid.IterFrom(got)
		if cell, ok := iter.Prev(); ok {
			return cell.Pos
		}
		return got
	}
	return got
}

// inlineSearchLeft walks left for the nearest cell whose char is in `needles`; returns the found point (err=nil) or the leftmost reached point (err non-nil).
func (t *Crosswords) inlineSearchLeft(point Pos, needles string) (Pos, error) {
	// Limit the starting point to the last line in the history.
	if point.Row < t.grid.TopmostLine() {
		point.Row = t.grid.TopmostLine()
	}
	iter := t.grid.IterFrom(point)
	lastColumn := t.grid.LastColumn()

	for {
		cell, ok := iter.Prev()
		if !ok {
			return point, errInlineSearch
		}
		if cell.Pos.Col == lastColumn && !cell.Cell.WrapLine() {
			break
		}
		point = cell.Pos
		if w := cell.Cell.Wide(); w != grid.WideSpacer && w != grid.WideLeadingSpacer {
			if strings.ContainsRune(needles, cell.Cell.Char()) {
				return point, nil
			}
		}
	}
	return point, errInlineSearch
}

// inlineSearchRight walks right for the nearest cell whose char is in `needles`; same contract as inlineSearchLeft.
func (t *Crosswords) inlineSearchRight(point Pos, needles string) (Pos, error) {
	if point.Row < t.grid.TopmostLine() {
		point.Row = t.grid.TopmostLine()
	}
	lastColumn := t.grid.LastColumn()

	// Immediately stop if start point is on a line break.
	if point.Col == lastColumn && !t.grid.Cell(point).WrapLine() {
		return point, errInlineSearch
	}

	iter := t.grid.IterFrom(point)
	for {
		cell, ok := iter.Next()
		if !ok {
			break
		}
		point = cell.Pos
		if w := cell.Cell.Wide(); w != grid.WideSpacer && w != grid.WideLeadingSpacer {
			if strings.ContainsRune(needles, cell.Cell.Char()) {
				return point, nil
			}
		}
		if point.Col == lastColumn && !cell.Cell.WrapLine() {
			break
		}
	}
	return point, errInlineSearch
}

// rowSearchLeft returns the beginning of the current line across linewraps.
func (t *Crosswords) rowSearchLeft(point Pos) Pos {
	for point.Row > t.grid.TopmostLine() &&
		t.grid.Cell(grid.NewPos(point.Row-1, t.grid.LastColumn())).WrapLine() {
		point.Row--
	}
	point.Col = 0
	return point
}

// rowSearchRight returns the end of the current line across linewraps.
func (t *Crosswords) rowSearchRight(point Pos) Pos {
	for point.Row+1 < grid.Line(t.grid.ScreenLines()) &&
		t.grid.Cell(grid.NewPos(point.Row, t.grid.LastColumn())).WrapLine() {
		point.Row++
	}
	point.Col = t.grid.LastColumn()
	return point
}

// errInlineSearch is the non-nil error returned when an inline search finds no needle.
var errInlineSearch = strErr("inline search: no needle")

type strErr string

func (e strErr) Error() string { return string(e) }
