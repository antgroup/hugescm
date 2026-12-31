package vt

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"
	"testing"
)

// graphics_footprint_test.go: pins the placeholder-row model —
// footprints scroll like text output.

// iterm2ImageWithCells: OSC 1337 payload, iTerm cell-unit resize form.
func iterm2ImageWithCells(cellW, cellH float64, widthCols, heightRows int) []byte {
	return iterm2ImageWithSize(widthCols*int(cellW), heightRows*int(cellH),
		"width="+strconv.Itoa(widthCols)+";height="+strconv.Itoa(heightRows))
}

// iterm2ImageWithSize builds one inline PNG with the given resize control data.
func iterm2ImageWithSize(w, h int, resize string) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.White)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return []byte("\x1b]1337;File=inline=1;" + resize + ":" +
		base64.StdEncoding.EncodeToString(buf.Bytes()) + "\x07")
}

// TestInlineImageFootprintScrollsScreen: a bottom-row image scrolls,
// not clamps; the anchor follows.
func TestInlineImageFootprintScrollsScreen(t *testing.T) {
	s := newTestSurface(t, 6, 4) // 6 cols, 4 rows
	rs := s.NewRenderState()
	s.SetCellSize(8, 16, 48, 64, 1)

	// Park the cursor on the bottom row (3 blank-filled linefeeds).
	s.Inject([]byte(strings.Repeat("\n", 3)))
	rs.Update()
	if line, col := rs.Cursor(); line != 3 || col != 0 {
		t.Fatalf("setup cursor=(%d,%d), want (3,0)", line, col)
	}

	// 3-row-tall image (height=3 cells at cellH 16 ⇒ 48px ⇒ 3 rows).
	s.Inject(iterm2ImageWithCells(8, 16, 2, 3))
	rs.Update()

	overs := rs.Overlays()
	if len(overs) != 1 {
		t.Fatalf("overlays=%d, want 1", len(overs))
	}
	// The 3 linefeeds scrolled 3 rows: anchor 3 → 0, cursor lands on
	// the prompt row below.
	if overs[0].AnchorRow != 0 || overs[0].AnchorCol != 0 {
		t.Fatalf("anchor=(%d,%d), want (0,0) — the image rides the advance's scrolls", overs[0].AnchorRow, overs[0].AnchorCol)
	}
	if line, col := rs.Cursor(); line != 3 || col != 0 {
		t.Fatalf("cursor=(%d,%d) after the footprint advance, want (3,0) (prompt row below the image)", line, col)
	}
	dh := overs[0].Data.DisplayHeight
	if dh == nil || *dh != 48 {
		t.Fatalf("DisplayHeight=%v, want 48 logical px (3 cells × 16)", dh)
	}
	// The scrolled-off rows entered history (scrollable — the
	// pre-fix clamp history stays empty).
	s.Scroll(1)
	rs.Update()
	if got := rs.DisplayOffset(); got != 1 {
		t.Fatalf("displayOffset=%d after one wheel step, want 1 (history holds the scrolled-off rows)", got)
	}
	// Display-only scroll: the anchor is grid-space, unmoved by the viewport.
	if overs = rs.Overlays(); len(overs) != 1 || overs[0].AnchorRow != 0 {
		t.Fatalf("anchor drifted on a display-only scroll: %+v", overs)
	}
}

// TestBackToBackImagesStackAndScroll: the second anchors below the
// first; scrolls shift both anchors.
func TestBackToBackImagesStackAndScroll(t *testing.T) {
	s := newTestSurface(t, 6, 4)
	rs := s.NewRenderState()
	s.SetCellSize(8, 16, 48, 64, 1)

	s.Inject(iterm2ImageWithCells(8, 16, 2, 3)) // image A: 3 rows at row 0
	rs.Update()
	s.Inject(iterm2ImageWithCells(8, 16, 2, 2)) // image B: 2 rows at cursor row 3
	rs.Update()

	overs := rs.Overlays()
	if len(overs) != 2 {
		t.Fatalf("overlays=%d, want 2 (back-to-back images stack)", len(overs))
	}
	// A anchors row 0 and walks to row 3 unscrolled; B anchors row 3
	// and scrolls; both stay visible.
	if overs[0].ID.Get() >= overs[1].ID.Get() {
		overs[0], overs[1] = overs[1], overs[0] // arrival order (atlas ids ascend)
	}
	if overs[0].AnchorRow != -2 {
		t.Fatalf("image A anchor=%d, want -2 (rode B's scrolls into history)", overs[0].AnchorRow)
	}
	if overs[1].AnchorRow != 1 {
		t.Fatalf("image B anchor=%d, want 1", overs[1].AnchorRow)
	}

	// More text scrolls everything up: both anchors shift by 2,
	// still glued to their rows.
	beforeA, beforeB := overs[0].AnchorRow, overs[1].AnchorRow
	s.Inject([]byte(strings.Repeat("\n", 5)))
	rs.Update()
	overs = rs.Overlays()
	if len(overs) != 2 {
		t.Fatalf("overlays=%d after scrolling, want 2 (both images survive)", len(overs))
	}
	if overs[0].ID.Get() >= overs[1].ID.Get() {
		overs[0], overs[1] = overs[1], overs[0]
	}
	if overs[0].AnchorRow != beforeA-5 || overs[1].AnchorRow != beforeB-5 {
		t.Fatalf("anchors after 5 scrolls: (%d,%d), want (%d,%d) — each rides the content",
			overs[0].AnchorRow, overs[1].AnchorRow, beforeA-5, beforeB-5)
	}
}

// TestTallImageSurvivesItsOwnAdvance: the anchor lands partially in
// history, partially on screen.
func TestTallImageSurvivesItsOwnAdvance(t *testing.T) {
	s := newTestSurface(t, 6, 4)
	rs := s.NewRenderState()
	s.SetCellSize(8, 16, 48, 64, 1)

	s.Inject([]byte(strings.Repeat("\n", 3))) // cursor to the bottom row
	s.Inject(iterm2ImageWithCells(8, 16, 2, 6))
	rs.Update()

	overs := rs.Overlays()
	if len(overs) != 1 {
		t.Fatalf("overlays=%d, want 1 (partially-visible tall image stays alive)", len(overs))
	}
	if got := overs[0].AnchorRow; got != -3 {
		t.Fatalf("tall-image anchor=%d, want -3 (6 linefeeds scrolled 3 past a full screen… anchor 3-6)", got)
	}
	if got := rs.DisplayOffset(); got != 0 {
		t.Fatalf("displayOffset=%d, want 0 (the live screen, not scrolled into history)", got)
	}
}

// TestAltScreenSessionLeavesImagesPinned: alt-screen churn leaves
// the main screen's images untouched.
func TestAltScreenSessionLeavesImagesPinned(t *testing.T) {
	s := newTestSurface(t, 6, 4)
	rs := s.NewRenderState()
	s.SetCellSize(8, 16, 48, 64, 1)

	s.Inject(iterm2ImageWithCells(8, 16, 2, 2)) // image on rows 0..1
	rs.Update()
	overs := rs.Overlays()
	if len(overs) != 1 {
		t.Fatalf("overlays=%d, want 1 (setup)", len(overs))
	}
	anchorBefore := overs[0].AnchorRow

	// ALT up: the alt screen shows its own (empty) set; main image parked.
	s.Inject([]byte("\x1b[?1049h"))
	rs.Update()
	if !rs.AltScreen() {
		t.Fatal("precondition: alt screen active")
	}
	if overs := rs.Overlays(); len(overs) != 0 {
		t.Fatalf("on alt overlays=%d, want 0 (alt starts with its own empty set)", len(overs))
	}

	// TUI session: scrolling, full erase, an image — against the alt set.
	s.Inject([]byte(strings.Repeat("\n", 8)))
	s.Inject([]byte("\x1b[2J\x1b[H"))
	s.Inject(iterm2ImageWithCells(8, 16, 2, 2))
	rs.Update()
	if overs = rs.Overlays(); len(overs) != 1 {
		t.Fatalf("alt-screen overlays=%d, want 1 (an imgcat inside alt lands and renders — per-screen sets)", len(overs))
	}

	// Swap back: the alt stray parks with the alt screen;
	// the main image returns with its anchor intact.
	s.Inject([]byte("\x1b[?1049l"))
	rs.Update()
	overs = rs.Overlays()
	if len(overs) != 1 {
		t.Fatalf("after the TUI round-trip overlays=%d, want 1 (the main-screen set swapped back)", len(overs))
	}
	if overs[0].AnchorRow != anchorBefore {
		t.Fatalf("anchor drifted across the TUI session: %d → %d, want pinned", anchorBefore, overs[0].AnchorRow)
	}
}

// kittyImageAPC builds the kitty-cat.sh wire form:
// direct transmit+display at the cursor.
func kittyImageAPC(id uint32, w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.White)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return []byte("\x1b_Ga=T,i=" + strconv.Itoa(int(id)) + ",f=100,q=2;" +
		base64.StdEncoding.EncodeToString(buf.Bytes()) + "\x1b\\")
}

// TestImpliedImageStaleViewClampsToScreen: a stale LARGE SetCellSize view must not book rows beyond the live screen.
func TestImpliedImageStaleViewClampsToScreen(t *testing.T) {
	s := newTestSurface(t, 20, 9) // live screen: 20x9
	rs := s.NewRenderState()
	s.SetCellSize(8, 16, 80*8, 24*16, 1) // a stale 80x24 pane view

	s.Inject(kittyImageAPC(1000101, 800, 700))
	rs.Update()

	overs := rs.Overlays()
	if len(overs) != 1 {
		t.Fatalf("overlays=%d, want 1", len(overs))
	}
	dh := overs[0].Data.DisplayHeight
	if dh == nil {
		t.Fatal("no display-height fit on the implied image")
	}
	if rows := (*dh + 15) / 16; rows > 9 {
		t.Errorf("booked %d rows over a 9-row screen (display %d px) — the stale view won", rows, *dh)
	}
	if cl, _ := rs.Cursor(); cl != 8 {
		t.Errorf("cursor line %d, want the sheet bottom 8", cl)
	}
}

// TestKittyDirectImageDiesOnClear: a kitty a=T placement dies on ED 2.
func TestKittyDirectImageDiesOnClear(t *testing.T) {
	s := newTestSurface(t, 6, 4)
	rs := s.NewRenderState()
	s.SetCellSize(8, 16, 48, 64, 1)

	s.Inject([]byte(strings.Repeat("\n", 3))) // cursor to the bottom row
	s.Inject(kittyImageAPC(1000001, 16, 48))  // 3 placeholder rows tall
	rs.Update()
	overs := rs.Overlays()
	if len(overs) != 1 {
		t.Fatalf("kitty a=T placed %d overlays, want 1 (the kitty-cat.sh path)", len(overs))
	}
	if overs[0].AnchorRow != 1 {
		t.Fatalf("kitty anchor=%d, want 1 (the 3-row footprint scrolled 2 rows)", overs[0].AnchorRow)
	}

	// `clear` — the macOS terminfo sequence: home, ED 2, (E3) ED 3.
	s.Inject([]byte("\x1b[H\x1b[2J"))
	rs.Update()
	if overs = rs.Overlays(); len(overs) != 0 {
		t.Fatalf("ED 2 left %d kitty overlays, want 0 (the full wipe takes the float — the pre-fix zombie)", len(overs))
	}

	// A history-anchored straggler (fully scrolled off) survives ED 2 …
	s.Inject(kittyImageAPC(1000002, 16, 16))  // post-clear top cursor row
	s.Inject([]byte(strings.Repeat("\n", 4))) // push its span fully into history
	rs.Update()
	overs = rs.Overlays()
	if len(overs) != 1 {
		t.Fatalf("after the second image overlays=%d, want 1 (history survival pre-purge is fine; the first died at ED 2 above)", len(overs))
	}
	for _, p := range overs {
		if p.AnchorRow >= 0 {
			t.Fatalf("a placement still spans the live screen after scrolling off: anchor=%d", p.AnchorRow)
		}
	}
	// … but the ED 3 scrollback purge takes it (ghostty reaps the pins).
	s.Inject([]byte("\x1b[3J"))
	rs.Update()
	if overs = rs.Overlays(); len(overs) != 0 {
		t.Fatalf("ED 3 left %d history kitty overlays, want 0 (the purge reaps them)", len(overs))
	}
}

// TestKittyCellRelativePlacementRefitsOnCellSize: c=/r= spans live cells, a cell-size re-arm re-fits, and the store stays bare.
func TestKittyCellRelativePlacementRefitsOnCellSize(t *testing.T) {
	s := newTestSurface(t, 6, 4)
	rs := s.NewRenderState()
	s.SetCellSize(8, 16, 48, 64, 1)

	// 2×1 red|green source (f=32 raw RGBA): a=t stores bare, a=p places it
	// over c=2,r=2 cells.
	raw := []byte{255, 0, 0, 255, 0, 255, 0, 255}
	s.Inject([]byte("\x1b_Ga=t,i=9,f=32,s=2,v=1;" + base64.StdEncoding.EncodeToString(raw) + "\x1b\\"))
	s.Inject([]byte("\x1b_Ga=p,i=9,c=2,r=2;\x1b\\"))
	rs.Update()
	overs := rs.Overlays()
	if len(overs) != 1 {
		t.Fatalf("overlays=%d, want 1", len(overs))
	}
	if overs[0].Data.DisplayWidth == nil || *overs[0].Data.DisplayWidth != 16 ||
		overs[0].Data.DisplayHeight == nil || *overs[0].Data.DisplayHeight != 32 {
		t.Fatalf("c=2,r=2 display = %vx%v, want 16×32 (2 cells × 8,16)", overs[0].Data.DisplayWidth, overs[0].Data.DisplayHeight)
	}

	// The font-zoom lane: cell metrics re-arm double → the placement re-fits.
	s.SetCellSize(16, 32, 96, 128, 1)
	rs.Update()
	overs = rs.Overlays()
	if len(overs) != 1 {
		t.Fatalf("post-zoom overlays=%d, want 1", len(overs))
	}
	if overs[0].Data.DisplayWidth == nil || *overs[0].Data.DisplayWidth != 32 ||
		overs[0].Data.DisplayHeight == nil || *overs[0].Data.DisplayHeight != 64 {
		t.Fatalf("post-zoom display = %vx%v, want 32×64 (the cell-relative re-fit)", overs[0].Data.DisplayWidth, overs[0].Data.DisplayHeight)
	}
	if !rs.RowDirty(0) {
		t.Fatal("the re-fit damaged no row")
	}

	// A same-values SetCellSize stays a no-op (no spurious damage churn).
	s.SetCellSize(16, 32, 96, 128, 1)
	rs.Update()
	overs = rs.Overlays()
	for line := 0; line < rs.Lines(); line++ {
		if rs.RowDirty(line) {
			t.Fatalf("a same-values SetCellSize damaged row %d", line)
		}
	}
	if overs[0].Data.DisplayWidth == nil || *overs[0].Data.DisplayWidth != 32 ||
		overs[0].Data.DisplayHeight == nil || *overs[0].Data.DisplayHeight != 64 {
		t.Fatal("a same-values SetCellSize moved the placement")
	}

	// A re-place WITHOUT c=/r= draws source px: the store never took the
	// placement's resize scoping (the re-place replaces in place, same ID).
	s.Inject([]byte("\x1b_Ga=p,i=9;\x1b\\"))
	rs.Update()
	overs = rs.Overlays()
	if len(overs) != 1 {
		t.Fatalf("re-place overlays=%d, want 1 (the same-ID re-place)", len(overs))
	}
	if overs[0].Data.Resize != nil {
		t.Fatalf("the re-place leaked the placement's resize scoping into the store: %+v", *overs[0].Data.Resize)
	}
	if overs[0].Data.DisplayWidth == nil || *overs[0].Data.DisplayWidth != 2 || *overs[0].Data.DisplayHeight != 1 {
		t.Fatalf("bare re-place display = %vx%v, want the 2×1 source px", overs[0].Data.DisplayWidth, overs[0].Data.DisplayHeight)
	}
}

// TestKittyDirectCursorAdvance pins kitty's C=0 landing (x+=cols, y+=rows-1) and C=1's stay.
func TestKittyDirectCursorAdvance(t *testing.T) {
	raw := []byte{255, 0, 0, 255, 0, 255, 0, 255} // 2×1
	payload := base64.StdEncoding.EncodeToString(raw)
	cases := []struct {
		name     string
		stream   []string
		wantLine int
		wantCol  int
	}{
		{"a=T", []string{"\x1b_Ga=T,i=9,f=32,s=2,v=1,c=2,r=2;" + payload + "\x1b\\"}, 1, 2},
		{"a=p", []string{"\x1b_Ga=t,i=9,f=32,s=2,v=1;" + payload + "\x1b\\", "\x1b_Ga=p,i=9,c=2,r=2;\x1b\\"}, 1, 2},
		{"C=1", []string{"\x1b_Ga=t,i=9,f=32,s=2,v=1;" + payload + "\x1b\\", "\x1b_Ga=p,i=9,c=2,r=2,C=1;\x1b\\"}, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newTestSurface(t, 6, 4)
			s.SetCellSize(8, 16, 48, 64, 1)
			for _, in := range c.stream {
				s.Inject([]byte(in))
			}
			rs := s.NewRenderState()
			rs.Update()
			line, col := rs.Cursor()
			if line != c.wantLine || col != c.wantCol {
				t.Fatalf("cursor=(%d,%d), want (%d,%d)", line, col, c.wantLine, c.wantCol)
			}
		})
	}
}

// TestKittyCellRelativePlacementSingleSide: an omitted side derives from the source aspect.
func TestKittyCellRelativePlacementSingleSide(t *testing.T) {
	cases := []struct {
		name    string
		raw     []byte
		src     string
		control string
		wantW   int
		wantH   int
		wantCol int
	}{
		{"c=2", []byte{255, 0, 0, 255, 0, 255, 0, 255}, "s=2,v=1", "c=2", 16, 8, 2},
		{"r=2", []byte{255, 0, 0, 255, 0, 0, 255, 255}, "s=1,v=2", "r=2", 16, 32, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newTestSurface(t, 6, 4)
			s.SetCellSize(8, 16, 48, 64, 1)
			payload := base64.StdEncoding.EncodeToString(c.raw)
			s.Inject([]byte("\x1b_Ga=t,i=9,f=32," + c.src + ";" + payload + "\x1b\\"))
			s.Inject([]byte("\x1b_Ga=p,i=9," + c.control + ";\x1b\\"))
			rs := s.NewRenderState()
			rs.Update()
			overs := rs.Overlays()
			if len(overs) != 1 {
				t.Fatalf("overlays=%d, want 1", len(overs))
			}
			if overs[0].Data.DisplayWidth == nil || *overs[0].Data.DisplayWidth != c.wantW ||
				overs[0].Data.DisplayHeight == nil || *overs[0].Data.DisplayHeight != c.wantH {
				t.Fatalf("display = %vx%v, want %dx%d", overs[0].Data.DisplayWidth, overs[0].Data.DisplayHeight, c.wantW, c.wantH)
			}
			if _, col := rs.Cursor(); col != c.wantCol {
				t.Fatalf("cursor col = %d, want %d", col, c.wantCol)
			}
		})
	}
}

// TestITerm2PixelPlacementRefitsOnScale: a device-px request re-derives on a DPI scale change.
func TestITerm2PixelPlacementRefitsOnScale(t *testing.T) {
	s := newTestSurface(t, 6, 4)
	s.SetCellSize(8, 16, 48, 64, 1)
	s.Inject(iterm2ImageWithPx(100, 40))
	rs := s.NewRenderState()
	rs.Update()
	overs := rs.Overlays()
	if len(overs) != 1 || overs[0].Data.DisplayWidth == nil || *overs[0].Data.DisplayWidth != 100 {
		t.Fatalf("scale-1 display = %+v, want 100px wide", overs)
	}
	s.SetCellSize(8, 16, 48, 64, 2) // scale only
	rs.Update()
	overs = rs.Overlays()
	if len(overs) != 1 || overs[0].Data.DisplayWidth == nil || *overs[0].Data.DisplayWidth != 50 ||
		*overs[0].Data.DisplayHeight != 20 {
		t.Fatalf("scale-2 display = %vx%v, want 50×20", overs[0].Data.DisplayWidth, overs[0].Data.DisplayHeight)
	}
}

// iterm2ImageWithPx builds the iTerm2 device-px resize form.
func iterm2ImageWithPx(w, h int) []byte {
	return iterm2ImageWithSize(w, h, "width="+strconv.Itoa(w)+"px;height="+strconv.Itoa(h)+"px")
}

// TestKittyDirectCursorWrapsAtRightEdge — kitty wraps once when x+cols reaches
// the right edge: column 0 on the next line, not a clamped last column.
func TestKittyDirectCursorWrapsAtRightEdge(t *testing.T) {
	s := newTestSurface(t, 6, 4)
	s.SetCellSize(8, 16, 48, 64, 1)
	s.Inject([]byte("\x1b[1;5H")) // row 0, column 4
	px := base64.StdEncoding.EncodeToString([]byte{255, 0, 0, 255})
	s.Inject([]byte("\x1b_Ga=T,i=9,f=32,s=1,v=1,c=4,r=1;" + px + "\x1b\\"))
	rs := s.NewRenderState()
	rs.Update()
	if line, col := rs.Cursor(); line != 1 || col != 0 {
		t.Fatalf("cursor=(%d,%d), want (1,0) (the right-edge wrap)", line, col)
	}
	overs := rs.Overlays()
	if len(overs) != 1 || overs[0].AnchorRow != 0 || overs[0].AnchorCol != 4 {
		t.Fatalf("anchor=%+v, want (0,4)", overs)
	}
}

// TestKittyDirectCursorScrollsAtBottom — a placement at the bottom scrolls by
// its rows-1 instead of clamping, leaving its last row on the screen bottom.
func TestKittyDirectCursorScrollsAtBottom(t *testing.T) {
	s := newTestSurface(t, 6, 4)
	s.SetCellSize(8, 16, 48, 64, 1)
	s.Inject([]byte(strings.Repeat("\n", 3))) // bottom row
	px := base64.StdEncoding.EncodeToString([]byte{255, 0, 0, 255})
	s.Inject([]byte("\x1b_Ga=T,i=9,f=32,s=1,v=1,c=2,r=2;" + px + "\x1b\\"))
	rs := s.NewRenderState()
	rs.Update()
	overs := rs.Overlays()
	if len(overs) != 1 || overs[0].AnchorRow != 2 {
		t.Fatalf("anchor=%+v, want row 2 (one scroll for the 2-row placement)", overs)
	}
	if line, col := rs.Cursor(); line != 3 || col != 2 {
		t.Fatalf("cursor=(%d,%d), want (3,2) (the image's last row)", line, col)
	}
}

// TestImpliedKittyRefitsOnScaleChange: a live implied image keeps its physical size when the device scale flips, so the logical display rect recomputes against the new scale.
func TestImpliedKittyRefitsOnScaleChange(t *testing.T) {
	s := newTestSurface(t, 40, 12)
	rs := s.NewRenderState()
	s.SetCellSize(8, 16, 320, 192, 1)
	s.Inject(kittyImageAPC(1000042, 100, 50))
	rs.Update()
	overs := rs.Overlays()
	if len(overs) != 1 || overs[0].Data.DisplayWidth == nil || *overs[0].Data.DisplayWidth != 100 || *overs[0].Data.DisplayHeight != 50 {
		t.Fatalf("scale-1 implied display = %+v, want 100x50", overs)
	}
	s.SetCellSize(8, 16, 320, 192, 2)
	rs.Update()
	overs = rs.Overlays()
	if len(overs) != 1 || overs[0].Data.DisplayWidth == nil || *overs[0].Data.DisplayWidth != 50 || *overs[0].Data.DisplayHeight != 25 {
		t.Fatalf("scale-2 implied display = %+v, want logical 50x25 (100x50 device)", overs)
	}
}
