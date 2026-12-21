package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// legacy RFC 0019 C0-2 pin: 2027 lays a ZWJ family as wide pair + zero-width tails.

// printEsc feeds prefixes the legacy-lane reset before the payload.
func printEsc(term *Crosswords, s string) { feed(term, s) }

func TestZWJFamilyIsOneCluster2027(t *testing.T) {
	// Rows: ZWJ family, ZWJ pairs, skin tone, RI pair, VS16-led tail, plain
	// wide — each is expected to form one cluster under mode 2027.
	battery := []struct {
		text string
		tail []rune // every member after the lead, as the lead's zero-width tail
	}{
		{"\U0001F468\u200d\U0001F469\u200d\U0001F467\u200d\U0001F466", []rune("\u200d\U0001F469\u200d\U0001F467\u200d\U0001F466")},
		{"\U0001F9D1\u200d\U0001F4BB", []rune("\u200d\U0001F4BB")},
		{"\U0001F9D1\u200d\U0001F91D\u200d\U0001F9D1", []rune("\u200d\U0001F91D\u200d\U0001F9D1")},
		{"\U0001F44D\U0001F3FB", []rune("\U0001F3FB")},
		{"\U0001F1E8\U0001F1F3", []rune("\U0001F1F3")},
		{"❤️\u200d\U0001F525", []rune("️\u200d\U0001F525")},
		{"\U0001F602", nil}, // 😀 plain wide
	}
	for _, b := range battery {
		t.Run(string([]rune(b.text)), func(t *testing.T) {
			for _, follow := range []string{"", "XY"} {
				term := newTerm(3, 12, 0)
				s := b.text + follow
				feed(term, s)
				if got := cellAt(term, 0, 0).Wide(); got != grid.WideWide {
					t.Fatalf("col0 wide=%v want WideWide (%q + follow %q)", got, b.text, follow)
				}
				if got := cellAt(term, 0, 1).Wide(); got != grid.WideSpacer {
					t.Fatalf("col1 wide=%v want WideSpacer (side-by-side members = the twins defect's vt form)", got)
				}
				tail := extrasOf(term, 0, 0)
				if len(tail) != len(b.tail) {
					t.Fatalf("lead tails=%q want %q (lost cluster members draw per-cell)", string(tail), string(b.tail))
				}
				for i := range tail {
					if tail[i] != b.tail[i] {
						t.Fatalf("lead tails=%q want %q", string(tail), string(b.tail))
					}
				}
				// No member ever gets a cell of its own: the whole row after the
				// cluster must hold exactly the follow text, starting col 2.
				if follow != "" {
					if c := cellAt(term, 0, 2); c.Char() != 'X' {
						t.Fatalf("follower lost: (0,2).Char=%q want 'X' (col over-consumption form of the defect)", string(c.Char()))
					}
					if c := cellAt(term, 0, 3); c.Char() != 'Y' {
						t.Fatalf("follower displaced: (0,3).Char=%q want 'Y'", string(c.Char()))
					}
				}
				if pos := term.grid.CursorPos(); pos.Col != grid.Column(2+len([]rune(follow))) {
					t.Fatalf("cursor col=%d want %d — vt consumed %d columns for a 2-column cluster", pos.Col, 2+len([]rune(follow)), pos.Col)
				}
			}
		})
	}
}

// Legacy (?2027 off) pinned self-consistency: advance == columns consumed.
func TestZWJLegacyLaneConsistent(t *testing.T) {
	family := "\U0001F468\u200d\U0001F469\u200d\U0001F467\u200d\U0001F466"
	term := newTerm(3, 20, 0)
	printEsc(term, "\x1b[?2027l"+family+"XY")
	runes := rowRunes(term, grid.Line(0))
	pos := term.grid.CursorPos()
	if runes[pos.Col-2] != 'X' || runes[pos.Col-1] != 'Y' {
		t.Fatalf("legacy follower misplaced: cursor col=%d row=%q (the XY must sit right behind the cursor)", pos.Col, string(runes))
	}
	t.Logf("legacy family row (legacy RFC 0005 ledger, twins by design today): %q", string(runes))
}
