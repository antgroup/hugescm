package vt

import (
	"strings"

	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/antgroup/hugescm/modules/vt/crosswords"
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// renderstate.go is the read side of the pull model: snapshots pulled under the Surface lock, rendered without it.

// ViewportSelection is a live drag selection mapped to viewport coordinates; IsBlock marks a rectangle.
type ViewportSelection struct {
	StartLine, StartCol, EndLine, EndCol uint16
	IsBlock                              bool
	// StartClipped/EndClipped mark an end the viewport edge cut off, so the silhouette rounds no corner there.
	StartClipped, EndClipped bool
}

// RenderState is the host-pulled snapshot; build once with the [Surface], Update before each render.
// One consumer per Surface: Update reads and resets the grid dirty rows, so a second
// RenderState on the same Surface sees all-clean rows after the first pulls. Frozen rows
// survive across Updates; overlays, virtual placements and glossary Record bytes are
// reuse-in-place — consume before the next Update.
type RenderState struct {
	surface *Surface

	// rows[i] is a DEEP copy of viewport row i, detached from the grid and frozen until its content changes.
	rows [][]grid.RenderCell
	// dirty[i] is the render-skip hint; [ResetDirty] clears it locally, never the grid.
	dirty []bool

	columns       int
	cursorLine    int
	cursorCol     int
	cursorShape   crosswords.CursorShape
	cursorVisible bool
	displayOffset int
	altScreen     bool
	historySize   int64
	// selection is the mapped live drag selection; value form avoids the per-Update alloc.
	selection    ViewportSelection
	hasSelection bool

	// palette caches the OSC 4/10..12 overrides; paletteSet[i] marks an overridden slot.
	palette    []crosswords.ColorRGB
	paletteSet []bool

	// overlays is the inline-image snapshot, REUSED in place across Updates: finish consuming before the next Update.
	overlays []graphics.PlacedImage

	// virtualPlacements is the kitty U=1 registry snapshot; same reuse-in-place contract as overlays.
	virtualPlacements []graphics.VirtualPlacement
	// virtualImages is the kitty transmit-only store snapshot; same reuse-in-place contract.
	virtualImages []graphics.PlacedImage

	// glossary is the Glyph Protocol snapshot; Record bytes are shared READ-ONLY.
	glossary        []crosswords.GlyphRegistration
	glossaryVersion uint64

	// snapExtras interns the extras content referenced by this snapshot's rows; rows may never alias live grid ids.
	snapExtras map[grid.ExtrasKey]*grid.CellExtra
	// snapExtrasNew counts new interning since the last rebuild — the CADENCE trigger, not a size check.
	snapExtrasNew int
}

// NewRenderState builds an empty RenderState bound to the surface.
func NewRenderState(s *Surface) *RenderState {
	return &RenderState{surface: s}
}

// Overlays returns the inline-image placements; stable across a lock-free render, empty until the first image.
func (rs *RenderState) Overlays() []graphics.PlacedImage { return rs.overlays }

// VirtualPlacements returns the kitty U=1 placement registry; nil until a=p;U=1 / a=T;U=1 lands.
func (rs *RenderState) VirtualPlacements() []graphics.VirtualPlacement {
	return rs.virtualPlacements
}

// VirtualImages returns the kitty transmit-only store as source-only placements; reuse contract as [Overlays].
func (rs *RenderState) VirtualImages() []graphics.PlacedImage { return rs.virtualImages }

// Glossary returns the Glyph Protocol registrations in FIFO order; empty until the first registration.
func (rs *RenderState) Glossary() []crosswords.GlyphRegistration { return rs.glossary }

// GlossaryStamp returns the glossary mutation stamp; invalidation compares stamps instead of diffing.
func (rs *RenderState) GlossaryStamp() uint64 { return rs.glossaryVersion }

// Update pulls a fresh snapshot incrementally: clean rows keep the previous frame's frozen slice.
func (rs *RenderState) Update() {
	s := rs.surface
	s.mu.Lock()
	defer s.mu.Unlock()
	// CRANE_IMAGE_LOCK_TRACE: registered after Unlock ⇒ runs first; the stamp ends at the true release edge.
	defer lockHoldAt("renderstate.update")()

	term := s.term
	g := term.Grid()
	rs.columns = g.Columns()
	screenLines := g.ScreenLines()
	displayOffset := g.DisplayOffset()
	rs.displayOffset = displayOffset
	rs.altScreen = term.Mode().Has(crosswords.ModeAltScreen)
	rs.historySize = int64(g.HistorySize())

	// Full-damage coalescer: while set every row is re-copied AND reports dirty.
	fullDamage := term.ConsumeFullDamage()

	// Grow/shrink the snapshot buffers to the current screen height; a grow appends nil slots (nil never reuses).
	for len(rs.rows) < screenLines {
		rs.rows = append(rs.rows, nil)
		rs.dirty = append(rs.dirty, false)
	}
	rs.rows = rs.rows[:screenLines]
	rs.dirty = rs.dirty[:screenLines]

	// Snapshot each visible row: read+reset the grid row's Dirty, then copy only the rows that changed.
	for i := range screenLines {
		gridLine := grid.Line(int32(i) - int32(displayOffset))
		gridRow := g.Row(gridLine)
		dirty := gridRow.Dirty
		rs.dirty[i] = dirty || fullDamage
		gridRow.Dirty = false
		prev := rs.rows[i]
		if !dirty && !fullDamage && prev != nil && len(prev) == gridRow.Len() {
			rs.rows[i] = prev // unchanged row: keep the frozen earlier snapshot
			continue
		}
		rs.rows[i] = rs.copyRow(g, gridRow, i)
		// The CADENCE check runs after the copied row is assigned into rs.rows, so a rebuild cannot drop its entries.
		if rs.snapExtrasNew > snapExtrasCap {
			rs.rebuildSnapExtras()
		}
	}

	// Cursor: the grid position is reported even when the viewport is scrolled.
	cursor := g.CursorPos()
	rs.cursorLine = max(int(cursor.Row), 0)
	rs.cursorCol = int(cursor.Col)
	rs.cursorShape = term.CursorShape()
	rs.cursorVisible = term.Mode().Has(crosswords.ModeShowCursor) &&
		displayOffset == 0 &&
		rs.cursorShape != crosswords.CursorShapeHidden

	rs.hasSelection = mapSelection(term.SelectionRange(), displayOffset, screenLines, rs.columns, &rs.selection)

	// Overlay snapshot: a copy of the inline-image store, frame-stable across the lock-free render.
	rs.overlays = append(rs.overlays[:0], term.ReadGraphics()...)

	// Kitty U=1 snapshot: placement registry + transmit-only store, copied under the same lock.
	rs.virtualPlacements = append(rs.virtualPlacements[:0], term.ReadKittyVirtualPlacements()...)
	rs.virtualImages = append(rs.virtualImages[:0], term.ReadKittyImages()...)

	// Glyph Protocol snapshot: reloaded only when the glossary stamp moved; Record bytes alias vt-owned storage.
	if v := term.GlossaryVersion(); v != rs.glossaryVersion {
		rs.glossaryVersion = v
		rs.glossary = term.ReadGlossary()
	}

	// Palette: re-snapshotted only when a color change dirtied it; content otherwise unchanged.
	if s.paletteDirty.Swap(false) {
		slots := term.PaletteSlots()
		if cap(rs.palette) < slots {
			rs.palette = make([]crosswords.ColorRGB, slots)
			rs.paletteSet = make([]bool, slots)
		} else {
			rs.palette = rs.palette[:slots]
			rs.paletteSet = rs.paletteSet[:slots]
		}
		for i := range slots {
			if c := term.ReadPaletteColor(i); c != nil {
				rs.palette[i] = *c
				rs.paletteSet[i] = true
			} else {
				rs.paletteSet[i] = false
			}
		}
	}
}

// copyRow returns a detached copy of a grid row, rehydrating extras and resolving block roles top-down against the rows above.
func (rs *RenderState) copyRow(g *grid.Grid, gridRow *grid.Row, line int) []grid.RenderCell {
	src := gridRow.All()
	dst := make([]grid.RenderCell, len(src))
	// Style runs resolve once per run; the run key is the cell's WHOLE packed value, not the id.
	lastID := ^uint32(0)
	var lastBGOnly bool
	lastBgPacked := ^uint64(0)
	var rcTmpl grid.RenderCell
	for i, c := range src {
		rc := &dst[i]
		bgOnly := c.IsBGOnly()
		if bgOnly {
			if lastBGOnly != bgOnly || lastBgPacked != uint64(c) {
				lastID = c.StyleID()
				lastBGOnly = bgOnly
				lastBgPacked = uint64(c)
				// bg-only fill: the ORIGINAL-form background rides inline; no extras reference exists.
				rcTmpl.FG = grid.Color{}
				rcTmpl.BG = c.BGOnlyColor()
				rcTmpl.UnderlineColor = grid.Color{}
				rcTmpl.Flags = 0
			}
		} else {
			if c.StyleID() != lastID || bgOnly != lastBGOnly {
				lastID = c.StyleID()
				lastBGOnly = bgOnly
				st := g.StyleContent(c.StyleID())
				rcTmpl.FG = st.FG
				rcTmpl.BG = st.BG
				rcTmpl.UnderlineColor = st.UnderlineColor
				rcTmpl.Flags = st.Flags
			}
		}
		// Field stores, not a block assign: RenderCell's pointer field lowers to a barrier-checked move per cell.
		rc.FG = rcTmpl.FG
		rc.BG = rcTmpl.BG
		rc.UnderlineColor = rcTmpl.UnderlineColor
		rc.Flags = rcTmpl.Flags | grid.CellFlags(c.Marks()&grid.MarkFlagsSnapshot)
		rc.Extra = nil
		rc.C = c.Char()
		rc.Wide = c.Wide()
		rc.Block = grid.BlockRef{}
		// Extras exist only on text cells: a bg-only cell's extras field is the BgRgb blue byte.
		if !bgOnly && c.ExtrasID() != 0 {
			ext := rs.snapExtra(g.ExtrasContent(c.ExtrasID()))
			if ext != nil {
				rc.Extra = ext
				if ext.TextBlock.Scale != 0 {
					rc.Block = grid.BlockRef{Role: grid.BlockLead, Line: int32(line), Col: int32(i)}
				}
			}
		}
		switch {
		case rc.Block.Role == grid.BlockLead:
		case c.Marks().Has(grid.FlagTextBlockRow):
			l, cc, ok := blockLeadLeft(dst, i)
			rc.Block = blockFollowerRef(grid.BlockFollowerRow, l, cc, ok)
		case c.Marks().Has(grid.FlagTextBlockBelow):
			l, cc, ok := rs.blockLeadAbove(line, i)
			rc.Block = blockFollowerRef(grid.BlockFollowerBelow, l, cc, ok)
		}
	}
	return dst
}

// blockFollowerRef builds a follower's ref: the lead's position under the follower's own role, Line < 0 when unresolvable.
func blockFollowerRef(role grid.BlockRole, line, col int, ok bool) grid.BlockRef {
	if !ok {
		return grid.BlockRef{Role: role, Line: -1}
	}
	return grid.BlockRef{Role: role, Line: int32(line), Col: int32(col)}
}

// blockLeadLeft walks a copied row left over same-row followers to the block's lead position.
func blockLeadLeft(dst []grid.RenderCell, col int) (int, int, bool) {
	for c := col - 1; c >= 0; c-- {
		role := dst[c].Block.Role
		if role == grid.BlockLead {
			return int(dst[c].Block.Line), int(dst[c].Block.Col), true
		}
		if role != grid.BlockFollowerRow {
			break
		}
	}
	return 0, 0, false
}

// blockLeadAbove resolves a continuation-row follower against the snapshot row above (freshly copied or frozen intact).
func (rs *RenderState) blockLeadAbove(line, col int) (int, int, bool) {
	if line <= 0 || line > len(rs.rows) || col >= len(rs.rows[line-1]) {
		return 0, 0, false
	}
	above := rs.rows[line-1][col].Block
	switch above.Role {
	case grid.BlockLead:
		return int(above.Line), int(above.Col), true
	case grid.BlockFollowerBelow:
		return int(above.Line), int(above.Col), above.Line >= 0
	case grid.BlockFollowerRow:
		return blockLeadLeft(rs.rows[line-1], col)
	}
	return 0, 0, false
}

// snapExtrasCap bounds [RenderState.snapExtras]; the rebuild trigger is a cadence counter, not map size.
const snapExtrasCap = 4096

// snapExtra interns content into the snapshot's extras map; nil/empty content resolves to nil.
func (rs *RenderState) snapExtra(e *grid.CellExtra) *grid.CellExtra {
	if e == nil || e.IsEmpty() {
		return nil
	}
	if rs.snapExtras == nil {
		rs.snapExtras = make(map[grid.ExtrasKey]*grid.CellExtra)
	}
	key := grid.ExtrasKeyOf(*e)
	if p, ok := rs.snapExtras[key]; ok {
		return p
	}
	clone := grid.CloneCellExtra(*e)
	rs.snapExtras[key] = &clone
	rs.snapExtrasNew++
	return &clone
}

// rebuildSnapExtras re-derives the intern map from the snapshot's rows, dropping unreferenced entries.
func (rs *RenderState) rebuildSnapExtras() {
	fresh := make(map[grid.ExtrasKey]*grid.CellExtra)
	for _, row := range rs.rows {
		for i := range row {
			if rc := &row[i]; rc.Extra != nil {
				fresh[grid.ExtrasKeyOf(*rc.Extra)] = rc.Extra
			}
		}
	}
	rs.snapExtras = fresh
	rs.snapExtrasNew = 0
}

// mapSelection translates a grid-space selection to viewport coordinates, clipping to the visible window.
func mapSelection(sr *crosswords.SelectionRange, displayOffset, screenLines, columns int, sel *ViewportSelection) bool {
	if sr == nil {
		return false
	}
	offset := displayOffset
	lines := screenLines
	start := int(sr.Start.Row) + offset
	end := int(sr.End.Row) + offset
	// start ≤ end by SelectionRange construction; clip to the visible window.
	if end < 0 || start >= lines {
		return false
	}
	clampedStart := max(start, 0)
	clampedEnd := min(end, lines-1)
	vs := ViewportSelection{
		StartLine: uint16(clampedStart),
		EndLine:   uint16(clampedEnd),
		IsBlock:   sr.IsBlock,
		// The same cut the column rewrites below fold, pinning a real boundary-row end vs a scrolled-out one.
		StartClipped: start < 0,
		EndClipped:   end >= lines,
	}
	if start < 0 {
		vs.StartCol = 0
	} else {
		vs.StartCol = uint16(sr.Start.Col)
	}
	if end >= lines {
		vs.EndCol = uint16(columns - 1)
	} else {
		vs.EndCol = uint16(sr.End.Col)
	}
	*sel = vs
	return true
}

// Columns returns the grid's column count at the last Update.
func (rs *RenderState) Columns() int { return rs.columns }

// Lines returns the number of visible rows in the snapshot (screen_lines).
func (rs *RenderState) Lines() int { return len(rs.rows) }

// RowDirty reports whether row `line` changed since the host last reset dirty.
func (rs *RenderState) RowDirty(line int) bool {
	if line < 0 || line >= len(rs.dirty) {
		return false
	}
	return rs.dirty[line]
}

// ResetDirty clears the local render-skip hints, touching only this RenderState's dirty slice.
func (rs *RenderState) ResetDirty() {
	for i := range rs.dirty {
		rs.dirty[i] = false
	}
}

// Cell returns a value copy of the cell at (line, col), or the zero Cell when out of range.
func (rs *RenderState) Cell(line, col int) grid.RenderCell {
	if line < 0 || line >= len(rs.rows) {
		return grid.RenderCell{}
	}
	row := rs.rows[line]
	if col < 0 || col >= len(row) {
		return grid.RenderCell{}
	}
	return row[col]
}

// Row returns the snapshot of visible row `line` (nil if out of range); treat as read-only.
func (rs *RenderState) Row(line int) []grid.RenderCell {
	if line < 0 || line >= len(rs.rows) {
		return nil
	}
	return rs.rows[line]
}

// Cursor returns the grid cursor position at the last Update; gate the paint on [CursorVisible].
func (rs *RenderState) Cursor() (int, int) { return rs.cursorLine, rs.cursorCol }

// CursorShape returns the current cursor glyph (Block/Underline/Beam/Hidden).
func (rs *RenderState) CursorShape() crosswords.CursorShape { return rs.cursorShape }

// CursorVisible is false when the program hid the cursor, the view is in history, or the shape is Hidden.
func (rs *RenderState) CursorVisible() bool { return rs.cursorVisible }

// DisplayOffset returns the viewport's scroll-into-history offset (0 = the live screen).
func (rs *RenderState) DisplayOffset() int { return rs.displayOffset }

// HistorySize returns the scrollback rows the viewport can climb into; 0 when there is no history.
func (rs *RenderState) HistorySize() int { return int(rs.historySize) }

// AltScreen reports whether the alternate screen (full-screen TUIs) is active.
func (rs *RenderState) AltScreen() bool { return rs.altScreen }

// Selection returns the live drag selection in viewport coordinates, or nil when there is none.
func (rs *RenderState) Selection() *ViewportSelection {
	if !rs.hasSelection {
		return nil
	}
	return &rs.selection
}

// LinkAt returns the OSC 8 hyperlink URI under the viewport cell, or "" when there is no link there.
func (rs *RenderState) LinkAt(line, col int) string {
	if line < 0 || line >= len(rs.rows) {
		return ""
	}
	row := rs.rows[line]
	if col < 0 || col >= len(row) {
		return ""
	}
	c := row[col]
	if !c.HasHyperlink() || c.Extra == nil || c.Extra.Hyperlink == nil {
		return ""
	}
	return c.Extra.Hyperlink.URI()
}

// LinkRun returns the contiguous same-hyperlink run on `line` inclusive of both ends; runs are per-row.
func (rs *RenderState) LinkRun(line, col int) (start, end int, ok bool) {
	uri := rs.LinkAt(line, col)
	if uri == "" {
		return 0, 0, false
	}
	start = col
	for start > 0 && rs.LinkAt(line, start-1) == uri {
		start--
	}
	end = col
	for end+1 < rs.columns && rs.LinkAt(line, end+1) == uri {
		end++
	}
	return start, end, true
}

// TextRow returns the row as plain text with the trailing whitespace run trimmed.
func (rs *RenderState) TextRow(line int) string {
	if line < 0 || line >= len(rs.rows) {
		return ""
	}
	row := rs.rows[line]
	var b strings.Builder
	b.Grow(len(row))
	for _, c := range row {
		ch := c.C
		if ch == 0 {
			ch = ' '
		}
		b.WriteRune(ch)
	}
	return strings.TrimRight(b.String(), " \t\r\n\x0b\x0c")
}

// ClusterText returns the cell's full grapheme-cluster text and whether any attachment exists.
func (rs *RenderState) ClusterText(line, col int) (string, bool) {
	if line < 0 || line >= len(rs.rows) {
		return "", false
	}
	row := rs.rows[line]
	if col < 0 || col >= len(row) {
		return "", false
	}
	c := row[col]
	if c.Extra == nil || len(c.Extra.Zerowidth) == 0 {
		return "", false
	}
	var b strings.Builder
	if c.C != 0 {
		b.WriteRune(c.C)
	}
	for _, z := range c.Extra.Zerowidth {
		b.WriteRune(z)
	}
	return b.String(), true
}

// PaletteColor returns the OSC-palette override for the slot; false means use the theme color.
func (rs *RenderState) PaletteColor(index int) (crosswords.ColorRGB, bool) {
	if index < 0 || index >= len(rs.palette) || !rs.paletteSet[index] {
		return crosswords.ColorRGB{}, false
	}
	return rs.palette[index], true
}
