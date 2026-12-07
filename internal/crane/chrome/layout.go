package chrome

// layout.go — the shared content-card shell, card head and editor face
// wrappers.

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/tokens"
)

// FaceBody hosts an editor face on the content plane with breathing.
func FaceBody(c *ui.Context, sz tokens.Metrics, body func()) ui.Element {
	return ui.Column(c).FillWidth().Padding(sz.XS, sz.Pad, 0, 0).Children(body)
}

// FaceBodyClipped clips a canvas wrapper at the card radius so its square
// child cannot overpaint the card's corners.
func FaceBodyClipped(c *ui.Context, sz tokens.Metrics, body func()) ui.Element {
	return FaceBody(c, sz, body).Radius(sz.BlockRadius).Clip()
}

// BlockShell builds a resident content card.
func BlockShell(c *ui.Context, tk tokens.Theme, sz tokens.Metrics, name string) ui.Element {
	// A resident card is a plane: a rim and a face, no shadow. The clip
	// rounds the children to the same arc: a face that paints its own
	// paper to the edges must not square the card's corners.
	return ui.Column(c).Label(name).
		Background(tk.Surface).
		BorderWidth(sz.HairlineW).BorderColor(tk.BlockEdge).
		Radius(sz.CardRadius).Clip()
}

// CardHead paints a detail card's head row and its separator.
// The actions closure receives the head element for intent-based reveal.
func CardHead(c *ui.Context, monoFont string, tk tokens.Theme, sz tokens.Metrics, caps, id string, actions func(head ui.Element)) {
	head := ui.Row(c).Height(sz.CardHead).Shrink(0).FillWidth().AlignItems(ui.Center).
		Label(i18n.T("card head ")+strings.ToUpper(i18n.T(caps))).
		Padding(0, sz.CardHeadRight, 0, sz.CardHeadLeft).Gap(sz.Gap)
	head.Children(func() {
		i18n.Text(c, strings.ToUpper(i18n.T(caps))).FontSize(sz.CardCaps).FontWeight(600).
			LetterSpacing(0.10 * sz.CardCaps).TextColor(tk.Muted).Shrink(0)
		if id != "" {
			i18n.Text(c, id).Font(monoFont).FontSize(sz.CardMeta).TextColor(tk.Faint).
				Shrink(1).MaxLines(1).MinWidth(0)
		}
		ui.Spacer(c).Grow(1)
		if actions != nil {
			actions(head)
		}
	})
	ui.Box(c).Height(sz.HairlineW).Shrink(0).FillWidth().Background(tk.Hairline)
}

// GhostIconBtn is the card head's ghost icon action.
func GhostIconBtn(c *ui.Context, tk tokens.Theme, sz tokens.Metrics, key, label, icon string, fn func()) {
	b := ui.ButtonBase(c.Key(key)).Size(sz.CardGhost, sz.CardGhost).Shrink(0).
		Center().Radius(sz.RadiusS).Label(label)
	b.Background(HoverFace(b, b.Hovered(), tk))
	b.Children(func() { IconEl(c, icon, sz.Icon, tk.Muted) })
	if b.Clicked() {
		fn()
	}
}

// InputFace is the shared input plate: a sunken fill, and an accent stroke
// when the caller's field is focused.
func InputFace(c *ui.Context, focused func() bool, tk tokens.Theme, sz tokens.Metrics) ui.Element {
	el := ui.Column(c).FillWidth().Radius(sz.RadiusS)
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		// At rest the sunken fill alone marks an input; focus adds the stroke.
		p.FillRadii(r, uniCorners(sz.RadiusS), tk.Sunken)
		if focused() {
			p.Stroke(r, tk.AccentBorder, sz.RadiusS, sz.HairlineW)
		}
	})
	return el
}

// FloatShell is the shared float anatomy: card plate, shadow and a
// hairline edge. The gap to a trigger belongs to placement, not here.
func FloatShell(c *ui.Context, tk tokens.Theme, sz tokens.Metrics, name string) ui.Element {
	return FloatShadow(ui.Column(c).Role(ui.RolePopup).Label(name).
		Background(tk.Surface).
		BorderWidth(sz.HairlineW).BorderColor(tk.HairlineStrong).
		Radius(sz.FloatRadius).Padding(sz.Mid).
		// Clip the plate so rounded overlays scissor their children.
		Clip(), c.Theme().Dark)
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
func FloatPlace(c *ui.Context, panel, anchor ui.Element, above bool, margin float32) {
	r := anchor.Bounds()
	winW, winH := c.Size()
	// The shared float width, kept off the window edges.
	x := max(4, min(r.X, winW-FloatPanelW-4))
	if above {
		panel.Attach(ui.AnchorBottomStart, ui.AnchorBottomStart).
			Left(x).Bottom(winH - r.Y + margin)
		return
	}
	panel.Attach(ui.AnchorTopStart, ui.AnchorTopStart).Left(x).Top(r.Y)
}

// floatFocusSnap records the float input's focus at build time, since
// the exit replay cannot call elements.
type floatFocusSnap struct{ on bool }

// FloatSearch builds a float's search field, which takes the focus when
// the dialog opens.
func FloatSearch(c *ui.Context, tk tokens.Theme, sz tokens.Metrics, text *string, placeholder string) (frame, in ui.Element) {
	return FloatSearchField(c, tk, sz, text, placeholder, true, false)
}

// FloatField is FloatSearch without the focus, for a dialog's second
// field: the first one built keeps the keyboard. grow lets the field
// take the room a row leaves, so a verb beside it keeps its seat.
func FloatField(c *ui.Context, tk tokens.Theme, sz tokens.Metrics, text *string, placeholder string, grow bool) (frame, in ui.Element) {
	return FloatSearchField(c, tk, sz, text, placeholder, false, grow)
}

// FloatSearchField builds the shared float input at the caller's focus
// and growth choice.
func FloatSearchField(c *ui.Context, tk tokens.Theme, sz tokens.Metrics, text *string, placeholder string, focus, grow bool) (frame, in ui.Element) {
	snap := &floatFocusSnap{}
	frame = ui.Column(c).Radius(sz.StatusRadius).Height(sz.FloatRowH).Shrink(0)
	if grow {
		frame = frame.Grow(1).MinWidth(0)
	} else {
		frame = frame.FillWidth()
	}
	frame.Draw(func(p *ui.Painter, r ui.Rect) {
		// The float search is a fill; focus adds the accent stroke.
		p.FillRadii(r, uniCorners(sz.StatusRadius), tk.Sunken)
		if snap.on {
			p.Stroke(r, tk.AccentBorder, sz.StatusRadius, sz.HairlineW)
		}
	})
	frame.Children(func() {
		in = ui.TextInput(c, text).Label(i18n.T(placeholder)).Placeholder(i18n.T(placeholder)).
			Fill().Height(sz.FloatRowH).Radius(sz.StatusRadius).
			Background(tk.Sunken).BorderWidth(0)
		if focus {
			in = in.AutoFocus()
		}
		snap.on = in.Focused()
	})
	return frame, in
}

// CapsTitle renders a float's section head in small caps.
func CapsTitle(c *ui.Context, tk tokens.Theme, sz tokens.Metrics, title string) {
	i18n.Text(c, strings.ToUpper(i18n.T(title))).FontSize(sz.FloatCaps).
		FontWeight(600).LetterSpacing(0.10*sz.FloatCaps).
		TextColor(tk.Faint).Shrink(0).MaxLines(1).
		Margin(0, 0, 0, sz.Gap)
}

func uniCorners(r float32) [4]float32 { return [4]float32{r, r, r, r} }
