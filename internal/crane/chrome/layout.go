package chrome

// layout.go — the shared content-card shell, card head and editor face
// wrappers.

import (
	"strings"

	"github.com/egoist/mygo/ui"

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
		Label("card head "+strings.ToUpper(caps)).
		Padding(0, sz.CardHeadRight, 0, sz.CardHeadLeft).Gap(sz.Gap)
	head.Children(func() {
		ui.Text(c, strings.ToUpper(caps)).FontSize(sz.CardCaps).FontWeight(600).
			LetterSpacing(0.10 * sz.CardCaps).TextColor(tk.Muted).Shrink(0)
		if id != "" {
			ui.Text(c, id).Font(monoFont).FontSize(sz.CardMeta).TextColor(tk.Faint).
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

func uniCorners(r float32) [4]float32 { return [4]float32{r, r, r, r} }
