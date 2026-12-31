package vt

import (
	"strings"

	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/antgroup/hugescm/modules/vt/crosswords"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

// renderstate.go is the read side of the pull model: snapshots pulled under the Surface lock, rendered without it.

// ViewportSelection is a live drag selection mapped to viewport coordinates; IsBlock marks a rectangle.
type ViewportSelection struct {
	StartLine, StartCol, EndLine, EndCol uint16
	IsBlock                              bool
	// StartClipped/EndClipped mark an end the viewport edge cut off, so the silhouette rounds no corner there.
	StartClipped, EndClipped bool
}

// RowMeta is one viewport row's passive shell-integration metadata: the
// OSC 133/633 prompt mark, the command line stamped on a prompt row, and
// the nonzero exit code of its finished command.
type RowMeta struct {
	Prompt      grid.SemanticPrompt
	CommandLine string
	ExitCode    int
}

// promptCacheKey invalidates the sticky-command cache when the viewport
// offset, row contents or prompt metadata move.
type promptCacheKey struct {
	offset, history, cols int
	rowGen, promptGen     uint64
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
	// above is the frozen row directly above the viewport (grid line -displayOffset-1) for pull rendering.
	above      []grid.RenderCell
	aboveValid bool
	// dirty[i] is the render-skip hint; [ResetDirty] clears it locally, never the grid.
	dirty []bool
	// meta[i] is viewport row i's shell-integration metadata, refreshed
	// every Update even when the cell snapshot stays frozen.
	meta []RowMeta
	// aboveMeta is the nearest prompt row above the viewport top, used by
	// the sticky command header.
	aboveMeta RowMeta
	aboveOK   bool
	aboveKey  promptCacheKey
	aboveSet  bool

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
	// virtualVersion gates the registry snapshot: rebuilt only when the core's placements changed.
	virtualVersion uint64
	// virtualImages is the kitty transmit-only store snapshot; same reuse-in-place contract.
	virtualImages []graphics.PlacedImage
	// virtualImagesVersion gates the store snapshot: rebuilt only when the core's images changed.
	virtualImagesVersion uint64

	// spare is the retired-row free list: Update pops a buffer per changed row and pushes back the row it replaced, so steady state never allocates.
	spare [][]grid.RenderCell

	// glossary is the Glyph Protocol snapshot; Record bytes are shared READ-ONLY.
	glossary        []crosswords.GlyphRegistration
	glossaryVersion uint64

	// snapExtras interns the extras content referenced by this snapshot's rows; rows may never alias live grid ids.
	snapExtras map[grid.ExtrasKey]*grid.CellExtra
	// snapExtrasNew counts new interning since the last rebuild — the CADENCE trigger, not a size check.
	snapExtrasNew int
	// snapByID caches this Update's extras-id resolution; the table is immutable under the lock.
	snapByID map[uint32]*grid.CellExtra
}

// NewRenderState builds an empty RenderState bound to the surface.
func NewRenderState(s *Surface) *RenderState {
	return &RenderState{surface: s}
}

// Overlays returns the inline-image placements; stable across a lock-free render, Pixels alias immutable bytes — consume before the next Update.
func (rs *RenderState) Overlays() []graphics.PlacedImage { return rs.overlays }

// VirtualPlacements returns the kitty U=1 placement registry; nil until a=p;U=1 / a=T;U=1 lands.
func (rs *RenderState) VirtualPlacements() []graphics.VirtualPlacement {
	return rs.virtualPlacements
}

// VirtualImages returns the kitty transmit-only store as source-only placements; reuse contract as [Overlays].
func (rs *RenderState) VirtualImages() []graphics.PlacedImage { return rs.virtualImages }

// Glossary returns the Glyph Protocol registrations in FIFO order; Record/Colrv0 alias immutable vt storage.
func (rs *RenderState) Glossary() []crosswords.GlyphRegistration { return rs.glossary }

// GlossaryStamp returns the glossary mutation stamp; invalidation compares stamps instead of diffing.
func (rs *RenderState) GlossaryStamp() uint64 { return rs.glossaryVersion }

// Update pulls a fresh snapshot incrementally: clean rows keep the previous frame's frozen slice.
func (rs *RenderState) Update() {
	s := rs.surface
	s.mu.Lock()
	defer s.mu.Unlock()
	// SEROW_IMAGE_LOCK_TRACE: registered after Unlock ⇒ runs first; the stamp ends at the true release edge.
	defer lockHoldAt("renderstate.update")()

	term := s.term
	prevByID := len(rs.snapByID)
	if rs.snapByID != nil {
		clear(rs.snapByID)
	}
	g := term.Grid()
	prevOffset := rs.displayOffset
	rs.columns = g.Columns()
	screenLines := g.ScreenLines()
	displayOffset := g.DisplayOffset()
	rs.displayOffset = displayOffset
	rs.altScreen = term.Mode().Has(crosswords.ModeAltScreen)
	rs.historySize = int64(g.HistorySize())

	// Full-damage coalescer: while set every row is re-copied AND reports dirty.
	fullDamage, scrollShift, scrollOK := term.ConsumeDamage()

	// Grow/shrink the snapshot buffers to the current screen height; a grow appends nil slots (nil never reuses).
	for len(rs.rows) < screenLines {
		rs.rows = append(rs.rows, nil)
		rs.dirty = append(rs.dirty, false)
	}
	rs.rows = rs.rows[:screenLines]
	rs.dirty = rs.dirty[:screenLines]
	for len(rs.meta) < screenLines {
		rs.meta = append(rs.meta, RowMeta{})
	}
	rs.meta = rs.meta[:screenLines]
	if len(rs.spare) > screenLines {
		rs.spare = rs.spare[:screenLines]
	}

	// A full-screen scroll moves frozen snapshot rows with the grid; only newly exposed rows need copying.
	rotate := fullDamage && scrollOK && scrollShift != 0 && prevOffset == 0 && displayOffset == 0 &&
		screenLines > 0 && scrollShift > -screenLines && scrollShift < screenLines
	if rotate {
		rs.rotateSnapshotRows(scrollShift)
	}

	// Snapshot each visible row: read+reset the grid row's Dirty, then copy only the rows that changed.
	warm := !g.HasColdPages()
	for i := range screenLines {
		gridLine := grid.Line(int32(i) - int32(displayOffset))
		prompt, commandLine, exitCode := g.RowPromptMeta(gridLine)
		rs.meta[i] = RowMeta{Prompt: prompt, CommandLine: commandLine, ExitCode: exitCode}
		var dirty bool
		var rowLen int
		if warm {
			dirty, rowLen = g.TakeRowDirtyWarm(gridLine)
		} else {
			dirty, rowLen = g.TakeRowDirty(gridLine)
		}
		rs.dirty[i] = dirty || fullDamage
		prev := rs.rows[i]
		if !dirty && prev != nil && len(prev) == rowLen && (rotate || !fullDamage) {
			continue
		}
		gridRow := g.Row(gridLine)
		rs.rows[i] = rs.copyRowInto(rs.takeSpare(rowLen), g, gridRow, i)
		rs.putSpare(prev)
		// The CADENCE check runs after the copied row is assigned into rs.rows, so a rebuild cannot drop its entries.
		if rs.snapExtrasNew > snapExtrasCap {
			rs.rebuildSnapExtras()
		}
	}
	if len(rs.spare) > screenLines {
		rs.spare = rs.spare[:screenLines]
	}
	rs.updateCommandAbove(g, displayOffset)

	// Row above the viewport: independent of the visible rows' dirty bits (never cleared here), copied for pull rendering.
	rs.aboveValid = !rs.altScreen && displayOffset < int(rs.historySize)
	if rs.aboveValid {
		gridRow := g.Row(grid.Line(-int32(displayOffset) - 1))
		if cap(rs.above) < gridRow.Len() {
			rs.above = make([]grid.RenderCell, gridRow.Len())
		} else {
			rs.above = rs.above[:gridRow.Len()]
		}
		rs.copyRowInto(rs.above, g, gridRow, 0)
	}

	rs.trimSnapByID(prevByID)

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
	rs.overlays = resetSlice(rs.overlays, term.ReadGraphics())

	// Kitty U=1 snapshot: placement registry + transmit-only store, copied under the same lock.
	if v := term.KittyVirtualVersion(); v != rs.virtualVersion {
		rs.virtualVersion = v
		rs.virtualPlacements = resetSlice(rs.virtualPlacements, term.ReadKittyVirtualPlacements())
	}
	if v := term.KittyImageVersion(); v != rs.virtualImagesVersion {
		rs.virtualImagesVersion = v
		rs.virtualImages = resetSlice(rs.virtualImages, term.ReadKittyImages())
	}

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

// trimSnapByID releases oversized per-frame lookup buckets after a heavy-extras frame drops back to sparse.
func (rs *RenderState) trimSnapByID(prev int) {
	if prev > snapExtrasCap && len(rs.snapByID)*4 < prev {
		rs.snapByID = nil
	}
}

// takeSpare pops a reusable buffer of at least n cells.
func (rs *RenderState) takeSpare(n int) []grid.RenderCell {
	if k := len(rs.spare); k > 0 {
		buf := rs.spare[k-1]
		rs.spare = rs.spare[:k-1]
		if cap(buf) >= n {
			return buf[:n]
		}
	}
	return make([]grid.RenderCell, n)
}

// resetSlice replaces dst with src and clears any reused tail so dropped payloads stop pinning buffers.
func resetSlice[T any](dst []T, src []T) []T {
	dst = append(dst[:0], src...)
	clear(dst[:cap(dst)][len(dst):])
	return dst
}

// putSpare retires a replaced row buffer for reuse; it keeps only its capacity.
func (rs *RenderState) putSpare(buf []grid.RenderCell) {
	if buf == nil {
		return
	}
	rs.spare = append(rs.spare, buf[:0])
}

// rotateSnapshotRows shifts frozen rows so the next update copies only newly exposed ones, recycling the rows that fall off.
func (rs *RenderState) rotateSnapshotRows(shift int) {
	n := len(rs.rows)
	if shift > 0 {
		for _, row := range rs.rows[:shift] {
			rs.putSpare(row)
		}
		copy(rs.rows, rs.rows[shift:])
		clear(rs.rows[n-shift:])
	} else {
		k := -shift
		for _, row := range rs.rows[n-k:] {
			rs.putSpare(row)
		}
		copy(rs.rows[k:], rs.rows[:n-k])
		clear(rs.rows[:k])
	}
	for _, row := range rs.rows {
		for i := range row {
			if b := &row[i].Block; b.Role != grid.BlockNone && b.Line >= 0 {
				b.Line -= int32(shift)
			}
		}
	}
}

// copyRow returns a detached copy of a grid row, rehydrating extras and resolving block roles top-down against the rows above.
func (rs *RenderState) copyRow(g *grid.Grid, gridRow grid.RowRef, line int) []grid.RenderCell {
	return rs.copyRowInto(make([]grid.RenderCell, gridRow.Len()), g, gridRow, line)
}

// copyRowInto fills dst from gridRow; dst must have the row's length.
func (rs *RenderState) copyRowInto(dst []grid.RenderCell, g *grid.Grid, gridRow grid.RowRef, line int) []grid.RenderCell {
	src := gridRow.All()
	dst = dst[:len(src)]
	// Style runs resolve once per run; the run key is the cell's WHOLE packed value, not the id.
	lastID := ^uint32(0)
	lastBGOnly := false
	lastBgPacked := ^uint64(0)
	var rcTmpl grid.RenderCell
	var lastExtrasID uint32
	var lastExtras *grid.CellExtra
	for i := range src {
		c := src[i]
		rc := &dst[i]
		bgOnly := c.IsBGOnly()
		sid := c.StyleID()
		if bgOnly {
			if !lastBGOnly || lastBgPacked != uint64(c) {
				lastID = sid
				lastBGOnly = true
				lastBgPacked = uint64(c)
				// bg-only fill: the ORIGINAL-form background rides inline; no extras reference exists.
				rcTmpl.FG = grid.Color(0)
				rcTmpl.BG = c.BGOnlyColor()
				rcTmpl.UnderlineColor = grid.Color(0)
				rcTmpl.Flags = 0
			}
		} else if sid != lastID || lastBGOnly {
			lastID = sid
			lastBGOnly = false
			st := g.StyleContent(sid)
			rcTmpl.FG = st.FG
			rcTmpl.BG = st.BG
			rcTmpl.UnderlineColor = st.UnderlineColor
			rcTmpl.Flags = st.Flags
		}
		marks := c.Marks()
		// Field stores, not a block assign: RenderCell's pointer field lowers to a barrier-checked move per cell.
		rc.FG = rcTmpl.FG
		rc.BG = rcTmpl.BG
		rc.UnderlineColor = rcTmpl.UnderlineColor
		rc.Flags = rcTmpl.Flags | grid.CellFlags(marks&grid.MarkFlagsSnapshot)
		rc.Extra = nil
		rc.C = c.Char()
		rc.Wide = c.Wide()
		rc.Block = grid.BlockRef{}
		// Extras exist only on text cells: a bg-only cell's extras field is the BgRgb blue byte.
		lead := false
		if !bgOnly {
			if id := c.ExtrasID(); id != 0 {
				ext := lastExtras
				if id != lastExtrasID {
					if cached, ok := rs.snapByID[id]; ok {
						ext = cached
					} else {
						ext = rs.snapExtra(g, id)
						if rs.snapByID == nil {
							rs.snapByID = make(map[uint32]*grid.CellExtra)
						}
						rs.snapByID[id] = ext
					}
					lastExtrasID, lastExtras = id, ext
				}
				if ext != nil {
					rc.Extra = ext
					if ext.Block().Scale != 0 {
						rc.Block = grid.BlockRef{Role: grid.BlockLead, Line: int32(line), Col: uint16(i)}
						lead = true
					}
				}
			}
		}
		if !lead && marks&(grid.FlagTextBlockRow|grid.FlagTextBlockBelow) != 0 {
			if marks.Has(grid.FlagTextBlockRow) {
				l, cc, ok := blockLeadLeft(dst, i)
				rc.Block = blockFollowerRef(grid.BlockFollowerRow, l, cc, ok)
			} else {
				l, cc, ok := rs.blockLeadAbove(line, i)
				rc.Block = blockFollowerRef(grid.BlockFollowerBelow, l, cc, ok)
			}
		}
	}
	return dst
}

// blockFollowerRef builds a follower's ref: the lead's position under the follower's own role, Line < 0 when unresolvable.
func blockFollowerRef(role grid.BlockRole, line, col int, ok bool) grid.BlockRef {
	if !ok {
		return grid.BlockRef{Role: role, Line: -1}
	}
	return grid.BlockRef{Role: role, Line: int32(line), Col: uint16(col)}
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

// snapExtra interns id's content into the snapshot's extras map; nil/empty content resolves to nil.
func (rs *RenderState) snapExtra(g *grid.Grid, id uint32) *grid.CellExtra {
	e := g.ExtrasContent(id)
	if e == nil || e.IsEmpty() {
		return nil
	}
	if rs.snapExtras == nil {
		rs.snapExtras = make(map[grid.ExtrasKey]*grid.CellExtra)
	}
	key, ok := g.ExtrasKey(id)
	if !ok {
		key = grid.ExtrasKeyOf(*e)
	}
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
	add := func(row []grid.RenderCell) {
		for i := range row {
			if rc := &row[i]; rc.Extra != nil {
				fresh[grid.ExtrasKeyOf(*rc.Extra)] = rc.Extra
			}
		}
	}
	for _, row := range rs.rows {
		add(row)
	}
	if rs.aboveValid {
		add(rs.above)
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

// AboveRow returns the frozen row above the viewport, or nil when none exists (live top, alt screen).
func (rs *RenderState) AboveRow() []grid.RenderCell {
	if !rs.aboveValid {
		return nil
	}
	return rs.above
}

// AboveView wraps the row above the viewport as a one-row RenderState (palette/glossary carried from rs), nil when none.
func (rs *RenderState) AboveView() *RenderState {
	if !rs.aboveValid {
		return nil
	}
	return &RenderState{
		rows:            [][]grid.RenderCell{rs.above},
		dirty:           []bool{true},
		columns:         rs.columns,
		cursorLine:      -1,
		cursorCol:       -1,
		cursorShape:     crosswords.CursorShapeHidden,
		displayOffset:   rs.displayOffset,
		altScreen:       rs.altScreen,
		historySize:     rs.historySize,
		palette:         rs.palette,
		paletteSet:      rs.paletteSet,
		glossary:        rs.glossary,
		glossaryVersion: rs.glossaryVersion,
	}
}

// HistorySize returns the scrollback rows the viewport can climb into; 0 when there is no history.
func (rs *RenderState) HistorySize() int { return int(rs.historySize) }

// AltScreen reports whether the alternate screen (full-screen TUIs) is active.
func (rs *RenderState) AltScreen() bool { return rs.altScreen }

// RowMeta returns the shell-integration metadata of viewport row line.
func (rs *RenderState) RowMeta(line int) RowMeta {
	if line < 0 || line >= len(rs.meta) {
		return RowMeta{}
	}
	return rs.meta[line]
}

// CommandAbove returns the nearest prompt row above the viewport top
// when the viewport has scrolled past its prompt; the host draws it as a
// sticky command header. The top visible row being a prompt hides it.
func (rs *RenderState) CommandAbove() (RowMeta, bool) {
	if !rs.aboveOK {
		return RowMeta{}, false
	}
	return rs.aboveMeta, true
}

// updateCommandAbove refreshes the sticky command header's source row;
// it scans scrollback only when the offset, rows or prompt metadata moved.
func (rs *RenderState) updateCommandAbove(g *grid.Grid, offset int) {
	key := promptCacheKey{
		offset: offset, history: g.HistorySize(), cols: g.Columns(),
		rowGen: g.RowMoveGen(), promptGen: g.PromptGen(),
	}
	if rs.aboveSet && key == rs.aboveKey {
		return
	}
	rs.aboveKey, rs.aboveSet = key, true
	rs.aboveOK = false
	rs.aboveMeta = RowMeta{}
	top := grid.Line(-offset)
	if prompt, _, _ := g.RowPromptMeta(top); prompt == grid.SemanticPromptPrompt {
		return
	}
	oldest := -g.HistorySize()
	for r := int(top) - 1; r >= oldest; r-- {
		prompt, commandLine, exitCode := g.RowPromptMeta(grid.Line(int32(r)))
		if prompt == grid.SemanticPromptPrompt {
			rs.aboveMeta = RowMeta{Prompt: prompt, CommandLine: commandLine, ExitCode: exitCode}
			rs.aboveOK = true
			return
		}
	}
}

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
	if c.Extra == nil || len(c.Extra.ZeroWidth) == 0 {
		return "", false
	}
	var b strings.Builder
	if c.C != 0 {
		b.WriteRune(c.C)
	}
	for _, z := range c.Extra.ZeroWidth {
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
