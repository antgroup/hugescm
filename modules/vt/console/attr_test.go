package console

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// modeled is the attr facet set StyleOf/ProjectAttr round-trip.
const modeled = fgAll | bgAll | CommonLvbReverseVideo | CommonLvbUnderscore

// Every modeled facet survives a style round-trip regardless of the color defaults.
func TestAttrStyleRoundTrip(t *testing.T) {
	for _, def := range []Attr{0, 0x07, 0x70, 0xF0} {
		for a := 0; a <= 0xFFFF; a++ {
			got := ProjectAttr(StyleOf(Attr(a), def), def)
			if want := Attr(a) & modeled; got != want {
				t.Fatalf("default %#04x attr %#04x: round-trip = %#04x, want %#04x", def, a, got, want)
			}
		}
	}
}

// Non-color default facets survive when the style leaves colors at default.
func TestProjectAttrKeepsDefaultFacets(t *testing.T) {
	const def = Attr(0x0F00) // LVB gridline bits, outside the modeled color/facet set
	if got := ProjectAttr(grid.Style{}, def); got != def {
		t.Fatalf("zero style = %#04x, want default %#04x", got, def)
	}
}

func TestStyleOf(t *testing.T) {
	tests := []struct {
		name string
		attr Attr
		want grid.Style
	}{
		{
			name: "fg red bg bright green",
			attr: ForegroundRed | BackgroundGreen | BackgroundIntensity,
			want: grid.Style{
				FG: grid.Color{Kind: grid.ColorIndexed, Index: 1},
				BG: grid.Color{Kind: grid.ColorIndexed, Index: 10},
			},
		},
		{
			name: "fg intensity is bold, not a bright index",
			attr: ForegroundBlue | ForegroundIntensity,
			want: grid.Style{
				FG:    grid.Color{Kind: grid.ColorIndexed, Index: 4},
				Flags: grid.FlagBold,
			},
		},
		{
			name: "reverse",
			attr: CommonLvbReverseVideo,
			want: grid.Style{Flags: grid.FlagInverse},
		},
		{
			name: "underline",
			attr: CommonLvbUnderscore,
			want: grid.Style{Flags: grid.FlagUnderline},
		},
		{
			name: "default is zero",
			attr: 0,
			want: grid.Style{},
		},
	}
	for _, tc := range tests {
		if got := StyleOf(tc.attr, 0); got != tc.want {
			t.Errorf("%s: StyleOf(%#04x) = %+v, want %+v", tc.name, tc.attr, got, tc.want)
		}
	}
}

func TestProjectAttrColors(t *testing.T) {
	tests := []struct {
		name  string
		style grid.Style
		want  Attr
	}{
		{
			name:  "named ansi passes through",
			style: grid.Style{FG: grid.Color{Kind: grid.ColorNamed, Named: grid.NamedLightRed}},
			want:  ForegroundIntensity | ForegroundRed,
		},
		{
			name:  "truecolor snaps to the nearest legacy slot",
			style: grid.Style{FG: grid.Color{Kind: grid.ColorSpec, R: 0xFF, G: 0, B: 0}},
			want:  ForegroundIntensity | ForegroundRed,
		},
		{
			name:  "256-index snaps to the nearest legacy slot",
			style: grid.Style{BG: grid.Color{Kind: grid.ColorIndexed, Index: 196}},
			want:  BackgroundIntensity | BackgroundRed,
		},
		{
			name:  "theme-only named color falls back to the default",
			style: grid.Style{FG: grid.Color{Kind: grid.ColorNamed, Named: grid.NamedForeground}},
			want:  0,
		},
	}
	for _, tc := range tests {
		if got := ProjectAttr(tc.style, 0); got != tc.want {
			t.Errorf("%s: ProjectAttr = %#04x, want %#04x", tc.name, got, tc.want)
		}
	}
}
