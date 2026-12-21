package serow

// contrast_test.go asserts the WCAG contrast of the interface ink pairs
// (quality.md §4.3: the missing automatic contrast gate). Body copy must
// clear 4.5:1; graphic marks (washes, status dots) clear 3:1.

import (
	"math"
	"testing"

	"github.com/egoist/mygo/style"
)

// contrastRatio is WCAG 2.x's relative-luminance ratio.
func contrastRatio(a, b style.Color) float64 {
	la, lb := relativeLuminance(a), relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// relativeLuminance linearizes the sRGB channels.
func relativeLuminance(c style.Color) float64 {
	ch := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func TestTokenContrast(t *testing.T) {
	for _, dark := range []bool{true, false} {
		tk := tokens(dark)
		name := "light"
		if dark {
			name = "dark"
		}
		pairs := []struct {
			name string
			fg   style.Color
			bg   style.Color
			min  float64
		}{
			{"ink/surface", tk.Ink, tk.Surface, 4.5},
			{"ink/sunken", tk.Ink, tk.Sunken, 4.5},
			{"ink/sunken2", tk.Ink, tk.Sunken2, 4.5},
			{"muted/surface", tk.Muted, tk.Surface, 4.5},
			{"muted/sunken", tk.Muted, tk.Sunken, 4.5},
			{"faint/surface", tk.Faint, tk.Surface, 4.5},
			{"accentText/surface", tk.AccentText, tk.Surface, 4.5},
			{"accentText/sunken", tk.AccentText, tk.Sunken, 4.5},
			{"onAccent/accent", tk.OnAccent, tk.Accent, 4.5},
			{"deleText/surface", tk.DeleText, tk.Surface, 4.5},
			{"success/surface", tk.Success, tk.Surface, 3.0},
			{"deletion/surface", tk.Deletion, tk.Surface, 3.0},
		}
		for _, p := range pairs {
			got := contrastRatio(p.fg, p.bg)
			t.Logf("%s %s = %.2f:1", name, p.name, got)
			if got < p.min {
				t.Errorf("%s %s contrast = %.2f:1, want >= %.1f", name, p.name, got, p.min)
			}
		}
	}
}
