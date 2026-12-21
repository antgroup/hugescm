package chrome

// rows.go — the list row state grammar and the float layer's shadow cast.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/tokens"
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

// RowFaceState returns a row's style attribute for its state: the
// background and, when the row can be pressed, the hover wash.
func RowFaceState(tk tokens.Theme, st RowState) s.Attr {
	switch {
	case st.Disabled:
		return s.Background(s.Transparent)
	case st.Dragging:
		return s.Background(tk.Surface)
	case st.Selected:
		return s.Background(tk.Sunken)
	}
	return s.Hover(s.Background(tk.Sunken2))
}

// RowFace returns a row's style for selection and hover.
func RowFace(tk tokens.Theme, selected bool) s.Attr {
	return RowFaceState(tk, RowState{Selected: selected})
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
			p.Border(r, tk.HairlineStrong, sz.HairlineW, sz.RadiusS)
		}
		// error: a 1px deletion edge, never a red block
		if st.Failed {
			p.Border(r, tk.Deletion, sz.HairlineW, sz.RadiusS)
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

// RowMarkBound is RowMark for a signal-backed choice: the getter is read
// at paint time, and the row's own style binding makes that paint follow
// the choice, so selecting rows never remakes the page.
func RowMarkBound(row ui.Element, selected func() bool, tk tokens.Theme, sz tokens.Metrics) {
	row.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !selected() {
			return
		}
		p.Fill(ui.Rect{
			X: r.X + sz.HairlineW, Y: r.Y + sz.XS,
			W: 2 * sz.HairlineW, H: r.H - 2*sz.XS,
		}, tk.Ink, sz.HairlineW)
	})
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
func RowInk(tk tokens.Theme, st RowState) s.Color {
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
func RowMutedInk(tk tokens.Theme, st RowState) s.Color {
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
func floatShadowInk(dark bool, far bool) s.Color {
	if dark {
		a := floatShadowNearAlpha
		if far {
			a = floatShadowFarAlpha
		}
		return s.RGBA(0, 0, 0, a)
	}
	a := floatShadowNearAlphaL
	if far {
		a = floatShadowFarAlphaL
	}
	return s.RGBA(20, 32, 45, a)
}

// FloatShadow mounts the float layer's two casts.
func FloatShadow(e ui.Element, dark bool) ui.Element {
	return e.Style(s.Shadow(
		s.BoxShadow{Y: floatShadowNearDy, Blur: floatShadowNearBlur, Spread: floatShadowSpread, Color: floatShadowInk(dark, false)},
		s.BoxShadow{Y: floatShadowFarDy, Blur: floatShadowFarBlur, Spread: floatShadowSpread, Color: floatShadowInk(dark, true)},
	))
}

// RowVoice dims a semantic voice with the rest of a disabled row.
func RowVoice(st RowState, c s.Color) s.Color {
	if st.Disabled {
		return c.Alpha(0.4)
	}
	return c
}
