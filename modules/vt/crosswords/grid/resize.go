package grid

import "slices"

// Column-reflow resize built only on pre-existing Row/Storage primitives. Iteration invariant: Storage.TakeAll returns newest→oldest so the reflow walks `for i := len(rows)-1; i >= 0; i--` and keeps the remap index `oldLen-1-i` — do NOT invert without rewriting the index.

// ReflowRemap tracks old-row → new-row absolute index across a column reflow: BaseAbs is the absolute index of ring position 0 at reflow start, NewPos[i] is where old row i's FIRST cell landed (-1 = dropped). Only filled when [Grid.SetTrackReflowRemap] is armed; its two wide-char tests are the reflow edge coverage.
type ReflowRemap struct {
	BaseAbs uint64
	NewPos  []int64
}

// RemapAbs remaps an absolute row through the reflow: (remappedAbs, true) for a surviving row, (0, false) for a dropped row, and (abs, true) pass-through for a row already off the ring at reflow start (scrollback expiry owns those).
func (r *ReflowRemap) RemapAbs(abs int64) (int64, bool) {
	pos := abs - int64(r.BaseAbs)
	if pos < 0 {
		return abs, true
	}
	if int(pos) >= len(r.NewPos) {
		return 0, false
	}
	new := r.NewPos[pos]
	if new < 0 {
		return 0, false
	}
	return int64(r.BaseAbs) + new, true
}

// fillNeg1 returns a fresh n-length slice pre-filled with -1.
func fillNeg1(n int) []int64 {
	v := make([]int64, n)
	for i := range v {
		v[i] = -1
	}
	return v
}

// Resize changes the grid's width and/or height, reflowing soft-wrapped content across the new column width when reflow is set (true for a host-driven resize, false for a geometry-only crop).
func (g *Grid) Resize(reflow bool, lines, columns int) {
	// Take the template (and pen pair): the line surgery's fills must run as a DEFAULT fill — through resetFill→SyncPenStyle under the live pen they would style the resize fills and clear penDirty, dropping the pending pen.
	template := g.cursorTemplate
	g.cursorTemplate = Cell(0)
	savedPenStyle, savedPenDirty := g.penStyle, g.penDirty
	g.penStyle, g.penDirty = Style{}, false

	// Only the column passes produce a row remap; a stale one from an earlier
	// resize must not leak through.
	g.reflowRemap = nil

	switch {
	case g.lines < lines:
		g.growLines(lines)
	case g.lines > lines:
		g.shrinkLines(lines)
	}
	switch {
	case g.columns < columns:
		g.growColumns(reflow, columns)
	case g.columns > columns:
		g.shrinkColumns(reflow, columns)
	}

	g.penStyle, g.penDirty = savedPenStyle, savedPenDirty
	g.cursorTemplate = template
}

// growLines grows the visible area, pulling new lines from scrollback while it lasts and adding them to the bottom once exhausted (the cursor stays at the bottom).
func (g *Grid) growLines(target int) {
	linesAdded := target - g.lines

	// Resize before updating the count.
	g.raw.GrowVisibleLines(target)
	g.lines = target

	historySize := g.HistorySize()
	fromHistory := min(historySize, linesAdded)

	// Move existing lines up for every line that couldn't be pulled from
	// history.
	if fromHistory != linesAdded {
		delta := linesAdded - fromHistory
		g.ScrollUp(Line(0), Line(int32(target)), delta)
	}

	// Move BOTH cursors down for every line pulled from history — primary and saved cursor (DECSC/alt-screen restore) travel together.
	g.savedCursorPos.Row += Line(int32(fromHistory))
	g.cursorPos.Row += Line(int32(fromHistory))

	// The viewport absorbed exactly the rows pulled from history (history may have had fewer); clamp so displayOffset stays valid.
	if g.displayOffset > fromHistory {
		g.displayOffset -= fromHistory
	} else {
		g.displayOffset = 0
	}
	g.decreaseScrollLimit(linesAdded)
	g.displayOffset = min(g.displayOffset, g.HistorySize())
}

// shrinkLines removes lines from the visible area, keeping the cursor at the bottom (push history "out the top").
func (g *Grid) shrinkLines(target int) {
	// Scroll up to keep content inside the window.
	requiredScrolling := 0
	if rowPlus1 := int(g.cursorPos.Row) + 1; rowPlus1 > target {
		requiredScrolling = rowPlus1 - target
	}
	if requiredScrolling > 0 {
		// `end` is exclusive and taken from the OLD g.lines, which shrink has not yet mutated.
		g.ScrollUp(Line(0), Line(int32(g.lines)), requiredScrolling)
		g.cursorPos.Row = clampLine(g.cursorPos.Row, 0, Line(int32(target)-1))
	}

	// Clamp saved cursor — only the primary cursor is scrolled into viewport.
	g.savedCursorPos.Row = clampLine(g.savedCursorPos.Row, 0, Line(int32(target)-1))

	g.raw.Rotate(g.lines - target)
	g.raw.ShrinkVisibleLines(target)
	g.lines = target
	g.displayOffset = min(g.displayOffset, g.HistorySize())
}

// shouldReflowRow reports whether a row should be rejoined with the next row: reflow on, non-empty, narrower than columns, and its last cell is soft-wrapped (a disabled reflow never rejoins rows).
func shouldReflowRow(row *Row, reflow bool, columns int) bool {
	if !reflow {
		return false
	}
	l := row.Len()
	return l > 0 && l < columns && row.At(Column(l-1)).WrapLine()
}

// growColumns grows the column count, reflowing soft-wrapped rows when reflow is set.
func (g *Grid) growColumns(reflow bool, columns int) {
	// Fast path: no row is soft-wrapped into the next → grow every row in place with no content movement.
	if !g.trackReflowRemap {
		anyReflow := false
		for i := range g.raw.Rows() {
			if shouldReflowRow(&g.raw.Rows()[i], reflow, columns) {
				anyReflow = true
				break
			}
		}
		if !anyReflow {
			g.columns = columns
			if g.cursorShouldWrap && reflow {
				g.cursorShouldWrap = false
				g.cursorPos.Col++
			}
			g.raw.GrowAllRows(columns)
			return
		}
	}

	g.columns = columns

	var reversed []Row
	cursorLineDelta := 0

	// Remove the linewrap special case by moving the cursor outside the grid.
	if g.cursorShouldWrap && reflow {
		g.cursorShouldWrap = false
		g.cursorPos.Col++
	}

	rows := g.raw.TakeAll()
	oldLen := len(rows)
	// Exact row tracking for image placements: rows walk oldest-first, so a row's absolute index is `baseAbs + oldest-first position` on both sides of the reflow.
	var remap *ReflowRemap
	if g.trackReflowRemap {
		remap = &ReflowRemap{BaseAbs: g.LinesEvicted(), NewPos: fillNeg1(oldLen)}
	}

	// TakeAll returns newest→oldest; iterate newest→oldest to keep the index `oldLen-1-i` aligned.
	for i := len(rows) - 1; i >= 0; i-- {
		row := &rows[i]
		mergeTarget := len(reversed) - 1
		if len(reversed) == 0 || !shouldReflowRow(&reversed[len(reversed)-1], reflow, columns) {
			reversed = append(reversed, *row)
			if remap != nil {
				remap.NewPos[oldLen-1-i] = int64(len(reversed) - 1)
			}
			continue
		}
		lastRow := &reversed[len(reversed)-1]

		// Remove the wrap flag before appending additional cells.
		if c := lastRow.Last(); c != nil {
			c.SetWrapLine(false)
		}

		// Remove a leading spacer when reflowing a wide char to the previous line.
		lastLen := lastRow.Len()
		if lastLen >= 1 && lastRow.At(Column(lastLen-1)).Wide() == WideLeadingSpacer {
			_ = lastRow.Shrink(lastLen - 1)
			lastLen = len(lastRow.Inner)
		}

		// Don't pull more cells from the next line than available.
		numWrapped := columns - lastLen
		length := min(row.Len(), numWrapped)

		// Move the wrapped cells from the front of `row` onto the end of
		// lastRow, in place.
		firstCellMoved := true
		if row.At(Column(length-1)).Wide() == WideWide {
			numWrapped--
			// With a single free column only the spacer is appended and the wide
			// char stays on this row.
			firstCellMoved = length > 1
			lastRow.AppendFrontOf(row, length-1)
			spacer := MakeCell(0, 0, 0, 0, WideLeadingSpacer)
			lastRow.Inner = append(lastRow.Inner, spacer)
			lastRow.occ++
		} else {
			lastRow.AppendFrontOf(row, length)
		}

		// The old row's first cell just landed at the end of the merge target unless the wide-char spacer case kept it on this row.
		if firstCellMoved && remap != nil {
			remap.NewPos[oldLen-1-i] = int64(mergeTarget)
		}

		cursorBufferLine := g.lines - int(g.cursorPos.Row) - 1

		if i == cursorBufferLine && reflow {
			// Resize the cursor's line and reflow the cursor if necessary.
			target := g.cursorPos.Sub(g, BoundaryCursor, numWrapped)
			// Clamp to the last column if no content was reflown with the cursor.
			if target.Col == 0 && row.IsClear() {
				g.cursorShouldWrap = true
				target = target.Sub(g, BoundaryCursor, 1)
			}
			g.cursorPos.Col = target.Col

			// Required cursor line changes: since numWrapped < columns, always 0 or 1.
			lineDelta := int(g.cursorPos.Row - target.Row)
			if lineDelta != 0 && row.IsClear() {
				continue
			}
			cursorLineDelta += lineDelta
		} else if row.IsClear() {
			if i < g.displayOffset {
				g.displayOffset--
			}
			if i < cursorBufferLine {
				g.cursorPos.Row++
			}
			// Don't push this line into the new buffer.
			continue
		}

		if c := lastRow.Last(); c != nil {
			c.SetWrapLine(true)
			lastRow.blank = false
		}

		reversed = append(reversed, *row)
		if !firstCellMoved && remap != nil {
			remap.NewPos[oldLen-1-i] = int64(len(reversed) - 1)
		}
	}

	// Make sure we have at least the viewport filled.
	if len(reversed) < g.lines {
		delta := int32(g.lines - len(reversed))
		g.cursorPos.Row = clampLine(g.cursorPos.Row-Line(delta), 0, 0)
		for len(reversed) < g.lines {
			reversed = append(reversed, NewRow(columns))
		}
	}

	// Pull content down to put the cursor in the correct position, or move the cursor up if there are no more lines to delete below it.
	if cursorLineDelta != 0 {
		cursorBufferLine := g.lines - int(g.cursorPos.Row) - 1
		available := min(cursorBufferLine, len(reversed)-g.lines)
		overflow := 0
		if cursorLineDelta > available {
			overflow = cursorLineDelta - available
		}
		reversed = reversed[:len(reversed)+overflow-cursorLineDelta]
		g.cursorPos.Row = clampLine(g.cursorPos.Row-Line(int32(overflow)), 0, 0)
	}

	// Restore oldest-first order and fill the rows still too short.
	slices.Reverse(reversed)
	for i := range reversed {
		if reversed[i].Len() < columns {
			reversed[i].Grow(columns)
		}
	}

	g.raw.ReplaceInner(reversed)

	// Clamp display offset in case lines above it got merged.
	g.displayOffset = min(g.displayOffset, g.HistorySize())

	g.reflowRemap = remap
}

// shrinkColumns shrinks the column count, wrapping overflow content onto new soft-wrapped rows when reflow is set.
func (g *Grid) shrinkColumns(reflow bool, columns int) {
	// Fast path: no row has occupied content beyond columns → per-row truncation of trailing blank cells.
	effectiveCursorCol := int(g.cursorPos.Col)
	if g.cursorShouldWrap && reflow {
		effectiveCursorCol++
	}
	if !g.trackReflowRemap {
		fitsCursor := !reflow || effectiveCursorCol <= columns
		allOcc := fitsCursor
		if allOcc {
			for i := range g.raw.Rows() {
				if g.raw.Rows()[i].occ > columns {
					allOcc = false
					break
				}
			}
		}
		if allOcc {
			g.columns = columns
			if g.cursorShouldWrap && reflow {
				g.cursorShouldWrap = false
				g.cursorPos.Col++
			}
			g.raw.ShrinkAllRows(columns)
			if !reflow {
				g.cursorPos.Col = clampColumn(g.cursorPos.Col, 0, Column(columns-1))
			} else if g.cursorPos.Col == Column(columns) && !g.Cell(NewPos(g.cursorPos.Row, Column(columns-1))).WrapLine() {
				g.cursorShouldWrap = true
				g.cursorPos.Col--
			} else {
				g.cursorPos = g.cursorPos.GridClamp(g, BoundaryCursor)
			}
			g.savedCursorPos.Col = clampColumn(g.savedCursorPos.Col, 0, Column(columns-1))
			return
		}
	}

	g.columns = columns

	// Remove the linewrap special case by moving the cursor outside the grid.
	if g.cursorShouldWrap && reflow {
		g.cursorShouldWrap = false
		g.cursorPos.Col++
	}

	var newRaw []Row
	var buffered []Cell

	rows := g.raw.TakeAll()
	oldLen := len(rows)
	var remap *ReflowRemap
	if g.trackReflowRemap {
		remap = &ReflowRemap{BaseAbs: g.LinesEvicted(), NewPos: fillNeg1(oldLen)}
	}

	// Each old row's first cell as (old position, offset from the head of the not-yet-pushed cell stream); offsets survive across iterations because a displaced wide char can travel in the buffered tail into the next iteration's first push.
	var trackers []tracker

	for i := len(rows) - 1; i >= 0; i-- {
		row := &rows[i]
		if remap != nil {
			ownFirst := int64(0)
			if buffered != nil {
				ownFirst = int64(len(buffered))
			}
			trackers = append(trackers, tracker{pos: oldLen - 1 - i, off: ownFirst})
		}

		// Append cells left over from the previous row.
		if buffered != nil {
			cursorBufferLine := g.lines - int(g.cursorPos.Row) - 1
			if i == cursorBufferLine {
				g.cursorPos.Col += Column(len(buffered))
			}
			row.AppendFront(buffered)
			buffered = nil
		}

		for {
			// Remove all cells which require reflowing.
			wrapped := row.Shrink(columns)
			if !reflow || wrapped == nil {
				cursorBufferLine := g.lines - int(g.cursorPos.Row) - 1
				if reflow && i == cursorBufferLine && int(g.cursorPos.Col) > columns {
					// Empty cells before the cursor are explicit whitespace that must wrap like normal content.
					wrapped = []Cell{}
				} else {
					// Fits — push the existing line without reflowing.
					newRaw = append(newRaw, *row)
					if remap != nil {
						for len(trackers) > 0 {
							t := trackers[0]
							if t.off >= 0 {
								remap.NewPos[t.pos] = int64(len(newRaw) - 1)
							}
							trackers = trackers[1:]
						}
					}
					break
				}
			}

			// Insert a spacer if a wide char would be wrapped into the last column.
			displaced := int64(0)
			if row.Len() >= columns && row.At(Column(columns-1)).Wide() == WideWide {
				if columns < 2 {
					// One-column reflow never terminates (col 0 is also last): destroy the wide char, leave a narrow blank, and drop the Spacer that followed so it cannot claim a row.
					*row.Mut(Column(columns - 1)) = Cell(0)
					for len(wrapped) > 0 && wrapped[0].Wide() == WideSpacer {
						wrapped = wrapped[1:]
					}
				} else {
					spacer := MakeCell(0, 0, 0, 0, WideLeadingSpacer)
					wideChar := row.At(Column(columns - 1))
					*row.Mut(Column(columns - 1)) = spacer
					wrapped = append([]Cell{wideChar}, wrapped...)
					displaced = 1
				}
			}

			// Remove a wide-char spacer before shrinking.
			length := len(wrapped)
			if length > 0 && wrapped[length-1].Wide() == WideLeadingSpacer {
				if length == 1 {
					row.Mut(Column(columns - 1)).SetWrapLine(true)
					newRaw = append(newRaw, *row)
					if remap != nil {
						t := trackers[0]
						if t.off >= 0 {
							remap.NewPos[t.pos] = int64(len(newRaw) - 1)
						}
						trackers = trackers[1:]
					}
					break
				}
				wrapped[length-2].SetWrapLine(true)
				wrapped = wrapped[:length-1]
			}

			newRaw = append(newRaw, *row)
			if remap != nil {
				consumed := int64(columns) - displaced
				keep := trackers[:0]
				for _, t := range trackers {
					if t.off < consumed {
						remap.NewPos[t.pos] = int64(len(newRaw) - 1)
					} else {
						keep = append(keep, tracker{pos: t.pos, off: t.off - consumed})
					}
				}
				trackers = keep
			}

			// Mark the line as wrapped if cells were removed; the SetWrapLine write lands on the row's last tail cell whose tailZero guarantee must be invalidated since occ was not advanced.
			if r := &newRaw[len(newRaw)-1]; r.Last() != nil {
				r.Last().SetWrapLine(true)
				r.tailZero = false
				r.blank = false
			}

			if len(wrapped) > 0 && wrapped[len(wrapped)-1].WrapLine() && i >= 1 && len(wrapped) < columns {
				// Clear the lingering previous wrap flag and carry the removed cells into the start of the next row.
				wrapped[len(wrapped)-1].SetWrapLine(false)
				buffered = wrapped
				break
			}
			// Reflow the cursor if a line below it is deleted.
			cursorBufferLine := g.lines - int(g.cursorPos.Row) - 1
			if (i == cursorBufferLine && int(g.cursorPos.Col) < columns) || i < cursorBufferLine {
				g.cursorPos.Row = clampLine(g.cursorPos.Row-1, 0, 0)
			}
			// Reflow the cursor if it is on this line beyond the width.
			if i == cursorBufferLine && int(g.cursorPos.Col) >= columns {
				g.cursorPos.Col -= Column(columns)
			}
			// Make sure the new row is at least as long as the new width.
			occ := len(wrapped)
			if occ < columns {
				for len(wrapped) < columns {
					wrapped = append(wrapped, Cell(0))
				}
			}
			*row = FromVec(wrapped, occ)
			if i < g.displayOffset {
				g.displayOffset++
			}
		}
	}

	// Restore oldest-first order and reuse the buffer as the new storage.
	slices.Reverse(newRaw)
	reversed := newRaw
	// Reflow can overflow the scrollback cap; the oldest lines fall off the ring and advance the absolute row base.
	cap := g.maxScrollLimit + g.lines
	if len(reversed) > cap {
		g.totalLinesScrolled += uint64(len(reversed) - cap)
	}
	if len(reversed) > cap {
		reversed = reversed[:cap]
	}
	g.raw.ReplaceInner(reversed)

	// Clamp display offset in case some lines went off.
	g.displayOffset = min(g.displayOffset, g.HistorySize())

	// Reflow the primary cursor, or clamp it if reflow is disabled.
	if !reflow {
		g.cursorPos.Col = clampColumn(g.cursorPos.Col, 0, Column(columns-1))
	} else if g.cursorPos.Col == Column(columns) && !g.Cell(NewPos(g.cursorPos.Row, Column(columns-1))).WrapLine() {
		g.cursorShouldWrap = true
		g.cursorPos.Col--
	} else {
		g.cursorPos = g.cursorPos.GridClamp(g, BoundaryCursor)
	}
	g.savedCursorPos.Col = clampColumn(g.savedCursorPos.Col, 0, Column(columns-1))

	g.reflowRemap = remap
}

// tracker holds a pending first-cell row mapping during shrinkColumns: the old position plus that row's first cell's offset from the head of the not-yet-pushed cell stream.
type tracker struct {
	pos int
	off int64
}

// clampColumn clamps c to [lo, hi] as a Column (re-flows-tail clamping of cursor columns).
func clampColumn(c Column, lo, hi Column) Column {
	if c < lo {
		return lo
	}
	if c > hi {
		return hi
	}
	return c
}
