// Screen resize, reflow hooks, and cursor damage helpers.

package crosswords

import "github.com/antgroup/hugescm/modules/vt/grid"

// SetSize resizes via reflow and fully damages; the signature is rows-first at the ABI boundary.
func (t *Crosswords) SetSize(rows, cols int) {
	t.setSize(rows, cols, t.mode.Has(ModeLineWrap))
}

// SetSizeMainReflow resizes like SetSize with the caller choosing whether the primary screen reflows.
func (t *Crosswords) SetSizeMainReflow(rows, cols int, mainReflow bool) {
	t.setSize(rows, cols, mainReflow)
}

// setSize is the resize body; only the primary screen reflows, and only when mainReflow is set.
func (t *Crosswords) setSize(rows, cols int, mainReflow bool) {
	cols = max(cols, 1)
	rows = max(rows, 1)
	// Pre-resize geometry for the selection rotate/clear hook.
	oldCols := t.grid.Columns()
	oldLines := t.grid.ScreenLines()
	// Arm reflow-remap tracking only for a screen that carries placements.
	sizeChanged := cols != oldCols || rows != oldLines
	activeGrid := t.PageGrid(t.activePage)
	parkedGrid := t.PageGrid(t.parkedGraphicsPage())
	trackActive := sizeChanged && !isAPIPage(t.activePage) && len(t.graphics) > 0
	trackParked := sizeChanged && len(t.inactiveGraphicsScreen.graphics) > 0
	if trackActive {
		activeGrid.SetTrackReflowRemap(true)
	}
	if trackParked {
		parkedGrid.SetTrackReflowRemap(true)
	}
	preActive, preInactive := newGraphicsRegridFrame(activeGrid), newGraphicsRegridFrame(parkedGrid)
	// Reflow can tear blocks (spec permits losing them): erase the doomed ones first.
	t.eraseBlocksForResize(activeGrid, oldCols, cols, rows)
	t.eraseBlocksForResize(parkedGrid, oldCols, cols, rows)
	for _, g := range t.extraPages {
		t.eraseBlocksForResize(g, oldCols, cols, rows)
	}
	// Ghostty: only the primary screen reflows (and only under DECAWM); shell redraw targets primary.
	primaryRedraw := grid.PromptRedrawOff
	if !t.replica && t.osc133.kind != osc133Output {
		primaryRedraw = promptRedrawForResize(t.osc133Redraw)
	}
	t.mainGrid.Resize(mainReflow, rows, cols, primaryRedraw)
	t.inactiveGrid.Resize(false, rows, cols, grid.PromptRedrawOff)
	for _, g := range t.extraPages {
		g.Resize(false, rows, cols, grid.PromptRedrawOff)
	}
	t.tabs = newTabStops(cols)

	// Reset region and margins on every resize; a fit-only clamp strands the region.
	t.resetLeftRightMargins()
	t.scrollStart = 0
	t.scrollEnd = grid.Line(int32(t.grid.ScreenLines()))

	// A column change clears the selection; a row change rotates it by the line delta.
	if s := t.selection; s != nil {
		if cols != oldCols {
			t.ClearSelection()
		} else if delta := rows - oldLines; delta != 0 {
			t.selection = s.Rotate(t.grid, 0, grid.Line(int32(maxLinesFromTwo(oldLines, rows))), -int32(delta))
		}
	}

	// Inline images ride the reflow: re-anchor placements through the row map, drop destroyed ones.
	if trackActive || trackParked {
		t.regridGraphics(preActive, preInactive, activeGrid, parkedGrid, rows-oldLines, cols)
		if trackActive {
			activeGrid.SetTrackReflowRemap(false)
		}
		if trackParked {
			parkedGrid.SetTrackReflowRemap(false)
		}
	}

	t.markFullyDamaged()
}

// maxLinesFromTwo bounds the SetSize selection-rotate range for grow and shrink.
func maxLinesFromTwo(a, b int) int {
	return max(a, b)
}

// damageCursor dirties the cursor's line.
func (t *Crosswords) damageCursor() { t.markLineDirty(int(t.grid.CursorPos().Row)) }
