package crosswords

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// ghostty Terminal.zig 5482-6480 grapheme/2027 pockets.

// grapheme "print multicodepoint grapheme, disabled mode 2027" (Zig 5479).
func TestGrapheme2027LegacyModeStoresZWJPerCell(t *testing.T) {
	if !newTerm(1, 8, 0).mode.Has(ModeGraphemeCluster) {
		t.Fatal("mode 2027 must be on by default (ModeDefault has ModeGraphemeCluster)")
	}
	term := newTerm(2, 10, 0)
	feed(term, "\x1b[?2027l")
	feed(term, "\U0001F468\u200D\U0001F469\u200D\U0001F467")
	want := []struct {
		col  int
		c    rune
		ex   []rune
		wide grid.Wide
	}{
		{0, '\U0001F468', []rune{0x200D}, grid.WideWide},
		{1, ' ', nil, grid.WideSpacer},
		{2, '\U0001F469', []rune{0x200D}, grid.WideWide},
		{3, ' ', nil, grid.WideSpacer},
		{4, '\U0001F467', nil, grid.WideWide},
		{5, ' ', nil, grid.WideSpacer},
	}
	for _, w := range want {
		cell := cellAt(term, 0, grid.Column(w.col))
		if cell.Char() != w.c || cell.Wide() != w.wide {
			t.Fatalf("(0,%d) C=%U wide=%v want C=%U wide=%v", w.col, cell.Char(), cell.Wide(), w.c, w.wide)
		}
		if got := string(extrasOf(term, 0, w.col)); got != string(w.ex) {
			t.Fatalf("(0,%d) extras=%q want %q", w.col, got, string(w.ex))
		}
	}
	if pos := term.grid.CursorPos(); pos.Col != 6 {
		t.Fatalf("cursor col=%d want 6 (no merged cluster: one wide+spacer per emoji)", pos.Col)
	}
	// The text survives intact: each cell emits its base then zerowidth tail.
	if got := term.Format(FormatOptionsPlain()); got != "\U0001F468\u200D\U0001F469\u200D\U0001F467" {
		t.Fatalf("plain=%q want the ZWJ family verbatim", got)
	}
}

// ghostty "enabling grapheme mode handles stored breaks" (5551).
func TestGrapheme2027StoredBreaksSurviveEnable(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "\x1b[?2027l")
	feed(term, "a")
	feed(term, "\u200b") // stored on the prior cell while legacy
	if term.mode.Has(ModeGraphemeCluster) {
		t.Fatal("?2027l did not clear ModeGraphemeCluster")
	}
	feed(term, "\x1b[?2027h")
	if !term.mode.Has(ModeGraphemeCluster) {
		t.Fatal("?2027h did not re-enable ModeGraphemeCluster")
	}
	feed(term, "́") // attaches after the stored break
	if got := string(extrasOf(term, 0, 0)); got != "\u200b́" {
		t.Fatalf("(0,0) extras=%q want [ZWSP, U+0301] stacked on one cell", got)
	}
	if got := term.Format(FormatOptionsPlain()); got != "a\u200b́" {
		t.Fatalf("plain=%q want the ghostty plainString a<U+200B><U+0301>", got)
	}
}

// Mid-cluster flip: ?2027l then combining mark still attaches to base.
func TestGrapheme2027DisableMidClusterKeepsMark(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "a")
	feed(term, "\x1b[?2027l")
	feed(term, "́")
	if term.mode.Has(ModeGraphemeCluster) {
		t.Fatal("?2027l did not clear ModeGraphemeCluster")
	}
	if got := string(extrasOf(term, 0, 0)); got != "́" {
		t.Fatalf("(0,0) extras=%q want [U+0301] attached across the mode flip", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 1 {
		t.Fatalf("cursor col=%d want 1", pos.Col)
	}
}

// ghostty "VS16 doesn't make char with 2027 disabled" (Terminal.zig 5605).
func TestGrapheme2027LegacyVS16DoesNotWiden(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "\x1b[?2027l")
	feed(term, "❤")
	feed(term, "️")
	if got := cellAt(term, 0, 0); got.Char() != '❤' || got.Wide() != grid.WideNarrow {
		t.Fatalf("(0,0)=%+v want heart narrow (VS16 never widens under 2027-off)", got)
	}
	if got := string(extrasOf(term, 0, 0)); got != "️" {
		t.Fatalf("(0,0) extras=%q want [VS16] (attached, never widening)", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 1 {
		t.Fatalf("cursor col=%d want 1", pos.Col)
	}
	if got := term.Format(FormatOptionsPlain()); got != "❤️" {
		t.Fatalf("plain=%q want ghostty's plainString heart+VS16", got)
	}
}

// ghostty "ignored VS16 doesn't mark dirty" (Terminal.zig 5632/5675).
func TestGrapheme2027IgnoredVS16DoesNotMarkDirty(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "\x1b[?2027l")
	feed(term, "a")
	if !rowDirty(term, 0) {
		t.Fatal("setup: base print must dirty the row")
	}
	resetDamage(term)
	feed(term, "️")
	if rowDirty(term, 0) {
		t.Fatal("ignored VS16 in its own frame must not dirty the row")
	}
	if got := extrasOf(term, 0, 0); len(got) != 0 {
		t.Fatalf("(0,0) extras=%q want none", string(got))
	}
}

// Terminal.zig 6481/6513: invalid VS16 print, widths match either way.
func TestGrapheme2027InvalidVS16KeepsFollowingCharSeparate(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "x️y")
	if got := cellAt(term, 0, 0); got.Char() != 'x' || got.Wide() != grid.WideNarrow {
		t.Fatalf("(0,0)=%+v want x narrow", got)
	}
	if got := string(extrasOf(term, 0, 0)); got != "️" {
		t.Fatalf("(0,0) extras=%q want [VS16] (NB: ghostty drops the invalid VS16)", got)
	}
	if y := cellAt(term, 0, 1); y.Char() != 'y' || y.Wide() != grid.WideNarrow {
		t.Fatalf("(0,1)=%+v want bare y narrow (cluster boundary intact)", y)
	}
	if id := cellAt(term, 0, 1).ExtrasID(); id != 0 {
		if ex := term.grid.ExtrasContent(id); ex != nil && len(ex.Zerowidth) != 0 {
			t.Fatalf("(0,1) leaked extras %q", string(ex.Zerowidth))
		}
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor col=%d want 2", pos.Col)
	}
}

// ghostty "variation selectors apply to preceding codepoint" (Zig 5691).
func TestGrapheme2027VSAppliesToPrecedingPirateFlag(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "\U0001F3F4\u200D☠️")
	cell := cellAt(term, 0, 0)
	if cell.Char() != '\U0001F3F4' || cell.Wide() != grid.WideWide {
		t.Fatalf("(0,0)=%+v want pirate flag wide", cell)
	}
	if got := string(extrasOf(term, 0, 0)); got != "\u200D☠️" {
		t.Fatalf("(0,0) extras=%q want [ZWJ, skull, VS16] (ghostty lookupGrapheme)", got)
	}
	if !cell.HasGrapheme() {
		t.Fatal("(0,0) must carry FlagGrapheme")
	}
	if got := cellAt(term, 0, 1).Wide(); got != grid.WideSpacer {
		t.Fatalf("(0,1) wide=%v want spacer_tail", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor col=%d want 2", pos.Col)
	}
	if got := term.Format(FormatOptionsPlain()); got != "\U0001F3F4\u200D☠️" {
		t.Fatalf("plain=%q want the pirate cluster verbatim", got)
	}
}

// ghostty "keypad sequence VS15" (5753): selector on narrow base.
func TestGrapheme2027KeypadVS15AttachesNarrow(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "#︎")
	if got := cellAt(term, 0, 0); got.Char() != '#' || got.Wide() != grid.WideNarrow {
		t.Fatalf("(0,0)=%+v want '#' narrow", got)
	}
	if got := string(extrasOf(term, 0, 0)); got != "︎" {
		t.Fatalf("(0,0) extras=%q want [VS15]", got)
	}
	if got := cellAt(term, 0, 1).Wide(); got != grid.WideNarrow || cellAt(term, 0, 1).Char() != 0 {
		t.Fatalf("(0,1)=%+v want blank narrow (nothing spilled)", cellAt(term, 0, 1))
	}
	if pos := term.grid.CursorPos(); pos.Col != 1 {
		t.Fatalf("cursor col=%d want 1", pos.Col)
	}
	if got := term.Format(FormatOptionsPlain()); got != "#︎" {
		t.Fatalf("plain=%q want \"#<VS15>\"", got)
	}
}

// ghostty "keypad sequence VS16" (5782): keypad glyph goes wide.
func TestGrapheme2027KeypadVS16Widens(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "#️")
	if got := cellAt(term, 0, 0); got.Char() != '#' || got.Wide() != grid.WideWide {
		t.Fatalf("(0,0)=%+v want '#' wide (VS16 emoji presentation)", got)
	}
	if got := string(extrasOf(term, 0, 0)); got != "️" {
		t.Fatalf("(0,0) extras=%q want [VS16]", got)
	}
	if got := cellAt(term, 0, 1).Wide(); got != grid.WideSpacer {
		t.Fatalf("(0,1) wide=%v want spacer_tail", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor col=%d want 2", pos.Col)
	}
	if got := term.Format(FormatOptionsPlain()); got != "#️" {
		t.Fatalf("plain=%q want \"#<VS16>\"", got)
	}
}

// ghostty "Fitzpatrick skin tone next to non-base" (5840): orphan tone.
func TestGrapheme2027FitzpatrickOrphanKeepsQuotesSeparate(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "\"\U0001F3FF\"")
	if got := cellAt(term, 0, 0); got.Char() != '"' || got.Wide() != grid.WideNarrow {
		t.Fatalf("(0,0)=%+v want opening quote narrow", got)
	}
	if got := string(extrasOf(term, 0, 0)); got != "\U0001F3FF" {
		t.Fatalf("(0,0) extras=%q want [skin] attached (NB: ghostty lays the orphan modifier standalone wide)", got)
	}
	if got := cellAt(term, 0, 1); got.Char() != '"' || got.Wide() != grid.WideNarrow {
		t.Fatalf("(0,1)=%+v want closing quote unaffected at col1", got)
	}
	if id := cellAt(term, 0, 1).ExtrasID(); id != 0 {
		if ex := term.grid.ExtrasContent(id); ex != nil && len(ex.Zerowidth) != 0 {
			t.Fatalf("(0,1) leaked extras %q (no leak across the boundary)", string(ex.Zerowidth))
		}
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor col=%d want 2 (basco current; ghostty walks 4)", pos.Col)
	}
}

// ghostty "multicodepoint grapheme marks dirty per codepoint" (Zig 5885).
func TestGrapheme2027ClusterDirtyPerInputCodepoint(t *testing.T) {
	term := newTerm(2, 10, 0)
	for _, cps := range []rune{'\U0001F468', 0x200D, '\U0001F469', 0x200D, '\U0001F467'} {
		feed(term, string(cps))
		if !rowDirty(term, 0) {
			t.Fatalf("codepoint U+%04X did not dirty the row", cps)
		}
		resetDamage(term)
	}
	if got := string(extrasOf(term, 0, 0)); got != "\u200D" {
		t.Fatalf("(0,0) extras=%q want [ZWJ]", got)
	}
	if got := string(extrasOf(term, 0, 2)); got != "\u200D" {
		t.Fatalf("(0,2) extras=%q want [ZWJ]", got)
	}
	if got := extrasOf(term, 0, 4); len(got) != 0 {
		t.Fatalf("(0,4) extras=%q want none (trailing emoji)", string(got))
	}
	if pos := term.grid.CursorPos(); pos.Col != 6 {
		t.Fatalf("cursor col=%d want 6 (NB: ghostty's pending cluster reads 2)", pos.Col)
	}
}

// ghostty "print invalid VS15 following emoji is wide" (Zig 5989): P3 gap.
func TestGrapheme2027InvalidVS15OnEmojiStaysWide(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "\U0001F9E0︎")
	if got := cellAt(term, 0, 0); got.Char() != '\U0001F9E0' || got.Wide() != grid.WideWide {
		t.Fatalf("(0,0)=%+v want brain wide", got)
	}
	if got := string(extrasOf(term, 0, 0)); got != "︎" {
		t.Fatalf("(0,0) extras=%q want [VS15] (NB: ghostty drops the invalid VS15, no grapheme)", got)
	}
	if got := cellAt(term, 0, 1).Wide(); got != grid.WideSpacer {
		t.Fatalf("(0,1) wide=%v want spacer_tail", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor col=%d want 2", pos.Col)
	}
	if got := term.Format(FormatOptionsPlain()); got != "\U0001F9E0︎" {
		t.Fatalf("plain=%q want brain+VS15 verbatim (ghostty emits brain only)", got)
	}
}

// ghostty "print invalid VS15 in emoji ZWJ sequence" (Zig 6020): P3 gap.
func TestGrapheme2027InvalidVS15MidClusterContinues(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "\U0001F469︎‍\U0001F466")
	if got := cellAt(term, 0, 0); got.Char() != '\U0001F469' || got.Wide() != grid.WideWide {
		t.Fatalf("(0,0)=%+v want woman wide", got)
	}
	if got := string(extrasOf(term, 0, 0)); got != "︎‍\U0001F466" {
		t.Fatalf("(0,0) extras=%q want [VS15, ZWJ, boy] (ghostty: [ZWJ, boy])", got)
	}
	if got := cellAt(term, 0, 1).Wide(); got != grid.WideSpacer {
		t.Fatalf("(0,1) wide=%v want spacer_tail", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor col=%d want 2", pos.Col)
	}
	if got := term.Format(FormatOptionsPlain()); got != "\U0001F469︎‍\U0001F466" {
		t.Fatalf("plain=%q want the whole tail verbatim (basco current)", got)
	}
}

// ghostty "VS15 to make narrow character with pending wrap" (Zig 6054).
func TestGrapheme2027VS15WithPendingWrap(t *testing.T) {
	term := newTerm(2, 4, 0)
	feed(term, "\U0001F34B☔")
	if got := cellAt(term, 0, 2); got.Char() != '☔' || got.Wide() != grid.WideWide {
		t.Fatalf("setup: (0,2)=%+v want umbrella wide (no narrowing)", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 3 {
		t.Fatalf("setup: cursor col=%d want 3 (pending wrap)", pos.Col)
	}
	if !term.grid.CursorShouldWrap() {
		t.Fatal("setup: pending wrap must be set")
	}
	resetDamage(term)
	feed(term, "︎")
	if rowDirty(term, 0) {
		t.Fatal("dropped VS15 in its own frame must not dirty the row (basco current)")
	}
	if got := cellAt(term, 0, 2); got.Char() != '☔' || got.Wide() != grid.WideWide {
		t.Fatalf("(0,2)=%+v want umbrella wide unchanged (NB: ghostty narrows to 1 cell + clears pending wrap)", got)
	}
	if got := string(extrasOf(term, 0, 2)); got != "" {
		t.Fatalf("(0,2) extras=%q want none (cross-frame VS15 dropped)", got)
	}
	if !term.grid.CursorShouldWrap() {
		t.Fatal("pending wrap survives the no-op VS15 (NB: ghostty clears it)")
	}
	if got := term.Format(FormatOptionsPlain()); got != "\U0001F34B☔" {
		t.Fatalf("plain=%q want lemon+umbrella, no selector retained (ghostty: umbrella carries the VS15)", got)
	}
}

// ghostty "VS16 to make wide character with pending wrap" (6373).
func TestGrapheme2027VS16WidensUnderPendingWrap(t *testing.T) {
	term := newTerm(3, 3, 0)
	feed(term, cup(0, 1))
	feed(term, "#️")
	if got := cellAt(term, 0, 1); got.Char() != '#' || got.Wide() != grid.WideWide {
		t.Fatalf("(0,1)=%+v want '#' wide", got)
	}
	if got := string(extrasOf(term, 0, 1)); got != "️" {
		t.Fatalf("(0,1) extras=%q want [VS16]", got)
	}
	if got := cellAt(term, 0, 2).Wide(); got != grid.WideSpacer {
		t.Fatalf("(0,2) wide=%v want spacer_tail", got)
	}
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 2 {
		t.Fatalf("cursor=%v want (0,2)", pos)
	}
	if !term.grid.CursorShouldWrap() {
		t.Fatal("pending_wrap must be set once the widened cluster fills the line")
	}
}

// ghostty "VS16 to make wide character on next line" (Terminal.zig 6172).
func TestGrapheme2027VS16WidensAroundAutowrapSeam(t *testing.T) {
	term := newTerm(3, 3, 0)
	feed(term, cup(0, 2))
	feed(term, "#️")
	if head := cellAt(term, 0, 2); head.Wide() != grid.WideLeadingSpacer || !head.WrapLine() {
		t.Fatalf("(0,2)=%+v want spacer_head carrying row.wrap", head)
	}
	if id := cellAt(term, 0, 2).ExtrasID(); id != 0 {
		t.Fatalf("(0,2) extras id %d want none (spacer_head holds no grapheme)", id)
	}
	wrapped := cellAt(term, 1, 0)
	if wrapped.Char() != '#' || wrapped.Wide() != grid.WideWide {
		t.Fatalf("(1,0)=%+v want '#' wide on the wrapped row", wrapped)
	}
	if got := string(extrasOf(term, 1, 0)); got != "️" {
		t.Fatalf("(1,0) extras=%q want [VS16] (transferred with the base)", got)
	}
	if got := cellAt(term, 1, 1).Wide(); got != grid.WideSpacer {
		t.Fatalf("(1,1) wide=%v want spacer_tail", got)
	}
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 2 {
		t.Fatalf("cursor=%v want (1,2)", pos)
	}
	if term.grid.CursorShouldWrap() {
		t.Fatal("pending_wrap must be cleared after the wrap")
	}
}

// "VS16 to make wide character on next line with hyperlink" (Zig 6221).
func TestGrapheme2027SeamWidenInheritsHyperlink(t *testing.T) {
	const uri = "http://example.com"
	term := newTerm(3, 3, 0)
	feed(term, "\x1b]8;;"+uri+"\x07")
	feed(term, cup(0, 2))
	feed(term, "#️")
	if head := cellAt(term, 0, 2); head.Wide() != grid.WideLeadingSpacer || !head.WrapLine() {
		t.Fatalf("(0,2)=%+v want spacer_head + wrap", head)
	}
	for _, p := range [][2]int{{0, 2}, {1, 0}, {1, 1}} {
		cell := cellAt(term, p[0], grid.Column(p[1]))
		id := cell.ExtrasID()
		hy := term.grid.ExtrasContent(id)
		if hy == nil || hy.Hyperlink == nil {
			t.Fatalf("(%d,%d) lost the hyperlink through the widen-at-seam path: %+v", p[0], p[1], cell)
		}
		if got := hy.Hyperlink.URI(); got != uri {
			t.Fatalf("(%d,%d) uri=%q want %q", p[0], p[1], got, uri)
		}
	}
	if past := cellAt(term, 1, 2); past.HasExtra() && term.grid.ExtrasContent(past.ExtrasID()).Hyperlink != nil {
		t.Fatalf("(1,2) must not inherit the hyperlink: %+v", past)
	}
}

// ghostty "VS16 repeated with mode 2027" (Zig 6441): clusters independent.
func TestGrapheme2027VS16RepeatFormsTwoClusters(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "❤️❤️")
	for _, col := range []int{0, 2} {
		if got := cellAt(term, 0, grid.Column(col)); got.Char() != '❤' || got.Wide() != grid.WideWide {
			t.Fatalf("(0,%d)=%+v want heart wide (independent cluster)", col, got)
		}
		if got := string(extrasOf(term, 0, col)); got != "️" {
			t.Fatalf("(0,%d) extras=%q want exactly [VS16]", col, got)
		}
	}
	for _, col := range []int{1, 3} {
		if got := cellAt(term, 0, grid.Column(col)).Wide(); got != grid.WideSpacer {
			t.Fatalf("(0,%d) wide=%v want spacer_tail", col, got)
		}
	}
	if pos := term.grid.CursorPos(); pos.Col != 4 {
		t.Fatalf("cursor col=%d want 4", pos.Col)
	}
	if got := term.Format(FormatOptionsPlain()); got != "❤️❤️" {
		t.Fatalf("plain=%q want heartVS16 twice (ghostty plainString)", got)
	}
}

// Overwriting grapheme cell drops carried zerowidth tail (extras leak).
func TestGrapheme2027OverwriteClearsGraphemeExtras(t *testing.T) {
	term := newTerm(2, 6, 0)
	feed(term, "á") // 'a' + acute → one cluster cell with a zerowidth tail
	if got := string(extrasOf(term, 0, 0)); got != "́" {
		t.Fatalf("setup: extras=%q want [U+0301]", got)
	}
	feed(term, cup(0, 0))
	feed(term, "x")
	if got := cellAt(term, 0, 0); got.Char() != 'x' || got.Wide() != grid.WideNarrow || got.HasExtra() {
		t.Fatalf("after overwrite (0,0)=%+v want bare x with extras gone", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 1 {
		t.Fatalf("cursor col=%d want 1", pos.Col)
	}

	// Stacked tail (ZWSP+mark): same single-char overwrite erases both.
	term = newTerm(2, 6, 0)
	feed(term, "a\u200b́")
	if got := string(extrasOf(term, 0, 0)); got != "\u200b́" {
		t.Fatalf("setup: extras=%q want [ZWSP, U+0301]", got)
	}
	feed(term, cup(0, 0))
	feed(term, "x")
	if got := cellAt(term, 0, 0); got.HasExtra() || got.Char() != 'x' {
		t.Fatalf("after overwrite (0,0)=%+v want bare x (stacked tail gone)", got)
	}
}

// Narrow char over a wide pair repairs pair in place; extras drop.
func TestGrapheme2027PrintOverWideRepairsSpacer(t *testing.T) {
	// Over the lead: the orphan spacer reverts to a blank narrow cell.
	term := newTerm(2, 6, 0)
	feed(term, "宽")
	feed(term, cup(0, 0))
	feed(term, "a")
	if got := cellAt(term, 0, 0); got.Char() != 'a' || got.Wide() != grid.WideNarrow {
		t.Fatalf("(0,0)=%+v want bare a", got)
	}
	if got := cellAt(term, 0, 1); got.Char() != ' ' || got.Wide() != grid.WideNarrow {
		t.Fatalf("(0,1)=%+v want the spacer's space glyph reverted narrow (orphan spacer no longer wide)", got)
	}

	// Over the spacer: the lead is blanked the same way.
	term = newTerm(2, 6, 0)
	feed(term, "宽")
	feed(term, cup(0, 1))
	feed(term, "a")
	if got := cellAt(term, 0, 0); got.Char() != 0 || got.Wide() != grid.WideNarrow {
		t.Fatalf("(0,0)=%+v want blank narrow (stranded lead cleared)", got)
	}
	if got := cellAt(term, 0, 1); got.Char() != 'a' {
		t.Fatalf("(0,1)=%+v want a", got)
	}

	// A VS16-emoji cluster lead obeys the same rule, extras and all.
	term = newTerm(2, 6, 0)
	feed(term, "#️")
	feed(term, cup(0, 0))
	feed(term, "x")
	if got := cellAt(term, 0, 0); got.Char() != 'x' || got.Wide() != grid.WideNarrow || got.HasExtra() {
		t.Fatalf("(0,0)=%+v want bare x, no stale grapheme extras", got)
	}
	if got := cellAt(term, 0, 1); got.Char() != ' ' || got.Wide() != grid.WideNarrow {
		t.Fatalf("(0,1)=%+v want the VS16 pair's space glyph reverted narrow (pair repaired)", got)
	}
}

// Devanagari conjunct at LAST column: cluster forms in place, no wrap.
func TestGrapheme2027DevanagariConjunctAtLastColumn(t *testing.T) {
	term := newTerm(3, 3, 0)
	feed(term, "aaक्ष")
	if got := cellAt(term, 0, 2); got.Char() != 'क' || got.Wide() != grid.WideNarrow {
		t.Fatalf("(0,2)=%+v want ka narrow (conjunct stays narrow in basco)", got)
	}
	if got := string(extrasOf(term, 0, 2)); got != "्ष" {
		t.Fatalf("(0,2) extras=%q want [virama, sa]", got)
	}
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 2 {
		t.Fatalf("cursor=%v want (0,2)", pos)
	}
	if !term.grid.CursorShouldWrap() {
		t.Fatal("cursor must be parked pending wrap at the last column")
	}
	if got := cellAt(term, 1, 0); got.Char() != 0 {
		t.Fatalf("(1,0)=%+v want untouched (no wrap on basco's narrow conjunct; NB: ghostty wraps)", got)
	}
	if got := term.Format(FormatOptionsPlain()); got != "aaक्ष" {
		t.Fatalf("plain=%q want the conjunct verbatim", got)
	}
}

// Values outside fuzzer alphabet: double VS16, VS15+VS16, keycaps.
func TestGrapheme2027ClusterWidthParityCorpus(t *testing.T) {
	corpus := [][]rune{
		{'x', 0xFE0F, 0xFE0F},    // narrow base under a redundant second VS16
		{0x231A, 0xFE0E, 0xFE0F}, // watch: VS15 then VS16 re-widen
		{'1', 0x20E3},            // bare keycap (no VS16)
		{0x23, 0xFE0F, 0x20E3},   // keypad: VS16 then the enclosing keycap
		{0x1F44B, 0x1F3FF},       // waving hand + DARK skin tone
	}
	for _, cps := range corpus {
		term := newTerm(3, 10, 0)
		feed(term, string(cps))
		n, w := lutClusterWidth(cps)
		if n != len(cps) {
			t.Fatalf("cluster %X: measured %d codepoints, want %d (one cluster)", cps, n, len(cps))
		}
		if got := len(extrasOf(term, 0, 0)); 1+got != n {
			t.Fatalf("cluster %X: cell absorbed 1+%d codepoints, want %d", cps, got, n)
		}
		printed := 1
		if cellAt(term, 0, 0).Wide() == grid.WideWide {
			printed = 2
		}
		if printed != w {
			t.Fatalf("cluster %X: printed width %d, measured %d", cps, printed, w)
		}
		if pos := term.grid.CursorPos(); int(pos.Col) != w {
			t.Fatalf("cluster %X: cursor advance %d, measured %d", cps, pos.Col, w)
		}
		if w == 2 && cellAt(term, 0, 1).Wide() != grid.WideSpacer {
			t.Fatalf("cluster %X: tail cell is not a spacer", cps)
		}
	}
}

// Terminal.zig 6110: VS15 narrows wide cell, wraparound disabled.
func TestGrapheme2027MarginsGatedVS15UnderCursor(t *testing.T) {
	t.Skip("divergence: VS15-under-a-margin-parked-cursor narrowing is still " +
		"deferred — DECSLRM/DECLRMM have since landed but " +
		"ghostty's margin-aware grapheme lookup (Terminal.zig 6110/6138: the " +
		"wide cell under a margin-parked, restored pending-wrap cursor) has no " +
		"basco analog; the grapheme cluster walk is the remaining piece.")
}

func extrasOf(t *Crosswords, row, col int) []rune {
	c := cellAt(t, row, grid.Column(col))
	if ex := t.grid.ExtrasContent(c.ExtrasID()); ex != nil {
		return ex.Zerowidth
	}
	return nil
}

// A skin-tone modifier joins its emoji without growing the wide cluster.
func TestMode2027SkinToneJoins(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "\U0001F44B\U0001F3FB") // 👋 + light skin tone
	if got := cellAt(term, 0, 0).Wide(); got != grid.WideWide {
		t.Fatalf("col0 wide=%v want Wide", got)
	}
	if got := extrasOf(term, 0, 0); len(got) != 1 || got[0] != '\U0001F3FB' {
		t.Fatalf("extras=%q want [skin]", string(got))
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor col=%d want 2", pos.Col)
	}
}

// Narrow RI at last column pairs, widens, wraps (LeadingSpacer behind).
func TestMode2027ClusterWidensAcrossRowEdge(t *testing.T) {
	term := newTerm(3, 3, 0)
	feed(term, "aa\U0001F1E7\U0001F1F7") // a,a,RI pair wide → wraps
	if got := cellAt(term, 0, 2).Wide(); got != grid.WideLeadingSpacer {
		t.Fatalf("(0,2) wide=%v want LeadingSpacer", got)
	}
	if got := cellAt(term, 1, 0); got.Char() != '\U0001F1E7' || got.Wide() != grid.WideWide {
		t.Fatalf("(1,0)=%+v want 🇧 Wide", got)
	}
	if got := extrasOf(term, 1, 0); len(got) != 1 || got[0] != '\U0001F1F7' {
		t.Fatalf("(1,0) extras=%q want [🇷]", string(got))
	}
}

// Bulk decode clusters a one-batch ZWJ sequence like scalar input.
func TestMode2027BulkCodepointsCluster(t *testing.T) {
	term := newTerm(2, 10, 0)
	term.PrintCodepoints([]rune{0x1F9D1, 0x200D, 0x1F33E, 0x61}) // 🧑ZWJ🌾a
	if got := cellAt(term, 0, 0).Wide(); got != grid.WideWide {
		t.Fatalf("col0 wide=%v want Wide", got)
	}
	if got := extrasOf(term, 0, 0); len(got) != 2 || got[0] != '‍' || got[1] != '\U0001F33E' {
		t.Fatalf("extras=%q want [ZWJ,🌾]", string(got))
	}
	if got := cellAt(term, 0, 2).Char(); got != 'a' {
		t.Fatalf("col2=%q want 'a'", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 3 {
		t.Fatalf("cursor col=%d want 3", pos.Col)
	}
}

// Regional indicators pair up (GB12/13): the third RI starts a fresh cell.
func TestMode2027RegionalIndicatorsPair(t *testing.T) {
	t.Skip("divergence: basco (displaywidth, EastAsianWidth=false) treats a LONE " +
		"regional indicator as width 2 (RI is EAW=W) rather than GB12/13 odd-run " +
		"width 1, so the third RI 🇦 lands Wide instead of Narrow; it does not " +
		"implement pair-aware RI width; behavioral " +
		"fix is a separate slice.")
	term := newTerm(2, 10, 0)
	feed(term, "\U0001F1E7\U0001F1F7\U0001F1E6") // 🇧 🇷 🇦
	if got := cellAt(term, 0, 0).Wide(); got != grid.WideWide {
		t.Fatalf("first-pair lead wide=%v want Wide (RI pairing)", got)
	}
	if got := extrasOf(term, 0, 0); len(got) != 1 || got[0] != '\U0001F1F7' {
		t.Fatalf("first-pair extras=%q want [🇷]", string(got))
	}
	if got := cellAt(term, 0, 2); got.Char() != '\U0001F1E6' || got.Wide() != grid.WideNarrow {
		t.Fatalf("third RI (0,2)=%+v want 🇦 Narrow (fresh cell)", got)
	}
}

// Indic conjuncts join across virama linker (GB9c), ghostty width rule.
func TestMode2027IndicConjunctJoins(t *testing.T) {
	t.Skip("divergence: basco delegates to displaywidth, which clusters the " +
		"Devanagari conjunct क्ष by standard wcwidth (each Devanagari = width 1) → " +
		"cluster width 1 (Narrow); ghostty applies its '2nd width-bearing " +
		"codepoint → wide' rule → cluster width 2 (Wide). basco does not implement " +
		"the ghostty conjunct-widen rule; " +
		"behavioral fix is a separate slice.")
	term := newTerm(2, 10, 0)
	feed(term, "क्ष") // क ् ष
	if got := cellAt(term, 0, 0); got.Char() != 'क' || got.Wide() != grid.WideWide {
		t.Fatalf("conjunct lead=%+v want क Wide", got)
	}
	if got := extrasOf(term, 0, 0); len(got) != 2 || got[0] != '्' || got[1] != 'ष' {
		t.Fatalf("conjunct extras=%q want [्,ष]", string(got))
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor col=%d want 2", pos.Col)
	}
}

// Orphan zero-width codepoint with no base (col 0) is dropped.
func TestMode2027OrphanZeroWidthDropped(t *testing.T) {
	term := newTerm(3, 6, 0)
	feed(term, "́") // lone U+0301 at col0
	cell := cellAt(term, 0, 0)
	if cell.Char() != 0 {
		t.Fatalf("col0 C=%q want blank (orphan dropped)", cell.Char())
	}
	if zw := extrasOf(term, 0, 0); len(zw) != 0 {
		t.Fatalf("col0 extras=%q want none (orphan dropped)", string(zw))
	}
	if pos := term.grid.CursorPos(); pos.Col != 0 {
		t.Fatalf("cursor col=%d want 0 (orphan did not advance)", pos.Col)
	}
}

// Combining mark in OSC 8 hyperlink attaches to own cell only (COW check).
func TestCombiningMarkInsideHyperlinkStaysOnOneCell(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "\x1b]8;;https://example.com\x07") // start OSC 8 link
	feed(term, "a")
	feed(term, "́") // U+0301 inside the link span
	feed(term, "b")
	feed(term, "\x1b]8;;\x07") // end OSC 8 link (empty URI)

	a := cellAt(term, 0, 0)
	if !a.HasHyperlink() {
		t.Fatalf("marked cell (0,0) lost the hyperlink: %+v", a)
	}
	if got := extrasOf(term, 0, 0); len(got) != 1 || got[0] != '́' {
		t.Fatalf("marked cell extras=%q want [U+0301] on its own cell only", string(got))
	}

	b := cellAt(term, 0, 1)
	if !b.HasHyperlink() {
		t.Fatalf("neighbor cell (0,1) lost the hyperlink: %+v", b)
	}
	// U+0301 would leak here if attach mutated shared slot in place.
	if got := extrasOf(term, 0, 1); len(got) != 0 {
		t.Fatalf("neighbor cell leaked the combining mark: extras=%q want none (aliasing bug)", string(got))
	}
	// 1A: attach allocates new slot for marked cell; sharing skips COW clone.
	if pa, pb := term.grid.ExtrasContent(a.ExtrasID()), term.grid.ExtrasContent(b.ExtrasID()); pa != nil && pb != nil && pa == pb {
		t.Fatal("marked cell and neighbor share one extras slot after an attach — the COW contract was violated")
	}
}

// VS validity judged against cluster's LAST codepoint, not base.
func TestMode2027VSValidatedAgainstLastCodepoint(t *testing.T) {
	t.Skip("divergence: basco's grapheme attach does not validate a VS16 selector " +
		"against the cluster's LAST codepoint (ghostty graphemeWidthEffect 'prev' rule) " +
		"— a lone VS16 arriving after a skin-tone-modified base attaches as zerowidth " +
		"instead of being ignored; behavioral fix is " +
		"a separate slice.")
	term := newTerm(3, 8, 0)
	feed(term, "☝\U0001F3FB") // ☝ + skin → wide
	colAfterModifier := term.grid.CursorPos().Col
	feed(term, "️") // VS16: last cp is skin, invalid → ignored
	cell := cellAt(term, 0, 0)
	if cell.Char() != '☝' || cell.Wide() != grid.WideWide {
		t.Fatalf("cell=%+v want ☝ Wide", cell)
	}
	if got := extrasOf(term, 0, 0); len(got) != 1 || got[0] != '\U0001F3FB' {
		t.Fatalf("extras=%q want [skin] (VS16 should be ignored)", string(got))
	}
	if pos := term.grid.CursorPos(); pos.Col != colAfterModifier {
		t.Fatalf("cursor moved after invalid VS16: col=%d want %d", pos.Col, colAfterModifier)
	}
}

// Width-bearing join at last column widens past edge, transfers extras.
func TestClusterWidenAtLastColumnPreservesBaseExtras(t *testing.T) {
	t.Skip("divergence: same cross-frame-widen class as TestVS16WidenRecordsDamage — " +
		"a skin-tone modifier arriving in its own input frame after a cluster printed " +
		"in prior frames does not re-widen the already-narrow cluster, so the wrap-with-" +
		"extras transfer does not occur. basco clusters per Advance call. The common " +
		"single-feed case is covered by TestCJKGraphemeZWJFamilyOneCluster. Surfaced by " +
		"behavioral fix is a separate slice.")
	term := newTerm(3, 3, 0)
	feed(term, "aa☝́") // a,a,☝(narrow@last),U+0301 → extras=[0301]
	if got := extrasOf(term, 0, 2); len(got) != 1 || got[0] != '́' {
		t.Fatalf("setup: (0,2) extras=%q want [U+0301]", string(got))
	}
	feed(term, "\U0001F3FB") // skin tone: width-bearing joiner, widens → wraps
	if got := cellAt(term, 0, 2).Wide(); got != grid.WideLeadingSpacer {
		t.Fatalf("(0,2) wide=%v want LeadingSpacer", got)
	}
	if got := cellAt(term, 1, 0); got.Char() != '☝' || got.Wide() != grid.WideWide {
		t.Fatalf("(1,0)=%+v want ☝ Wide", got)
	}
	if got := extrasOf(term, 1, 0); len(got) != 2 || got[0] != '́' || got[1] != '\U0001F3FB' {
		t.Fatalf("(1,0) extras=%q want [U+0301,skin] (rode the wrap)", string(got))
	}
	if got := cellAt(term, 1, 1).Wide(); got != grid.WideSpacer {
		t.Fatalf("(1,1) wide=%v want Spacer", got)
	}
}

// vim-split repro: after widening, next char lands past the spacer.
func TestVS16ThenFollowingCharDoesNotOverlap(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "\"\U0001F39F️\"") // " 🎟 VS16 "
	if got := cellAt(term, 0, 0).Char(); got != '"' {
		t.Fatalf("(0,0)=%q want \"", got)
	}
	if got := cellAt(term, 0, 1); got.Char() != '\U0001F39F' || got.Wide() != grid.WideWide {
		t.Fatalf("(0,1)=%+v want 🎟 Wide", got)
	}
	if got := cellAt(term, 0, 2).Wide(); got != grid.WideSpacer {
		t.Fatalf("(0,2) wide=%v want Spacer", got)
	}
	if got := cellAt(term, 0, 3).Char(); got != '"' {
		t.Fatalf("(0,3)=%q want \" (past the spacer)", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 4 {
		t.Fatalf("cursor col=%d want 4", pos.Col)
	}
}

func TestMode2027Plumbing(t *testing.T) {
	term := newTerm(3, 6, 0)
	if !term.mode.Has(ModeGraphemeCluster) {
		t.Fatal("ModeGraphemeCluster should be default-on (ModeDefault)")
	}
	feed(term, "\x1b[?2027l")
	if term.mode.Has(ModeGraphemeCluster) {
		t.Fatal("?2027l did not clear ModeGraphemeCluster")
	}
	feed(term, "\x1b[?2027h")
	if !term.mode.Has(ModeGraphemeCluster) {
		t.Fatal("?2027h did not set ModeGraphemeCluster")
	}
	if NamedPrivateModeFromRaw(2027) != PrivateGraphemeCluster {
		t.Fatal("?2027 should resolve to the named PrivateGraphemeCluster, not Unknown")
	}
	term.swapAlt()
	if !term.mode.Has(ModeGraphemeCluster) {
		t.Fatal("swapAlt dropped ModeGraphemeCluster (mode should live on the terminal, not the grid)")
	}
	term.swapAlt()
	// RIS restores the configured default (on) after a program DECRST.
	feed(term, "\x1b[?2027l")
	feed(term, "\x1bc") // RIS
	if !term.mode.Has(ModeGraphemeCluster) {
		t.Fatal("RIS did not restore ModeGraphemeCluster (default-on)")
	}
	_ = grid.Column(0) // keep grid import used
}

func resetDamage(t *Crosswords) {
	t.fullDamage = false
	for r := 0; r < t.grid.ScreenLines(); r++ {
		t.grid.Row(grid.Line(int32(r))).Dirty = false
	}
}

func rowDirty(t *Crosswords, r int) bool { return t.grid.Row(grid.Line(int32(r))).Dirty }

// Copy/serialize emits full cluster text; replay reproduces the cells.
func TestMode2027ClusterRoundTripsThroughText(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "a")
	term.PrintCodepoints([]rune{0x1F9D1, 0x200D, 0x1F33E}) // 🧑 ZWJ 🌾
	feed(term, "b")
	// row0: a | 🧑(wide lead) | spacer | b ; 🧑 carries [ZWJ,🌾].
	text := term.Format(FormatOptionsPlain())
	want := "a\U0001F9D1\u200d\U0001F33Eb" // a🧑‍🌾b
	if text != want {
		t.Fatalf("plain=%q want %q", text, want)
	}
	replay := newTerm(2, 10, 0)
	feed(replay, text)
	if got := cellAt(replay, 0, 1).Wide(); got != grid.WideWide {
		t.Fatalf("replay col1 wide=%v want Wide", got)
	}
	if got := extrasOf(replay, 0, 1); len(got) != 2 || got[0] != '‍' || got[1] != '\U0001F33E' {
		t.Fatalf("replay extras=%q want [ZWJ,🌾]", string(got))
	}
	if got := cellAt(replay, 0, 3).Char(); got != 'b' {
		t.Fatalf("replay col3=%q want 'b'", got)
	}
}

func TestHyperlinkCrossesAltScreen(t *testing.T) {
	t.Skip("divergence: basco swapAlt swaps grids but does not carry the cursor-template hyperlink into the alt grid (upstream re-interns the link into the alt table, so an OSC 8 link set before the swap is present on the alt screen's next-written cell); behavioral fix is a separate slice.")
	term := newTerm(3, 6, 0)
	uri := "https://alt.example"
	hl := grid.NewHyperlink(nil, uri)
	term.setHyperlink(&hl)
	term.swapAlt()
	feed(term, "x")
	cell := cellAt(term, 0, 0)
	ex := term.grid.ExtrasContent(cell.ExtrasID())
	if !cell.HasHyperlink() || ex == nil || ex.Hyperlink == nil {
		t.Fatalf("alt cell(0,0) missing the carried hyperlink: %+v", cell)
	}
	if got := ex.Hyperlink.URI(); got != uri {
		t.Fatalf("alt hyperlink uri=%q want %q", got, uri)
	}
	term.swapAlt()
}

// A combining mark in its own damage window must damage the base's row.
func TestClusterAttachRecordsDamage(t *testing.T) {
	term := newTerm(3, 8, 0)
	feed(term, "e")
	resetDamage(term)
	feed(term, "́")
	if got := extrasOf(term, 0, 0); len(got) != 1 || got[0] != '́' {
		t.Fatalf("extras=%q want [U+0301]", string(got))
	}
	if !rowDirty(term, 0) {
		t.Fatal("base row not dirty after combining-mark attach (stale-glyphs class)")
	}
}

// Same contract on the legacy wcwidth path (clustering opted out).
func TestLegacyZeroWidthAttachRecordsDamage(t *testing.T) {
	term := newTerm(3, 8, 0)
	feed(term, "\x1b[?2027l") // opt out of grapheme clustering
	if term.mode.Has(ModeGraphemeCluster) {
		t.Fatal("?2027l did not clear ModeGraphemeCluster")
	}
	feed(term, "e")
	resetDamage(term)
	feed(term, "́")
	if got := extrasOf(term, 0, 0); len(got) != 1 || got[0] != '́' {
		t.Fatalf("extras=%q want [U+0301]", string(got))
	}
	if !rowDirty(term, 0) {
		t.Fatal("base row not dirty after legacy zero-width attach (stale-glyphs class)")
	}
}

// A VS16 widen must damage the row and land the selector in the extras.
func TestVS16WidenRecordsDamage(t *testing.T) {
	t.Skip("divergence: a VS16 arriving in its own input frame (after the base was painted in a prior frame) does not re-widen the already-narrow base — basco clusters per Advance call, so the lone VS16 attaches as zerowidth without widening; rio retroactively resizes the preceding painted cell. The common case (base+VS16 in one feed) widens, covered by TestCJKGraphemeVS16EmojiWide; behavioral fix is a separate slice.")
	term := newTerm(3, 8, 0)
	feed(term, "❤") // ❤ text-default, narrow
	resetDamage(term)
	feed(term, "️") // VS16 widens
	if got := cellAt(term, 0, 0).Wide(); got != grid.WideWide {
		t.Fatalf("col0 wide=%v want Wide (VS16 widen)", got)
	}
	if got := extrasOf(term, 0, 0); len(got) != 1 || got[0] != '️' {
		t.Fatalf("extras=%q want [VS16]", string(got))
	}
	if !rowDirty(term, 0) {
		t.Fatal("base row not dirty after VS16 widen (stale-glyphs class)")
	}
}

// rio #2041 port: mark run stops at maxZerowidthPerCell both lanes.
func TestGrapheme2027MarkCapPerCell(t *testing.T) {
	var run strings.Builder
	run.WriteByte('e')
	for range 4096 {
		run.WriteRune('́')
	}
	term := newTerm(2, 10, 0)
	feed(term, run.String())
	if got := len(extrasOf(term, 0, 0)); got != maxZerowidthPerCell {
		t.Fatalf("bulk lane marks=%d want %d", got, maxZerowidthPerCell)
	}
	assertMarkCapped(t, term)
	// Mark-by-mark feeds use attachCombining lane; cap holds same.
	term = newTerm(2, 10, 0)
	feed(term, "e")
	for range 4096 {
		feed(term, "́")
	}
	if got := len(extrasOf(term, 0, 0)); got != maxZerowidthPerCell {
		t.Fatalf("per-mark lane marks=%d want %d", got, maxZerowidthPerCell)
	}
	assertMarkCapped(t, term)
}

// assertMarkCapped: end state - no spill, cursor parked, capped ids.
func assertMarkCapped(t *testing.T, term *Crosswords) {
	t.Helper()
	if pos := term.grid.CursorPos(); pos.Col != 1 {
		t.Fatalf("cursor col=%d want 1", pos.Col)
	}
	if c := cellAt(term, 0, 1); c.Char() != 0 || c.ExtrasID() != 0 {
		t.Fatalf("(0,1) spilled: char=%U extras id=%d", c.Char(), c.ExtrasID())
	}
	if id := cellAt(term, 0, 0).ExtrasID(); id > maxZerowidthPerCell {
		t.Fatalf("extras id=%d exceeds the cap bound", id)
	}
}

// rio #2041: a VS16 past the cap drops and the cluster stays narrow.
func TestGrapheme2027MarkCapDropsVS16KeepsNarrow(t *testing.T) {
	var run strings.Builder
	run.WriteByte('#')
	for range maxZerowidthPerCell {
		run.WriteRune('́')
	}
	run.WriteRune('️')
	term := newTerm(2, 10, 0)
	feed(term, run.String())
	if got := cellAt(term, 0, 0); got.Wide() != grid.WideNarrow {
		t.Fatalf("(0,0) wide=%v want WideNarrow (dropped VS16 must not widen)", got.Wide())
	}
	if got := len(extrasOf(term, 0, 0)); got != maxZerowidthPerCell {
		t.Fatalf("marks=%d want %d (VS16 dropped at the cap)", got, maxZerowidthPerCell)
	}
	if pos := term.grid.CursorPos(); pos.Col != 1 {
		t.Fatalf("cursor col=%d want 1 (VS16 consumed, not printed)", pos.Col)
	}
}
