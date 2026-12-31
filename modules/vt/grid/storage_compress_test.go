package grid

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/codec"
	_ "github.com/antgroup/hugescm/modules/vt/codec/flate"
)

// buildHistoryGrid scrolls filled rows into history so pages hold scrollback rows.
func buildHistoryGrid(t *testing.T) *Grid {
	t.Helper()
	g := New(4, 24, 500)
	for step := range 240 {
		row := step % 4
		for col := range 24 {
			p := g.CellMut(NewPos(Line(row), Column(col)))
			*p = p.WithChar(rune('a' + (step+col)%26))
		}
		g.ScrollUp(Line(0), Line(4), 1)
	}
	return g
}

func snapshotRows(g *Grid) []string {
	out := make([]string, 0, g.TotalLines())
	for line := g.TopmostLine(); line <= g.BottommostLine(); line++ {
		var b strings.Builder
		row := g.Row(line)
		for col := 0; col < g.Columns(); col++ {
			c := row.At(Column(col)).Char()
			if c == 0 {
				c = ' '
			}
			b.WriteRune(c)
		}
		out = append(out, b.String())
	}
	return out
}

func TestCompressHistoryRoundTrip(t *testing.T) {
	g := buildHistoryGrid(t)
	before := snapshotRows(g)
	packed, rawBytes, storedBytes := g.CompressHistory()
	if packed == 0 {
		t.Fatal("nothing packed")
	}
	if storedBytes >= rawBytes {
		t.Fatalf("packed=%d raw=%d stored=%d: no compression", packed, rawBytes, storedBytes)
	}
	t.Logf("packed=%d raw=%d stored=%d ratio=%.1fx", packed, rawBytes, storedBytes, float64(rawBytes)/float64(storedBytes))
	// Visible rows stay in raw pages; history rows moved into packed pages.
	for line := Line(0); line < Line(g.ScreenLines()); line++ {
		idx := g.raw.computeIndex(line)
		loc := g.raw.rows[idx].loc()
		if loc == noRowLoc {
			continue
		}
		pi := int(loc >> pageSlotShift)
		if g.raw.pages.pages[pi].packed != nil {
			t.Fatalf("visible line %d landed in a packed page", line)
		}
	}
	foundPackedHistory := false
	for idx := range g.raw.rows {
		loc := g.raw.rows[idx].loc()
		if loc == noRowLoc {
			continue
		}
		pi := int(loc >> pageSlotShift)
		if g.raw.pages.pages[pi].packed != nil {
			foundPackedHistory = true
			break
		}
	}
	if !foundPackedHistory {
		t.Fatal("no packed history page")
	}
	// A second pass while nothing reads the pages packs nothing new.
	if p, _, _ := g.CompressHistory(); p != 0 {
		t.Fatalf("second pass packed %d pages", p)
	}
	after := snapshotRows(g)
	if len(before) != len(after) {
		t.Fatalf("row count changed: %d -> %d", len(before), len(after))
	}
	for i := range before {
		if before[i] != after[i] {
			t.Fatalf("row %d changed: %q -> %q", i, before[i], after[i])
		}
	}
}

func TestCompressedPageMaterializesOnWriteAndResize(t *testing.T) {
	g := buildHistoryGrid(t)
	before := snapshotRows(g)
	if packed, _, _ := g.CompressHistory(); packed == 0 {
		t.Fatal("nothing packed")
	}
	// Writing a history row materializes its page without disturbing others.
	top := g.TopmostLine()
	row := g.raw.Row(top)
	*row.Mut(0) = row.At(0).WithChar('Z')
	if got := g.raw.Row(top).At(0).Char(); got != 'Z' {
		t.Fatalf("write after pack = %q, want Z", got)
	}
	// A column resize reflows every packed page back through the reflow path.
	g.Resize(true, 2, 20, PromptRedrawOff)
	if g.Row(Line(0)).Len() != 20 {
		t.Fatalf("resize left row width %d", g.Row(Line(0)).Len())
	}
	after := snapshotRows(g)
	if len(after) == 0 || len(before) == 0 {
		t.Fatal("empty snapshot")
	}
}

func TestRegisteredCodec(t *testing.T) {
	orig, ok := codec.Get(codec.Flate)
	if !ok {
		t.Fatal("flate codec not registered")
	}
	t.Cleanup(func() { codec.Register(orig) })
	var encodes, decodes int
	codec.Register(codec.Codec{
		ID: codec.Flate,
		EncodeAll: func(src, dst []byte) []byte {
			encodes++
			return orig.EncodeAll(src, dst)
		},
		DecodeAll: func(src, dst []byte) ([]byte, error) {
			decodes++
			return orig.DecodeAll(src, dst)
		},
	})
	g := buildHistoryGrid(t)
	before := snapshotRows(g)
	if packed, _, _ := g.CompressHistory(); packed == 0 || encodes == 0 {
		t.Fatalf("packed=%d encodes=%d", packed, encodes)
	}
	got := snapshotRows(g)
	if len(got) != len(before) {
		t.Fatalf("rows=%d want %d", len(got), len(before))
	}
	for i := range before {
		if got[i] != before[i] {
			t.Fatalf("row %d changed: %q -> %q", i, before[i], got[i])
		}
	}
	if decodes == 0 {
		t.Fatal("registered decoder was not used")
	}
}
