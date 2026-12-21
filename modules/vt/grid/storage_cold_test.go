package grid

import "testing"

// rowOf builds a one-cell row holding content, leaving the other columns blank.
func rowOf(columns int, content rune) Row {
	r := NewRow(columns)
	cell := r.Mut(Column(0))
	*cell = cell.WithChar(content)
	return r
}

func coldStorage() *Storage {
	rows := make([]Row, 6)
	for i := range 2 {
		rows[i] = rowOf(4, '.')
	}
	s := WithCapacity(2, 4)
	s.ReplaceInner(rows)
	return s
}

// TestStorageColdPagesMaterializeOnRow: rows stay encoded until Row reaches their page.
func TestStorageColdPagesMaterializeOnRow(t *testing.T) {
	s := coldStorage()
	decoded := 0
	s.SetColdPages([]ColdPage{
		{Start: 2, Count: 2, Decode: func() []Row {
			decoded++
			return []Row{rowOf(4, 'a'), rowOf(4, 'b')}
		}},
		{Start: 4, Count: 2, Decode: func() []Row {
			decoded++
			return []Row{rowOf(4, 'c'), rowOf(4, 'd')}
		}},
	})

	if got := string(rune(s.Row(Line(-1)).At(0).Char())); got != "a" {
		t.Fatalf("line -1 = %q want a", got)
	}
	if decoded != 1 {
		t.Fatalf("decoded=%d want 1 page", decoded)
	}
	if got := string(rune(s.Row(Line(-3)).At(0).Char())); got != "c" {
		t.Fatalf("line -3 = %q want c", got)
	}
	if decoded != 2 {
		t.Fatalf("decoded=%d want 2 pages", decoded)
	}
}

// TestStorageColdPagesMaterializeOnRows: whole-buffer access decodes every page first.
func TestStorageColdPagesMaterializeOnRows(t *testing.T) {
	s := coldStorage()
	decoded := 0
	s.SetColdPages([]ColdPage{
		{Start: 2, Count: 2, Decode: func() []Row { decoded++; return []Row{rowOf(4, 'a'), rowOf(4, 'b')} }},
		{Start: 4, Count: 2, Decode: func() []Row { decoded++; return []Row{rowOf(4, 'c'), rowOf(4, 'd')} }},
	})
	rows := s.Rows()
	if decoded != 2 {
		t.Fatalf("Rows decoded=%d want 2 pages", decoded)
	}
	if got := string(rune(rows[5].At(0).Char())); got != "d" {
		t.Fatalf("physical row 5 = %q want d", got)
	}
}

// TestStorageColdPagesSurviveRotate: Rotate only moves the logical mapping, so a cold page stays
// cold and decodes correctly at its new logical line.
func TestStorageColdPagesSurviveRotate(t *testing.T) {
	s := coldStorage()
	decoded := 0
	s.SetColdPages([]ColdPage{
		{Start: 2, Count: 2, Decode: func() []Row { decoded++; return []Row{rowOf(4, 'a'), rowOf(4, 'b')} }},
		{Start: 4, Count: 2, Decode: func() []Row { decoded++; return []Row{rowOf(4, 'c'), rowOf(4, 'd')} }},
	})
	s.Rotate(-1)
	if decoded != 0 {
		t.Fatalf("Rotate materialized %d pages", decoded)
	}
	// zero=5 mod 6: logical line -2 maps to physical 2, inside the first cold page.
	if got := string(rune(s.Row(Line(-2)).At(0).Char())); got != "a" {
		t.Fatalf("line -2 after rotate = %q want a", got)
	}
	if decoded != 1 {
		t.Fatalf("decoded=%d want 1 page", decoded)
	}
}
