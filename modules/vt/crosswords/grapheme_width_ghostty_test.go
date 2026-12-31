package crosswords

// grapheme_width_ghostty_test.go — the terminal width kernel follows ghostty: valid VS15 narrows,
// VS16 widens, visible tails widen the cluster, invalid selectors drop, and the same effects apply
// when the tail arrives in a later inject than its base.

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

func TestGhosttyVariationSelectorWidths(t *testing.T) {
	cases := []struct {
		name   string
		feed   string
		width  grid.Wide
		cursor int
		extras string
	}{
		{"VS15 narrows wide emoji", "☔︎", grid.WideNarrow, 1, "︎"},
		{"VS15 narrows thumbs up", "👍︎", grid.WideNarrow, 1, "︎"},
		{"VS15 keeps narrow base", "❤︎", grid.WideNarrow, 1, "︎"},
		{"VS16 widens ticket", "🎟️", grid.WideWide, 2, "️"},
		{"invalid VS15 on brain is ignored", "🧠︎", grid.WideWide, 2, ""},
		{"VS15 then VS16 keeps narrow (selector not a base)", "⌛︎️", grid.WideNarrow, 1, "︎"},
		{"redundant selectors on ascii drop", "x️️", grid.WideNarrow, 1, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			term := newTerm(2, 10, 0)
			feed(term, tc.feed)
			cell := cellAt(term, 0, 0)
			if cell.Wide() != tc.width {
				t.Fatalf("lead wide=%v want %v", cell.Wide(), tc.width)
			}
			if got := string(extrasOf(term, 0, 0)); got != tc.extras {
				t.Fatalf("extras=%q want %q", got, tc.extras)
			}
			if pos := term.grid.CursorPos(); int(pos.Col) != tc.cursor {
				t.Fatalf("cursor col=%d want %d", pos.Col, tc.cursor)
			}
		})
	}
}

func TestGhosttyVariationSelectorAcrossFrames(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "☔")
	feed(term, "︎")
	if cell := cellAt(term, 0, 0); cell.Wide() != grid.WideNarrow {
		t.Fatalf("VS15 across frames: wide=%v want narrow", cell.Wide())
	}
	if pos := term.grid.CursorPos(); pos.Col != 1 || term.grid.CursorShouldWrap() {
		t.Fatalf("VS15 across frames: cursor=%v wrap=%v want col1", pos, term.grid.CursorShouldWrap())
	}
	if got := string(extrasOf(term, 0, 0)); got != "︎" {
		t.Fatalf("extras=%q want [VS15]", got)
	}

	term = newTerm(2, 10, 0)
	feed(term, "🎟")
	feed(term, "️")
	if cell := cellAt(term, 0, 0); cell.Wide() != grid.WideWide {
		t.Fatalf("VS16 across frames: wide=%v want wide", cell.Wide())
	}
	if cell := cellAt(term, 0, 1); cell.Wide() != grid.WideSpacer {
		t.Fatalf("VS16 across frames: tail=%v want spacer", cell.Wide())
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("VS16 across frames: cursor col=%d want 2", pos.Col)
	}

	// Invalid selector in a later inject is dropped, not attached.
	term = newTerm(2, 10, 0)
	feed(term, "🧠")
	feed(term, "︎")
	if cell := cellAt(term, 0, 0); cell.Wide() != grid.WideWide {
		t.Fatalf("invalid VS across frames: wide=%v want wide", cell.Wide())
	}
	if got := string(extrasOf(term, 0, 0)); got != "" {
		t.Fatalf("invalid VS across frames: extras=%q want none", got)
	}
}

func TestGhosttySkinToneAcrossFrames(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "✌") // narrow text-default emoji
	feed(term, "\U0001F3FB")
	if cell := cellAt(term, 0, 0); cell.Wide() != grid.WideWide {
		t.Fatalf("tone across frames: wide=%v want wide", cell.Wide())
	}
	if got := string(extrasOf(term, 0, 0)); got != "\U0001F3FB" {
		t.Fatalf("tone across frames: extras=%q", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("tone across frames: cursor col=%d want 2", pos.Col)
	}
}

// A lone VS15 at the pending-wrap column narrows the cell under the parked cursor and clears the wrap.
func TestGhosttyVS15AtPendingWrap(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "ab☔") // wide ☔ at cols 2-3 parks the cursor on the spacer
	feed(term, "︎")
	cell := cellAt(term, 0, 2)
	if cell.Char() != '☔' || cell.Wide() != grid.WideNarrow {
		t.Fatalf("(0,2)=%q wide=%v want narrow umbrella", string(cell.Char()), cell.Wide())
	}
	if term.grid.CursorShouldWrap() {
		t.Fatal("VS15 must clear the pending wrap")
	}
	if pos := term.grid.CursorPos(); pos.Col != 3 {
		t.Fatalf("cursor col=%d want 3", pos.Col)
	}
}

// Visible continuations split across injects join the previous cell's cluster and widen it.
func TestGhosttyVisibleTailAcrossFrames(t *testing.T) {
	t.Run("devanagari conjunct", func(t *testing.T) {
		term := newTerm(2, 10, 0)
		feed(term, "क्")
		feed(term, "ष")
		if cell := cellAt(term, 0, 0); cell.Char() != 'क' || cell.Wide() != grid.WideWide {
			t.Fatalf("(0,0)=%q wide=%v want ka wide", string(cell.Char()), cell.Wide())
		}
		if got := string(extrasOf(term, 0, 0)); got != "्ष" {
			t.Fatalf("extras=%q want [virama, sa]", got)
		}
		if pos := term.grid.CursorPos(); pos.Col != 2 {
			t.Fatalf("cursor col=%d want 2", pos.Col)
		}
	})

	t.Run("hangul jamo", func(t *testing.T) {
		term := newTerm(2, 10, 0)
		feed(term, "ᄀ")
		feed(term, "ᅡ")
		feed(term, "ᆨ")
		if cell := cellAt(term, 0, 0); cell.Wide() != grid.WideWide {
			t.Fatalf("(0,0) wide=%v want the jamo cluster wide", cell.Wide())
		}
		if got := string(extrasOf(term, 0, 0)); got != "ᅡᆨ" {
			t.Fatalf("extras=%q want [V, T]", got)
		}
	})

	t.Run("ri pair parity", func(t *testing.T) {
		term := newTerm(2, 10, 0)
		feed(term, "🇨")
		feed(term, "🇳")
		if got := string(extrasOf(term, 0, 0)); got != "🇳" {
			t.Fatalf("extras=%q want the second RI joined to the pair", got)
		}
		feed(term, "🇨") // odd run: a third RI starts a new wide cell
		if cell := cellAt(term, 0, 2); cell.Char() != '🇨' || cell.Wide() != grid.WideWide {
			t.Fatalf("(0,2)=%q wide=%v want the lone RI wide", string(cell.Char()), cell.Wide())
		}
		if pos := term.grid.CursorPos(); pos.Col != 4 {
			t.Fatalf("cursor col=%d want 4", pos.Col)
		}
	})

	t.Run("zwj extpict", func(t *testing.T) {
		term := newTerm(2, 10, 0)
		feed(term, "❤")
		feed(term, "\u200d")
		feed(term, "👍")
		if cell := cellAt(term, 0, 0); cell.Char() != '❤' || cell.Wide() != grid.WideWide {
			t.Fatalf("(0,0)=%q wide=%v want heart wide", string(cell.Char()), cell.Wide())
		}
		if got := string(extrasOf(term, 0, 0)); got != "\u200d👍" {
			t.Fatalf("extras=%q want [ZWJ, thumbs]", got)
		}
	})
}

// Widening at the last column transfers the cluster to the next row.
func TestGhosttyWidenAtLastColumnWraps(t *testing.T) {
	term := newTerm(2, 20, 10)
	feed(term, "aaaaaaaaaaaaaaaaaaa") // 19 cols
	feed(term, "❤")                   // narrow at 19, cursor parked
	if !term.grid.CursorShouldWrap() {
		t.Fatal("setup: heart must park the pending wrap")
	}
	feed(term, "\u200d")
	feed(term, "👍")
	base := cellAt(term, 1, 0)
	if base.Char() != '❤' || base.Wide() != grid.WideWide {
		t.Fatalf("(1,0)=%q wide=%v want the heart wide on the wrapped row", string(base.Char()), base.Wide())
	}
	if got := string(extrasOf(term, 1, 0)); got != "\u200d👍" {
		t.Fatalf("extras=%q want [ZWJ, thumbs]", got)
	}
	if got := cellAt(term, 0, 19).Wide(); got != grid.WideLeadingSpacer {
		t.Fatalf("(0,19) wide=%v want the wrap's leading spacer", got)
	}
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 2 {
		t.Fatalf("cursor=%v want (1,2)", pos)
	}
}

// TestGhosttyPrependClusterWidth pins ghostty's buffered kernel: a Prepend lead (U+0600)
// followed by a visible tail widens the cluster to 2 cells.
func TestGhosttyPrependClusterWidth(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "؀a")
	if cell := cellAt(term, 0, 0); cell.Char() != 0x0600 || cell.Wide() != grid.WideWide {
		t.Fatalf("(0,0)=%q wide=%v want prepend lead wide", string(cell.Char()), cell.Wide())
	}
	if got := string(extrasOf(term, 0, 0)); got != "a" {
		t.Fatalf("extras=%q want [a]", got)
	}
	if pos := term.grid.CursorPos(); pos.Col != 2 {
		t.Fatalf("cursor col=%d want 2", pos.Col)
	}
	// Ghostty's kernel test vector: Prepend + emoji modifier is also wide.
	if w := (&Crosswords{}).clusterWidth([]rune{0x0600, 0x0600, 'a'}); w != 2 {
		t.Fatalf("clusterWidth(Prepend Prepend a)=%d want 2", w)
	}
	if w := (&Crosswords{}).clusterWidth([]rune{0x0600, 0x1F3FB}); w != 2 {
		t.Fatalf("clusterWidth(Prepend modifier)=%d want 2", w)
	}
}

// TestGhosttyPrependAcrossFrames pins GB9b buffering: a Prepend at the end of one inject glues to the next codepoint (ASCII bulk, wide, or another Prepend), and a control before it flushes the pending cluster.
func TestGhosttyPrependAcrossFrames(t *testing.T) {
	t.Run("ascii next frame", func(t *testing.T) {
		term := newTerm(2, 10, 0)
		feed(term, "\u0600")
		feed(term, "a")
		cell := cellAt(term, 0, 0)
		if cell.Char() != 0x0600 || cell.Wide() != grid.WideWide || string(extrasOf(term, 0, 0)) != "a" {
			t.Fatalf("(0,0)=%q wide=%v extras=%q want prepend lead wide + a", string(cell.Char()), cell.Wide(), extrasOf(term, 0, 0))
		}
		if pos := term.grid.CursorPos(); pos.Col != 2 {
			t.Fatalf("cursor col=%d want 2", pos.Col)
		}
	})
	t.Run("wide next frame", func(t *testing.T) {
		term := newTerm(2, 10, 0)
		feed(term, "\u0600")
		feed(term, "世")
		cell := cellAt(term, 0, 0)
		if cell.Char() != 0x0600 || cell.Wide() != grid.WideWide || string(extrasOf(term, 0, 0)) != "世" {
			t.Fatalf("(0,0)=%q wide=%v extras=%q want prepend lead wide + 世", string(cell.Char()), cell.Wide(), extrasOf(term, 0, 0))
		}
	})
	t.Run("control flushes pending", func(t *testing.T) {
		term := newTerm(2, 10, 0)
		feed(term, "\u0600")
		feed(term, "\r\n")
		feed(term, "a")
		cell := cellAt(term, 1, 0)
		if cell.Char() != 'a' || cell.Wide() != grid.WideNarrow {
			t.Fatalf("(1,0)=%q wide=%v want plain a", string(cell.Char()), cell.Wide())
		}
	})
}
