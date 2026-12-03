package chrome

// rows.go — the list row state grammar and the float layer's shadow cast.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/tokens"
)

// RowState is one list row's state set.
type RowState struct {
	Selected bool
	Disabled bool
	Dirty    bool
	Failed   bool
	Loading  bool
	Dragging bool
}

// RowFaceState returns a row's background for its state.
func RowFaceState(row ui.Element, st RowState, tk tokens.Theme) ui.Color {
	if st.Disabled {
		return ui.Transparent
	}
	if st.Dragging {
		return tk.Surface
	}
	if st.Selected {
		return tk.Sunken
	}
	if row.Hovered() {
		return tk.Sunken2
	}
	return ui.Transparent
}

// RowFace returns a row's background for selection and hover.
func RowFace(row ui.Element, selected bool, tk tokens.Theme) ui.Color {
	return RowFaceState(row, RowState{Selected: selected}, tk)
}

// RowStateMark paints a row's state overlays in one DrawOver.
func RowStateMark(row ui.Element, st RowState, tk tokens.Theme, sz tokens.Metrics) {
	if !st.Selected && !st.Dirty && !st.Failed && !st.Loading && !st.Dragging {
		return
	}
	row.DrawOver(func(p *ui.Painter, r ui.Rect) {
		// loading: an indeterminate bar along the top edge
		if st.Loading {
			inner := r.W - 2*sz.RadiusS
			w := inner * 0.38
			p.Fill(ui.Rect{
				X: r.X + sz.RadiusS + (inner-w)/2, Y: r.Y,
				W: w, H: 2 * sz.HairlineW,
			}, tk.Muted, sz.HairlineW)
		}
		// drag: a lifted piece keeps its own outline
		if st.Dragging {
			p.Stroke(r, tk.HairlineStrong, sz.RadiusS, sz.HairlineW)
		}
		// error: a 1px deletion edge, never a red block
		if st.Failed {
			p.Stroke(r, tk.Deletion, sz.RadiusS, sz.HairlineW)
		}
		// selected: a 2px ink bar inset from the rounded corners
		if st.Selected && !st.Disabled {
			p.Fill(ui.Rect{
				X: r.X + sz.HairlineW, Y: r.Y + sz.XS,
				W: 2 * sz.HairlineW, H: r.H - 2*sz.XS,
			}, tk.Ink, sz.HairlineW)
		}
		// dirty: a small muted dot in the trailing padding
		if st.Dirty {
			const d float32 = 5
			p.Fill(ui.Rect{
				X: r.X + r.W - sz.Gap - d, Y: r.Y + (r.H-d)/2,
				W: d, H: d,
			}, tk.Muted, d/2)
		}
	})
}

// RowMark paints the selected row's ink mark.
func RowMark(row ui.Element, selected bool, tk tokens.Theme, sz tokens.Metrics) {
	RowStateMark(row, RowState{Selected: selected}, tk, sz)
}

// RowDisabled applies the disabled contract: no input, 40% ink.
func RowDisabled(row ui.Element, st RowState) ui.Element {
	if !st.Disabled {
		return row
	}
	return row.Disabled(true).DimDisabled(false)
}

// RowDragLift gives a dragged row the float shadow.
func RowDragLift(row ui.Element, st RowState, dark bool) ui.Element {
	if !st.Dragging {
		return row
	}
	return FloatShadow(row, dark)
}

// RowInk returns a row's primary ink for its state.
func RowInk(tk tokens.Theme, st RowState) ui.Color {
	switch {
	case st.Disabled:
		return tk.Ink.Alpha(0.4)
	case st.Failed:
		return tk.Deletion
	default:
		return tk.Ink
	}
}

// RowMutedInk returns a row's secondary ink for its state.
func RowMutedInk(tk tokens.Theme, st RowState) ui.Color {
	if st.Disabled {
		return tk.Muted.Alpha(0.4)
	}
	return tk.Muted
}

// the float layer's two-cast shadow
const (
	floatShadowNearDy     float32 = 2  // the seating cast
	floatShadowNearBlur   float32 = 6  // its tight blur
	floatShadowFarDy      float32 = 16 // the lifting cast
	floatShadowFarBlur    float32 = 40 // its wide breath
	floatShadowSpread     float32 = 0  // both keep the plate's shape
	floatShadowNearAlpha  float32 = 0.35
	floatShadowFarAlpha   float32 = 0.50
	floatShadowNearAlphaL float32 = 0.10
	floatShadowFarAlphaL  float32 = 0.18
)

// floatShadowInk returns the cast ink for one appearance and grade.
func floatShadowInk(dark bool, far bool) ui.Color {
	if dark {
		a := floatShadowNearAlpha
		if far {
			a = floatShadowFarAlpha
		}
		return ui.RGBA(0, 0, 0, a)
	}
	a := floatShadowNearAlphaL
	if far {
		a = floatShadowFarAlphaL
	}
	return ui.RGBA(20, 32, 45, a)
}

// FloatShadow mounts the float layer's two casts.
func FloatShadow(e ui.Element, dark bool) ui.Element {
	e = e.Shadow(0, floatShadowNearDy, floatShadowNearBlur, floatShadowSpread, floatShadowInk(dark, false))
	return e.Shadow(0, floatShadowFarDy, floatShadowFarBlur, floatShadowSpread, floatShadowInk(dark, true))
}

// RowVoice dims a semantic voice with the rest of a disabled row.
func RowVoice(st RowState, c ui.Color) ui.Color {
	if st.Disabled {
		return c.Alpha(0.4)
	}
	return c
}
