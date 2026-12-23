package serow

// sprite_test.go covers procedural cell sprites.

import (
	"image"
	"os/exec"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/internal/sprite"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

// TestBuildRunsFoldsProcCells — the fold: a proc cell never lands in
// run.text (no rune can shape into tofu), same-color text folds around
// it with the cols table recording the skew, a different bg splits the
// run, and the hyperlink guard keeps proc cells from crossing hl runs.
func TestBuildRunsFoldsProcCells(t *testing.T) {
	tv := &term.View{Theme: term.ThemeByName("default")}
	ink := grid.Color{Kind: grid.ColorSpec, R: 0xe8, G: 0xea, B: 0xed}
	bg := grid.Color{Kind: grid.ColorSpec, R: 0x40, G: 0x74, B: 0xe4}

	// 'ab─cd' same style: one run, text "abcd" (no 0x2500 anywhere),
	// five cells, the cols table recording the proc cell's skew.
	row := []grid.RenderCell{
		{C: 'a', FG: ink}, {C: 'b', FG: ink},
		{C: '─', FG: ink},
		{C: 'c', FG: ink}, {C: 'd', FG: ink},
	}
	runs, decor, sprite := term.BuildRuns(tv, row, nil)
	if !sprite || decor {
		t.Fatalf("sprite=%v decor=%v, want true/false", sprite, decor)
	}
	if len(runs) != 1 {
		t.Fatalf("runs = %d, want 1 (the proc cell folds into its neighbors)", len(runs))
	}
	r := runs[0]
	if r.Text != "abcd" {
		t.Fatalf("text = %q, want %q — the proc rune must never reach the text", r.Text, "abcd")
	}
	if r.C1-r.C0 != 5 || r.NRune != 4 {
		t.Fatalf("span %d cells / %d runes, want 5/4 (the bg covers the proc cell)", r.C1-r.C0, r.NRune)
	}
	wantCols := []int16{0, 1, 3, 4}
	if len(r.Cols) != len(wantCols) {
		t.Fatalf("cols = %v, want %v", r.Cols, wantCols)
	}
	for i := range wantCols {
		if r.Cols[i] != wantCols[i] {
			t.Errorf("cols[%d] = %d, want %d", i, r.Cols[i], wantCols[i])
		}
	}

	// A proc cell on a DIFFERENT bg starts its own " " run carrying its
	// own bg — folding it into the neighbors would paint the wrong band.
	row = []grid.RenderCell{
		{C: 'a', FG: ink},
		{C: '█', FG: ink, BG: bg},
		{C: 'b', FG: ink},
	}
	runs, _, _ = term.BuildRuns(tv, row, nil)
	if len(runs) != 3 {
		t.Fatalf("bg-split runs = %d, want 3: %+v", len(runs), runs)
	}
	if runs[1].Text != " " || runs[1].C0 != 1 || runs[1].C1 != 2 {
		t.Fatalf("the proc run = %+v, want one \" \" cell at col 1", runs[1])
	}
	if runs[1].BG != tv.ResolveColor(bg, false, nil) {
		t.Fatalf("the proc run lost its own bg")
	}

	// The hyperlink guard: a proc cell carrying hl does not join a
	// non-hl run (and vice versa).
	row = []grid.RenderCell{
		{C: 'a', FG: ink},
		{C: '─', FG: ink, Flags: grid.FlagHyperlink},
		{C: 'b', FG: ink},
	}
	runs, _, _ = term.BuildRuns(tv, row, nil)
	if len(runs) != 3 {
		t.Fatalf("hl-split runs = %d, want 3: %+v", len(runs), runs)
	}
	if !runs[1].HL {
		t.Fatalf("the proc run lost its hl: %+v", runs[1])
	}

	// A wide lead's spacer before a proc cell: the fold still lands in
	// the same run and the cols table keeps the true columns.
	row = []grid.RenderCell{
		{C: 'a', FG: ink},
		{C: '中', FG: ink, Wide: grid.WideWide},
		{Wide: grid.WideSpacer},
		{C: '─', FG: ink},
		{C: 'b', FG: ink},
	}
	runs, _, _ = term.BuildRuns(tv, row, nil)
	if len(runs) != 1 {
		t.Fatalf("folded runs = %d, want 1: %+v", len(runs), runs)
	}
	r = runs[0]
	if r.Text != "a中b" || r.C1-r.C0 != 5 || r.NRune != 3 {
		t.Fatalf("run = %+v, want a中b over 5 cells / 3 runes", r)
	}
	wantCols = []int16{0, 1, 4}
	if len(r.Cols) != len(wantCols) {
		t.Fatalf("cols = %v, want %v", r.Cols, wantCols)
	}
	for i := range wantCols {
		if r.Cols[i] != wantCols[i] {
			t.Errorf("cols[%d] = %d, want %d", i, r.Cols[i], wantCols[i])
		}
	}
}

// ---- real-surface probes ----

// spriteCellLoc pumps until the first cell matching want shows in the
// snapshot (decoCellLoc's walk), returning the RAW grid row v (the
// tv.rs.Row index), its column, the canvas rect and the view stripe's
// display offset — the paint row is v − off.
func spriteCellLoc(t *testing.T, tr *ui.Tester, tv *term.View, want func(grid.RenderCell) bool) (v, col int, cx ui.Rect, off int) {
	t.Helper()
	c, ok := tr.Find("Terminal")
	if !ok {
		t.Fatal("no canvas node")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pump(tr, 2)
		tv.RS.Update()
		off, _ = tv.Surf.ViewportStripe()
		for v2 := 0; v2 < tv.RS.Lines(); v2++ {
			if v2-off < 0 {
				continue
			}
			for c2, cell := range tv.RS.Row(v2) {
				if want(cell) {
					return v2, c2, c, off
				}
			}
		}
	}
	t.Fatal("no cell ever matched")
	return 0, 0, c, 0
}

// paintRow is the viewport row a raw grid row maps to.
func paintRow(v, off int) int { return v - off }

// cellRect is the on-canvas pixel rect of one cell (decoInkNear's walk
// takes these).
func cellRect(cx ui.Rect, tv *term.View, row, col int) image.Rectangle {
	x0 := int(cx.X + float32(col)*tv.CellDipW)
	y0 := int(cx.Y + float32(row)*tv.CellDipH)
	return image.Rect(x0, y0, x0+int(tv.CellDipW), y0+int(tv.CellDipH))
}

// at reports whether the pixel sits within tolerance of want (decoNear).
func at(img *image.RGBA, x, y int, want s.Color) bool { return decoNear(img.RGBAAt(x, y), want) }

// TestBoxSpriteJunctionSolid — the box corner table drawn by sprites:
// the ─ cell's stroke spans its FULL width so the ink continues through
// both cell borders (the misjoin regression), the vertical stroke runs
// unbroken down the three rows (corner joins solid), and the stroke
// thickness anywhere is sprite.BoxThickness(cellH) ± 1.
func TestBoxSpriteJunctionSolid(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	// Start on a fresh line: the top row could otherwise land after the
	// shell prompt, whose column differs by host, while the rows after a
	// newline always begin at column 0.
	tv.Surf.Inject([]byte("\x1b[0m\r\n┌─┐\r\n│ │\r\n└─┘"))
	v, col, cx, off := spriteCellLoc(t, tr, tv, func(c grid.RenderCell) bool { return c.C == '┌' })
	if tv.RS.Row(v)[col+1].C != '─' || tv.RS.Row(v)[col+2].C != '┐' {
		t.Fatalf("the box top row did not land as drawn: %q",
			[]rune{tv.RS.Row(v)[col].C, tv.RS.Row(v)[col+1].C, tv.RS.Row(v)[col+2].C})
	}
	if tv.RS.Row(v + 1)[col].C != '│' || tv.RS.Row(v + 1)[col+1].C != ' ' || tv.RS.Row(v + 2)[col].C != '└' {
		t.Fatalf("the box block's lower rows are not where they should be")
	}
	prow := paintRow(v, off)
	img := tr.Image()
	dumpDeco(t, "proc_box_junction", img)
	fg := tv.Theme.FG
	x0 := int(cx.X + float32(col)*tv.CellDipW)
	cw := int(tv.CellDipW)
	y0 := int(cx.Y + float32(prow)*tv.CellDipH)
	ch := int(tv.CellDipH)
	thick := sprite.BoxThickness(int(tv.CellH))
	midY := y0 + (ch-thick)/2 + thick/2
	// Horizontal continuity through BOTH borders: from a column inside
	// ┌'s right arm, across the full ─ cell, to one inside ┐'s left
	// arm — every mid-band pixel carries fg.
	broke := 0
	for x := x0 + cw - 1; x <= x0+2*cw+1; x++ {
		if !at(img, x, midY, fg) {
			broke++
		}
	}
	if broke > 0 {
		t.Fatalf("%d columns uninked at the stroke mid (first at offset %d) — the join broke", broke, x0+cw-1)
	}
	// Vertical continuity: the stroke's mid column inks from ┌'s down
	// arm through │ into └'s up arm, every row unbroken.
	midX := x0 + (cw-thick)/2 + thick/2
	broke = 0
	for y := y0 + ch/2; y < y0+2*ch+ch/2; y++ {
		if !at(img, midX, y, fg) {
			broke++
		}
	}
	if broke > 0 {
		t.Fatalf("%d rows uninked at the vertical stroke mid — the corner join broke", broke)
	}
	// Thickness: inked rows at the ─ cell's center column.
	rows := 0
	for y := y0; y < y0+ch; y++ {
		if at(img, x0+cw/2+1, y, fg) {
			rows++
		}
	}
	if rows < thick-1 || rows > thick+1 {
		t.Fatalf("the stroke is %d rows thick, want sprite.BoxThickness(%d)=%d ± 1", rows, int(tv.CellH), thick)
	}
}

// TestBlockFractionBars — the block elements draw as CELL fractions,
// not font EM fractions: █ covers the whole cell rect (font glyphs are
// narrower — edges touch the borders), ▄/▀ split bottom/top halves,
// ▌/▐ split left/right, ▓ shows stepped mid-tone coverage in every
// quadrant, and ▄'s ink sits flush against the cell's bottom border
// (the fraction fill's floor/ceil snapping).
func TestBlockFractionBars(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b[0m█▄▀▌▐▓░"))
	v, col, cx, off := spriteCellLoc(t, tr, tv, func(c grid.RenderCell) bool { return c.C == '█' })
	if tv.RS.Row(v)[col+1].C != '▄' || tv.RS.Row(v)[col+6].C != '░' {
		t.Fatalf("the block run did not land as drawn")
	}
	prow := paintRow(v, off)
	img := tr.Image()
	fg := tv.Theme.FG
	cellAt := func(i int) image.Rectangle { return cellRect(cx, tv, prow, col+i) }
	midpt := func(r image.Rectangle) (int, int) { return (r.Min.Y + r.Max.Y) / 2, (r.Min.X + r.Max.X) / 2 }

	// █: full coverage — all four edges inked near their midpoints.
	full := cellAt(0)
	my, mx := midpt(full)
	for _, p := range []image.Point{
		{full.Min.X + 1, my}, {full.Max.X - 1, my},
		{mx, full.Min.Y + 1}, {mx, full.Max.Y - 1},
	} {
		if !at(img, p.X, p.Y, fg) {
			t.Fatalf("█ edge point %v uninked — the sprite is not cell-filling", p)
		}
	}
	// ▄: bottom half only, flush against the bottom border.
	r := cellAt(1)
	if at(img, r.Min.X+2, r.Min.Y+2, fg) {
		t.Fatal("▄ inked in its top half")
	}
	for x := r.Min.X + 1; x < r.Max.X-1; x++ {
		if !at(img, x, r.Max.Y-2, fg) {
			t.Fatalf("▄ bottom border column %d uninked — the fill did not snap flush", x)
		}
	}
	// ▀: top half only.
	r = cellAt(2)
	_, mx = midpt(r)
	if at(img, r.Min.X+2, r.Max.Y-2, fg) {
		t.Fatal("▀ inked in its bottom half")
	}
	if !at(img, mx, r.Min.Y+2, fg) {
		t.Fatal("▀ uninked in its top half")
	}
	// ▌: left half only; ▐: right half only.
	r = cellAt(3)
	my, _ = midpt(r)
	if at(img, r.Max.X-2, my, fg) {
		t.Fatal("▌ inked in its right half")
	}
	if !at(img, r.Min.X+1, my, fg) {
		t.Fatal("▌ uninked in its left half")
	}
	r = cellAt(4)
	if at(img, r.Min.X+1, my, fg) {
		t.Fatal("▐ inked in its left half")
	}
	if !at(img, r.Max.X-2, my, fg) {
		t.Fatal("▐ uninked in its right half")
	}
	// ▓: stepped coverage — every quadrant holds mid-tone pixels
	// (neither bg nor fg: the 0xBF alpha lands between).
	r = cellAt(5)
	mtone := func(q image.Rectangle) int {
		n := 0
		for y := q.Min.Y; y < q.Max.Y; y++ {
			for x := q.Min.X; x < q.Max.X; x++ {
				c := img.RGBAAt(x, y)
				if !decoNear(c, fg) && !decoNear(c, tv.Theme.BG) {
					n++
				}
			}
		}
		return n
	}
	myy, mxx := midpt(r)
	for _, q := range []image.Rectangle{
		image.Rect(r.Min.X, r.Min.Y, mxx, myy), image.Rect(mxx, r.Min.Y, r.Max.X, myy),
		image.Rect(r.Min.X, myy, mxx, r.Max.Y), image.Rect(mxx, myy, r.Max.X, r.Max.Y),
	} {
		if n := mtone(q); n == 0 {
			t.Fatalf("▓ quadrant %v holds no mid-tone px — the shade did not draw stepped", q)
		}
	}
	// ░: light shade — mid-tones exist, and its mass leans bg.
	r = cellAt(6)
	if mtone(r) == 0 {
		t.Fatal("░ holds no mid-tone px")
	}
	dumpDeco(t, "proc_blocks", img)
}

// TestBrailleDotsPin — the braille matrix: ⠁ is one dot cluster in the
// upper-left quadrant sized ≈ (0.18·cell)², ⣿ carries ink in all four
// quadrants, and U+2800 (blank) has ZERO fg pixels — the tofu-absent
// sentinel (a font .notdef paints a box there).
func TestBrailleDotsPin(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b[0m⠁⣿⠀"))
	v, col, cx, off := spriteCellLoc(t, tr, tv, func(c grid.RenderCell) bool { return c.C == 0x2801 })
	if tv.RS.Row(v)[col+1].C != 0x28FF || tv.RS.Row(v)[col+2].C != 0x2800 {
		t.Fatalf("the braille run did not land as drawn")
	}
	prow := paintRow(v, off)
	img := tr.Image()
	fg := tv.Theme.FG
	// ⠁: one cluster, upper-left quadrant only.
	r := cellRect(cx, tv, prow, col)
	dotW := max(1, int(0.18*float64(tv.CellW)+0.5))
	dotH := max(1, int(0.18*float64(tv.CellH)+0.5))
	minX, minY, maxX, maxY, n := 1<<30, 1<<30, -1, -1, 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if at(img, x, y, fg) {
				n++
				minX, minY = min(minX, x), min(minY, y)
				maxX, maxY = max(maxX, x), max(maxY, y)
			}
		}
	}
	if n == 0 {
		t.Fatal("⠁ carries no ink")
	}
	if maxX >= r.Min.X+r.Dx()/2 || maxY >= r.Min.Y+r.Dy()/2 {
		t.Fatalf("⠁ ink spilled past the upper-left quadrant (bbox %d,%d..%d,%d)", minX, minY, maxX, maxY)
	}
	// the snap can widen a dot by one px on each side (floor/ceil).
	if bw, bh := maxX-minX+1, maxY-minY+1; bw > dotW+1 || bh > dotH+1 {
		t.Fatalf("⠁ dot is %dx%d, want ≈ %dx%d (0.18·cell)", bw, bh, dotW, dotH)
	}
	// ⣿: all eight dots — ink in every quadrant.
	r = cellRect(cx, tv, prow, col+1)
	mx, my := (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2
	for _, q := range []image.Rectangle{
		image.Rect(r.Min.X, r.Min.Y, mx, my), image.Rect(mx, r.Min.Y, r.Max.X, my),
		image.Rect(r.Min.X, my, mx, r.Max.Y), image.Rect(mx, my, r.Max.X, r.Max.Y),
	} {
		if decoInkNear(img, q, fg) == 0 {
			t.Fatalf("⣿ quadrant %v holds no ink — a dot row/col dropped", q)
		}
	}
	if n := decoInkNear(img, r, fg); n < 4*dotW*dotH {
		t.Fatalf("⣿ carries only %d ink px, want the eight-dot matrix", n)
	}
	// U+2800: zero fg pixels — the blank sprite (a font .notdef would
	// paint a box).
	r = cellRect(cx, tv, prow, col+2)
	if n := decoInkNear(img, r, fg); n != 0 {
		t.Fatalf("U+2800 holds %d fg px, want zero — the blank sprite must be empty", n)
	}
	dumpDeco(t, "proc_braille", img)
}

// TestPowerlineWedgeStrips checks the powerline wedge rasters.
func TestPowerlineWedgeStrips(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b[0m\ue0b0\ue0b2\ue0b1"))
	v, col, cx, off := spriteCellLoc(t, tr, tv, func(c grid.RenderCell) bool { return c.C == 0xE0B0 })
	if tv.RS.Row(v)[col+1].C != 0xE0B2 || tv.RS.Row(v)[col+2].C != 0xE0B1 {
		t.Fatalf("the powerline run did not land as drawn")
	}
	prow := paintRow(v, off)
	img := tr.Image()
	fg := tv.Theme.FG
	r := cellRect(cx, tv, prow, col)
	w := r.Dx()
	midY := (r.Min.Y + r.Max.Y) / 2
	// E0B0's mid row spans nearly the full width.
	mid := 0
	for x := r.Min.X; x < r.Max.X; x++ {
		if at(img, x, midY, fg) {
			mid++
		}
	}
	if mid < w-3 {
		t.Fatalf("E0B0 mid row spans %d/%d px, want nearly full", mid, w)
	}
	// …while the rows just inside the top/bottom edges carry only the
	// snap sliver (the strips at t≈0/1 narrow to a 1px clamp).
	for _, y := range []int{r.Min.Y + 1, r.Max.Y - 1} {
		n := 0
		for x := r.Min.X; x < r.Max.X; x++ {
			if at(img, x, y, fg) {
				n++
			}
		}
		if n > 3 {
			t.Fatalf("E0B0 near-edge row y=%d carries %d ink px, want the apex sliver", y, n)
		}
	}
	// E0B2 mirrors E0B0's rows.
	r = cellRect(cx, tv, prow, col+1)
	midY = (r.Min.Y + r.Max.Y) / 2
	for _, y := range []int{r.Min.Y + 1, r.Max.Y - 1} {
		n := 0
		for x := r.Min.X; x < r.Max.X; x++ {
			if at(img, x, y, fg) {
				n++
			}
		}
		if n < w-3 {
			t.Fatalf("E0B2 near-edge row y=%d spans %d/%d px, want nearly full (the pwLeft mass)", y, n, w)
		}
	}
	if at(img, r.Min.X+1, midY, fg) {
		t.Fatal("E0B2 mid row reaches its left edge — the apex must ride mid-right")
	}
	// E0B1's diagonal rides the upper-left plane.
	r = cellRect(cx, tv, prow, col+2)
	top := 0
	for x := r.Min.X; x < r.Max.X; x++ {
		if at(img, x, r.Min.Y+1, fg) {
			top++
		}
	}
	if top < w/2 {
		t.Fatalf("E0B1 top band spans %d/%d px — it lost the ur_ll plane (E0B0's top is a sliver)", top, w)
	}
	dumpDeco(t, "proc_powerline", img)
}

// TestProcSpriteCacheReuse — the hit path never re-synths: two frames
// on the same content keep the ledger and the sampled bitmap pointer
// unchanged, a font jump moves the physical size and the same cp
// resolves to a NEW bitmap under the new key (old entries leave only
// through the budget, never per-frame).
func TestProcSpriteCacheReuse(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b[0m─█⠁"))
	spriteCellLoc(t, tr, tv, func(c grid.RenderCell) bool { return c.C == 0x2801 })
	famBase, gid, _ := sprite.Family('─')
	key := term.ProcKey{Face: sprite.FaceID(famBase, 0), GID: gid, W: int(tv.CellW), H: int(tv.CellH)}
	bmp1, ok := term.ProcSpriteCache[key]
	if !ok || bmp1 == nil {
		t.Fatalf("the ─ sprite never cached at %v (had %d entries)", key, len(term.ProcSpriteCache))
	}
	len1, bytes1 := len(term.ProcSpriteCache), term.ProcSpriteBytes
	pump(tr, 3)
	if len(term.ProcSpriteCache) != len1 || term.ProcSpriteBytes != bytes1 {
		t.Fatalf("two idle frames moved the ledger: %d→%d entries, %d→%d bytes — a per-frame synth is loose",
			len1, len(term.ProcSpriteCache), bytes1, term.ProcSpriteBytes)
	}
	if bmp2 := term.ProcSpriteCache[key]; bmp2 != bmp1 {
		t.Fatal("the ─ key answered a different bitmap after idle frames — the hit path re-synths")
	}
	// A font jump remeasures the cell: the same cp rides a new (w,h)
	// key, synthesizing once — and staying put across further frames.
	tv.FontPt += 4
	tv.CellDipH = 0
	pump(tr, 4)
	key2 := term.ProcKey{Face: sprite.FaceID(famBase, 0), GID: gid, W: int(tv.CellW), H: int(tv.CellH)}
	if key2 == key {
		t.Skip("the font jump did not move the physical cell size")
	}
	bmpR, ok := term.ProcSpriteCache[key2]
	if !ok || bmpR == bmp1 {
		t.Fatal("the resized key did not synth a fresh bitmap")
	}
	len2, bytes2 := len(term.ProcSpriteCache), term.ProcSpriteBytes
	pump(tr, 3)
	if len(term.ProcSpriteCache) != len2 || term.ProcSpriteBytes != bytes2 {
		t.Fatalf("post-resize idle frames moved the ledger: %d→%d entries", len2, len(term.ProcSpriteCache))
	}
	if bmp3 := term.ProcSpriteCache[key2]; bmp3 != bmpR {
		t.Fatal("the resized key re-synths per frame")
	}
}
