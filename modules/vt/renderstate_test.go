package vt

import (
	"fmt"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// renderstate_extras_test.go pins the snapExtras intern-map bound: OSC 8 constructs a fresh *Hyperlink per emission (ExtrasKey.HL rides by pointer), so the map grows PER-EMISSION and must be rebuilt from the snapshot's own rows once snapExtrasCap NEW interning accumulate. Invariant checked after every Update: every Extra pointer reachable from rs.rows is still present in the map under its content key with pointer identity — no entry a row references was dropped by a rebuild (the renderer's Hyperlink identity compare depends on one content = one pointer). The map SIZE is phase-dependent (bounded between rebuilds by referenced set + cap new entries) — size assertions live in the individual tests.
func requireSnapExtrasInvariant(t *testing.T, rs *RenderState, label string) {
	t.Helper()
	for i := range rs.rows {
		for c := range rs.rows[i] {
			rc := &rs.rows[i][c]
			if rc.Extra == nil {
				continue
			}
			got, ok := rs.snapExtras[grid.ExtrasKeyOf(*rc.Extra)]
			if !ok {
				t.Fatalf("%s: row %d col %d: snapshot Extra (uri %q) missing from the intern map",
					label, i, c, rc.Extra.Hyperlink.URI())
			}
			if got != rc.Extra {
				t.Fatalf("%s: row %d col %d: intern map holds a different pointer for the content key (uri %q)",
					label, i, c, rc.Extra.Hyperlink.URI())
			}
		}
	}
}

// linkEmission builds one OSC 8 wrap of a unique URI (each parseHyperlink call allocates a fresh *Hyperlink, so distinct n = distinct intern-map key) plus the carriage return that scrolls the previous line into history.
func linkEmission(n int) string {
	return fmt.Sprintf("\x1b]8;;http://h/%d\x07L%d\x1b]8;;\x07\r\n", n, n)
}

func TestRenderState_SnapExtrasBoundedByCap(t *testing.T) {
	rows, cols := 4, 40
	s := newTestSurface(t, cols, rows)
	rs := s.NewRenderState()
	rs.Update()
	requireSnapExtrasInvariant(t, rs, "initial")

	// Drive > cap distinct emissions, batched so several rows are dirty per Update (the cap crossing then lands mid-copyRow-sequence, exercising the per-row trigger). After every Update both invariants must hold.
	total := snapExtrasCap + 128
	const batch = 8
	var b strings.Builder
	for n := 1; n <= total; n++ {
		b.WriteString(linkEmission(n))
		if n%batch == 0 || n == total {
			s.Inject([]byte(b.String()))
			b.Reset()
			rs.Update()
			requireSnapExtrasInvariant(t, rs, fmt.Sprintf("after %d emissions", n))
		}
	}

	// The map must actually have grown along the way (guard against a vacuous pass where OSC 8 never landed as extras — it would sit at > cap entries here, per-emission growth being the whole point).
	if len(rs.snapExtras) == 0 {
		t.Fatal("snapExtras empty after the drive: OSC 8 content never interned")
	}

	// A live hyperlink cell must still resolve, both by pointer and by content, after at least one rebuild.
	s.Inject([]byte(linkEmission(total + 1)))
	rs.Update()
	var found *grid.CellExtra
	for i := range rs.rows {
		for c := range rs.rows[i] {
			if rc := &rs.rows[i][c]; rc.Extra != nil && rc.Extra.Hyperlink != nil &&
				rc.Extra.Hyperlink.URI() == fmt.Sprintf("http://h/%d", total+1) {
				found = rc.Extra
			}
		}
	}
	if found == nil {
		t.Fatal("no snapshot cell carries the last emitted hyperlink")
	}
	if got := rs.snapExtras[grid.ExtrasKeyOf(*found)]; got != found {
		t.Fatal("last emitted hyperlink not interned under its content key")
	}
}

// TestRenderState_SnapExtrasPreservesReferencedIdentity pins the survival property directly: an extras pointer held by a FROZEN row (a clean row the next Update reuses verbatim) must keep its identity across the rebuilds later emissions trigger — the frozen row is never recopied, so the rebuild walk (which reads rs.rows, frozen rows included) is what keeps it interned.
func TestRenderState_SnapExtrasPreservesReferencedIdentity(t *testing.T) {
	rows := 4
	s := newTestSurface(t, 40, rows)
	rs := s.NewRenderState()
	rs.Update()

	// Land a link on row 0 and freeze the row: one more (idle) Update finds the grid row clean and reuses this exact slice.
	s.Inject([]byte("\x1b[H\x1b]8;;http://frozen\x07keep\x1b]8;;\x07"))
	rs.Update()
	frozenRow := rs.rows[0]
	var frozen *grid.CellExtra
	for c := range frozenRow {
		if rc := &frozenRow[c]; rc.Extra != nil && rc.Extra.Hyperlink != nil &&
			rc.Extra.Hyperlink.URI() == "http://frozen" {
			frozen = rc.Extra
		}
	}
	if frozen == nil {
		t.Fatal("frozen link not snapshotted")
	}
	rs.Update()
	if &rs.rows[0][0] != &frozenRow[0] {
		t.Fatal("row 0 was recopied by the idle Update; test precondition broken")
	}

	// Move the cursor to the last row in its own step: CUP dirties the cursor's OLD line, and the cursor still sits on row 0 here — this Update consumes that one-time damage so the spam loop below can't touch row 0 again.
	s.Inject(fmt.Appendf(nil, "\x1b[%d;1H", rows))
	rs.Update()

	// Re-capture: the recopy re-resolved the extras through the intern map, so the pointer must be identical — and the row frozen again from here on.
	frozenRow = rs.rows[0]
	if &rs.rows[0][0] != &frozenRow[0] {
		t.Fatal("row 0 not frozen after the cursor-move Update")
	}
	for c := range frozenRow {
		if frozenRow[c].Extra != nil && frozenRow[c].Extra != frozen {
			t.Fatalf("frozen row col %d changed pointer across recopy", c)
		}
	}

	// Spam past the cap with links written to the LAST row only (no scroll), so row 0 stays clean/frozen while the map crosses the cap and rebuilds.
	for n := range snapExtrasCap + 64 {
		s.Inject(fmt.Appendf(nil, "\x1b[%d;1H\x1b]8;;http://s/%d\x07S%d\x1b]8;;\x07", rows, n, n))
		rs.Update()
	}

	// Rebuilds must have fired (the map is bounded despite the > cap distinct emissions) and the frozen row must still hold its pointer — both in its cells and in the map under the same content key.
	if &rs.rows[0][0] != &frozenRow[0] {
		t.Fatal("frozen row was recopied during the spam drive")
	}
	for c := range rs.rows[0] {
		if rs.rows[0][c].Extra != nil && rs.rows[0][c].Extra != frozen {
			t.Fatalf("frozen row col %d changed pointer across rebuilds", c)
		}
	}
	got, ok := rs.snapExtras[grid.ExtrasKeyOf(*frozen)]
	if !ok || got != frozen {
		t.Fatalf("frozen row's Extra pointer dropped by rebuild (present=%t, identity=%t)", ok, got == frozen)
	}
	requireSnapExtrasInvariant(t, rs, "after spam")
}

// TestRenderState_SnapExtrasCadenceTrigger pins the rebuild TRIGGER shape: it is the new-interning cadence counter, not a map-size check — a map persistently above the cap (post-rebuild referenced set on a real grid with per-cell-unique hyperlink content) would make a len() check permanently true and re-walk every row on every copyRow (O(rows²·cols) per full-damage frame). White-box: the map is inflated past the cap with DEAD entries while the counter sits at 0 — dirtying a row must NOT rebuild — and crossing the counter must.
func TestRenderState_SnapExtrasCadenceTrigger(t *testing.T) {
	s := newTestSurface(t, 8, 2)
	rs := s.NewRenderState()

	// Fill the 2x8 viewport with distinct OSC 8 links through the real path: 16 content keys interned, rows hold their pointers.
	s.Inject([]byte("\x1b[H"))
	for r := range 2 {
		var b strings.Builder
		fmt.Fprintf(&b, "\x1b[%d;1H", r+1)
		for c := range 8 {
			fmt.Fprintf(&b, "\x1b]8;;http://seed/%d/%d\x07x\x1b]8;;\x07", r, c)
		}
		s.Inject([]byte(b.String()))
	}
	rs.Update()
	requireSnapExtrasInvariant(t, rs, "seeded")
	seeded := make([]*grid.CellExtra, 0, 16)
	for i := range rs.rows {
		for c := range rs.rows[i] {
			if rc := &rs.rows[i][c]; rc.Extra != nil {
				seeded = append(seeded, rc.Extra)
			}
		}
	}
	if len(seeded) != 16 {
		t.Fatalf("seeded %d referenced extras, want 16", len(seeded))
	}

	// Inflate the map with cap+16 DEAD entries (white-box direct writes — no snapExtra, so the cadence counter stays 0): len > cap with counter 0 is exactly the post-rebuild-above-cap world the size-based trigger would thrash on.
	for n := range snapExtrasCap + 16 {
		var id string
		h := grid.NewHyperlink(&id, fmt.Sprintf("http://dead/%d", n))
		clone := grid.CloneCellExtra(grid.CellExtra{Hyperlink: &h})
		rs.snapExtras[grid.ExtrasKeyOf(clone)] = &clone
	}

	// Dirty rows WITHOUT touching content semantics (cursor move dirties both lines; copyRow re-resolves through the intern map): a size trigger would rebuild here — the map must survive intact, dead entries included. (The cadence counter may tick on the re-resolve — bounded by the viewport size per redraw, exactly the workload the cadence amortizes.)
	s.Inject([]byte("\x1b[2;1H"))
	rs.Update()
	if len(rs.snapExtras) <= snapExtrasCap {
		t.Fatalf("map = %d after a below-cadence update: a rebuild fired on size, not cadence", len(rs.snapExtras))
	}
	requireSnapExtrasInvariant(t, rs, "no-rebuild phase")

	// Crossing the counter DOES fire the rebuild: the map drops back to the referenced set and identity is preserved by the walk.
	rs.snapExtrasNew = snapExtrasCap + 1
	s.Inject([]byte("\x1b[1;1H"))
	rs.Update()
	if len(rs.snapExtras) != 16 {
		t.Fatalf("map = %d after the counter crossing, want 16 (referenced set only)", len(rs.snapExtras))
	}
	if rs.snapExtrasNew != 0 {
		t.Fatalf("counter not reset by the rebuild: %d", rs.snapExtrasNew)
	}
	requireSnapExtrasInvariant(t, rs, "after counter crossing")
}

// Guardrail tests for RenderState.copyRow against the side-table packing seams: the per-style-run cache must break on bg-only/text provenance flips (a bg-only cell's packed style FIELD carries the bg payload, so its raw id can equal a real text style id), and extras must resolve for text cells only (a BgRgb cell's "extras" bits are the blue byte).

// TestCopyRowRunBreaksOnProvenanceFlip pins both directions of the flip: a bg-only blank whose packed field reads the same value as a text cell's style id must never keep (or lend) the other kind's run template.
func TestCopyRowRunBreaksOnProvenanceFlip(t *testing.T) {
	g := grid.New(2, 8, 0)
	// Intern 4 filler styles so the styled cell lands on id 5 — the same value a bg-only indexed-5 blank carries in its style FIELD.
	var last uint32
	for i := range 4 {
		last = g.StyleAlloc(grid.Style{FG: grid.RGBColor(200+byte(i), 0, 0)})
	}
	textStyle := g.StyleAlloc(grid.Style{
		FG:    grid.RGBColor(9, 0, 0),
		BG:    grid.RGBColor(8, 0, 0),
		Flags: grid.FlagBold | grid.FlagItalic,
	})
	_ = last
	if textStyle == 0 {
		t.Fatal("interning unexpectedly dropped the styled cell")
	}

	// Row 0: text(id) followed by bg-only blank carrying id IN ITS FIELD (bg-only indexed X reads StyleID()==X).
	row := g.Raw().Row(0)
	row.Put(0, grid.MakeCell('X', textStyle, 0, 0, grid.WideNarrow))
	bgOnly5 := grid.BackgroundCell(grid.IndexedColor(byte(textStyle)))
	row.Put(1, bgOnly5)

	rs := &RenderState{}
	out := rs.copyRow(g, row, 0)

	// The text cell keeps its flags + bg.
	if out[0].Flags&(grid.FlagBold|grid.FlagItalic) != grid.FlagBold|grid.FlagItalic {
		t.Fatalf("text cell lost its flags across the flip: %+v", out[0].Flags)
	}
	if out[0].BG != (grid.RGBColor(8, 0, 0)) {
		t.Fatalf("text cell lost its bg: %+v", out[0].BG)
	}
	// The bg-only blank keeps ITS background, not the text's template.
	if out[1].BG.Kind() != grid.ColorIndexed || out[1].BG.Index() != byte(textStyle) {
		t.Fatalf("bg-only blank lost its own background after the flip: %+v", out[1].BG)
	}
	if out[1].Flags != 0 {
		t.Fatalf("bg-only blank inherited text flags: %+v", out[1].Flags)
	}

	// Inverse direction: bg-only blank FIRST, then a text cell reusing the same raw id — the text must re-resolve, not inherit the blank's template.
	row2 := g.Raw().Row(1)
	row2.Put(0, bgOnly5)
	row2.Put(1, grid.MakeCell('Y', textStyle, 0, 0, grid.WideNarrow))
	out2 := rs.copyRow(g, row2, 0)
	if out2[1].Flags&(grid.FlagBold|grid.FlagItalic) != grid.FlagBold|grid.FlagItalic {
		t.Fatalf("text cell after a colliding blank lost its flags: %+v", out2[1].Flags)
	}
}

// TestCopyRowBGOnlyNeverGrabsExtras pins the extras gate: BgRgb packs B into bits 48..55 (the extras field), so a blank whose blue byte collides with a real extras id must not adopt that slot's hyperlink.
func TestCopyRowBGOnlyNeverGrabsExtras(t *testing.T) {
	g := grid.New(2, 8, 0)
	// Intern an extras slot a hyperlink lands on (id 1 = the first alloc).
	link := grid.NewHyperlink(nil, "http://evil")
	id1 := g.ExtrasAlloc(grid.CellExtra{Hyperlink: &link})

	// A bg-only rgb blank whose blue byte == 1 reads ExtrasID()==1.
	blank := grid.BackgroundCell(grid.RGBColor(0, 0, byte(id1)))
	if bgOnly := blank.IsBGOnly(); !bgOnly {
		t.Fatal("setup: blank is not bg-only")
	}
	row := g.Raw().Row(0)
	row.Put(0, blank)
	rs := &RenderState{}
	out := rs.copyRow(g, row, 0)
	if out[0].Extra != nil {
		t.Fatalf("bg-only blank adopted extras slot %d: %+v", id1, out[0].Extra)
	}
	if out[0].BG != (grid.RGBColor(0, 0, byte(id1))) {
		t.Fatalf("bg-only rgb blank lost its color: %+v", out[0].BG)
	}
}

// renderstate_incremental_test.go locks the incremental-snapshot equivalence: [RenderState.Update] re-copies only the rows the grid marked dirty, so the ONE thing that could break the host is a changed viewport row handed back as a stale reused slice. The oracle here is a freshly-rebuilt RenderState (a full deep copy of every row), compared cell-by-cell after every step of a damage-adversarial drive: bulk writes, sub-region scrolls with content below the region (both scrollback and no-scrollback grids), RI/ED/DECALN, cursor motion, resize (grow + shrink), scrollback navigation, a selection drag, OSC color overrides + CJK/combining clusters.

// driveStep is one element of the drive script: a label + a surface input.
type driveStep struct {
	label string
	apply func(t *testing.T, s *Surface)
}

// injectStep is driveStep over raw terminal bytes (Inject is the production path).
func injectStep(label, bytes string) driveStep {
	return driveStep{
		label: label,
		apply: func(t *testing.T, s *Surface) {
			t.Helper()
			s.Inject([]byte(bytes))
		},
	}
}

// requireSameRows fails when the incremental snapshot's rows differ from the full-snapshot oracle. Only CELL CONTENT is compared, not the dirty hints: the hints are read-and-reset per Update, so an rs with a history of Updates and a freshly-built one legitimately disagree on them (hint semantics pinned separately; the oracle's own Update must run AFTER the incremental one so the grid bits this step produced are consumed by the incremental path first).
func requireSameRows(t *testing.T, incremental, full *RenderState, label string) {
	t.Helper()
	if incremental.Lines() != full.Lines() || incremental.Columns() != full.Columns() {
		t.Fatalf("%s: dims differ incremental=%dx%d full=%dx%d", label,
			incremental.Lines(), incremental.Columns(), full.Lines(), full.Columns())
	}
	for i := 0; i < incremental.Lines(); i++ {
		a, b := incremental.Row(i), full.Row(i)
		if len(a) != len(b) {
			t.Fatalf("%s: row %d len = %d, want %d", label, i, len(a), len(b))
		}
		for c := range a {
			if !cellSnapEqual(a[c], b[c]) {
				t.Fatalf("%s: stale reused row %d col %d: incremental=%q+Extra(full) full=%q",
					label, i, c, a[c].C, b[c].C)
			}
		}
	}
}

// cellSnapEqual is pkg/render's cellEqual semantics (value fields + Extra's ZeroWidth by content + Hyperlink by pointer), local to the vt tests.
func cellSnapEqual(a, b grid.RenderCell) bool {
	if a.C != b.C || a.FG != b.FG || a.BG != b.BG ||
		a.UnderlineColor != b.UnderlineColor ||
		a.Flags != b.Flags || a.Wide != b.Wide || a.Block != b.Block {
		return false
	}
	if (a.Extra == nil) != (b.Extra == nil) {
		return false
	}
	if a.Extra == nil {
		return true
	}
	if a.Extra.ZeroWidth != b.Extra.ZeroWidth {
		return false
	}
	return a.Extra.Hyperlink == b.Extra.Hyperlink
}

// driveEquivalence presses each step onto the surface, then Updates BOTH the incremental state and a fresh full-snapshot oracle and compares.
func driveEquivalence(t *testing.T, s *Surface, inc *RenderState, steps []driveStep) {
	t.Helper()
	for _, st := range steps {
		st.apply(t, s)
		// Both snapshots read the SAME terminal state: inc carries rows over and re-copies only dirty rows; full is a from-scratch deep copy.
		inc.Update()
		full := s.NewRenderState()
		full.Update()
		requireSameRows(t, inc, full, st.label)
	}
}

func nopStep(label string) driveStep {
	return driveStep{label: label, apply: func(*testing.T, *Surface) {}}
}

func TestRenderState_IncrementalMatchesFullSnapshot(t *testing.T) {
	rows, cols := 8, 24
	s := newTestSurface(t, cols, rows)
	inc := s.NewRenderState()
	inc.Update()
	driveEquivalence(t, s, inc, []driveStep{
		injectStep("bulk write 1: plain ascii", "plain ascii first line\r\n"),
		injectStep("bulk write 2: wide + combining cluster", "second line with a wide 世 pair and a combining é\r\n"),
		nopStep("steady state: an idle frame flips nothing"),
		// Sub-region scroll (DECSTBM) with live content BELOW the region — the rotate/swap paths that move Row content between indices.
		injectStep("DECSTBM sub-region", "\x1b[2;5r"),
		injectStep("region content + below-region content", "\x1b[2;1Hl1\r\nl2\r\nl3\r\nl4\r\n"),
		injectStep("SU: scroll region up 1", "\x1bMS"),              // SU: scroll the region content up 1
		injectStep("IL inside the region", "\x1b[3;1Hinserted\r\n"), // IL inside the region
		injectStep("DCH deletes 3 cells", "\x1b[3P"),                // DCH deletes 3 cells on the cursor row
		injectStep("IL at the cursor", "\x1b[2L"),                   // IL at the cursor
		injectStep("RI: reverse index", "\x1b[M"),                   // RI: reverse index
		// scrolled-out + scrolled-in content (rows pulled from history).
		injectStep("scrolled-out + pulled-from-history rows", "\r\n\r\n\r\n\r\n\r\n"),
		injectStep("ED below cursor", "\x1b[0J"), // ED below cursor
		injectStep("ED all", "\x1b[2J"),          // ED all
		injectStep("charset shift", "\x1bn"),     // charset shift onto the cursor row's line
		// alternate screen round-trip (swap the whole grid).
		injectStep("alt screen entered", "\x1b[?1049h"),
		nopStep("alt screen entered"),
		injectStep("alt screen exited: history restored", "\x1b[?1049l"),
		nopStep("alt screen exited: history restored"),
		// DECALN (CellMut writes without per-line markLineDirty) + RIS.
		injectStep("DECALN (CellMut without per-line dirty marks)", "\x1b#8"),
		injectStep("RIS full reset", "\x1bc"),
		// OSC 4 + OSC 10/12 palette overrides (path re-snapshots but copies no row).
		injectStep("OSC 4 palette override", "\x1b]4;1;rgb:ff/00/00\x07"),
		injectStep("OSC 4 palette override again", "\x1b]4;1;rgb:00/ff/00\x07"),
		injectStep("write after palette change", "post palette write\r\n"),
	})
}

func TestRenderState_IncrementalTracksResize(t *testing.T) {
	s := newTestSurface(t, 20, 6)
	inc := s.NewRenderState()
	inc.Update()
	steps := []driveStep{
		injectStep("reflow bait", "\x1b[2;1Hsome reflow bait text running wider than twenty columns to force wraps\r\n"),
	}
	driveEquivalence(t, s, inc, steps)
	driveEquivalence(t, s, inc, []driveStep{
		{label: "grow rows+cols", apply: func(*testing.T, *Surface) { s.Resize(30, 10, 0, 0) }},
	})
	ref := s.NewRenderState()
	ref.Update()
	requireSameRows(t, inc, ref, "after grow")
	driveEquivalence(t, s, inc, []driveStep{
		{label: "shrink rows+cols", apply: func(*testing.T, *Surface) { s.Resize(12, 3, 0, 0) }},
	})
	ref = s.NewRenderState()
	ref.Update()
	requireSameRows(t, inc, ref, "after shrink")
}

func TestRenderState_IncrementalTracksScrollbackAndSelection(t *testing.T) {
	s := newTestSurface(t, 20, 5)
	inc := s.NewRenderState()
	inc.Update()
	driveEquivalence(t, s, inc, []driveStep{
		injectStep("fill scrollback", "line one\r\nline two\r\nline three\r\nline four\r\nline five\r\nline six\r\nline seven\r\n"),
		{label: "scroll into history", apply: func(*testing.T, *Surface) { s.Scroll(2) }},
		nopStep("idle while scrolled: rows must NOT go stale"),
		{label: "selection drag while scrolled", apply: func(*testing.T, *Surface) { s.SelectionBegin(1, 0, SelectionSimple, SideLeft) }},
		{label: "scroll further under selection", apply: func(*testing.T, *Surface) { s.Scroll(3) }},
		{label: "selection clear", apply: func(*testing.T, *Surface) { s.SelectionClear() }},
		{label: "scroll back to live", apply: func(*testing.T, *Surface) { s.Scroll(-7) }},
		nopStep("steady again after returning to the live screen"),
	})
}

// TestRenderState_SteadyStateUpdateDoesNotAllocate pins the retired-row free list: a scrolling frame recycles the replaced snapshot rows instead of dropping one per frame.
func TestRenderState_SteadyStateUpdateDoesNotAllocate(t *testing.T) {
	s := newTestSurface(t, 12, 4)
	rs := s.NewRenderState()
	line := []byte("serow frame\r\n")
	for range 8 {
		s.Inject(line)
		rs.Update()
	}
	if got := testing.AllocsPerRun(16, func() {
		s.Inject(line)
		rs.Update()
	}); got != 0 {
		t.Fatalf("steady-state scroll frame allocates %v times, want 0", got)
	}
}

func TestRenderState_IncrementalFullDamageForcesAllDirtyRows(t *testing.T) {
	s := newTestSurface(t, 10, 4)
	inc := s.NewRenderState()
	inc.Update()
	inc.ResetDirty()

	// A displayOffset move (Surface.Scroll) writes no cell: the full-damage coalescer must report EVERY row dirty for that frame, and the next idle update must fall back to the per-row hints (clean).
	s.Inject([]byte("seed\r\nsuch\r\n"))
	inc.Update()
	s.Scroll(1)
	inc.Update()
	for i := 0; i < inc.Lines(); i++ {
		if !inc.RowDirty(i) {
			t.Fatalf("fullDamage frame: row %d not dirty", i)
		}
	}
	inc.Update()
	for i := 0; i < inc.Lines(); i++ {
		if inc.RowDirty(i) {
			t.Fatalf("post-fullDamage idle frame: row %d stayed dirty", i)
		}
	}
}

// Bounded model checking of copyRow: every sequence (length 1..6) over a 7-class collision-faithful alphabet rehydrates into a fresh row and must match an uncached per-cell reference (no run-cache bleed), gate extras to text cells, and intern equal extras content to one pointer across rows.

const (
	copyRowCols       = 8
	copyRowMaxLenFull = 6 // 7^1+…+7^6 = 137,256 rows full
	copyRowMaxLenShot = 4 // make-test short tier: 2,800 rows
)

// copyRowCell is one alphabet class.
type copyRowCell struct {
	name string
	cell grid.Cell
	uri  string // the hyperlink content the cell's extras id carries ("" = none)
}

// copyRowHarness owns the interning the alphabet's collisions anchor on.
type copyRowHarness struct {
	g  *grid.Grid
	rs *RenderState // reused across rows so J3's intern echo holds grid-wide

	t1, t2 uint32 // real text style ids
	e1     uint32 // real extras id (first alloc = the hyperlink)
	uri    string // the T1E hyperlink content

	linkA, linkB grid.Hyperlink

	alphabet []copyRowCell
}

func newCopyRowHarness() *copyRowHarness {
	h := &copyRowHarness{g: grid.New(2, copyRowCols, 0), rs: &RenderState{}}
	// Deterministic interning: four distinct filler styles, then the two alphabet styles — the same discipline the F2 guard pins use.
	for i := range 4 {
		h.g.StyleAlloc(grid.Style{FG: grid.RGBColor(200+byte(i), 0, 0)})
	}
	h.t1 = h.g.StyleAlloc(grid.Style{
		FG:    grid.RGBColor(9, 0, 0),
		BG:    grid.RGBColor(8, 0, 0),
		Flags: grid.FlagBold | grid.FlagItalic,
	})
	h.t2 = h.g.StyleAlloc(grid.Style{
		FG: grid.NamedColorOf(grid.NamedBlue),
		BG: grid.RGBColor(1, 2, 3),
	})
	h.linkA = grid.NewHyperlink(nil, "http://crw")
	h.linkB = grid.NewHyperlink(nil, "http://crwB")
	h.e1 = h.g.ExtrasAlloc(grid.CellExtra{Hyperlink: &h.linkA})
	h.uri = h.linkA.URI()

	h.alphabet = []copyRowCell{
		{name: "T1", cell: grid.MakeCell('X', h.t1, 0, 0, grid.WideNarrow)},
		{name: "T2", cell: grid.MakeCell('Y', h.t2, 0, 0, grid.WideNarrow)},
		{name: "T1E", cell: grid.MakeCell('Z', h.t1, h.e1, 0, grid.WideNarrow), uri: h.uri},
		{name: "B0", cell: grid.BackgroundCell(grid.IndexedColor(0))},
		// Packed-FIELD collision: a bg-only indexed blank whose raw style field reads t1 — copyRow's run key resolved on the id alone would adopt the text template (or lend it), both directions F2 killed.
		{name: "Bt1", cell: grid.BackgroundCell(grid.IndexedColor(byte(h.t1)))},
		// Extras-field collision: BgRgb packs B into packed bits 48..55 (the extras field), so this blank READS ExtrasID()==e1.
		{name: "BR", cell: grid.BackgroundCell(grid.RGBColor(0, 0, byte(h.e1)))},
		{name: "BN", cell: grid.BackgroundCell(grid.NamedColorOf(grid.NamedRed))},
	}
	return h
}

// refResolve is the uncached oracle for one cell: text → StyleContent of the packed style id; bg-only → exactly the projection copyRow's bg-only branch must produce (computed from scratch, never through the run template).
func (h *copyRowHarness) refResolve(c grid.Cell) (st grid.Style, bgOnly bool) {
	if c.IsBGOnly() {
		return grid.Style{BG: c.BGOnlyColor()}, true
	}
	return h.g.StyleContent(c.StyleID()), false
}

// copyRowRun enumerates every sequence with length 1..maxLen over the alphabet and asserts the three properties per row.
func copyRowRun(t *testing.T, maxLen int) (rows, cells int) {
	t.Helper()
	h := newCopyRowHarness()
	row := h.g.Raw().Row(0)
	byKey := make(map[grid.ExtrasKey]*grid.CellExtra) // J3: content → pointer
	byPtr := make(map[*grid.CellExtra]grid.ExtrasKey) // J3: pointer → content

	path := make([]int, 0, maxLen)
	var walk func(depthLeft int)
	walk = func(depthLeft int) {
		if depthLeft == 0 {
			return
		}
		for i := range h.alphabet {
			// Compose the row: the sequence prefix, then blank the tail so every row starts from a known state.
			path = append(path, i)
			for col := 0; col < len(path); col++ {
				row.Put(grid.Column(col), h.alphabet[path[col]].cell)
			}
			for col := len(path); col < copyRowCols; col++ {
				row.Put(grid.Column(col), grid.Cell(0))
			}

			out := h.rs.copyRow(h.g, row, 0)
			rows++
			cells += len(out)

			for j := range copyRowCols {
				src := copyRowBlankCell
				uri := ""
				if j < len(path) {
					src = h.alphabet[path[j]].cell
					uri = h.alphabet[path[j]].uri
				}
				rc := out[j]
				label := seqLabel(path, j, h.alphabet)
				want, bgOnly := h.refResolve(src)

				// J1: the resolved projection per cell.
				if fg, bg, uc := want.FG, want.BG, want.UnderlineColor; bgOnly {
					if rc.FG != (grid.Color(0)) || rc.BG != bg || rc.UnderlineColor != (grid.Color(0)) {
						t.Fatalf("J1 bg-only resolve at %s: got FG=%+v BG=%+v UC=%+v want BGOnly=%+v",
							label, rc.FG, rc.BG, rc.UnderlineColor, bg)
					}
				} else if rc.FG != fg || rc.BG != bg || rc.UnderlineColor != uc || rc.Flags != want.Flags ||
					rc.C != src.Char() || rc.Wide != src.Wide() {
					t.Fatalf("J1 text resolve at %s: got %q flags=%v FG=%+v BG=%+v UC=%+v wide=%v, want flags=%v FG=%+v BG=%+v UC=%+v",
						label, rc.C, rc.Flags, rc.FG, rc.BG, rc.UnderlineColor, rc.Wide, want.Flags, fg, bg, uc)
				}
				if bgOnly && rc.Flags != 0 {
					t.Fatalf("J1 bg-only inherited flags at %s: %v", label, rc.Flags)
				}

				// J2: extras gate — text && ExtrasID≠0, never bg-only.
				wantExtra := !bgOnly && src.ExtrasID() != 0
				if (rc.Extra != nil) != wantExtra {
					t.Fatalf("J2 extras gate at %s: Extra=%v (want %v)", label, rc.Extra != nil, wantExtra)
				}
				if rc.Extra != nil {
					var gotURI string
					if rc.Extra.Hyperlink != nil {
						gotURI = rc.Extra.Hyperlink.URI()
					}
					if gotURI != uri {
						t.Fatalf("J2 extras content at %s: %q, want %q", label, gotURI, uri)
					}
					// J3: equal content ⇒ one interned pointer; a pointer never classes with a second content (both directions).
					key := grid.ExtrasKeyOf(*rc.Extra)
					if prev, ok := byKey[key]; ok && prev != rc.Extra {
						t.Fatalf("J3 intern echo at %s: content %v resolved to two pointers", label, key)
					}
					if prevKey, ok := byPtr[rc.Extra]; ok && prevKey != key {
						t.Fatalf("J3 pointer classing at %s: one pointer under two contents", label)
					}
					byKey[key] = rc.Extra
					byPtr[rc.Extra] = key
				}
			}
			walk(depthLeft - 1)
			path = path[:len(path)-1]
		}
	}
	walk(maxLen)
	return rows, cells
}

// copyRowBlankCell is the never-written tail class (a default cell).
var copyRowBlankCell = grid.Cell(0)

// seqLabel renders the failure identity: the written-cell class names plus the index of the cell the complaint is about.
func seqLabel(path []int, j int, alphabet []copyRowCell) string {
	if j >= len(path) {
		j = len(path) - 1
	}
	var b strings.Builder
	for i := 0; i <= j; i++ {
		b.WriteString(alphabet[path[i]].name)
		b.WriteByte(',')
	}
	return b.String()[:len(b.String())-1] + "/cell" + fmtInt(j)
}

// fmtInt is base-10 for cell indexes that never leave the single digit here, spelled out to keep the label helper alloc-artless.
func fmtInt(j int) string {
	if j >= 0 && j < 10 {
		return string(rune('0' + j))
	}
	return "?" // declared bounds keep cell indexes in [0,8)
}

// TestCopyRowModelProjection is the full depth-6 model (the vt-verify tier).
func TestCopyRowModelProjection(t *testing.T) {
	if testing.Short() {
		t.Skip("full depth-6 copyRow model is the vt-verify tier; -short runs TestCopyRowModelProjectionShort")
	}
	rows, cells := copyRowRun(t, copyRowMaxLenFull)
	t.Logf("copyRow model: len 1..%d rows=%d cells=%d",
		copyRowMaxLenFull, rows, cells)
}

// TestCopyRowModelProjectionShort is the -short tier: length 1..4 (2,800 rows).
func TestCopyRowModelProjectionShort(t *testing.T) {
	if !testing.Short() {
		t.Skip("short tier is a -short-only tier")
	}
	rows, _ := copyRowRun(t, copyRowMaxLenShot)
	t.Logf("copyRow model (short): len 1..%d rows=%d", copyRowMaxLenShot, rows)
}

// TestRenderStateTrimSnapByID pins the per-frame extras cache shrink: a burst before Update must not pin oversized buckets once sparse.
func TestRenderStateTrimSnapByID(t *testing.T) {
	rs := &RenderState{}
	rs.snapByID = make(map[uint32]*grid.CellExtra, 2048)
	for i := range 5000 {
		rs.snapByID[uint32(i)] = &grid.CellExtra{}
	}
	prev := len(rs.snapByID)
	clear(rs.snapByID)
	rs.snapByID[1] = &grid.CellExtra{}
	rs.trimSnapByID(prev)
	if rs.snapByID != nil {
		t.Fatal("oversized snapByID map retained after sparse frame")
	}
	rs.snapByID = map[uint32]*grid.CellExtra{1: {}}
	rs.trimSnapByID(100)
	if rs.snapByID == nil {
		t.Fatal("small snapByID map released prematurely")
	}
}
