package settings

import (
	"testing"

	"github.com/antgroup/hugescm/internal/config"
)

// TestLanguageWords round-trips the three language handles.
func TestLanguageWords(t *testing.T) {
	cases := []struct{ word, display string }{
		{"", "System default"},
		{"auto", "System default"},
		{"en", "English"},
		{"zh-CN", "简体中文"},
	}
	for _, tc := range cases {
		if got := languageDisplay(tc.word); got != tc.display {
			t.Errorf("languageDisplay(%q) = %q, want %q", tc.word, got, tc.display)
		}
	}
	for _, tc := range []struct{ display, word string }{
		{"System default", "auto"},
		{"English", "en"},
		{"简体中文", "zh-CN"},
	} {
		if got := languageWord(tc.display); got != tc.word {
			t.Errorf("languageWord(%q) = %q, want %q", tc.display, got, tc.word)
		}
	}
}

// TestCwdWords round-trips the startup-dir vocabulary and its literals.
func TestCwdWords(t *testing.T) {
	if got := cwdDisplay(""); got != "Repository root" {
		t.Errorf("cwdDisplay(empty) = %q", got)
	}
	if got := cwdWord("Home directory"); got != "home" {
		t.Errorf("cwdWord(home) = %q", got)
	}
	if got := cwdWord("/tmp/scratch"); got != "/tmp/scratch" {
		t.Errorf("cwdWord(literal) = %q", got)
	}
	opts := cwdOptions("/tmp/scratch")
	if opts[len(opts)-1] != "/tmp/scratch" {
		t.Errorf("cwdOptions lost the current literal: %v", opts)
	}
}

// TestBoldColorWords pins the Auto/bright/Custom mapping and its seed.
func TestBoldColorWords(t *testing.T) {
	if got := boldColorDisplay(""); got != "Auto" {
		t.Errorf("boldColorDisplay(empty) = %q", got)
	}
	if got := boldColorWord("Custom", ""); got != "#FFCC00" {
		t.Errorf("boldColorWord(Custom, empty) = %q, want the seed", got)
	}
	if got := boldColorWord("Custom", "#abcdef"); got != "#abcdef" {
		t.Errorf("boldColorWord(Custom, hex) = %q", got)
	}
}

// TestScrollbackWords round-trips the presets.
func TestScrollbackWords(t *testing.T) {
	if got := scrollbackDisplay(0); got != "Unlimited" {
		t.Errorf("scrollbackDisplay(0) = %q", got)
	}
	if got := scrollbackWord("Unlimited"); got != 0 {
		t.Errorf("scrollbackWord(Unlimited) = %d", got)
	}
	if got := scrollbackWord("bogus"); got != config.DefaultScrollback {
		t.Errorf("scrollbackWord(bogus) = %d, want the default", got)
	}
	if opts := scrollbackOptions(1234); opts[len(opts)-1] != "1234" {
		t.Errorf("scrollbackOptions lost the custom value: %v", opts)
	}
}

// TestFontOptionsWith keeps the stored family visible when the platform
// list no longer carries it.
func TestFontOptionsWith(t *testing.T) {
	base := []string{"System default", "Mono One"}
	got := fontOptionsWith(base, "Removed Face")
	if got[len(got)-1] != "Removed Face" {
		t.Errorf("fontOptionsWith dropped the current family: %v", got)
	}
	if again := fontOptionsWith(base, "Mono One"); len(again) != len(base) {
		t.Errorf("fontOptionsWith duplicated a listed family: %v", again)
	}
	if got := systemWord("System default"); got != "" {
		t.Errorf("systemWord(System default) = %q", got)
	}
}
