package settings

import (
	"fmt"
	"testing"

	"github.com/antgroup/hugescm/internal/serow/tokens"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestSelectFieldVirtualizesLongOptions pins the settings drop-down on
// mygo's virtualized option list: a long list opens with only the rows
// in view, caps at SelectRows, scrolls, and picks a visible option.
func TestSelectFieldVirtualizesLongOptions(t *testing.T) {
	options := make([]string, 60)
	for i := range options {
		options[i] = fmt.Sprintf("Option %02d", i)
	}
	cur := ui.NewSignal(options[0])
	ch := Chrome{
		Theme: tokens.Theme{
			Surface: s.Hex("#FFFFFF"), Sunken: s.Hex("#EEF2F6"), Sunken2: s.Hex("#E5EBF1"),
			Ink: s.Hex("#1A2028"), Muted: s.Hex("#5C6876"), HairlineStrong: s.Hex("#AEB9C6"),
			Hairline: s.Hex("#D5DCE4"), AccentBorder: s.Hex("#0E7F8E"), BlockEdge: s.Hex("#D5DCE4"),
		},
		Metrics: tokens.Metrics{
			RowH: 32, BodySize: 13, XS: 4, Gap: 8, HairlineW: 1,
			FloatRadius: 8, RadiusS: 4, Icon: 16,
		},
	}
	tr := ui.NewTester(func() {
		ui.Column().Style(s.Width(320), s.Padding(20)).Children(func() {
			selectField(ch, "Pick", options, cur, nil)
		})
	}, 400, 400)
	tr.Frame()
	if err := tr.Click("Pick"); err != nil {
		t.Fatalf("open the select: %v", err)
	}
	tr.Frame()
	if !tr.HasText("Option 00") {
		t.Fatalf("the chosen option did not show: %v", tr.Texts())
	}
	if tr.HasText("Option 59") {
		t.Fatalf("the last option mounted though the popup shows only %d rows", SelectRows)
	}
	if err := tr.Click("Option 03"); err != nil {
		t.Fatalf("pick an option: %v", err)
	}
	tr.Frame()
	if cur.Peek() != options[3] {
		t.Fatalf("chosen option = %q, want %q", cur.Peek(), options[3])
	}
	if u := tr.Untracked(); len(u) > 0 {
		t.Errorf("the select reads signals outside a binding: %v", u)
	}
}

// TestNumberRowStepsAndApplies pins the free numeric rows on mygo's
// NumberInput: the step buttons and keys change the bound value between
// its bounds.
func TestNumberRowStepsAndApplies(t *testing.T) {
	var applied []float64
	ch := Chrome{
		Theme: tokens.Theme{
			Surface: s.Hex("#FFFFFF"), Sunken: s.Hex("#EEF2F6"), Sunken2: s.Hex("#E5EBF1"),
			Ink: s.Hex("#1A2028"), Muted: s.Hex("#5C6876"), Hairline: s.Hex("#D5DCE4"),
			HairlineStrong: s.Hex("#AEB9C6"), AccentBorder: s.Hex("#0E7F8E"), BlockEdge: s.Hex("#D5DCE4"),
		},
		Metrics: tokens.Metrics{
			RowH: 32, BodySize: 13, XS: 4, Gap: 8, HairlineW: 1, ControlRadius: 6,
			FloatRadius: 8, RadiusS: 4, Icon: 16,
		},
	}
	tr := ui.NewTester(func() {
		ui.Column().Style(s.Width(360), s.Padding(20)).Children(func() {
			numberRow(ch, "Size", "Size value", 13, 10, 17, 1, func(v float64) {
				applied = append(applied, v)
			})
		})
	}, 360, 80)
	tr.Frame()
	if err := tr.Click("Increase"); err != nil {
		t.Fatalf("step up: %v", err)
	}
	if len(applied) != 1 || applied[0] != 14 {
		t.Fatalf("applied after + = %v, want [14]", applied)
	}
	r, ok := tr.Find("Size value")
	if !ok {
		t.Fatal("no size field")
	}
	tr.ClickAt(ui.Point{X: r.X + 40, Y: r.Y + r.H/2})
	tr.Key(0, ui.KeyDown)
	if len(applied) != 2 || applied[1] != 13 {
		t.Fatalf("applied after Down = %v, want [14 13]", applied)
	}
	if u := tr.Untracked(); len(u) > 0 {
		t.Errorf("the row reads signals outside a binding: %v", u)
	}
}

// TestUISizeRowWalksLadder pins the HIG ladder row: the arrows walk the
// rungs (13 → 15 → 17) without needing a page rebuild between clicks.
func TestUISizeRowWalksLadder(t *testing.T) {
	var got []int
	ch := Chrome{
		Theme: tokens.Theme{
			Surface: s.Hex("#FFFFFF"), Sunken: s.Hex("#EEF2F6"), Sunken2: s.Hex("#E5EBF1"),
			Ink: s.Hex("#1A2028"), Muted: s.Hex("#5C6876"), Faint: s.Hex("#66717E"),
			Hairline: s.Hex("#D5DCE4"), HairlineStrong: s.Hex("#AEB9C6"), AccentBorder: s.Hex("#0E7F8E"),
		},
		Metrics: tokens.Metrics{
			RowH: 32, BodySize: 13, XS: 4, Gap: 8, HairlineW: 1, ControlRadius: 6,
			FloatRadius: 8, RadiusS: 4, Icon: 16,
		},
	}
	h := &Host{
		Values:     Values{UISize: 13},
		Verbs:      Verbs{SetUISize: func(v int) { got = append(got, v) }},
		UISizeText: &Stepper{},
	}
	tr := ui.NewTester(func() {
		ui.Column().Style(s.Width(360), s.Padding(20)).Children(func() {
			uiSizeRow(ch, h)
		})
	}, 360, 80)
	tr.Frame()
	for range 2 {
		if err := tr.Click("Increase UI size value"); err != nil {
			t.Fatalf("step up: %v", err)
		}
	}
	if len(got) != 2 || got[0] != 15 || got[1] != 17 {
		t.Fatalf("applied after ++ = %v, want [15 17]", got)
	}
	if err := tr.Click("Decrease UI size value"); err != nil {
		t.Fatalf("step down: %v", err)
	}
	if len(got) != 3 || got[2] != 15 {
		t.Fatalf("applied after − = %v, want [15 17 15]", got)
	}
	if u := tr.Untracked(); len(u) > 0 {
		t.Errorf("the ladder reads signals outside a binding: %v", u)
	}
}
