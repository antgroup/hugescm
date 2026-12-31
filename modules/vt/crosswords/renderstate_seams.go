package crosswords

import "github.com/antgroup/hugescm/modules/vt/grid"

// Read-side + damage-control seams for the parent modules/vt pull-model layer (which cannot reach these fields): readers copy under the Surface lock; the full-damage mark/consume pair lets selection mutations order a full repaint (a drag touches no cells, so per-row Dirty alone misses it).

// CursorShape returns the current cursor glyph; cursor visibility is hidden both by DECTCEM (?25l clears ModeShowCursor) and the Hidden shape itself.
func (t *Crosswords) CursorShape() CursorShape { return t.cursorShape }

// SetCursorShape changes the live cursor glyph and the default that
// DECSCUSR 0 resets to. A running program may still set its own
// afterwards through DECSCUSR or OSC 50.
func (t *Crosswords) SetCursorShape(shape CursorShape) {
	t.cursorShape = shape
	t.defaultCursorShape = shape
}

// MarkFullyDamaged forces the next RenderState.Update to treat every visible row as dirty (a full viewport repaint); used by the Surface selection entry points and any host action that changes screen geometry without writing through the grid.
func (t *Crosswords) MarkFullyDamaged() { t.fullDamage = true }

// ConsumeDamage reads and clears the full-damage coalescer plus a scroll shift that explains it:
// full marks every visible row dirty, and scrollShift (positive = content moved up) lets the
// snapshot rotate rows instead of re-copying them.
func (t *Crosswords) ConsumeDamage() (full bool, scrollShift int, scroll bool) {
	full = t.fullDamage
	if t.scrollValid {
		scrollShift, scroll = t.scrollShift, true
	}
	t.fullDamage = false
	t.scrollShift = 0
	t.scrollValid = false
	t.damageDirty = false
	return full, scrollShift, scroll
}

// ConsumeFullDamage keeps the boolean-only seam used by tests.
func (t *Crosswords) ConsumeFullDamage() bool {
	full, _, _ := t.ConsumeDamage()
	return full
}

// PaletteSlots returns the per-grid color override table width (indexed by NamedColor value or a 0..255 indexed slot); a RenderState snapshots exactly this many entries when an OSC color change dirties the palette.
func (t *Crosswords) PaletteSlots() int { return paletteColorSlots }

// ClearScrollback purges scrollback while leaving the live screen and cursor untouched.
func (t *Crosswords) ClearScrollback() {
	t.clearScreen(ClearSaved, false)
	t.clearMainHistory()
}

// ClearScreenHome erases the active screen and moves the cursor to the origin.
func (t *Crosswords) ClearScreenHome() {
	t.clearScreen(ClearAll, false)
	t.clearScreen(ClearSaved, false)
	t.clearMainHistory()
	t.cursorTo(0, 0)
	t.markFullyDamaged()
}

// clearMainHistory purges the primary screen's history while the alternate screen is active.
func (t *Crosswords) clearMainHistory() {
	if t.activePage == grid.PageMain || t.mainGrid.HistorySize() == 0 {
		return
	}
	gs := &t.inactiveGraphicsScreen
	if len(gs.graphics) > 0 {
		kept := gs.graphics[:0]
		for _, p := range gs.graphics {
			span := max(1, t.placedFootprintRows(p))
			if p.AnchorRow+span > 0 {
				kept = append(kept, p)
			}
		}
		gs.graphics = compactSlice(kept)
	}
	t.mainGrid.ClearHistory()
	t.markFullyDamaged()
}
