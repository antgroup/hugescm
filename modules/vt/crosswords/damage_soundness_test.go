package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// The suite's single highest-value test, a randomized soundness differential for the damage model: every row whose VISIBLE content changed since the last reset must be covered by the reported damage (per-row Row.Dirty, coalesced by fullDamage for full-screen ops). basco model = fullDamage (bool) + Row.Dirty; adaptation snapshots each row's (C, Wide, zerowidth, grapheme-flag) content and any snapshot-changed row after a chunk must have Row.Dirty OR fullDamage set — the converse is NOT required (over-reporting allowed), this targets under-reporting (the "stale glyphs until you scroll" class). Bare-continuation codepoints (lone U+0301) are their own chunk so the cross-frame attach lands in its own damage window (the exact class the randomized harness targets).

type cellSnap struct {
	c     rune
	wide  grid.Wide
	zw    []rune
	graph bool
}

func snapshotRows(t *Crosswords, rows, cols int) [][]cellSnap {
	out := make([][]cellSnap, rows)
	for r := range rows {
		row := t.grid.Row(grid.Line(int32(r)))
		s := make([]cellSnap, cols)
		for c := range cols {
			cell := row.At(grid.Column(c))
			var zw []rune
			if ex := t.grid.ExtrasContent(cell.ExtrasID()); ex != nil {
				zw = append(zw, ex.Zerowidth...)
			}
			s[c] = cellSnap{c: cell.Char(), wide: cell.Wide(), zw: zw, graph: cell.Marks().Has(grid.FlagGrapheme)}
		}
		out[r] = s
	}
	return out
}

func rowsChanged(before, after [][]cellSnap) []int {
	var changed []int
	for r := range before {
		same := len(before[r]) == len(after[r])
		for c := 0; same && c < len(before[r]); c++ {
			b, a := before[r][c], after[r][c]
			if b.c != a.c || b.wide != a.wide || b.graph != a.graph || !runesEq(b.zw, a.zw) {
				same = false
			}
		}
		if !same {
			changed = append(changed, r)
		}
	}
	return changed
}

// lcgStep is a deterministic LCG (a Go test may seed its own LCG deterministically — the harness forbids Math.random in workflow scripts).
type lcg struct{ state uint64 }

func (l *lcg) next(bound int) int {
	l.state = l.state*6364136223846793005 + 1
	return int((l.state >> 33) % uint64(bound))
}

func TestDamageCoversEveryContentChange(t *testing.T) {
	const (
		cols  = 40
		rows  = 12
		iters = 600
	)
	term := newTerm(rows, cols, rows) // scrollback so scrolls/su land in history

	// A menu of operation chunks spanning the parser surfaces: plain text, wide, combining (incl. a lone 0301 in its own chunk — the target class), control moves, erases, insert/delete lines, scroll region, alt screen.
	ops := []string{
		"abAB12", "中", "a中b", "́", "abc中",
		"\n", "\r", "\r\n", "\t", "\x1bD", "\x1bM", "\x08",
		"\x1b[H", "\x1b[1;1H", "\x1b[2;2H", "\x1b[3;5H",
		"\x1b[K", "\x1b[0K", "\x1b[1K", "\x1b[2K",
		"\x1b[J", "\x1b[0J", "\x1b[1J", "\x1b[2J",
		"\x1b[X", "\x1b[3X", "\x1b[P", "\x1b[2P", "\x1b[@", "\x1b[2@",
		"\x1b[L", "\x1b[2L", "\x1b[M", "\x1b[2M",
		"\x1b[2;8r", "\x1b[1;9r", "\x1b[r",
		"\x1b[?1049h", "\x1b[?1049l",
	}

	rng := lcg{state: 0x9E37_79B9_7F4A_7C15}
	prev := snapshotRows(term, rows, cols)

	for i := range iters {
		chunk := ops[rng.next(len(ops))]
		resetDamage(term)
		feed(term, chunk)
		cur := snapshotRows(term, rows, cols)
		changed := rowsChanged(prev, cur)
		if !term.fullDamage {
			for _, r := range changed {
				if !rowDirty(term, r) {
					t.Fatalf("iter %d chunk %q: row %d content changed but was not reported dirty (under-reporting — stale-glyphs class)", i, chunk, r)
				}
			}
		}
		// fullDamage covers the whole viewport, so any change is implicitly reported — no per-row assertion needed in that branch.
		prev = cur
	}
}
