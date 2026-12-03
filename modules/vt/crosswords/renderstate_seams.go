package crosswords

// Read-side + damage-control seams for the parent pkg/vt pull-model layer (which cannot reach these fields): readers copy under the Surface lock; the full-damage mark/consume pair lets selection mutations order a full repaint (a drag touches no cells, so per-row Dirty alone misses it).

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

// ConsumeFullDamage reads and clears the full-damage coalescer under the Surface lock: true → mark every visible row dirty and clear, false → Update falls back to the per-row Dirty bits.
func (t *Crosswords) ConsumeFullDamage() bool {
	v := t.fullDamage
	t.fullDamage = false
	return v
}

// PaletteSlots returns the per-grid color override table width (indexed by NamedColor value or a 0..255 indexed slot); a RenderState snapshots exactly this many entries when an OSC color change dirties the palette.
func (t *Crosswords) PaletteSlots() int { return paletteColorSlots }
