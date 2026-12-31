package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// The row blank memo (grid.Row.Blank) must never lie about content: true means every cell is the zero Cell, so an erase that consults the memo may skip the write and the dirty mark. The invariant sweep rides the same randomized operation menu as the damage soundness differential, adding the bg-colored erase arms (an erase carrying a background writes non-zero cells and is NOT blank — the ghostty 2178e635d rule).
func TestBlankBitNeverCoversContent(t *testing.T) {
	ops := []string{
		"abAB12", "中", "a中b", "́", "abc中", "\t",
		"\n", "\r", "\r\n", "\x1bD", "\x1bM", "\x08",
		"\x1b[H", "\x1b[1;1H", "\x1b[2;2H", "\x1b[3;5H",
		"\x1b[K", "\x1b[0K", "\x1b[1K", "\x1b[2K",
		"\x1b[J", "\x1b[0J", "\x1b[1J", "\x1b[2J",
		"\x1b[41m\x1b[2J\x1b[m", "\x1b[44m\x1b[2K\x1b[m", "\x1b[48;5;1m\x1b[1J\x1b[m",
		"\x1b[3;5r\x1b[2J\x1b[r",
		"\x1b[?1049h", "\x1b[?1049l",
		"\x1b]133;A\x1b\\", "\x1b]133;B\x1b\\",
	}
	const rows, cols = 12, 40
	term := newTerm(rows, cols, rows)
	rng := lcg{state: 0x9E37_79B9_7F4A_7C15}
	for i := range 600 {
		chunk := ops[rng.next(len(ops))]
		feed(term, chunk)
		for r := range rows {
			row := term.grid.Row(grid.Line(int32(r)))
			if !row.Blank() {
				continue
			}
			for c := range cols {
				if cell := row.At(grid.Column(c)); cell != 0 {
					t.Fatalf("iter %d chunk %q: row %d col %d holds %#x but the row claims blank", i, chunk, r, c, uint64(cell))
				}
			}
		}
	}
}

// ED 1 on the second row must erase row 0; the cursor row is erased only through the cursor column.
func TestED1ErasesRowAboveCursorOnSecondLine(t *testing.T) {
	term := newTerm(10, 10, 0)
	feed(term, "AAAAAAAAAA\r\nBBBBBBBBBB\x1b[2;6H\x1b[1J")
	for c := range 10 {
		if got := cellAt(term, 0, grid.Column(c)).Char(); got != 0 {
			t.Fatalf("row 0 col %d survived ED 1: %q", c, got)
		}
	}
	for c := range 10 {
		got := cellAt(term, 1, grid.Column(c)).Char()
		want := rune(0)
		if c >= 6 {
			want = 'B'
		}
		if got != want {
			t.Fatalf("row 1 col %d = %q want %q", c, got, want)
		}
	}
}

// A repeated ED 2 on an already-blank screen is bit-identical: no full damage and no row dirty, so the renderer's frozen row snapshots survive (the erase-family win this bit exists for).
func TestEraseOnBlankScreenBooksNoDamage(t *testing.T) {
	term := newTerm(12, 40, 12)
	feed(term, "hello 中 world\r\nsecond line")
	feed(term, "\x1b[2J")
	if !term.fullDamage {
		t.Fatal("first ED 2 after content archived rows: full damage expected")
	}
	resetDamage(term)
	feed(term, "\x1b[2J")
	if term.fullDamage {
		t.Fatal("second ED 2 on an already-blank screen booked full damage")
	}
	for r := range 12 {
		if rowDirty(term, r) {
			t.Fatalf("row %d still dirty after a no-op ED 2", r)
		}
		if !term.grid.Row(grid.Line(int32(r))).Blank() {
			t.Fatalf("row %d not blank after ED 2", r)
		}
	}
}

// An erase carrying a background writes non-zero cells: the rows change, the memo must drop, and the damage must book (2178e635d).
func TestEraseWithBackgroundDamagesAndDropsBlank(t *testing.T) {
	term := newTerm(12, 40, 12)
	feed(term, "\x1b[41m\x1b[2J")
	if !term.fullDamage {
		t.Fatal("bg-colored ED 2 booked no damage")
	}
	for r := range 12 {
		if term.grid.Row(grid.Line(int32(r))).Blank() {
			t.Fatalf("row %d erased with a red background still claims blank", r)
		}
	}
}

// The blank memo is cell-level; the OSC 133 prompt mark is row-level — a prompt-marked blank row erased to def blank must still book its damage (the reset clears the mark).
func TestPromptMarkedBlankRowStillDamages(t *testing.T) {
	term := newTerm(12, 40, 12)
	feed(term, "\x1b]133;A\x1b\\")
	if term.grid.Row(0).SemanticPrompt() == grid.SemanticPromptNone {
		t.Fatal("OSC 133 A did not mark the row")
	}
	if !term.grid.Row(0).Blank() {
		t.Fatal("a prompt mark alone should not unblank a row")
	}
	resetDamage(term)
	feed(term, "\x1b[2J")
	if term.grid.Row(0).SemanticPrompt() != grid.SemanticPromptNone {
		t.Fatal("ED 2 left the prompt mark on a blank row")
	}
	if !term.fullDamage {
		t.Fatal("prompt-marked row cleared by ED 2 booked no damage")
	}
}

// A selection active across an otherwise no-op ED 2 must still book full damage — dropping the selection visually changes the rows even though no cell byte moved.
func TestEraseOnBlankScreenWithSelectionStillDamages(t *testing.T) {
	term := newTerm(12, 40, 12)
	feed(term, "\x1b[2J")
	term.SetSelection(NewSelection(SelectionSimple, grid.NewPos(grid.Line(3), grid.Column(2)), SideLeft))
	feed(term, "\x1b[2J\x1b[2J")
	if !term.fullDamage {
		t.Fatal("no-op ED 2 with a live selection booked no damage")
	}
}

// BenchmarkClearStorm measures the repeated-ERASE workload the blank bit targets (shells drawing prompts, ncurses refreshes): ED 2 over a screen already blank past line 1 — every reset after the first rides the fast path (no memset, no dirty, no full damage).
func BenchmarkClearStorm(b *testing.B) {
	term := newTerm(24, 80, 24)
	feed(term, "\x1b[2J")
	b.ReportAllocs()
	for b.Loop() {
		feed(term, "\x1b[Hline\r\n\x1b[2J")
	}
	b.StopTimer()
}

// BenchmarkClearStormBg is the A/B arm: the same cycle with a bg-colored fill, so every erase must rewrite all 24 rows (the pre-blank-bit cost shape).
func BenchmarkClearStormBg(b *testing.B) {
	term := newTerm(24, 80, 24)
	feed(term, "\x1b[2J")
	b.ReportAllocs()
	for b.Loop() {
		feed(term, "\x1b[Hline\r\n\x1b[41m\x1b[2J\x1b[49m")
	}
	b.StopTimer()
}
