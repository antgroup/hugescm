package keys

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt"
	"github.com/egoist/mygo/ui"
)

func TestMods(t *testing.T) {
	if got := Mods(0); got != 0 {
		t.Errorf("Mods(0) = %v, want 0", got)
	}
	cases := []struct {
		in   ui.Modifiers
		want vt.Modifiers
	}{
		{ui.Shift, vt.ModShift},
		{ui.Ctrl, vt.ModCtrl},
		{ui.Alt, vt.ModAlt},
		{ui.Super, vt.ModSuper},
		{ui.Ctrl | ui.Alt, vt.ModCtrl | vt.ModAlt},
		{ui.Shift | ui.Ctrl | ui.Alt | ui.Super, vt.ModShift | vt.ModCtrl | vt.ModAlt | vt.ModSuper},
	}
	for _, tc := range cases {
		if got := Mods(tc.in); got != tc.want {
			t.Errorf("Mods(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestSpecialKey(t *testing.T) {
	cases := map[ui.Key]vt.Key{
		ui.KeyEnter:     vt.Enter,
		ui.KeyTab:       vt.Tab,
		ui.KeyBackspace: vt.Backspace,
		ui.KeyEscape:    vt.Escape,
		ui.KeyUp:        vt.Up,
		ui.KeyDown:      vt.Down,
		ui.KeyLeft:      vt.Left,
		ui.KeyRight:     vt.Right,
		ui.KeyHome:      vt.Home,
		ui.KeyEnd:       vt.End,
		ui.KeyPageUp:    vt.PageUp,
		ui.KeyPageDown:  vt.PageDown,
		ui.KeyInsert:    vt.Insert,
		ui.KeyDelete:    vt.Delete,
	}
	for in, want := range cases {
		got, ok := SpecialKey(in)
		if !ok || got != want {
			t.Errorf("SpecialKey(%v) = %v/%v, want %v/true", in, got, ok, want)
		}
	}
	for _, in := range []ui.Key{ui.KeyA, ui.Key0, ui.KeySpace, ui.KeyF1, ui.KeyUnknown} {
		if got, ok := SpecialKey(in); ok {
			t.Errorf("SpecialKey(%v) = %v, want no special mapping", in, got)
		}
	}
}

func TestCharKey(t *testing.T) {
	if got, ok := CharKey(ui.KeyA); !ok || got != 'a' {
		t.Errorf("KeyA = %q/%v, want a/true", got, ok)
	}
	if got, ok := CharKey(ui.KeyZ); !ok || got != 'z' {
		t.Errorf("KeyZ = %q/%v, want z/true", got, ok)
	}
	if got, ok := CharKey(ui.Key0); !ok || got != '0' {
		t.Errorf("Key0 = %q/%v, want 0/true", got, ok)
	}
	if got, ok := CharKey(ui.Key9); !ok || got != '9' {
		t.Errorf("Key9 = %q/%v, want 9/true", got, ok)
	}
	punct := map[ui.Key]rune{
		ui.KeyMinus:        '-',
		ui.KeyEqual:        '=',
		ui.KeyComma:        ',',
		ui.KeyPeriod:       '.',
		ui.KeySlash:        '/',
		ui.KeySemicolon:    ';',
		ui.KeyQuote:        '\'',
		ui.KeyBracketLeft:  '[',
		ui.KeyBracketRight: ']',
		ui.KeyBackslash:    '\\',
		ui.KeyBackquote:    '`',
		ui.KeySpace:        ' ',
	}
	for in, want := range punct {
		got, ok := CharKey(in)
		if !ok || got != want {
			t.Errorf("CharKey(%v) = %q/%v, want %q/true", in, got, ok, want)
		}
	}
	for _, in := range []ui.Key{ui.KeyEnter, ui.KeyTab, ui.KeyEscape, ui.KeyF1, ui.KeyUnknown} {
		if got, ok := CharKey(in); ok {
			t.Errorf("CharKey(%v) = %q, want no character", in, got)
		}
	}
}
