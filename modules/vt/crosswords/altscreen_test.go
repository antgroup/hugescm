package crosswords

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// Pins alt-screen modes 47/1047/1049 and the ?1048 saved-cursor slot.

// altPlain is the trimmed plain-text dump of the active screen.
func altPlain(term *Crosswords) string { return term.Format(FormatOptionsPlain()) }

// TestAltScreenMode47LegacySwapRetainsAltContent pins 47 swap-no-save.
func TestAltScreenMode47LegacySwapRetainsAltContent(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, "1A")

	feed(term, "\x1b[?47h")
	if !term.mode.Has(ModeAltScreen) {
		t.Fatal("?47h should enter the alternate screen")
	}
	if got := altPlain(term); got != "" {
		t.Fatalf("fresh alt screen = %q, want empty", got)
	}
	// Live cursor position copied on entry: "2B" paints two cols in, not home.
	feed(term, "2B")
	assertRow(t, term, 0, "  2B", "alt after 47h+2B (cursor copied from primary)")

	feed(term, "\x1b[?47l")
	if term.mode.Has(ModeAltScreen) {
		t.Fatal("?47l should return to the primary screen")
	}
	assertRow(t, term, 0, "1A", "primary kept its contents")

	// Mode 47 neither saves nor clears the alternate screen.
	feed(term, "\x1b[?47h")
	assertRow(t, term, 0, "  2B", "mode 47 retains the alt contents across exits")
}

// TestAltScreenMode47CursorStyleCopiedBothDirections pins 2-way copy.
func TestAltScreenMode47CursorStyleCopiedBothDirections(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, "\x1b[31m")
	feed(term, "\x1b[?47h")
	if fg := template(term).FG; fg.Kind != grid.ColorNamed || fg.Named != 1 {
		t.Fatalf("after 47h the alt cursor template fg=%+v, want red (copied)", fg)
	}
	feed(term, "\x1b[32m")
	feed(term, "\x1b[?47l")
	if fg := template(term).FG; fg.Kind != grid.ColorNamed || fg.Named != 2 {
		t.Fatalf("after 47l the primary cursor template fg=%+v, want green (copied back)", fg)
	}
}

// TestAltScreenMode1047ClearsAltOnExit pins 1047 clearing alt on exit.
func TestAltScreenMode1047ClearsAltOnExit(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, "1A")
	feed(term, "\x1b[?1047h")
	if got := altPlain(term); got != "" {
		t.Fatalf("fresh alt screen = %q, want empty", got)
	}
	feed(term, "2B")
	assertRow(t, term, 0, "  2B", "alt after 1047h+2B")

	feed(term, "\x1b[?1047l")
	assertRow(t, term, 0, "1A", "primary kept its contents on exit")

	// The alt was wiped on the way out: re-entry starts blank.
	feed(term, "\x1b[?1047h")
	if got := altPlain(term); got != "" {
		t.Fatalf("mode 1047 re-entry = %q, want empty (alt cleared on exit)", got)
	}
}

// TestAltScreenMode1047CursorStyleCopiedBothDirections pins 2-way copy.
func TestAltScreenMode1047CursorStyleCopiedBothDirections(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, "\x1b[31m")
	feed(term, "\x1b[?1047h")
	if fg := template(term).FG; fg.Kind != grid.ColorNamed || fg.Named != 1 {
		t.Fatalf("after 1047h the alt cursor template fg=%+v, want red (copied)", fg)
	}
	feed(term, "\x1b[32m")
	feed(term, "\x1b[?1047l")
	if fg := template(term).FG; fg.Kind != grid.ColorNamed || fg.Named != 2 {
		t.Fatalf("after 1047l the primary cursor template fg=%+v, want green (copied back)", fg)
	}
}

// TestAltScreenMode1049RestoresCursorOnPrimary pins 1049 save/restore.
func TestAltScreenMode1049RestoresCursorOnPrimary(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, "1A")
	feed(term, "\x1b[?1049h")
	if got := altPlain(term); got != "" {
		t.Fatalf("fresh alt screen = %q, want empty", got)
	}
	feed(term, "2B")
	assertRow(t, term, 0, "  2B", "alt after 1049h+2B")

	feed(term, "\x1b[?1049l")
	assertRow(t, term, 0, "1A", "primary kept its contents on exit")
	// Exit restores the saved primary cursor: "C" appends to "1A".
	feed(term, "C")
	assertRow(t, term, 0, "1AC", "post-exit cursor restored to the saved position")

	// Re-entry blanks the alt again (1049 clears ON ENTRY).
	feed(term, "\x1b[?1049h")
	if got := altPlain(term); got != "" {
		t.Fatalf("mode 1049 re-entry = %q, want empty (alt cleared on entry)", got)
	}
}

// TestAltScreen1048SaveRestoreCursorSlot pins ?1048 pos, wrap, template.
func TestAltScreen1048SaveRestoreCursorSlot(t *testing.T) {
	// Position: restore returns to saved point, past the 'B' after the save.
	term := newTerm(5, 10, 0)
	feed(term, "\x1b[1;5HA") // A at (0,4), cursor now (0,5)
	feed(term, "\x1b[?1048h")
	feed(term, "\x1b[1;1H")
	feed(term, "B")
	feed(term, "\x1b[?1048l")
	feed(term, "X")
	assertRow(t, term, 0, "B   AX", "?1048 restore lands at the saved position")

	// Pending wrap: restored cursor carries it; X wraps to next row.
	term2 := newTerm(5, 5, 0)
	feed(term2, "\x1b[1;5HA")
	feed(term2, "\x1b[?1048h")
	feed(term2, "\x1b[1;1H")
	feed(term2, "B")
	feed(term2, "\x1b[?1048l")
	feed(term2, "X")
	if got := altPlain(term2); got != "B   A\nX" {
		t.Fatalf("?1048 saved pending-wrap: %q, want \"B   A\\nX\"", got)
	}

	// Style: the saved template rides along (ghostty saveCursor "bold" case).
	term3 := newTerm(3, 5, 0)
	feed(term3, "\x1b[1m")
	feed(term3, "\x1b[?1048h")
	feed(term3, "\x1b[0m")
	feed(term3, "\x1b[?1048l")
	if flags := template(term3).Flags; flags&grid.FlagBold == 0 {
		t.Fatalf("?1048 restore lost the saved style: flags=%+v", flags)
	}
}

// TestAltScreen1048SavedCursorOriginMode pins origin restore abs point.
func TestAltScreen1048SavedCursorOriginMode(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, "\x1b[?6h") // origin mode on
	feed(term, "\x1b7")    // save (cursor home, absolute (0,0))
	feed(term, "\x1b[2;4r")
	feed(term, "\x1b8")
	feed(term, "X")
	if got := altPlain(term); got != "X" {
		t.Fatalf("origin-mode save/restore: %q, want \"X\"", got)
	}
	if p := term.grid.CursorPos(); p.Row != 0 || p.Col != 1 {
		t.Fatalf("cursor after restore+%s = %v, want (0,1)", "X", p)
	}
}

// TestAltScreenSavedCursorClampedByShrink pins shrink clamps saved cursor.
func TestAltScreenSavedCursorClampedByShrink(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, "\x1b[1;10H") // cursor to the last column
	feed(term, "\x1b7")
	term.SetSize(5, 5)
	term.grid.RestoreCursor()
	feed(term, "X")
	if got := altPlain(term); got != "    X" {
		t.Fatalf("saved cursor after shrink: %q, want \"    X\" (clamped to col 4)", got)
	}
}

// TestAltScreenResetClearsSavedCursorAndOrigin pins RIS clears both.
func TestAltScreenResetClearsSavedCursorAndOrigin(t *testing.T) {
	term := newTerm(5, 10, 0)
	feed(term, "\x1b[3;5H\x1b[31m\x1b7") // non-home point, styled template
	if p := term.grid.SavedCursorPos(); p.Row == 0 && p.Col == 0 {
		t.Fatal("setup: saved cursor should be non-home")
	}
	feed(term, "\x1bc")
	if st := *term.grid.SavedCursorTemplate(); st.StyleID() != 0 || st.IsBGOnly() {
		t.Fatalf("RIS left the saved template styled: cell=%#x", uint64(st))
	}
	if p := term.grid.SavedCursorPos(); p.Row != 0 || p.Col != 0 {
		t.Fatalf("RIS left the saved position at %v", p)
	}

	// Origin mode: RIS resets the mode and homess the cursor.
	term2 := newTerm(5, 10, 0)
	feed(term2, "\x1b[3;5H\x1b[?6h")
	feed(term2, "\x1bc")
	if term2.mode.Has(ModeOrigin) {
		t.Fatal("RIS left origin mode set")
	}
	if p := term2.grid.CursorPos(); p.Row != 0 || p.Col != 0 {
		t.Fatalf("cursor after RIS = %v, want home (0,0)", p)
	}
}

// TestAltScreenRISReturnsToPrimary pins RIS swaps back pre-reset.
func TestAltScreenRISReturnsToPrimary(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, "P")
	primary := term.grid // pointer identity is the swap-under-test

	feed(term, "\x1b[?1049h")
	if term.grid == primary || term.inactiveGrid == nil {
		t.Fatal("setup: ?1049h should swap to the alt grid")
	}
	feed(term, "A")
	feed(term, "\x1bc") // RIS from the alt screen

	if term.grid != primary {
		t.Fatal("RIS on the alt screen must swap back to the primary grid")
	}
	if term.mode.Has(ModeAltScreen) {
		t.Fatal("RIS must clear the alt-screen mode bit")
	}
	if got := altPlain(term); got != "" {
		t.Fatalf("primary after RIS = %q, want reset", got)
	}

	// DECRQM ?1049 now reads reset truthfully (mode bit + active grid agree).
	term2, buf := newTermW(5, 5, 0)
	feed(term2, "\x1b[?1049hA\x1bc\x1b[?1049$p")
	if !strings.Contains(buf.String(), "\x1b[?1049;2$y") {
		t.Fatalf("DECRQM ?1049 after RIS = %q, want reset (\\x1b[?1049;2$y)", buf.String())
	}

	// ?1049l is a no-op after RIS; ?1049h re-enters the alt cleanly.
	feed(term, "\x1b[?1049l")
	if term.grid != primary {
		t.Fatal("?1049l after RIS must not swap again (already on the primary)")
	}
	feed(term, "\x1b[?1049h")
	if term.grid == primary {
		t.Fatal("?1049h after RIS should re-enter the alt grid")
	}
	feed(term, "\x1b[?1049l")
	if term.grid != primary {
		t.Fatal("?1049l should return to the primary grid")
	}
}
