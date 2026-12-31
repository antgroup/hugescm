package term

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords"
	s "github.com/egoist/mygo/style"
)

func TestSpecialColorCursorAndBellOverrides(t *testing.T) {
	tv := &View{Theme: ThemeByName("default")}
	tv.Theme.CursorAccent = s.RGB(1, 2, 3)
	tv.chrome.AccentBorder = s.RGB(4, 5, 6)

	if got := tv.CursorTextColor(); got != tv.Theme.CursorAccent {
		t.Fatalf("default cursor text = %+v, want CursorAccent", got)
	}
	if got := tv.BellColor(); got != tv.chrome.AccentBorder {
		t.Fatalf("default bell = %+v, want AccentBorder", got)
	}

	tv.ApplySpecialColor(vt.SpecialColorAction{
		Kind:  crosswords.SpecialCursorText,
		Set:   true,
		Color: vt.ColorRGB{R: 0x11, G: 0x22, B: 0x33},
	})
	tv.ApplySpecialColor(vt.SpecialColorAction{
		Kind:  crosswords.SpecialVisualBell,
		Set:   true,
		Color: vt.ColorRGB{R: 0x44, G: 0x55, B: 0x66},
	})
	if got := tv.CursorTextColor(); got.R != 0x11 || got.G != 0x22 || got.B != 0x33 {
		t.Fatalf("cursor text override = %+v, want 11/22/33", got)
	}
	if got := tv.BellColor(); got.R != 0x44 || got.G != 0x55 || got.B != 0x66 {
		t.Fatalf("bell override = %+v, want 44/55/66", got)
	}
	if got := tv.specialColorResolver(crosswords.SpecialVisualBell); got == nil || *got != (crosswords.ColorRGB{R: 0x44, G: 0x55, B: 0x66}) {
		t.Fatalf("visual bell resolver = %+v", got)
	}

	tv.ApplySpecialColor(vt.SpecialColorAction{Kind: crosswords.SpecialCursorText})
	tv.ApplySpecialColor(vt.SpecialColorAction{Kind: crosswords.SpecialVisualBell})
	if got := tv.CursorTextColor(); got != tv.Theme.CursorAccent {
		t.Fatalf("cursor text reset = %+v, want CursorAccent", got)
	}
	if got := tv.BellColor(); got != tv.chrome.AccentBorder {
		t.Fatalf("bell reset = %+v, want AccentBorder", got)
	}
}
