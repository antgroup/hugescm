package settings

// controls.go holds the settings sheet's shared controls: rows, fields,
// selects, switches, segmented pickers and numeric steppers.

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/tokens"
	"github.com/antgroup/hugescm/internal/palette"
	"github.com/egoist/mygo/ui"
)

// segThumbAnim slides a segmented control's thumb between its seats:
// quick enough to feel direct, eased so the arrival does not snap.
var segThumbAnim = ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}

// intentReveal shows a secondary control only on hover or focus. The
// hidden control still takes input: a verb that ignores input can never
// hold the keyboard, so its own focus could never reveal it.
func intentReveal(e ui.Element, reveal bool) {
	if reveal {
		e.Opacity(1)
		return
	}
	e.Opacity(0)
}

// card is one settings card.
func card(c *ui.Context, ch Chrome, title string, body func()) ui.Element {
	tk, sz := ch.Theme, ch.Metrics
	el := ui.Column(c).FillWidth().Shrink(0).
		Background(tk.Surface).
		BorderWidth(sz.HairlineW).BorderColor(tk.BlockEdge).
		Radius(sz.CardRadius).Clip().Label(title + " card")
	el.Children(func() {
		ui.Row(c).Height(sz.CardHead).Shrink(0).FillWidth().
			AlignItems(ui.Center).Padding(0, sz.CardHeadRight, 0, sz.CardHeadLeft).Children(func() {
			i18n.Text(c, strings.ToUpper(i18n.T(title))).FontSize(sz.CardCaps).FontWeight(600).
				LetterSpacing(0.10 * sz.CardCaps).TextColor(tk.Muted).Shrink(1).MaxLines(1)
		})
		ui.Column(c).FillWidth().Grow(1).MinHeight(0).Shrink(0).Padding(sz.SheetInset).
			Gap(sz.XS).Children(body)
	})
	return el
}

// controlBox pins a control's column: mygo's Segmented with FillEqually
// takes its PARENT's width, so a bare Width on the control is ignored —
// the parent box is what makes the instruction true.
func controlBox(c *ui.Context, w float32, body func()) {
	ui.Column(c).Width(w).Shrink(0).Children(body)
}

// row is one setting line: the label takes the free width, the control
// keeps its own 280px column at the row's right edge.
func row(c *ui.Context, ch Chrome, label string, control func()) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Row(c).FillWidth().Shrink(0).MinHeight(sz.InputH).
		AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
		i18n.Text(c, label).FontSize(sz.BodySize).TextColor(tk.Ink).
			Grow(1).Shrink(1).MaxLines(1)
		control()
	})
}

// field is the settings input face.
func field(c *ui.Context, ch Chrome, focused func() bool, body func()) {
	fieldH(c, ch, ch.Metrics.InputH, focused, body)
}

// fieldH is field at a caller's height.
func fieldH(c *ui.Context, ch Chrome, h float32, focused func() bool, body func()) {
	chrome.InputFace(c, focused, ch.Theme, ch.Metrics).Height(h).Shrink(0).Children(body)
}

// selectField is the settings drop-down.
func selectField(c *ui.Context, ch Chrome, label string, options []string, cur *string, changed func()) {
	tk, sz := ch.Theme, ch.Metrics
	parts := ui.SelectBase(c, cur)
	tr := parts.Trigger.Height(sz.InputH).FillWidth().Shrink(0).
		Radius(sz.RadiusS).Padding(0, sz.Gap).Label(label)
	tr.Draw(func(p *ui.Painter, r ui.Rect) {
		// the field face: fill at rest, raise on hover, accent on focus
		face := tk.Sunken
		if tr.Hovered() || tr.Pressed() {
			face = tk.Sunken2
		}
		p.FillRadii(r, uniCorners(sz.RadiusS), face)
		if tr.Focused() {
			p.Stroke(r, tk.AccentBorder, sz.RadiusS, sz.HairlineW)
		}
	})
	tr.Children(func() {
		i18n.Text(c, *cur).FontSize(sz.BodySize).TextColor(tk.Ink).
			Grow(1).Shrink(1).MaxLines(1).MinWidth(0)
		chrome.IconEl(c, "chevron-down", sz.Icon, tk.Muted)
	})
	parts.Popup(func(panel ui.Element) {
		// the float anatomy: plate, two casts, hairline and clip
		panel.Background(tk.Surface).
			BorderWidth(sz.HairlineW).BorderColor(tk.HairlineStrong).
			Radius(sz.FloatRadius).Padding(sz.XS).
			Margin(sz.XS, 0, 0, 0).Clip()
		chrome.FloatShadow(panel, c.Theme().Dark)
		rows := min(len(options), SelectRows)
		ui.Scroll(c).FillWidth().Height(float32(rows) * sz.RowH).Shrink(0).
			Children(func() {
				for _, opt := range options {
					it := parts.Item(opt).Height(sz.RowH).FillWidth().Shrink(0).
						Radius(sz.RadiusS).Padding(0, sz.Gap)
					switch {
					case it.Highlighted():
						it.Background(tk.Sunken2)
					case opt == *cur:
						it.Background(tk.Sunken)
					}
					it.Children(func() {
						i18n.Text(c, opt).FontSize(sz.BodySize).TextColor(tk.Ink).
							MaxLines(1)
					})
				}
			})
	})
	if tr.Changed() {
		changed()
	}
}

// switchRow is a boolean line: the visible name rides a sibling Text
// (mygo's Switch paints no label of its own).
func switchRow(c *ui.Context, ch Chrome, label string, on *bool, tag string, fn func(bool)) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Row(c).FillWidth().Shrink(0).Gap(sz.Gap).AlignItems(ui.Center).
		MinHeight(sz.RowH).Children(func() {
		i18n.Text(c, label).FontSize(sz.BodySize).TextColor(tk.Ink).Grow(1)
		if sw := ui.Switch(c, on).Label(tag); sw.Changed() {
			fn(*on)
		}
	})
}

// segmented is the settings segmented control: a sunken track, one
// plate that slides between the seats, and a shape glyph on each seat.
// labels are the accessible names (and the tests' handles), never
// painted. Painting the plate and the glyphs in one DrawOver keeps the
// stacking right on the way: the plate rides above the hover washes and
// the glyphs stay above the plate as it passes under them.
func segmented(c *ui.Context, ch Chrome, sel *int, tag string, labels, glyphs []string, fn func()) {
	tk, sz := ch.Theme, ch.Metrics
	parts := ui.SegmentedBase(c, sel, len(labels))
	in := sz.XS / 2
	track := parts.Track.
		Height(sz.InputH).Shrink(0).
		Padding(in).Gap(in).
		Radius(sz.ControlRadius).Background(tk.Sunken).
		Label(tag)
	// The seat index is what animates; pixels are derived in the painter
	// from the track's own box, so the first frame and a resize both land
	// on the right seat without measuring the segments.
	pos := track.AnimateTo("segThumb", float32(*sel), segThumbAnim)
	// The glyph's ink rides the same motion as the plate: the leaving seat
	// fades down while the arriving one brightens.
	inks := make([]ui.Color, len(labels))
	track.Children(func() {
		for i := range labels {
			seg := parts.Segment(i).
				FillHeight().
				Radius(sz.ControlRadius - in).
				Label(tag + " " + labels[i])
			chosen := i == *sel
			if !chosen && seg.Hovered() {
				seg.Background(tk.Sunken.Mix(tk.Ink, 0.05))
			}
			ink := tk.Muted
			if chosen || seg.Hovered() {
				ink = tk.Ink
			}
			inks[i] = seg.AnimateColor("segInk", ink, segThumbAnim)
		}
	}).FillEqually() // segments' Grow lands after they exist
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
		thumb.X = r.X + in + pos*(seatW+in)
		p.Fill(thumb, segPlate(tk), radius)
		p.Stroke(thumb, tk.HairlineStrong, radius, sz.HairlineW)
		for i, g := range glyphs {
			if i < len(labels) && g != "" {
				cursorGlyph(p, seat(i), g, inks[i], sz)
			}
		}
	})
	if track.Changed() {
		fn()
	}
}

// segPlate is the selected segment's raised thumb.
func segPlate(tk tokens.Theme) ui.Color {
	if tk.Dark {
		return tk.Sunken2
	}
	return tk.Surface
}

// cursorGlyph paints a cursor shape sample in a seat: a rod, a block, or
// a baseline dash — geometry only, so the face needs no font fallback.
func cursorGlyph(p *ui.Painter, r ui.Rect, kind string, ink ui.Color, sz tokens.Metrics) {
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

// stepperModel is one numeric pill's arithmetic: the arrows ask step, a
// typed value asks accept, and format drives the display.
type stepperModel struct {
	format func(float64) string
	step   func(v float64, dir float64) float64
	accept func(v float64) (float64, bool)
}

// stepperPill is the numeric pill both the free rows and the HIG ladder
// row sit on: a value input between − and +, each side answering the
// model. A landed change is formatted and applied once.
func stepperPill(c *ui.Context, ch Chrome, label, tag string,
	value *float64, ed *Stepper, m stepperModel, apply func(float64)) {
	tk, sz := ch.Theme, ch.Metrics
	row(c, ch, label, func() {
		controlBox(c, ControlW, func() {
			v0 := *value
			// The display starts on the current value, not a blank pill.
			if ed.Text == "" {
				ed.Text = m.format(v0)
			}
			pill := ui.Row(c).Height(sz.InputH).FillWidth().Shrink(0).
				Radius(sz.ControlRadius).Border(sz.HairlineW, tk.Hairline).Clip().
				Background(tk.Sunken).AlignItems(ui.Center)
			var in ui.Element
			pill.Children(func() {
				in = ui.TextInputBase(c, &ed.Text).Grow(1).Shrink(1).MinWidth(0).
					FillHeight().Padding(0, sz.Gap).Label(tag)
				if in.Shortcut(0, ui.KeyUp) {
					*value = m.step(*value, 1)
				}
				if in.Shortcut(0, ui.KeyDown) {
					*value = m.step(*value, -1)
				}
				if in.Changed() {
					if v, err := strconv.ParseFloat(strings.TrimSpace(ed.Text), 64); err == nil {
						if next, ok := m.accept(v); ok {
							*value = next
						}
					}
				}
				if !in.Focused() {
					ed.Text = m.format(*value)
				}
				divider := func() {
					ui.Box(c).Width(sz.HairlineW).FillHeight().Shrink(0).Background(tk.Hairline)
				}
				arrow := func(sym, name string, dir float64) {
					next := m.step(*value, dir)
					atBound := next == *value
					// At a bound the arrow is inert: no focus, no click, no
					// hover wash. The faint ink is the stepper's own voice.
					b := ui.ButtonBase(c.Key("stepper " + tag + " " + name)).
						Width(30).FillHeight().Shrink(0).Center().
						Label(name + " " + tag).Disabled(atBound).DimDisabled(false)
					if atBound {
						b.Background(ui.Transparent)
					} else {
						b.Background(chrome.HoverFace(b, b.Hovered(), tk))
					}
					b.Children(func() {
						ink := tk.Muted
						if b.Hovered() {
							ink = tk.Ink
						}
						if atBound {
							ink = tk.Faint
						}
						i18n.Text(c, sym).FontSize(sz.BodySize).TextColor(ink)
					})
					if b.Clicked() {
						*value = next
					}
				}
				divider()
				arrow("−", "Decrease", -1)
				divider()
				arrow("+", "Increase", 1)
			})
			if *value != v0 {
				ed.Text = m.format(*value)
				apply(*value)
			}
			focus := tk.Sunken // the resting border is the fill
			if in.Focused() {
				focus = tk.Accent // the focus ring is accent's job
			}
			pill.BorderColor(focus)
		})
	})
}

// stepperRow is one free numeric row: the arrows add step and the typed
// value must land inside [lo, hi].
func stepperRow(c *ui.Context, ch Chrome, label, tag string,
	value *float64, lo, hi, step float64, apply func(float64), ed *Stepper) {
	clamp := func(v float64) float64 { return math.Max(lo, math.Min(hi, v)) }
	decimals := stepDecimals(step)
	format := func(v float64) string { return strconv.FormatFloat(v, 'f', decimals, 64) }
	stepperPill(c, ch, label, tag, value, ed, stepperModel{
		format: format,
		step: func(v float64, dir float64) float64 {
			return clamp(v + dir*step)
		},
		accept: func(v float64) (float64, bool) {
			if v < lo || v > hi {
				return 0, false
			}
			return v, true
		},
	}, apply)
}

// themeChip is one theme's theme at a glance: the theme's OWN background
// as the chip's fill (hairline-edged, so a light theme reads on the
// light card), with its six ANSI hues as a strip inside. The old four
// dots showed inks without the plane — a dark theme and a light theme
// could wear near-identical dots, and the swatch said nothing about the
// surface the terminal would paint.
func themeChip(c *ui.Context, th palette.Theme, ch Chrome) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Box(c).Width(48).Height(sz.Check).Shrink(0).Radius(sz.RadiusS).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillRadii(r, uniCorners(sz.RadiusS), th.BG)
			p.Stroke(r, tk.Hairline, sz.RadiusS, sz.HairlineW)
			x := r.X + 4
			for _, col := range th.ANSI[1:7] { // red, green, yellow, blue, magenta, cyan
				p.Fill(ui.Rect{X: x, Y: r.Y + 3, W: 5, H: r.H - 6}, col, 1)
				x += 5 + 2
			}
		})
}

// chip is a small inline row verb.
func chip(c *ui.Context, ch Chrome, key, label string, danger, reveal bool, fn func()) {
	tk, sz := ch.Theme, ch.Metrics
	b := ui.ButtonBase(c.Key(key)).Height(sz.InputH).Shrink(0).
		Radius(sz.ControlRadius).Role(ui.RoleButton).Label(label).
		Padding(0, sz.Gap, 0, sz.Gap)
	b.Background(chrome.HoverFace(b, b.Hovered(), tk))
	b.Children(func() {
		col := tk.Muted
		if danger {
			col = tk.DeleText
		}
		i18n.Text(c, label).FontSize(sz.BodySize).TextColor(col)
	})
	intentReveal(b, reveal)
	if b.Clicked() {
		fn()
	}
}

// uniCorners is one radius on all four corners.
func uniCorners(r float32) [4]float32 { return [4]float32{r, r, r, r} }
