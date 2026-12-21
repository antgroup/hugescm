package chrome

// layout.go — the shared content-card shell, card head and editor face
// wrappers.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// FaceBody hosts an editor face on the content plane with breathing.
func FaceBody(sz tokens.Metrics, body func()) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Padding(sz.XS, sz.Pad, 0, 0)).Children(body)
}

// FaceBodyClipped clips a canvas wrapper at the card radius so its square
// child cannot overpaint the card's corners.
func FaceBodyClipped(sz tokens.Metrics, body func()) ui.Element {
	return FaceBody(sz, body).Style(s.Radius(sz.BlockRadius), s.Overflow(s.Clip))
}

// BlockShell builds a resident content card.
func BlockShell(tk tokens.Theme, sz tokens.Metrics, name string) ui.Element {
	// A resident card is a plane: a rim and a face, no shadow. The clip
	// rounds the children to the same arc: a face that paints its own
	// paper to the edges must not square the card's corners.
	return ui.Column().Label(name).
		Style(s.Background(tk.Surface), s.BorderWidth(sz.HairlineW), s.BorderColor(tk.BlockEdge), s.Radius(sz.CardRadius), s.Overflow(s.Clip))
}

// CardHead paints a detail card's head row and its separator.
// The actions closure receives the head element for intent-based reveal.
func CardHead(tk tokens.Theme, sz tokens.Metrics, monoFont, caps, id string, actions func(head ui.Element)) {
	head := ui.Row().Style(s.Height(sz.CardHead), s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center), s.Padding(0, sz.CardHeadRight, 0, sz.CardHeadLeft), s.Gap(sz.Gap)).Label(i18n.T("card head ") + strings.ToUpper(i18n.T(caps)))

	head.Children(func() {
		i18n.Text(strings.ToUpper(i18n.T(caps))).Style(
			s.FontSize(sz.CardCaps), s.FontWeight(600),
			s.LetterSpacing(0.10*sz.CardCaps), s.TextColor(tk.Muted), s.NoShrink(true))
		if id != "" {
			i18n.Text(id).Style(s.Font(monoFont), s.FontSize(sz.CardMeta), s.TextColor(tk.Faint),
				s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
		}
		ui.Spacer().Style(s.Grow(1))
		if actions != nil {
			actions(head)
		}
	})
	ui.Box().Style(s.Height(sz.HairlineW), s.NoShrink(true), s.Width(s.Fill), s.Background(tk.Hairline))
}

// GhostIconBtn is the card head's ghost icon action.
func GhostIconBtn(tk tokens.Theme, sz tokens.Metrics, key, label, icon string, fn func()) {
	b := ui.ButtonBase().Key(key).
		Style(s.Width(sz.CardGhost), s.Height(sz.CardGhost), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS), HoverFace(tk)).
		Label(label)
	b.Children(func() { IconEl(icon, sz.Icon, tk.Muted) })
	b.OnClick(func() {
		fn()
	})
}

// InputFace is the shared input plate: a sunken fill, and an accent stroke
// when the caller's field is focused.
func InputFace(tk tokens.Theme, sz tokens.Metrics, focused func() bool) ui.Element {
	el := ui.Column().Style(s.Width(s.Fill), s.Radius(sz.RadiusS))
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		// At rest the sunken fill alone marks an input; focus adds the stroke.
		p.FillRadii(r, UniformCorners(sz.RadiusS), tk.Sunken)
		if focused() {
			p.Border(r, tk.AccentBorder, sz.HairlineW, sz.RadiusS)
		}
	})
	return el
}

// FloatShell is the shared float anatomy: card plate, shadow and a
// hairline edge. The gap to a trigger belongs to placement, not here.
func FloatShell(tk tokens.Theme, sz tokens.Metrics, name string) ui.Element {
	c := ui.Current()
	return FloatShadow(ui.Column().Role(ui.RolePopup).Label(name).
		Style(s.Background(tk.Surface), s.BorderWidth(sz.HairlineW), s.BorderColor(tk.HairlineStrong), s.Radius(sz.FloatRadius), s.Padding(sz.Mid), s.Overflow(s.Clip)), // Clip the plate so rounded overlays scissor their children.
		ui.Untrack(func() bool { return c.Theme().Dark }))
}

// FloatPanelW is the shared width of the floating panels.
const FloatPanelW float32 = 560

// FloatPlace puts a dialog panel at the anchor's last-frame rect without
// making it the anchor's popover. mygo scopes an attached popover by its
// anchor's dialog scope, so a dialog panel attached to a page anchor
// leaves the dialog's scope — and its AutoFocus is cleared with it, the
// keyboard never reaching the filter. The dialog backdrop is the full
// window, so Attach plus insets place the panel in window coordinates
// and the dialog keeps its focus scope. above grows the panel upward
// from the anchor with margin air between them.
func FloatPlace(panel ui.Element, r ui.Rect, above bool, margin float32) {
	c := ui.Current()
	// The anchor rect is a build-time reading too: the float lives for
	// the interaction that opened it, so the window size is read once here.
	size := c.Size().Peek()
	winW, winH := size.Width, size.Height
	// The shared float width, kept off the window edges.
	x := max(4, min(r.X, winW-FloatPanelW-4))
	if above {
		panel.Style(s.Attach(s.AnchorBottomStart, s.AnchorBottomStart),
			s.Left(x), s.Bottom(winH-r.Y+margin))
		return
	}
	panel.Style(s.Attach(s.AnchorTopStart, s.AnchorTopStart), s.Left(x), s.Top(r.Y))
}

// floatFocusSnap records the float input's focus at build time, since
// the exit replay cannot call elements.
type floatFocusSnap struct{ on bool }

// FloatSearch builds a float's search field, which takes the focus when
// the dialog opens.
func FloatSearch(tk tokens.Theme, sz tokens.Metrics, text *ui.Signal[string], placeholder string) (frame, in ui.Element) {
	return FloatSearchField(tk, sz, text, placeholder, true, false)
}

// FloatField is FloatSearch without the focus, for a dialog's second
// field: the first one built keeps the keyboard. grow lets the field
// take the room a row leaves, so a verb beside it keeps its seat.
func FloatField(tk tokens.Theme, sz tokens.Metrics, text *ui.Signal[string], placeholder string, grow bool) (frame, in ui.Element) {
	return FloatSearchField(tk, sz, text, placeholder, false, grow)
}

// FloatFocusField is FloatField with the open-time focus: a dialog's
// first field when a verb row sits beside it.
func FloatFocusField(tk tokens.Theme, sz tokens.Metrics, text *ui.Signal[string], placeholder string, grow bool) (frame, in ui.Element) {
	return FloatSearchField(tk, sz, text, placeholder, true, grow)
}

// FloatSearchField builds the shared float input at the caller's focus
// and growth choice.
func FloatSearchField(tk tokens.Theme, sz tokens.Metrics, text *ui.Signal[string], placeholder string, focus, grow bool) (frame, in ui.Element) {
	snap := &floatFocusSnap{}
	frame = ui.Column().Style(s.Radius(sz.StatusRadius), s.Height(sz.FloatRowH), s.NoShrink(true))
	if grow {
		frame = frame.Style(s.Grow(1), s.MinWidth(0))
	} else {
		frame = frame.Style(s.Width(s.Fill))
	}
	frame.Draw(func(p *ui.Painter, r ui.Rect) {
		// The float search is a fill; focus adds the accent stroke.
		p.FillRadii(r, UniformCorners(sz.StatusRadius), tk.Sunken)
		if snap.on {
			p.Border(r, tk.AccentBorder, sz.HairlineW, sz.StatusRadius)
		}
	})
	frame.Children(func() {
		in = ui.TextInput(text).Placeholder(i18n.T(placeholder)).Label(i18n.T(placeholder)).
			Style(s.Width(s.Fill), s.Height(sz.FloatRowH), s.Radius(sz.StatusRadius), s.Background(tk.Sunken), s.BorderWidth(0))
		if focus {
			in = in.AutoFocus()
		}
		snap.on = in.Focused()
	})
	return frame, in
}

// CapsTitle renders a float's section head in small caps.
func CapsTitle(tk tokens.Theme, sz tokens.Metrics, title string) {
	i18n.Text(strings.ToUpper(i18n.T(title))).Style(
		s.FontSize(sz.FloatCaps), s.FontWeight(600), s.LetterSpacing(0.10*sz.FloatCaps),
		s.TextColor(tk.Faint), s.NoShrink(true), s.MaxLines(1), s.Margin(0, 0, 0, sz.Gap))
}

// UniformCorners is one radius on all four corners, as painters take it.
func UniformCorners(r float32) [4]float32 { return [4]float32{r, r, r, r} }
