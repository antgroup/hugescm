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
	newVal := r.NewPos[pos]
	if newVal < 0 {
		return 0, false
	}
	return int64(r.BaseAbs) + newVal, true
}

// fillNeg1 returns a fresh n-length slice pre-filled with -1.
func fillNeg1(n int) []int64 {
	v := make([]int64, n)
	for i := range v {
		v[i] = -1
	}
	return v
}

// PromptRedraw is the OSC 133 redraw= option the host passes into a resize: the
// spec default clears the whole prompt zone on reflow, `last` clears only the
// prompt/input line the cursor sits on, and off disables the clearing (bash).
type PromptRedraw uint8

const (
	PromptRedrawOff PromptRedraw = iota
	PromptRedrawTrue
	PromptRedrawLast
)

// promptPlan is one resolved shell-redraw: the walk's start row (viewport
// lines; negative rows are scrollback) plus its mode; the zero value (Off)
// disables the clearing. startIdx is the walk row's TakeAll slot
// (lines-1-row) for the reflow loops.
type promptPlan struct {
	mode PromptRedraw
	// line is the walk's start row; negative values are scrollback rows.
	line int
	// startIdx is the same row's TakeAll slot at the time the loops run.
	startIdx int
}

// planPromptRedraw surveys the post-line-adjust rows for the shell-redraw start
// row (upstream promptRedrawStart): Last starts at the cursor row and climbs
// only while the row above wraps into a still-marked row and a column reflow
// is coming; True scans up for the nearest prompt mark with nextLeftUp's run
// landing. Both walks continue into scrollback like upstream's page pins; Off
// is returned when the walk finds no prompt.
func (g *Grid) planPromptRedraw(mode PromptRedraw, reflows bool) promptPlan {
	cur := int(g.cursorPos.Row)
	oldest := -g.HistorySize()
	switch mode {
	case PromptRedrawLast:
		start := cur
		for start > oldest && reflows {
			up := g.Row(Line(int32(start - 1)))
			if !tailWrapped(up) || up.SemanticPrompt() == SemanticPromptNone {
				break
			}
			start--
		}
		return promptPlan{mode: PromptRedrawLast, line: start, startIdx: g.lines - 1 - start}
	case PromptRedrawTrue:
		for r := cur; r >= oldest; r-- {
			switch g.Row(Line(int32(r))).SemanticPrompt() {
			case SemanticPromptPrompt:
				return promptPlan{mode: PromptRedrawTrue, line: r, startIdx: g.lines - 1 - r}
			case SemanticPromptContinuation:
				// Keep only the continuation's run start: an unmarked row above
				// ends the run there, a prompt above wins.
				for run := r; run > oldest; run-- {
					switch g.Row(Line(int32(run - 1))).SemanticPrompt() {
					case SemanticPromptNone:
						return promptPlan{mode: PromptRedrawTrue, line: run, startIdx: g.lines - 1 - run}
					case SemanticPromptPrompt:
						return promptPlan{mode: PromptRedrawTrue, line: run - 1, startIdx: g.lines - 1 - run + 1}
					}
				}
				// The run reaches the oldest row with neither a prompt nor a
				// terminator: upstream's iterator yields nothing.
				return promptPlan{}
			}
		}
	}
	return promptPlan{}
}

type rowLike interface {
	Len() int
	At(Column) Cell
	SemanticPrompt() SemanticPrompt
	CommandLine() string
	CommandExitCode() int
}

// tailWrapped reads the trailing wrap flag a row's last cell holds (the row
// means to continue onto the next row).
func tailWrapped(r rowLike) bool {
	if r.Len() == 0 {
		return false
	}
	return r.At(Column(r.Len() - 1)).WrapLine()
}

// planAdvances folds one old row into the shell-redraw blanking state with
// upstream's order: the line-extent terminator first, then the start match.
func planAdvances(plan promptPlan, blanking bool, i int, row rowLike) bool {
	if blanking && plan.mode == PromptRedrawLast && row.SemanticPrompt() == SemanticPromptNone {
		return false
	}
	if !blanking && i == plan.startIdx {
		return true
	}
	return blanking
}

// blankPromptRow builds the plan's emission for one old row: a blank row at the
// new width keeping the source's prompt mark (upstream reflowBlankRow, whose
// fresh rows are zero cells too — only its non-reflow clear writes spaces).
func blankPromptRow(src rowLike, columns int) RowBuf {
	r := NewRow(columns)
	r.SetSemanticPrompt(src.SemanticPrompt())
	r.SetCommandLine(src.CommandLine())
	r.SetCommandExitCode(src.CommandExitCode())
	return r
}

// clearPromptForRedraw blanks the rows the shell will redraw (upstream
// clearPromptForRedraw, the post-resize pass when the column surgery did not
// run the plan): Last clears the start row only, True from the start to the
// bottom; covered rows drop their cells (zeros, not upstream's spaces — space
// cells are content and would archive under ED 2) and keep the prompt mark.
func (g *Grid) clearPromptForRedraw(plan promptPlan) {
	bottom := Line(int32(g.lines) - 1)
	end := bottom + 1
	if plan.mode == PromptRedrawLast {
		end = Line(int32(plan.line)) + 1
	}
	for l := Line(int32(plan.line)); l < end; l++ {
		row := g.Row(l)
		keep := row.SemanticPrompt()
		g.raw.resetLine(l, 0) // the erase's default fill; a marked row takes the full path and dirties
		row.SetSemanticPrompt(keep)
	}
}

// Resize changes the grid's width and/or height, reflowing soft-wrapped content across the new column width when reflow is set (true for a host-driven resize, false for a geometry-only crop). The redraw mode drives the OSC 133 shell-redraw blanking; off (the default) disables it.
func (g *Grid) Resize(reflow bool, lines, columns int, redraw PromptRedraw) {
	if g.lines == lines && g.columns == columns {
		g.reflowRemap = nil
		return
	}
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
	// The shell-redraw walk reads the post-line-adjust rows (marks and wrap
	// bits survive a line move whole); it must land before the column surgery
	// starts mutating them.
	oldColumns := g.columns
	colsChanged := oldColumns != columns
	plan := g.planPromptRedraw(redraw, reflow && colsChanged)
	loopPlan := promptPlan{}
	if plan.mode != PromptRedrawOff && reflow && colsChanged {
		loopPlan = plan
	}
	// Park cells beyond the new width before a non-reflowing shrink drops them.
	if colsChanged && oldColumns > columns && !reflow {
		g.preserveOverflowColumns(columns)
	}
	var planned bool
	switch {
	case g.columns < columns:
		planned = g.growColumns(reflow, columns, loopPlan)
	case g.columns > columns:
		planned = g.shrinkColumns(reflow, columns, loopPlan)
	}
	// Without the column surgery the plan blanked nothing in the loops
	// (upstream clearPromptForRedraw after the resize); a fast path likewise.
	if plan.mode != PromptRedrawOff && !planned {
		g.clearPromptForRedraw(plan)
	}

	if colsChanged {
		g.resizeBelowColumns(columns)
		if reflow {
			g.ClearRight() // reflow rewrites the row stream; parked overflow cannot be re-attached
		} else if oldColumns < columns {
			g.restoreOverflowColumns(columns)
		}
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
func shouldReflowRow(cells []Cell, reflow bool, columns int) bool {
	if !reflow {
		return false
	}
	l := len(cells)
	return l > 0 && l < columns && cells[l-1].WrapLine()
}

// growColumns grows the column count, reflowing soft-wrapped rows when reflow is set. It reports whether the full path ran the shell-redraw plan.
func (g *Grid) growColumns(reflow bool, columns int, plan promptPlan) (planned bool) {
	// Fast path: no row is soft-wrapped into the next → grow every row in place with no content movement.
	if !g.trackReflowRemap {
		if !g.raw.anyReflowRow(reflow, columns) {
			g.columns = columns
			if g.cursorShouldWrap && reflow {
				g.cursorShouldWrap = false
				g.cursorPos.Col++
			}
			g.raw.GrowAllRows(columns)
			return false
		}
	}

	g.columns = columns

	cursorLineDelta := 0

	// Remove the linewrap special case by moving the cursor outside the grid.
	if g.cursorShouldWrap && reflow {
		g.cursorShouldWrap = false
		g.cursorPos.Col++
	}

	g.raw.prepareReflow(columns)
	rows := g.raw.takeAllReflow()
	oldLen := len(rows)
	reversed := g.raw.reflowOutput(max(oldLen, g.lines))
	// Exact row tracking for image placements: rows walk oldest-first, so a row's absolute index is `baseAbs + oldest-first position` on both sides of the reflow.
	var remap *ReflowRemap
	if g.trackReflowRemap {
		remap = &ReflowRemap{BaseAbs: g.LinesEvicted(), NewPos: fillNeg1(oldLen)}
	}

	// TakeAll returns newest→oldest; iterate newest→oldest to keep the index `oldLen-1-i` aligned.
	var blanking bool
	for i := len(rows) - 1; i >= 0; i-- {
		row := &rows[i]
		if plan.mode != PromptRedrawOff {
			blanking = planAdvances(plan, blanking, i, row)
			if blanking {
				// A line above the plan that filled with content now ends at the row before this one (upstream reflowBlankRow).
				if last := len(reversed) - 1; last >= 0 {
					if c := reversed[last].Last(); c != nil && c.WrapLine() {
						c.SetWrapLine(false)
					}
				}
				reversed = append(reversed, blankPromptRow(row, columns))
				if remap != nil {
					remap.NewPos[oldLen-1-i] = int64(len(reversed) - 1)
				}
				// The extent continues past this row only when its old trailing wrap chained it to the next one.
				if plan.mode == PromptRedrawLast {
					blanking = tailWrapped(row)
				}
				continue
			}
		}
		mergeTarget := len(reversed) - 1
		if len(reversed) == 0 || !shouldReflowRow(reversed[len(reversed)-1].Cells, reflow, columns) {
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
			_ = lastRow.Shrink(lastLen - 1) // row shrink is best-effort
			lastLen = len(lastRow.Cells)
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
			lastRow.noteWrite(len(lastRow.Cells))
			lastRow.Cells = append(lastRow.Cells, spacer)
			lastRow.setOcc(lastRow.Occ() + 1)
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
			lastRow.noteWrite(lastRow.Len() - 1)
			lastRow.setBlank(false)
		}

		reversed = append(reversed, *row)
		if !firstCellMoved && remap != nil {
			remap.NewPos[oldLen-1-i] = int64(len(reversed) - 1)
		}
	}

	g.raw.releaseReflowRows(rows)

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

	g.raw.replaceReflow(reversed)
	g.raw.releaseReflowOutput(reversed)

	// Clamp display offset in case lines above it got merged.
	g.displayOffset = min(g.displayOffset, g.HistorySize())

	g.reflowRemap = remap
	return plan.mode != PromptRedrawOff
}

// shrinkColumns shrinks the column count, wrapping overflow content onto new soft-wrapped rows when reflow is set. It reports whether the full path ran the shell-redraw plan.
func (g *Grid) shrinkColumns(reflow bool, columns int, plan promptPlan) (planned bool) {
	// Fast path: no row has occupied content beyond columns → per-row truncation of trailing blank cells.
	effectiveCursorCol := int(g.cursorPos.Col)
	if g.cursorShouldWrap && reflow {
		effectiveCursorCol++
	}
	if !g.trackReflowRemap {
		fitsCursor := !reflow || effectiveCursorCol <= columns
		allOcc := fitsCursor
		if allOcc {
			allOcc = !g.raw.anyRowOccOver(columns)
		}
		if allOcc {
			g.columns = columns
			if g.cursorShouldWrap && reflow {
				g.cursorShouldWrap = false
				g.cursorPos.Col++
			}
			g.raw.ShrinkAllRows(columns)
			g.clampCursorAfterResize(columns, reflow)
			return false
		}
	}

	g.columns = columns

	// The live cursor becomes a pin: an identity on the TakeAll slot's cell
	// stream, resolved to the emission that ends up holding it (ghostty's
	// pin-follow model, #15141 — the old in-sweep stepping arm lost the anchor
	// whenever fragment rows multiplied above the cursor). Captured before the
	// pending push so a parked cursor keeps its last-cell column.
	var cur *cursorPin
	if reflow {
		cur = &cursorPin{
			slot: g.lines - 1 - int(g.cursorPos.Row),
			col:  int(g.cursorPos.Col),
			pend: g.cursorShouldWrap,
		}
	}

	// Remove the linewrap special case by moving the cursor outside the grid.
	if g.cursorShouldWrap && reflow {
		g.cursorShouldWrap = false
		g.cursorPos.Col++
	}

	var buffered []Cell
	tailEnded := false

	g.raw.prepareReflow(columns)
	rows := g.raw.takeAllReflow()
	oldLen := len(rows)
	newRaw := g.raw.reflowOutput(max(oldLen, g.lines))
	var remap *ReflowRemap
	if g.trackReflowRemap {
		remap = &ReflowRemap{BaseAbs: g.LinesEvicted(), NewPos: fillNeg1(oldLen)}
	}

	// Each old row's first cell as (old position, offset from the head of the not-yet-pushed cell stream); offsets survive across iterations because a displaced wide char can travel in the buffered tail into the next iteration's first push.
	var trackers []tracker

	var blanking bool
	for i := len(rows) - 1; i >= 0; i-- {
		row := &rows[i]

		// Shell-redraw plan: terminator first, then the start match (upstream's
		// order); a row in the zone emits exactly one blank row and never joins.
		if plan.mode != PromptRedrawOff {
			blanking = planAdvances(plan, blanking, i, row)
			if blanking {
				// The old row's trailing wrap decides whether the extent passes
				// on to the next row; read it before the row is blanked away.
				chained := plan.mode == PromptRedrawTrue || tailWrapped(row)
				blank := blankPromptRow(row, columns)

				// A line above the plan can carry a tail split off it: the tail
				// stays chained to its head (same line), but the line ends here —
				// the blanked row starts a fresh one (upstream reflowBlankRow).
				if buffered != nil {
					occ := len(buffered)
					for len(buffered) < columns {
						buffered = append(buffered, Cell(0))
					}
					tail := FromVec(buffered, occ)
					buffered = nil
					// The carried cell keeps its content but must not claim the
					// line continues into the blanked row.
					if occ > 0 && tail.Cells[occ-1].WrapLine() {
						tail.Cells[occ-1].SetWrapLine(false)
					}
					newRaw = append(newRaw, tail)
					if remap != nil {
						for len(trackers) > 0 {
							t := trackers[0]
							if t.off >= 0 {
								remap.NewPos[t.pos] = int64(len(newRaw) - 1)
							}
							trackers = trackers[1:]
						}
					}
					if i+1 < g.displayOffset {
						g.displayOffset++
					}
				}

				newRaw = append(newRaw, blank)
				if cur != nil && i == cur.slot && !cur.found {
					// The pinned cursor stays on its blanked row with its column clamped; a pending wrap re-parks at the rim.
					cur.found = true
					cur.em = len(newRaw) - 1
					cur.emCol = min(cur.col, columns-1)
					cur.carry = false
				}
				if remap != nil {
					remap.NewPos[oldLen-1-i] = int64(len(newRaw) - 1)
				}
				blanking = chained
				continue
			}
		}

		if remap != nil {
			ownFirst := int64(0)
			if buffered != nil {
				ownFirst = int64(len(buffered))
			}
			trackers = append(trackers, tracker{pos: oldLen - 1 - i, off: ownFirst})
		}

		// Append cells left over from the previous row.
		if buffered != nil {
			if cur != nil && i == cur.slot && !cur.found && !cur.carry {
				// Own cells shift right under a foreign prepend; a carried tail
				// already re-expressed the pin inside the buffered region.
				cur.col += len(buffered)
			}
			row.AppendFront(buffered)
			buffered = nil
		}

		for {
			// Remove all cells which require reflowing.
			wrapped := row.Shrink(columns)
			if !reflow || wrapped == nil {
				if cur != nil && i == cur.slot && !cur.found && !tailEnded && cur.col > columns {
					// Empty cells before the cursor are explicit whitespace that must wrap like normal content. One shot: the fuse the old stepping arm fed is gone.
					wrapped = []Cell{}
					tailEnded = true
				} else {
					// Fits — push the existing line without reflowing.
					newRaw = append(newRaw, *row)
					if cur != nil && i == cur.slot {
						pinObserve(cur, len(newRaw)-1, row.Len(), true)
					}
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
					if cur != nil && i == cur.slot {
						pinObserve(cur, len(newRaw)-1, row.Len(), true)
					}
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
			if cur != nil && i == cur.slot {
				// The spacer replaced the wide char in the emitted head, so the
				// stream gave up one cell fewer than the head holds.
				pinObserve(cur, len(newRaw)-1, row.Len()-int(displaced), false)
			}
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
				r.noteWrite(r.Len() - 1)
				r.setTailZero(false)
				r.setBlank(false)
			}

			if len(wrapped) > 0 && wrapped[len(wrapped)-1].WrapLine() && i >= 1 && len(wrapped) < columns {
				// Clear the lingering previous wrap flag and carry the removed cells into the start of the next row.
				wrapped[len(wrapped)-1].SetWrapLine(false)
				if cur != nil && i == cur.slot && !cur.found {
					// The pin rode in the carried tail: re-target the newer row
					// (its col is already tail-relative via the observe above).
					cur.carry = true
					cur.slot = i - 1
				}
				buffered = wrapped
				break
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

	g.raw.releaseReflowRows(rows)

	// Restore oldest-first order and reuse the buffer as the new storage.
	total := len(newRaw)
	slices.Reverse(newRaw)
	reversed := newRaw
	// Reflow can overflow the scrollback cap; the oldest lines fall off the ring and advance the absolute row base.
	capLimit := g.maxScrollLimit + g.lines
	if len(reversed) > capLimit {
		g.totalLinesScrolled += uint64(len(reversed) - capLimit)
	}
	if len(reversed) > capLimit {
		clear(reversed[capLimit:])
		reversed = reversed[:capLimit]
	}
	g.raw.replaceReflow(reversed)

	// Clamp display offset in case some lines went off.
	g.displayOffset = min(g.displayOffset, g.HistorySize())

	// Reflow the primary cursor, or clamp it if reflow is disabled.
	g.clampCursorAfterResize(columns, reflow)

	// Place the pinned cursor at its remapped cell: the emission's newest-first
	// position decides the row, the parked/observed column decides the spot —
	// a pending cursor's logical spot is one past its parked cell, and a spot
	// past a full fragment parks pending at the rim.
	if cur != nil && cur.found {
		p := total - 1 - cur.em
		trim := total - len(reversed)
		switch {
		case trim > 0 && cur.em < trim, p >= g.lines:
			// The anchor cell fell into scrollback or above the window: home.
			g.cursorPos = NewPos(0, 0)
			g.cursorShouldWrap = false
		default:
			off := cur.emCol
			if cur.pend {
				off++
			}
			if off >= columns {
				g.cursorPos = NewPos(Line(int32(g.lines-1-p)), Column(columns-1))
				g.cursorShouldWrap = true
			} else {
				g.cursorPos = NewPos(Line(int32(g.lines-1-p)), Column(off))
				g.cursorShouldWrap = false
			}
		}
	}

	g.raw.releaseReflowOutput(reversed)
	g.reflowRemap = remap
	return plan.mode != PromptRedrawOff
}

// cursorPin is the live cursor as a reflow identity: the TakeAll slot holding
// its cell plus that cell's coordinate in the slot's cell stream, resolved to
// the emission that ends up holding it (ghostty's pin-follow model, #15141).
type cursorPin struct {
	slot  int  // TakeAll index (newest=0) of the cursor's original row
	col   int  // the pinned cell's coordinate in the slot's cell stream
	pend  bool // wrap was pending at reflow start: the logical spot is one past the parked cell
	found bool
	carry bool // the pin rode a tail carried into the next-newer row
	em    int  // the emission (oldest-first newRaw index) holding the pinned cell
	emCol int  // the pinned cell's column within that emission
}

// pinObserve records the emission holding the pinned cell, or flows the stream
// coordinate past a fragment that emitted whole. emitLen counts the stream
// cells the emission consumed; terminal emissions (the row's last) also catch
// a spot one past their end.
func pinObserve(cur *cursorPin, em, emitLen int, terminal bool) {
	if cur.found {
		return
	}
	if cur.col < emitLen || (terminal && cur.col == emitLen) {
		cur.found = true
		cur.em = em
		cur.emCol = cur.col
		return
	}
	cur.col -= emitLen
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

// clampCursorAfterResize reflows or clamps the primary and saved cursor columns to the new width.
func (g *Grid) clampCursorAfterResize(columns int, reflow bool) {
	if !reflow {
		g.cursorPos.Col = clampColumn(g.cursorPos.Col, 0, Column(columns-1))
	} else if g.cursorPos.Col == Column(columns) && !g.Cell(NewPos(g.cursorPos.Row, Column(columns-1))).WrapLine() {
		g.cursorShouldWrap = true
		g.cursorPos.Col--
	} else {
		g.cursorPos = g.cursorPos.Clamp(g, BoundaryCursor)
	}
	g.savedCursorPos.Col = clampColumn(g.savedCursorPos.Col, 0, Column(columns-1))
}
