package keymap

// keymap_test.go pins the chord grammar, the shipped map and the
// override/conflict resolution. The app-side binding tests live in
// package crane.

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestParseKeyChord(t *testing.T) {
	cases := []struct {
		word string
		mods ui.Modifiers
		key  ui.Key
	}{
		{"Cmd+P", ui.Cmd, ui.KeyP},
		{"ctrl+shift+f", ui.Ctrl | ui.Shift, ui.KeyF},
		{"Shift+Alt+F", ui.Shift | ui.Alt, ui.KeyF},
		{"Ctrl+`", ui.Ctrl, ui.KeyBackquote},
		{"Ctrl+-", ui.Ctrl, ui.KeyMinus},
		{"Cmd+,", ui.Cmd, ui.KeyComma},
		{"Cmd+/", ui.Cmd, ui.KeySlash},
		{"F12", 0, ui.KeyF12},
		{"Ctrl+Space", ui.Ctrl, ui.KeySpace},
		{"Cmd+Alt+Left", ui.Cmd | ui.Alt, ui.KeyLeft},
		{"Ctrl+backquote", ui.Ctrl, ui.KeyBackquote},
	}
	for _, c := range cases {
		ch, err := ParseChord(c.word)
		if err != nil {
			t.Errorf("%q: %v", c.word, err)
			continue
		}
		if ch.Mods != c.mods || ch.Key != c.key || ch.HasSecond() {
			t.Errorf("%q => mods=%v key=%v, want %v/%v", c.word, ch.Mods, ch.Key, c.mods, c.key)
		}
	}
	// The editor's two-step chord.
	ch, err := ParseChord("Cmd+K Cmd+I")
	if err != nil {
		t.Fatalf("two-step: %v", err)
	}
	if ch.Mods != ui.Cmd || ch.Key != ui.KeyK || ch.ThenMods != ui.Cmd || ch.ThenKey != ui.KeyI {
		t.Errorf("two-step parsed as %+v", ch)
	}
	for _, bad := range []string{"", "Cmd+", "Banana+P", "Cmd+P+Q", "Cmd+K Cmd+I Cmd+J"} {
		if _, err := ParseChord(bad); err == nil {
			t.Errorf("%q parsed, want an error", bad)
		}
	}
}

func TestDefaultKeymapParses(t *testing.T) {
	km := Default()
	seen := map[[2]int]string{}
	for _, act := range Catalog {
		e, ok := km.entries[act.ID]
		if !ok || !e.enabled {
			t.Errorf("%s: default did not resolve", act.ID)
			continue
		}
		if act.Editor {
			continue
		}
		// Two window actions may share a chord only across forms.
		k := [2]int{int(e.chord.Mods), int(e.chord.Key)}
		if other, dup := seen[k]; dup {
			a, _ := ByID(act.ID)
			b, _ := ByID(other)
			if scopesOverlap(a.Scopes, b.Scopes) {
				t.Errorf("%s and %s share a default chord in a common scope", act.ID, other)
			}
		}
		seen[k] = act.ID
	}
	if errs := conflicts(km); len(errs) > 0 {
		t.Errorf("shipped keymap conflicts: %v", errs)
	}
}

func TestResolveKeymapOverrides(t *testing.T) {
	km, errs := Resolve(map[string]string{
		"command_center": "Ctrl+Alt+K",
		"close_tab":      "",
	})
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if e := km.entries["command_center"]; !e.enabled || e.chord.Key != ui.KeyK || e.chord.Mods != ui.Ctrl|ui.Alt {
		t.Errorf("override not applied: %+v", e)
	}
	if e := km.entries["close_tab"]; e.enabled {
		t.Errorf("empty word did not disable: %+v", e)
	}

	// A bad word keeps the default and reports.
	km, errs = Resolve(map[string]string{"command_center": "Cmd+Banana"})
	if len(errs) == 0 {
		t.Error("bad chord reported nothing")
	}
	if e := km.entries["command_center"]; e.chord.Key != ui.KeyP {
		t.Errorf("bad chord replaced the default: %+v", e)
	}

	// Unknown ids report too.
	if _, errs = Resolve(map[string]string{"nonsense": "Cmd+P"}); len(errs) == 0 {
		t.Error("unknown action reported nothing")
	}

	// A two-step chord on a window action is refused.
	if _, errs = Resolve(map[string]string{"command_center": "Cmd+K Cmd+P"}); len(errs) == 0 {
		t.Error("two-step window chord reported nothing")
	}
}

func TestKeymapConflictDetection(t *testing.T) {
	_, errs := Resolve(map[string]string{"next_tab": "Ctrl+Shift+Tab"})
	if len(errs) == 0 {
		t.Fatal("next_tab and prev_tab share Ctrl+Shift+Tab but no conflict was reported")
	}
	// The same chord across forms is fine: the workbench cycles file tabs
	// while the terminal form cycles terminal tabs.
	if _, errs := Resolve(map[string]string{"term_next_tab": "Ctrl+Alt+Tab", "next_tab": "Ctrl+Tab"}); len(errs) != 0 {
		t.Errorf("cross-form chord collided: %v", errs)
	}
}
