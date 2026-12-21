package config

import "testing"

// TestDefault pins the shipped baseline.
func TestDefault(t *testing.T) {
	c := Default()
	if c.Terminal.Cursor != "beam" || c.Terminal.Theme != "default" ||
		c.Terminal.FontSize != DefaultFontPt || c.Terminal.Scrollback != DefaultScrollback ||
		c.Appearance.Zoom != DefaultZoomPct ||
		c.Appearance.UISize != DefaultUIPt || c.Appearance.CodeSize != DefaultCodePt ||
		!c.Appearance.ProcessReadout || c.Appearance.Minimap {
		t.Fatalf("defaults = %+v", c)
	}
}

// TestNormalizeClamps pins the vocabulary clamps.
func TestNormalizeClamps(t *testing.T) {
	c := Default()
	c.Terminal.Cursor = "wobbly"
	c.Terminal.Theme = "nope"
	c.Terminal.FontSize = 99
	c.Terminal.LineHeight = 9
	c.Terminal.Scrollback = -5
	c.Terminal.CWD = "ROOT"
	Normalize(&c)
	if c.Terminal.Cursor != "beam" || c.Terminal.Theme != "default" {
		t.Errorf("words = %q/%q", c.Terminal.Cursor, c.Terminal.Theme)
	}
	if c.Terminal.FontSize != DefaultFontPt || c.Terminal.LineHeight != 1 || c.Terminal.Scrollback != DefaultScrollback {
		t.Errorf("numbers = %v/%v/%v", c.Terminal.FontSize, c.Terminal.LineHeight, c.Terminal.Scrollback)
	}
	if c.Terminal.CWD != "" {
		t.Errorf("cwd = %q, want the repo default", c.Terminal.CWD)
	}
}

// TestClampRanges pins the numeric bounds.
func TestClampRanges(t *testing.T) {
	if ClampFontPt(99) != DefaultFontPt || ClampFontPt(9) != 9 {
		t.Errorf("font size clamps failed")
	}
	if ClampLineHeight(9) != 1 || ClampLineHeight(1.5) != 1.5 {
		t.Errorf("line height clamps failed")
	}
	if ClampScrollback(-1) != DefaultScrollback || ClampScrollback(0) != 0 || ClampScrollback(MaxScrollback+1) != MaxScrollback {
		t.Errorf("scrollback clamps failed")
	}
	if ClampZoom(0) != DefaultZoomPct || ClampZoom(50) != MinZoomPct || ClampZoom(999) != MaxZoomPct {
		t.Errorf("zoom clamps failed")
	}
}

// TestNormalizeLanguage pins the language vocabulary.
func TestNormalizeLanguage(t *testing.T) {
	for in, want := range map[string]string{
		"": "auto", "auto": "auto", "system": "auto", "nonsense": "auto",
		"en": "en", "EN-US": "en", "english": "en",
		"zh": "zh-CN", "zh-CN": "zh-CN", "zh-Hans": "zh-CN", "chinese": "zh-CN",
	} {
		if got := NormalizeLanguage(in); got != want {
			t.Errorf("NormalizeLanguage(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestSizeLadder pins the snap and the step: nearest rung, ties up, the
// ends hold; the code range clamps freely.
func TestSizeLadder(t *testing.T) {
	for in, want := range map[UIPt]UIPt{0: DefaultUIPt, 9: 10, 13: 13, 14: 15, 16: 17, 18: 17} {
		if got := ClampUIPt(in); got != want {
			t.Errorf("ClampUIPt(%v) = %v, want %v", in, got, want)
		}
	}
	for _, s := range []struct {
		from UIPt
		dir  int
		want UIPt
	}{{10, -1, 10}, {13, 1, 15}, {15, -1, 13}, {17, 1, 17}} {
		if got := StepUIPt(s.from, s.dir); got != s.want {
			t.Errorf("StepUIPt(%v, %d) = %v, want %v", s.from, s.dir, got, s.want)
		}
	}
	for in, want := range map[CodePt]CodePt{0: DefaultCodePt, 7: 8, 14: 14, 40: 32} {
		if got := ClampCodePt(in); got != want {
			t.Errorf("ClampCodePt(%v) = %v, want %v", in, got, want)
		}
	}
}
