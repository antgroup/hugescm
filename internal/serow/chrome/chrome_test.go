package chrome

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/internal/serow/tokens"
	"github.com/egoist/mygo/ui"
)

func TestTabBandGeometry(t *testing.T) {
	sz := tokens.Metrics{Strip: 24, HairlineW: 1}
	cases := []struct {
		barH             float32
		row, band, slack float32
	}{
		{0, 24, TabTrackH + 8, 4},
		{10, 24, TabTrackH + 8, 4},
		{40, 39, 40, 4},
		{60, 59, 59, 13.5},
	}
	for _, tc := range cases {
		if got := StripRowHeight(sz, tc.barH); got != tc.row {
			t.Errorf("StripRowHeight(barH=%v) = %v, want %v", tc.barH, got, tc.row)
		}
		if got := TabBandHeight(sz, tc.barH); got != tc.band {
			t.Errorf("TabBandHeight(barH=%v) = %v, want %v", tc.barH, got, tc.band)
		}
		if got := TabBandSlack(sz, tc.barH); got != tc.slack {
			t.Errorf("TabBandSlack(barH=%v) = %v, want %v", tc.barH, got, tc.slack)
		}
	}
}

type fakeMeasurer struct{ perRune float32 }

func (m fakeMeasurer) MeasureText(width float32, spans ...ui.Span) (float32, float32) {
	if len(spans) == 0 {
		return 0, 0
	}
	return float32(len([]rune(spans[0].Text))) * m.perRune, 12
}

func TestFitLabel(t *testing.T) {
	m := fakeMeasurer{perRune: 10}
	if got := FitLabel(m, "abc", 12, 0); got != "" {
		t.Errorf("zero width = %q, want empty", got)
	}
	if got := FitLabel(m, "abc", 12, -5); got != "" {
		t.Errorf("negative width = %q, want empty", got)
	}
	if got := FitLabel(m, "abc", 12, 30); got != "abc" {
		t.Errorf("exact fit = %q, want abc", got)
	}
	if got := FitLabel(m, "abcdef", 12, 35); got != "ab…" {
		t.Errorf("fitted = %q, want ab…", got)
	}
	if got := FitLabel(m, "abcdef", 12, 5); got != "" {
		t.Errorf("too-narrow = %q, want empty", got)
	}
	if got := FitLabel(m, "", 12, 20); got != "" {
		t.Errorf("empty label = %q", got)
	}
}

func TestUniformCorners(t *testing.T) {
	if got := UniformCorners(12); got != ([4]float32{12, 12, 12, 12}) {
		t.Errorf("UniformCorners = %v", got)
	}
}

func TestIconVault(t *testing.T) {
	names, err := fs.Glob(IconFS, "icons/*.svg")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) == 0 {
		t.Fatal("icon vault is empty")
	}
	for _, path := range names {
		name := strings.TrimSuffix(strings.TrimPrefix(path, "icons/"), ".svg")
		icon := Icon(name)
		if icon == nil {
			t.Errorf("embedded icon %q failed to parse", name)
			continue
		}
		if again := Icon(name); again != icon {
			t.Errorf("icon %q was not cached", name)
		}
	}
	if Icon("no-such-icon") != nil {
		t.Error("missing icon returned a value")
	}
}

func TestPersonaVault(t *testing.T) {
	names, err := fs.Glob(PersonaFS, "persona/*.svg")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) == 0 {
		t.Fatal("persona vault is empty")
	}
	for _, path := range names {
		name := strings.TrimSuffix(strings.TrimPrefix(path, "persona/"), ".svg")
		icon := PersonaIcon(name)
		if icon == nil {
			t.Errorf("embedded persona %q failed to parse", name)
			continue
		}
		if PersonaIcon(name) != icon {
			t.Errorf("persona %q was not cached", name)
		}
	}
	if PersonaIcon("no-such-persona") != nil {
		t.Error("missing persona returned a value")
	}
}
