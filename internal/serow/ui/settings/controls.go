package settings

// controls.go holds the settings sheet's shared controls: rows, fields,
// selects, switches, segmented pickers and numeric steppers.

import (
	"math"
	"time"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// segThumbAnim slides a segmented control's thumb between its seats:
// quick enough to feel direct, eased so the arrival does not snap.
var segThumbAnim = ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}

// card is one settings card.
func card(ch Chrome, title string, body func()) ui.Element {
	tk, sz := ch.Theme, ch.Metrics
	el := ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Background(tk.Surface),
		s.BorderWidth(sz.HairlineW), s.BorderColor(tk.BlockEdge), s.Radius(sz.CardRadius),
		s.Padding(CardPad), s.Gap(sz.XS)).Label(title + " card")
	el.Children(func() {
		ui.Row().Style(s.Height(CardTitleH), s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			i18n.Text(i18n.T(title)).Style(
				s.FontSize(sz.TitleSize), s.FontWeight(500), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1))
		})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.NoShrink(true), s.Gap(sz.XS)).Children(body)
	})
	return el
}

// controlBox pins a control's column: mygo's Segmented with FillEqually
// takes its PARENT's width, so a bare Width on the control is ignored —
// the parent box is what makes the instruction true.
func controlBox(w float32, body func()) {
	ui.Column().Style(s.Width(w), s.NoShrink(true)).Children(body)
}

// row is one setting line: the label takes the free width, the control
// keeps its own 280px column at the row's right edge.
func row(ch Chrome, label string, control func()) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.MinHeight(RowH), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
		i18n.Text(label).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink),
			s.Grow(1), s.Shrink(1), s.MaxLines(1))
		control()
	})
}

// field is the settings input face.
func field(ch Chrome, focused func() bool, body func()) {
	fieldH(ch, FieldH, focused, body)
}

// fieldH is field at a caller's height.
func fieldH(ch Chrome, h float32, focused func() bool, body func()) {
	chrome.InputFace(ch.Theme, ch.Metrics, focused).Style(s.Height(h), s.NoShrink(true)).Children(body)
}

// selectField is the settings drop-down.
func selectField(ch Chrome, label string, options []string, cur *ui.Signal[string], changed func(string)) {
	tk, sz := ch.Theme, ch.Metrics
	parts := ui.SelectBase(cur)
	tr := parts.Trigger.
		Style(s.Height(FieldH), s.Width(s.Fill), s.NoShrink(true), s.Padding(0, sz.Gap), s.Radius(sz.RadiusS),
			s.Background(tk.Sunken),
			s.Hover(s.Background(tk.Sunken2)),
			s.Focused(s.BorderWidth(sz.HairlineW), s.BorderColor(tk.AccentBorder)),
			ui.Animate(&ui.Transition{Colors: true})).
		Label(label)
	tr.Children(func() {
		// The value's display name is a catalog word ("System default"),
		// so it is translated as it shows; the value itself stays canonical.
		ui.Text(func() string { return i18n.T(cur.Get()) }).
			Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Grow(1), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
		chrome.IconEl("chevron-down", sz.Icon, tk.Muted)
	})
	parts.Popup(func(panel ui.Element) {
		// the float anatomy: plate, two casts, hairline and clip; the
		// option list scrolls itself and caps at SelectRows
		panel.Style(s.Background(tk.Surface), s.BorderWidth(sz.HairlineW), s.BorderColor(tk.HairlineStrong),
			s.Radius(sz.FloatRadius), s.Padding(sz.XS), s.Margin(sz.XS, 0, 0, 0),
			s.MaxHeight(float32(SelectRows)*sz.RowH+2*sz.XS), s.Overflow(s.Clip))
		chrome.FloatShadow(panel, tk.Dark)
		parts.Items(options, func(opt string, it ui.Element) {
			it.Style(s.Height(sz.RowH), s.Width(s.Fill), s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(0, sz.Gap),
				s.Checked(s.Background(tk.Sunken)),
				s.Focused(s.Background(tk.Sunken2))).
				Label(i18n.T(opt))
			it.Children(func() {
				i18n.Text(i18n.T(opt)).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.MaxLines(1))
			})
		}).RowHeight(sz.RowH).
			ItemLabel(func(opt string) string { return i18n.T(opt) })
	})
	if changed != nil {
		chrome.WatchChange(cur, changed)
	}
}

// switchRow is a boolean line: the visible name rides a sibling Text
// and the Switch keeps only the accessible name (mygo paints whatever
// label it is given beside the track).
func switchRow(ch Chrome, label string, on *ui.Signal[bool], tag string, fn func(bool)) {
	tk, sz := ch.Theme, ch.Metrics
	if fn != nil {
		chrome.WatchChange(on, fn)
	}
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(sz.Gap), s.Align(s.Center), s.MinHeight(RowH)).Children(func() {
		i18n.Text(label).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Grow(1))
		ui.Switch(on, "").Label(tag)
	})
}

// segmented is the settings segmented control: a sunken track with a
// raised thumb sliding to the chosen seat, and optional glyphs.
func segmented(ch Chrome, sel *ui.Signal[int], tag string, labels, glyphs []string, fn func(int)) {
	tk, sz := ch.Theme, ch.Metrics
	if fn != nil {
		chrome.WatchChange(sel, fn)
	}
	parts := ui.SegmentedBase(sel)
	in := sz.XS / 2
	track := parts.Group.
		Style(s.Height(FieldH), s.NoShrink(true), s.Padding(in), s.Gap(in), s.Radius(sz.ControlRadius), s.Background(tk.Sunken)).
		Label(tag)
	// The thumb's seat and each glyph's ink glide with the pick.
	pos := ui.AnimateTo(func() float32 { return float32(sel.Get()) }, segThumbAnim)
	inks := make([]*ui.AnimatedColor, len(labels))
	track.Children(func() {
		for i := range labels {
			parts.Segment().
				Style(s.Grow(1), s.Height(s.Fill), s.Radius(sz.ControlRadius-in)).
				Label(tag + " " + labels[i])
			inks[i] = ui.AnimateColorTo(func() s.Color {
				if sel.Get() == i {
					return tk.Ink
				}
				return tk.Muted
			}, segThumbAnim)
		}
	})
	track.DrawOver(func(p *ui.Painter, r ui.Rect) {
		n := float32(len(labels))
		if n == 0 {
			return
		}
		seatW := (r.W - 2*in - (n-1)*in) / n
		seat := func(i int) ui.Rect {
			return ui.Rect{
				X: r.X + in + float32(i)*(seatW+in),
				Y: r.Y + in,
				W: seatW,
				H: r.H - 2*in,
			}
		}
		radius := sz.ControlRadius - in
		thumb := seat(0)
		thumb.X = r.X + in + pos.Peek()*(seatW+in)
		p.Fill(thumb, segPlate(tk), radius)
		p.Border(thumb, tk.HairlineStrong, sz.HairlineW, radius)
		for i, g := range glyphs {
			if i < len(labels) && g != "" {
				cursorGlyph(p, seat(i), g, inks[i].Peek(), sz)
			}
		}
	})
	// A Draw follows nothing; the animated seat and inks are read with
	// Peek, and this effect is what repaints the track as they move.
	ui.Effect(func() {
		pos.Get()
		for _, ink := range inks {
			ink.Get()
		}
		track.Repaint()
	})
}

// segPlate is the selected segment's raised thumb.
func segPlate(tk tokens.Theme) s.Color {
	if tk.Dark {
		return tk.Sunken2
	}
	return tk.Surface
}

// cursorGlyph paints a cursor shape sample.
func cursorGlyph(p *ui.Painter, r ui.Rect, kind string, ink s.Color, sz tokens.Metrics) {
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	h := float32(math.Round(float64(r.H) * 0.5))
	w := 2 * sz.HairlineW
	switch kind {
	case "block":
		w = 8 * sz.HairlineW
		p.Fill(ui.Rect{X: cx - w/2, Y: cy - h/2, W: w, H: h}, ink, sz.HairlineW)
	case "underline":
		w = 12 * sz.HairlineW
		h = 2 * sz.HairlineW
		p.Fill(ui.Rect{X: cx - w/2, Y: cy + r.H*0.14, W: w, H: h}, ink, h/2)
	default: // beam
		p.Fill(ui.Rect{X: cx - w/2, Y: cy - h/2, W: w, H: h}, ink, w/2)
	}
}

// numberRow is one free numeric row: mygo's NumberInput edits the bound
// value between [lo, hi] by step, from its − / + buttons or the keys.
func numberRow(ch Chrome, label, tag string, value, lo, hi, step float64, apply func(float64)) {
	tk, sz := ch.Theme, ch.Metrics
	row(ch, label, func() {
		controlBox(ControlW, func() {
			sig := ui.NewSignal(value)
			n := ui.NumberInput(sig, lo, hi, step).Label(tag)
			n.Style(s.Height(FieldH), s.Width(s.Fill), s.NoShrink(true), s.Radius(sz.ControlRadius),
				s.BorderWidth(sz.HairlineW), s.BorderColor(tk.Hairline), s.Background(tk.Sunken),
				s.Overflow(s.Clip), s.Align(s.Center), s.Gap(0),
				s.FocusWithin(s.BorderColor(tk.AccentBorder)))
			n.Input().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(s.Fill),
				s.Padding(0, sz.Gap), s.BorderWidth(0), s.Background(s.Transparent))
			for _, b := range []ui.Element{n.Decrease(), n.Increase()} {
				b.Style(s.Width(30), s.Height(s.Fill), s.NoShrink(true), s.Radius(0),
					s.BorderWidth(0, 0, 0, sz.HairlineW), s.BorderColor(tk.Hairline),
					s.Padding(0), chrome.HoverFace(tk))
			}
			chrome.WatchChange(sig, apply)
		})
	})
}

// chip is a small inline row verb.
func chip(ch Chrome, key, label string, danger, reveal bool, fn func()) {
	tk, sz := ch.Theme, ch.Metrics
	b := ui.ButtonBase().Key(key).Style(s.Height(FieldH), s.NoShrink(true), s.Radius(sz.ControlRadius), s.Padding(0, sz.Gap, 0, sz.Gap), chrome.HoverFace(tk)).Role(ui.RoleButton).Label(label)
	b.Children(func() {
		col := tk.Muted
		if danger {
			col = tk.DeleText
		}
		i18n.Text(label).Style(s.FontSize(sz.BodySize), s.TextColor(col))
	})
	chrome.IntentReveal(b, reveal)
	b.OnClick(func() {
		fn()
	})
}
