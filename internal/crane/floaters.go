package crane

import (
	"strings"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/egoist/mygo/ui"
)

// ---- floating dialog primitives ----

// floatPlace puts a dialog panel at the anchor's last-frame rect without
// making it the anchor's popover. mygo scopes an attached popover by its
// anchor's dialog scope, so a dialog panel attached to a page anchor
// leaves the dialog's scope — and its AutoFocus is cleared with it, the
// keyboard never reaching the filter. The dialog backdrop is the full
// window, so Attach plus insets place the panel in window coordinates
// and the dialog keeps its focus scope. above grows the panel upward
// from the anchor with margin air between them.
func floatPlace(c *ui.Context, panel, anchor ui.Element, above bool, margin float32) {
	r := anchor.Bounds()
	winW, winH := c.Size()
	// The shared float width, kept off the window edges.
	x := max(4, min(r.X, winW-floatPanelW-4))
	if above {
		panel.Attach(ui.AnchorBottomStart, ui.AnchorBottomStart).
			Left(x).Bottom(winH - r.Y + margin)
		return
	}
	panel.Attach(ui.AnchorTopStart, ui.AnchorTopStart).Left(x).Top(r.Y)
}

// floatShell is the shared float anatomy: card plate, shadow and a
// hairline edge. The gap to the trigger belongs in floatPlace, not on
// this shell (a margin here only pads the panel's inside).
func floatShell(c *ui.Context, tk theme, sz metrics, name string) ui.Element {
	el := ui.Column(c).Role(ui.RolePopup).Label(name).
		Background(tk.Surface).
		BorderWidth(sz.HairlineW).BorderColor(tk.HairlineStrong).
		Radius(sz.FloatRadius).Padding(sz.Mid).
		// Clip the plate so rounded overlays scissor their children.
		Clip()
		// No mount fade: overlay panels must follow their content every frame.
	return chrome.FloatShadow(el, c.Theme().Dark)
}

// floatFocusSnap records the float input's focus at build time, since
// the exit replay cannot call elements.
type floatFocusSnap struct{ on bool }

// floatSearch builds a float's search field, which takes the focus when
// the dialog opens.
func floatSearch(c *ui.Context, tk theme, sz metrics, text *string, placeholder string) (frame, in ui.Element) {
	return floatSearchField(c, tk, sz, text, placeholder, true, false)
}

// floatField is floatSearch without the focus, for a dialog's second
// field: the first one built keeps the keyboard. grow lets the field
// take the room a row leaves, so a verb beside it keeps its seat.
func floatField(c *ui.Context, tk theme, sz metrics, text *string, placeholder string, grow bool) (frame, in ui.Element) {
	return floatSearchField(c, tk, sz, text, placeholder, false, grow)
}

func floatSearchField(c *ui.Context, tk theme, sz metrics, text *string, placeholder string, focus, grow bool) (frame, in ui.Element) {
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
		in = ui.TextInput(c, text).Label(placeholder).Placeholder(placeholder).
			Fill().Height(sz.FloatRowH).Radius(sz.StatusRadius).
			Background(tk.Sunken).BorderWidth(0)
		if focus {
			in = in.AutoFocus()
		}
		snap.on = in.Focused()
	})
	return frame, in
}

// capsTitle renders a float's section head in small caps.
func capsTitle(c *ui.Context, tk theme, sz metrics, title string) {
	ui.Text(c, strings.ToUpper(title)).FontSize(sz.FloatCaps).
		FontWeight(600).LetterSpacing(0.10*sz.FloatCaps).
		TextColor(tk.Faint).Shrink(0).MaxLines(1).
		Margin(0, 0, 0, sz.Gap)
}

// floatPanelW is the shared width of all three floats.
const floatPanelW float32 = 560

// floatFilter keeps rows whose text matches the query as a subsequence.
func floatFilter(rows []string, query string) []string {
	query = strings.TrimSpace(query)
	if query == "" {
		return rows
	}
	kept := make([]string, 0, len(rows))
	for _, r := range rows {
		if fuzzyMatch(r, query) != nil {
			kept = append(kept, r)
		}
	}
	return kept
}
