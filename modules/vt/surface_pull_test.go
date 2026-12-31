package vt

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// no-PTY pull-model suite: Inject drives a fresh Surface;
// RenderState reads it back.

// Test helpers.

func newTestSurface(t *testing.T, cols, rows int) *Surface {
	t.Helper()
	return newTestSurfaceWith(t, nil, cols, rows, 1000)
}

func newTestSurfaceWith(t *testing.T, delegate SurfaceDelegate, cols, rows, scrollback int) *Surface {
	t.Helper()
	if delegate == nil {
		delegate = DefaultSurfaceDelegate{}
	}
	e := NewEngine(delegate)
	s, err := e.CreateSurface(&SurfaceDesc{
		Cols:       uint16(cols),
		Rows:       uint16(rows),
		Scrollback: scrollback,
	})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	return s
}

// actionRecorder captures every Action funneled through a SurfaceDelegate.
type actionRecorder struct {
	DefaultSurfaceDelegate
	mu      sync.Mutex
	actions []Action
}

func (r *actionRecorder) Action(_ SurfaceID, a Action) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.actions = append(r.actions, a)
}

func (r *actionRecorder) progressActions() []ProgressAction {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []ProgressAction
	for _, a := range r.actions {
		if p, ok := a.(ProgressAction); ok {
			out = append(out, p)
		}
	}
	return out
}

func assertDeepEq(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %#v\nwant %#v", what, got, want)
	}
}

// 1. Mouse reports encode both forms (unit on mouseReport).

func TestMouseReportsEncodeBothForms(t *testing.T) {
	var mb [24]byte
	// SGR press keeps the button and ends in 'M'; release ends in 'm'.
	assertDeepEq(t, "sgr press",
		mouseReport(mb[:0], 64, 4, 2, true, true, false, false),
		[]byte("\x1b[<64;5;3M"))
	assertDeepEq(t, "sgr release",
		mouseReport(mb[:0], 0, 4, 2, false, true, false, false),
		[]byte("\x1b[<0;5;3m"))
	// X10 press offsets by 32; release collapses to button 3 (low 2 bits).
	assertDeepEq(t, "x10 press",
		mouseReport(mb[:0], 65, 0, 0, true, false, false, false),
		[]byte{0x1b, '[', 'M', 32 + 65, 33, 33})
	assertDeepEq(t, "x10 release",
		mouseReport(mb[:0], 0, 0, 0, false, false, false, false),
		[]byte{0x1b, '[', 'M', 32 + 3, 33, 33})
	// A legacy release keeps the modifier bits: ctrl+left release is 16|3=19.
	assertDeepEq(t, "x10 ctrl release",
		mouseReport(mb[:0], 16, 0, 0, false, false, false, false),
		[]byte{0x1b, '[', 'M', 32 + 19, 33, 33})
	// urxvt 1015: decimal 1-based, M terminator; release ORs 3 on button.
	assertDeepEq(t, "urxvt press",
		mouseReport(mb[:0], 0, 4, 2, true, false, false, true),
		[]byte("\x1b[0;5;3M"))
	assertDeepEq(t, "urxvt release",
		mouseReport(mb[:0], 0, 4, 2, false, false, false, true),
		[]byte("\x1b[3;5;3M"))
}

// 2. Wheel becomes cursor keys on the alternate screen.

func TestWheelBecomesCursorKeysOnAltScreen(t *testing.T) {
	s := newTestSurface(t, 80, 24)
	// Alternate screen + alternate scroll (pagers/TUIs set this).
	s.Inject([]byte("\x1b[?1049h\x1b[?1007h"))
	if !s.ScrollWheel(3, 0, 0, ModEmpty) {
		t.Errorf("alt+altScroll: wheel should be consumed as cursor keys")
	}
	// Application cursor mode swaps CSI for SS3.
	s.Inject([]byte("\x1b[?1h"))
	if !s.ScrollWheel(-1, 0, 0, ModEmpty) {
		t.Errorf("app-cursor down should be consumed")
	}
	// Same posture on shift: pager gets the arrows, no shift distinction.
	if !s.ScrollWheel(3, 0, 0, ModShift) {
		t.Errorf("shift+wheel on the alt screen must still fan arrows (modifier-blind)")
	}
}

// 3. Wheel becomes a mouse report when the program asks.

func TestWheelBecomesMouseReportWhenAsked(t *testing.T) {
	s := newTestSurface(t, 80, 24)
	s.Inject([]byte("\x1b[?1000h\x1b[?1006h"))
	if !s.ScrollWheel(1, 4, 2, ModEmpty) {
		t.Errorf("mouse mode on: wheel should report")
	}
	// Modifier-blind wheel: shift+wheel under a reporting program still
	// reports (+4 shift bit).
	if !s.ScrollWheel(1, 4, 2, ModShift) {
		t.Errorf("shift+wheel inside a mouse-reporting program must still report (ghostty wheel is modifier-blind)")
	}
}

// --- 4. wheel scrolls the view in a plain shell -------------------

func TestWheelScrollsViewInPlainShell(t *testing.T) {
	s := newTestSurface(t, 80, 24)
	rs := s.NewRenderState()

	var text strings.Builder
	for i := range 80 {
		fmt.Fprintf(&text, "line %d\r\n", i)
	}
	s.Inject([]byte(text.String()))

	if s.ScrollWheel(5, 0, 0, ModEmpty) {
		t.Errorf("plain shell: wheel should scroll the view, not be consumed")
	}
	rs.Update()
	if rs.DisplayOffset() == 0 {
		t.Errorf("wheel up should have scrolled the viewport into history (offset > 0)")
	}
}

// --- 5. render state exposes cluster text -------------------

func TestRenderStateExposesClusterText(t *testing.T) {
	s := newTestSurface(t, 80, 24)
	rs := s.NewRenderState()

	// Mode 2027 on, then a ZWJ emoji, then a decomposed accent
	// so the mark attaches as a cluster tail.
	const zwjFamily = "\U0001F9D1\U0000200D\U0001F33E"
	s.Inject([]byte("\x1b[?2027h" + zwjFamily + "éx"))
	rs.Update()

	// The 2-cell wide ZWJ family at cells (0,0)..(0,1); cluster text =
	// lead base + zero-width tail.
	if got, ok := rs.ClusterText(0, 0); !ok || got != zwjFamily {
		t.Errorf("ClusterText(0,0)=(%q,%v), want (%q,true)", got, ok, zwjFamily)
	}
	const decomposedAccent = "é" // decomposed e-with-acute
	if got, ok := rs.ClusterText(0, 2); !ok || got != decomposedAccent {
		t.Errorf("ClusterText(0,2)=(%q,%v), want (%q,true)", got, ok, decomposedAccent)
	}
	if _, ok := rs.ClusterText(0, 3); ok {
		t.Errorf("ClusterText(0,3)=(..,true), want false for a plain cell")
	}
}

// --- 6. clicks report when the program asks -----------------

func TestClicksReportWhenAsked(t *testing.T) {
	s := newTestSurface(t, 80, 24)

	// Nothing grabs the mouse yet.
	if s.MouseButton(4, 2, 0, true, ModEmpty) {
		t.Errorf("MouseButton should not report before mouse mode is on")
	}

	s.Inject([]byte("\x1b[?1000h\x1b[?1006h"))
	if !s.MouseButton(4, 2, 0, true, ModEmpty) {
		t.Errorf("press should report under 1000+1006")
	}
	if !s.MouseButton(4, 2, 0, false, ModEmpty) {
		t.Errorf("release should report under 1000+1006")
	}
	// Modifier-blind click: shift+click under a reporting program
	// is still a report (+4 bit).
	if !s.MouseButton(4, 2, 0, true, ModShift) {
		t.Errorf("shift+click under a mouse-reporting program must still report (modifier-blind)")
	}
	// 1000 is click-only: motion isn't wanted until 1002/1003.
	if s.MouseMotion(5, 2, 0, ModEmpty) {
		t.Errorf("motion should not report under 1000 only")
	}

	s.Inject([]byte("\x1b[?1002h"))
	if !s.MouseMotion(5, 2, 0, ModEmpty) {
		t.Errorf("motion should report under 1002 (button held)")
	}
}

// TestMouseMotionDedupesSameCell pins xterm's last-cell rule: motion repeats in one cell are
// dropped, while press/release and cell changes always report.
func TestMouseMotionDedupesSameCell(t *testing.T) {
	s := newTestSurface(t, 80, 24)
	s.Inject([]byte("\x1b[?1003h\x1b[?1006h"))
	if !s.MouseMotion(5, 2, 0, ModEmpty) {
		t.Fatal("first motion must report")
	}
	if s.MouseMotion(5, 2, 0, ModEmpty) {
		t.Fatal("same-cell motion must be dropped")
	}
	if !s.MouseMotion(6, 2, 0, ModEmpty) {
		t.Fatal("a new cell must report")
	}
	if !s.MouseButton(6, 2, 0, true, ModEmpty) {
		t.Fatal("press must report")
	}
	if s.MouseMotion(6, 2, 0, ModEmpty) {
		t.Fatal("motion after press in the same cell must be dropped")
	}
	if !s.MouseMotion(7, 2, 0, ModEmpty) {
		t.Fatal("motion to another cell must report")
	}
	// A format change is a real resync: it forgets the last cell.
	s.Inject([]byte("\x1b[?1006l"))
	if !s.MouseMotion(7, 2, 0, ModEmpty) {
		t.Fatal("a format resync must forget the last cell")
	}
}

// --- 7. OSC 8 links resolve from the render state -----------

func TestOSC8LinksResolveFromRenderState(t *testing.T) {
	s := newTestSurface(t, 80, 24)
	rs := s.NewRenderState()

	s.Inject([]byte("\x1b[2J\x1b[Hpre \x1b]8;;https://example.com/term\x1b\\term link\x1b]8;;\x1b\\ post"))
	rs.Update()

	if got := rs.LinkAt(0, 0); got != "" {
		t.Errorf("LinkAt(0,0)=%q, want empty (pre, no link)", got)
	}
	if got := rs.LinkAt(0, 4); got != "https://example.com/term" {
		t.Errorf("LinkAt(0,4)=%q, want the URL", got)
	}
	if got := rs.LinkAt(0, 11); got != "https://example.com/term" {
		t.Errorf("LinkAt(0,11)=%q, want the URL (last cell of the link)", got)
	}
	if got := rs.LinkAt(0, 13); got != "" {
		t.Errorf("LinkAt(0,13)=%q, want empty (post, no link)", got)
	}
	if start, end, ok := rs.LinkRun(0, 6); !ok || start != 4 || end != 12 {
		t.Errorf("LinkRun(0,6)=(%d,%d,%v), want (4,12,true)", start, end, ok)
	}
	if _, _, ok := rs.LinkRun(0, 0); ok {
		t.Errorf("LinkRun(0,0) should be none (col 0 not part of a link)")
	}
}

// --- 8. paste brackets when the program asks ----------------

func TestPasteBracketsWhenAsked(t *testing.T) {
	s := newTestSurface(t, 80, 24)

	if bits := s.ModeBits(); bits&(1<<3) != 0 {
		t.Errorf("bracketed paste should be off by default; bits=%b", bits)
	}
	s.Inject([]byte("\x1b[?2004h"))
	if bits := s.ModeBits(); bits&(1<<3) == 0 {
		t.Errorf("bracketed paste bit should be set after ?2004h; bits=%b", bits)
	}
	// Then app cursor, alt screen, mouse -> all four bits set.
	s.Inject([]byte("\x1b[?1h\x1b[?1049h\x1b[?1000h"))
	if bits := s.ModeBits(); bits != 0b1111 {
		t.Errorf("mode bits = %b, want 0b1111", bits)
	}
}

// --- 9. cursor visibility tracks DECTCEM and scroll ---------

func TestCursorVisibilityTracksDectcemAndScroll(t *testing.T) {
	s := newTestSurface(t, 40, 5)
	rs := s.NewRenderState()

	rs.Update()
	if !rs.CursorVisible() {
		t.Errorf("cursor visible by default")
	}

	s.Inject([]byte("\x1b[?25l"))
	rs.Update()
	if rs.CursorVisible() {
		t.Errorf("cursor should be hidden after ?25l")
	}

	s.Inject([]byte("\x1b[?25h"))
	rs.Update()
	if !rs.CursorVisible() {
		t.Errorf("cursor should be visible after ?25h")
	}

	for i := range 20 {
		s.Inject(fmt.Appendf(nil, "line %d\r\n", i))
	}
	s.Scroll(5)
	rs.Update()
	if rs.CursorVisible() {
		t.Errorf("cursor should be hidden when the viewport is scrolled into history")
	}
	s.Scroll(-100)
	rs.Update()
	if !rs.CursorVisible() {
		t.Errorf("cursor should be visible after scrolling back to the bottom")
	}
}

// --- 10. input scrolls back to live screen ------------------

func TestInputScrollsBackToLiveScreen(t *testing.T) {
	s := newTestSurface(t, 80, 24)
	rs := s.NewRenderState()

	var text strings.Builder
	for i := range 72 {
		fmt.Fprintf(&text, "line %d\r\n", i)
	}
	s.Inject([]byte(text.String()))
	s.Scroll(10)
	rs.Update()
	if rs.DisplayOffset() == 0 {
		t.Errorf("Scroll(10) should enter history")
	}

	s.Write([]byte("x"))
	rs.Update()
	if rs.DisplayOffset() != 0 {
		t.Errorf("input should snap the viewport back to the bottom; got offset %d", rs.DisplayOffset())
	}
}

// --- 11. progress reports reach the delegate (listener adapter) ---

func TestProgressReportsReachDelegate(t *testing.T) {
	rec := &actionRecorder{}
	s := newTestSurfaceWith(t, rec, 80, 24, 1000)

	s.Inject([]byte("\x1b]9;4;1;42\x07")) // set, 42%
	s.Inject([]byte("\x1b]9;4;0\x07"))    // remove

	progress := rec.progressActions()
	// HasValue rides state 1 (42 = a real percent;
	// the null-pct indeterminate spelling distinguishes it).
	want := []ProgressAction{{State: 1, Value: 42, HasValue: true}, {State: 0, Value: 0}}
	if !reflect.DeepEqual(progress, want) {
		t.Errorf("progress actions = %#v, want %#v", progress, want)
	}
}

// --- 12. a backwards drag reaches the first column ---------

func TestBackwardsDragReachesFirstColumn(t *testing.T) {
	s := newTestSurface(t, 80, 24)
	s.Inject([]byte("\x1b[H\x1b[2JABCDEF"))

	// Press inside the right half of column 5, drag left to column 0.
	s.SelectionBegin(0, 5, SelectionSimple, SideRight)
	s.SelectionUpdate(0, 0, SideLeft)

	rs := s.NewRenderState()
	rs.Update()
	sel := rs.Selection()
	if sel == nil {
		t.Fatalf("selection should be active after a drag")
	}
	if sel.StartCol != 0 {
		t.Errorf("backwards drag start col = %d, want 0 (drag should include column 0)", sel.StartCol)
	}
}

// --- 13. erase fills resolve inline bg (no style-of indirection) ---

func TestEraseFillsResolveInlineBg(t *testing.T) {
	s := newTestSurface(t, 80, 24)
	rs := s.NewRenderState()

	// Row 5: green bg, erase-to-EOL; row 6: truecolor bg, erase-whole-line.
	// Colors ride the cell inline.
	s.Inject([]byte("\x1b[6;1H\x1b[42mA\x1b[K\r\n\x1b[48;2;9;8;7m\x1b[2KB\x1b[0m"))
	rs.Update()

	last := rs.Columns() - 1

	// EL fill at row 5 col `last`: named green bg (SGR 42 -> named 2).
	if c := rs.Cell(5, last); c.BG.Kind() != grid.ColorNamed || c.BG.Named() != grid.NamedGreen {
		t.Errorf("row-5 EL fill bg = %+v, want NamedNamedGreen", c.BG)
	}
	// The 2K erase on row 6 carries the truecolor spec bg.
	if c := rs.Cell(6, last); c.BG.Kind() != grid.ColorSpec || c.BG.R() != 9 || c.BG.G() != 8 || c.BG.B() != 7 {
		t.Errorf("row-6 2K fill bg = %+v, want ColorSpec{9,8,7}", c.BG)
	}
	// Snapshot text renders the fills as trimmable spaces, not NULs.
	if got := rs.TextRow(5); got != "A" {
		t.Errorf("TextRow(5)=%q, want \"A\"", got)
	}
	if got := rs.TextRow(6); got != "B" {
		t.Errorf("TextRow(6)=%q, want \"B\"", got)
	}
}

// --- 15. a wide glyph (CJK W=2) drag-selected as an atomic pair ---

// A wide glyph [lead + spacer] is an atomic selection unit:
// a drag onto it encloses the WHOLE glyph.
func TestWideGlyphDragSelectsBothCells(t *testing.T) {
	s := newTestSurface(t, 10, 1)
	// A rightward drag from col0 onto the glyph must enclose col0 +
	// BOTH glyph cells [1,2].
	s.Inject([]byte("A田BCDEFGH"))
	rs := s.NewRenderState()

	// (The 3-cell rightward case: selection keeps col0 + the glyph pair.)
	s.SelectionBegin(0, 0, SelectionSimple, SideRight)
	s.SelectionUpdate(0, 2, SideLeft)
	rs.Update()

	sel := rs.Selection()
	if sel == nil {
		t.Fatalf("rightward drag onto the wide glyph left no selection")
	}
	// Both lead (col 1) and spacer (col 2) must be inside the selected span.
	if sel.StartCol > 1 || sel.EndCol < 2 {
		t.Errorf("rightward drag half-selects the wide glyph: span cols [%d,%d], "+
			"want both lead(1)+spacer(2) enclosed (the macOS half-glyph bug)", sel.StartCol, sel.EndCol)
	}
}

// TestWideGlyphSelectionNoHalfCut sweeps drags asserting a wide pair
// is never cut in half.
func TestWideGlyphSelectionNoHalfCut(t *testing.T) {
	cases := []struct {
		name                string
		beginCol, beginLine int
		beginSide           Side
		updCol, updLine     int
		updSide             Side
	}{
		{"fwd-onto-spacer-L", 0, 0, SideRight, 2, 0, SideLeft},
		{"fwd-onto-spacer-R", 0, 0, SideRight, 2, 0, SideRight},
		{"fwd-onto-lead-L", 0, 0, SideRight, 1, 0, SideLeft},
		{"fwd-onto-lead-R", 0, 0, SideRight, 1, 0, SideRight},
		{"bwd-onto-spacer-R", 4, 0, SideLeft, 2, 0, SideRight},
		{"bwd-onto-spacer-L", 4, 0, SideLeft, 2, 0, SideLeft},
		{"bwd-onto-lead-R", 4, 0, SideLeft, 1, 0, SideRight},
		{"bwd-onto-lead-L", 4, 0, SideLeft, 1, 0, SideLeft},
		{"start-lead-fwd", 1, 0, SideLeft, 4, 0, SideLeft},
		{"start-lead-bwd", 1, 0, SideLeft, 0, 0, SideRight},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newTestSurface(t, 10, 1)
			s.Inject([]byte("A田BCDEFGH")) // U+7530 W=2 → cols 1(lead)+2(spacer)
			s.SelectionBegin(c.beginLine, c.beginCol, SelectionSimple, c.beginSide)
			s.SelectionUpdate(c.updLine, c.updCol, c.updSide)
			rs := s.NewRenderState()
			rs.Update()
			sel := rs.Selection()
			// Ordered effective span; rangeSimple may emit start>end (side-fold).
			lo, hi := 1<<30, -1
			if sel != nil {
				lo, hi = int(min(sel.StartCol, sel.EndCol)), int(max(sel.StartCol, sel.EndCol))
			}
			leadIn := lo <= 1 && hi >= 1
			spacerIn := lo <= 2 && hi >= 2
			if leadIn != spacerIn {
				t.Errorf("%-22s HALF-CUT: span [%d,%d] → lead(1)=%v spacer(2)=%v (must be both-or-neither)",
					c.name, lo, hi, leadIn, spacerIn)
			}
		})
	}
}

func TestMouseMotionShiftBypassHonorsShiftCapture(t *testing.T) {
	s := newTestSurface(t, 80, 24)
	s.Inject([]byte("\x1b[?1003h\x1b[?1006h"))
	if s.MouseMotion(5, 2, 0, ModShift) {
		t.Fatal("Shift motion reported without XTSHIFTESCAPE")
	}
	s.Inject([]byte("\x1b[>1s"))
	if !s.MouseShiftCapture() {
		t.Fatal("XTSHIFTESCAPE did not turn on")
	}
	if !s.MouseMotion(6, 2, 0, ModShift) {
		t.Fatal("Shift motion was withheld with XTSHIFTESCAPE on")
	}
}
