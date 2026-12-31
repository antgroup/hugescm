package term

// view_cursor.go paints the terminal cursor and its block-cursor glyph tint.

import (
	"time"

	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/egoist/mygo/ui"
)

// paintCursor paints the cursor in the terminal's current shape and phase.
func (tv *View) paintCursor(p *ui.Painter, rs *vt.RenderState, lines int, r ui.Rect) {
	if !rs.CursorVisible() {
		return
	}
	// The RenderState's cursor shape is the live truth.
	shape := rs.CursorShape()
	on := true
	if tv.cursorBlink {
		now := p.Now()
		on = now.UnixMilli()%1060 < 530
		// Only flip frames request a repaint, scheduled at the flip's own time.
		if on != tv.blinkOn || !tv.blinkSet {
			tv.blinkOn, tv.blinkSet = on, true
			ms := now.UnixMilli() % 1060
			if on {
				p.RepaintAfter(time.Duration(1060-ms) * time.Millisecond) // the off flip
			} else {
				p.RepaintAfter(time.Duration(530-ms) * time.Millisecond) // the on flip
			}
		}
	}
	if !on {
		return
	}
	cl, cc := rs.Cursor()
	if cl < 0 || cc < 0 || cl >= lines || cc >= rs.Columns() {
		return
	}
	cw, ch := tv.CellDipW, tv.CellDipH
	// The caret cell and the canvas origin it was painted at, read next
	// frame by TextCaret: the platform wants window DIPs, not cell ones.
	tv.curCol, tv.curLine, tv.curW, tv.curH = cc, cl, cw, ch
	tv.curX, tv.curY = r.X, r.Y
	tv.curSeen = true
	x := r.X + float32(cc)*cw
	y := r.Y + float32(cl)*ch
	// OSC 12 precedes the theme's cursor, matching resolveColor's precedence.
	cur := PaletteSpecial(rs, tv.Theme.Cursor, grid.NamedCursor)
	if !tv.focused {
		cur = cur.Alpha(0.5) // dimmed: the keyboard is elsewhere
	}
	rw, rh := CursorRect(shape, cw, ch, tv.LastScale)
	switch shape {
	case vt.CursorShapeBeam:
		p.Fill(ui.Rect{X: x, Y: y, W: rw, H: rh}, cur, 0)
	case vt.CursorShapeUnderline:
		p.Fill(ui.Rect{X: x, Y: y + ch - rh, W: rw, H: rh}, cur, 0)
	default:
		p.Fill(ui.Rect{X: x, Y: y, W: rw, H: rh}, cur, 0)
		if shape == vt.CursorShapeBlock {
			tv.paintCursorGlyph(p, rs, cl, cc, x, y)
		}
	}
}

// paintCursorGlyph repaints the block cursor's cell glyph in the cursor-text ink.
func (tv *View) paintCursorGlyph(p *ui.Painter, rs *vt.RenderState, line, col int, x, y float32) {
	row := rs.Row(line)
	if col < 0 || col >= len(row) {
		return
	}
	cell := row[col]
	if cell.C == 0 || cell.C == ' ' || cell.IsSpacer() || cell.C == kittyPlaceholder {
		return
	}
	fg := tv.CursorTextColor()
	cell.FG = grid.RGBColor(fg.R, fg.G, fg.B)
	runs, _, _ := BuildRuns(tv, []grid.RenderCell{cell}, rs)
	for i := range runs {
		run := &runs[i]
		if run.Text == "" {
			continue
		}
		for _, seg := range tv.PlaceRun(run) {
			p.Glyphs(seg.Glyphs, x, y+tv.Ascent+seg.DY, fg)
		}
	}
}

// CursorRect computes the cursor's DIP rect for a cell.
func CursorRect(shape vt.CursorShape, cw, ch, scale float32) (w, h float32) {
	bar := max(float32(1), cw*0.12)
	line := max(float32(1), ch*0.12)
	switch shape {
	case vt.CursorShapeBeam:
		return bar, ch
	case vt.CursorShapeUnderline:
		return cw, line
	}
	return cw, ch
}
