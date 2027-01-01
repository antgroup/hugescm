package terminal

import (
	"testing"

	"github.com/antgroup/hugescm/internal/serow/tokens"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestSplitPaneHeadMatchesTerminalPaper pins the pane head to the shell's
// paper: the focused head no longer paints a lighter band than the canvas.
func TestSplitPaneHeadMatchesTerminalPaper(t *testing.T) {
	paper := s.Hex("#123456")
	ink := s.Hex("#ffffff")
	sz := tokens.Metrics{HeadBtn: 22, Icon: 16, BodySize: 13, XS: 4, SectionPad: 8, HairlineW: 1, SheetRadius: 8}
	ch := Chrome{Theme: tokens.Theme{Dark: true, Surface: s.Hex("#000000"), Ink: ink, Muted: ink, Faint: ink, AccentText: ink}, Metrics: sz}
	tr := ui.NewTester(func() {
		SplitPane(ch, PaneHost{
			ID: 1, Name: "sh", Paper: paper, Ink: ink, Focused: true,
			Body: func() { ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(paper)) },
		})
	}, 400, 200)
	tr.Frame()
	tr.Frame()
	img := tr.Image()
	// A blank seat in the head, between the identity row and the verbs.
	px := img.RGBAAt(200, int(sz.HeadBtn/2))
	want := paper
	if px.R != uint8(want.R) || px.G != uint8(want.G) || px.B != uint8(want.B) {
		t.Errorf("head pixel = #%02x%02x%02x, want paper #%02x%02x%02x", px.R, px.G, px.B, uint8(want.R), uint8(want.G), uint8(want.B))
	}
}
