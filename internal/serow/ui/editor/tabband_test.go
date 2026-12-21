package editor

import (
	"fmt"
	"testing"

	"github.com/antgroup/hugescm/internal/serow/tokens"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// runeMeasurer widens each rune by a fixed step, for width tests.
type runeMeasurer float32

func (m runeMeasurer) MeasureText(_ float32, spans ...ui.Span) (float32, float32) {
	w := float32(0)
	for _, sp := range spans {
		w += float32(len([]rune(sp.Text))) * float32(m)
	}
	return w, 0
}

// TestTabChipsMeasureTheirLabels pins the chip's natural width: the file
// strip follows the name, as the workbench's tabs do, and the ceiling
// still fits the label.
func TestTabChipsMeasureTheirLabels(t *testing.T) {
	sz := tokens.Metrics{TabMin: 100, TabMax: 200, TabText: 11, TabCloseHit: 16, Small: 4, XS: 4}
	short, shortFitted := tabWidth(runeMeasurer(7), "a.md", sz)
	long, longFitted := tabWidth(runeMeasurer(7), "a-very-long-markdown-file-name.md", sz)
	if short < sz.TabMin || short > sz.TabMax || long > sz.TabMax {
		t.Errorf("chip widths = %.1f / %.1f, want within [%.0f, %.0f]",
			short, long, sz.TabMin, sz.TabMax)
	}
	if short >= long {
		t.Errorf("chip widths did not follow the labels: %.1f vs %.1f", short, long)
	}
	if shortFitted != "a.md" || longFitted == "" {
		t.Errorf("fitted labels = %q / %q, want the short as is and the long clipped",
			shortFitted, longFitted)
	}
}

// TestTabBandRoomFollowsWindowResize pins the band's width binding: the
// row narrows with the window without a page rebuild, so a resize keeps
// the new-file button on screen.
func TestTabBandRoomFollowsWindowResize(t *testing.T) {
	sz := tokens.Metrics{
		Strip: 48, HairlineW: 1, TabMin: 100, TabMax: 200, TabText: 11,
		TabCloseHit: 16, Small: 4, XS: 4, Gap: 8, Pad: 12, TitlePad: 12,
		HeadBtn: 28, RadiusS: 6, Icon: 16, MonoSize: 8,
	}
	tabs := make([]Tab, 20)
	for i := range tabs {
		tabs[i] = Tab{Ident: fmt.Sprint(i), Label: fmt.Sprintf("file-%02d-with-a-long-name.md", i)}
	}
	active, reveal := 0, 0
	host := Host{Tabs: tabs, Active: &active, Scroll: ui.NewScrollState(), Reveal: &reveal}
	tr := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			TabBand(Chrome{Metrics: sz}, host)
		})
	}, float32(900), float32(60))
	frames := func(n int) {
		for range n {
			tr.Frame()
		}
	}
	plusX := func() float32 {
		r, ok := tr.Find("New file")
		if !ok {
			t.Fatalf("no new-file button: %v", tr.Texts())
		}
		return r.X
	}
	frames(3)
	if u := tr.Untracked(); len(u) > 0 {
		t.Errorf("the band reads signals outside a binding: %v", u)
	}
	wide := plusX()
	tr.Resize(500, 60)
	frames(3)
	narrow := plusX()
	if narrow >= wide {
		t.Errorf("the band kept its width across a resize: plus at %.1f, then %.1f", wide, narrow)
	}
}
