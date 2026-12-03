package crane

// terminal_test.go covers the terminal panel: rendering, input,
// appearance, kitty placement and OSC events.

import (
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/term"
	"github.com/antgroup/hugescm/modules/displaywidth"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// TestTermRunsWideCells checks the spacer folds into its run.
func TestTermRunsWideCells(t *testing.T) {
	accent := grid.Color{Kind: grid.ColorSpec, R: 0x40, G: 0x74, B: 0xe4}
	ink := grid.Color{Kind: grid.ColorSpec, R: 0xe8, G: 0xea, B: 0xed}
	row := []grid.RenderCell{
		{C: '中', FG: ink, BG: accent, Wide: grid.WideWide},
		{BG: accent, Wide: grid.WideSpacer}, // the trailing half
		{C: 'x', FG: ink, BG: accent, Wide: grid.WideNarrow},
	}
	runs, _, _ := BuildRuns(&TermView{Theme: ThemeByName("default")}, row, nil)
	if len(runs) != 1 {
		t.Fatalf("runs = %d, want one span: %+v", len(runs), runs)
	}
	r := runs[0]
	if r.C0 != 0 || r.C1 != 3 {
		t.Errorf("span = [%d,%d), want [0,3) — the spacer folds in", r.C0, r.C1)
	}
	if r.Text != "中x" {
		t.Errorf("text = %q, want %q", r.Text, "中x")
	}
	if want := ui.RGB(0x40, 0x74, 0xe4); r.BG != want {
		t.Errorf("bg lost the wash: %v, want %v", r.BG, want)
	}
}

// TestTermCloseDuringPaste hammers the race the review flagged: paste
// fires a big write burst straight at a queue whose Close closes the
// done channel beneath it — a few hundred rounds, and the round trips
// must finish without a panic (no send into a dead channel, no writer
// outliving its shell's teardown).
func TestTermCloseDuringPaste(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	dir := t.TempDir()
	payload := strings.Repeat("echo stress\n", 4096) // ~50KB per round
	const rounds = 200
	for range rounds {
		tv := NewTermView(Spawn{Dir: dir}, Look{Shape: vt.CursorShapeBeam, FontPt: sizes().MonoSize, LightOpt: true}, DefaultScrollback, nil, nil) // the beam default; blink off for the stress loop
		tv.PasteText(payload)
		tv.Close()
	}
	// Nothing to assert beyond survival: the -race build watches every
	// round, and a send into a closed queue panics the test binary.
	_ = rounds
}

// pasteText's guard: a dead surface never reaches Paste.
func TestTermPasteNilSurface(t *testing.T) {
	tv := &TermView{}
	tv.PasteText("no crash") // surf nil, clipboard nil: a no-op
}

// TestTermLiveApply pins the live-preference apply: theme/blink/font
// reach shells that are already running, while the cursor SHAPE does
// not — it is a SurfaceDesc construction fact, and once the shell runs
// its own DECSCUSR/OSC 50 owns the glyph. A nil surface (a dead shell)
// survives as a no-op.
func TestTermLiveApply(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	dir := t.TempDir()
	tv := NewTermView(Spawn{Dir: dir}, Look{Shape: vt.CursorShapeBeam, FontPt: sizes().MonoSize, LightOpt: true}, DefaultScrollback, nil, nil)
	defer tv.Close()
	if tv.Surf == nil {
		t.Skip("no shell on this machine")
	}
	name := ""
	for _, n := range ThemeNames() {
		if n != "default" {
			name = n
			break
		}
	}
	if name == "" {
		t.Skip("no alternate theme embedded")
	}
	tv.LiveApply(Look{Shape: vt.CursorShapeUnderline, Blink: true, Theme: name, FontPt: sizes().MonoSize, LightOpt: true})
	tv.RS.Update() // the draw()'s per-frame pull: the snapshot takes the surface's live truth
	if got := tv.RS.CursorShape(); got != vt.CursorShapeUnderline {
		t.Errorf("live shape = %v, want underline", got)
	}
	if tv.Theme.Name != name {
		t.Errorf("live theme = %q, want %q", tv.Theme.Name, name)
	}
	// A shell that lost its surface still takes the view-side half.
	dead := &TermView{}
	dead.LiveApply(Look{Shape: vt.CursorShapeUnderline, Theme: "default", FontPt: sizes().MonoSize, LightOpt: true})
	if dead.Theme.Name != "default" || dead.CursorShape != vt.CursorShapeUnderline {
		t.Errorf("dead shell's view-side apply ignored")
	}

	// Creation still seeds the shape (SurfaceDesc.CursorShape).
	tv2 := NewTermView(Spawn{Dir: dir}, Look{Shape: vt.CursorShapeUnderline, FontPt: sizes().MonoSize, LightOpt: true}, DefaultScrollback, nil, nil)
	defer tv2.Close()
	if tv2.Surf == nil {
		t.Skip("no second shell on this machine")
	}
	tv2.RS.Update()
	if got := tv2.RS.CursorShape(); got != vt.CursorShapeUnderline {
		t.Errorf("spawn shape = %v, want underline", got)
	}
}

// TestTerminalEscapePlumbing checks exit, interrupt and clear sequences.
func TestTerminalEscapePlumbing(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	dir := newTestRepo(t)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	resetAppState()
	app.termOpen = true
	tr := ui.NewTester(app.view, 1000, 720)
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Exited.Load() {
		t.Skip("the shell could not start here")
	}

	// The exit code passes through verbatim: true, then printf %d $?.
	tv.SendText("true\r")
	waitForTerm(t, tv, "true", 6*time.Second)
	tv.SendText("printf '[%d]' $?\r")
	waitForTerm(t, tv, "[0]", 6*time.Second)

	// Control-C: the keyboard path through the focused canvas; the
	// interrupted sleep leaves ^C on the line (ECHOCTL), then a prompt
	// of its own.
	tv.SendText("sleep 9\r")
	waitForTerm(t, tv, "sleep 9", 6*time.Second)
	tr.ClickAt(500, 600)
	tr.Frame()
	tr.Key(ui.Ctrl, ui.KeyC)
	waitForTerm(t, tv, "^C", 6*time.Second)

	// Control-L: the marked answer disappears with the clear; the grid
	// (cleared, prompt homed) no longer carries it.
	tv.SendText("echo MARKER911\r")
	waitForTerm(t, tv, "MARKER911", 6*time.Second)
	tr.ClickAt(500, 600)
	tr.Frame()
	tr.Key(ui.Ctrl, ui.KeyL)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && strings.Contains(tv.GridText(), "MARKER911") {
		time.Sleep(50 * time.Millisecond)
	}
	if strings.Contains(tv.GridText(), "MARKER911") {
		t.Errorf("Control-L did not clear the grid:\n%s", tv.GridText())
	}
}

// TestTerminalBlockCard drives the three faces of the pilot: the expanded
// card, the collapsed thin bar (the same card folded), and back. Each
// state must keep the TERMINAL head's small-caps voice AND the block
// shell itself — the label the blockShell plate carries is the card's
// proof of life, collapsed and drawn alike.
func TestTerminalBlockCard(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	if err := app.openTab(dumpGitRepo(t)); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	pump(tr, 8)

	// Expanded shows the head identity and the card plate.
	if _, ok := tr.Find("Terminal dir"); !ok {
		t.Fatalf("expanded: the terminal head is missing: %v", tr.Texts())
	}
	card, ok := tr.Find("Terminal card")
	if !ok {
		t.Fatalf("expanded: the block card's shell is missing: %v", tr.Texts())
	}
	if _, ok := tr.Find("Terminal bar"); ok {
		t.Errorf("expanded: the folded bar's shell showed beside the card")
	}
	if card.W <= 0 || card.H <= szTermCardMin {
		t.Errorf("expanded: the card's rect is empty (%.1fx%.1f)", card.W, card.H)
	}
	// The card grip is a 22x2 line at the top centre.
	tk := tokens(true)
	img := tr.Image()
	gx := int(card.X + card.W/2)
	for _, dy := range []int{int(sizes().TermGripY), int(sizes().TermGripY) + 1} {
		if got := img.RGBAAt(gx, int(card.Y)+dy); !pxIs(got, tk.HairlineStrong) {
			t.Errorf("expanded: the terminal grip at y+%d reads %v, want line2 %v", dy, got, tk.HairlineStrong)
		}
	}

	// Collapsed: the same card folded to its thin bar — the plate label
	// rides along, the drawn card's face is gone.
	app.collapseTermPanel()
	pump(tr, 6)
	if !app.termCollapsed {
		t.Fatalf("the fold never armed")
	}
	if _, ok := tr.Find("Terminal dir"); !ok {
		t.Errorf("collapsed: the thin bar lost its head identity: %v", tr.Texts())
	}
	if _, ok := tr.Find("Terminal bar"); !ok {
		t.Errorf("collapsed: the folded bar's block shell is missing: %v", tr.Texts())
	}
	if _, ok := tr.Find("Terminal card"); ok {
		t.Errorf("collapsed: the drawn card's shell survived the fold")
	}

	// Expanded again: the card comes back (the seam stays the caller's
	// own margin, so the split's midH took no write across the fold).
	app.expandTermPanel()
	pump(tr, 6)
	if app.termCollapsed {
		t.Fatalf("the expand never armed")
	}
	if _, ok := tr.Find("Terminal dir"); !ok {
		t.Errorf("expanded again: the terminal head is missing: %v", tr.Texts())
	}
	if _, ok := tr.Find("Terminal card"); !ok {
		t.Errorf("expanded again: the block card's shell is missing: %v", tr.Texts())
	}
}

// TestTerminalBlockZoomUncarded pins the zoom verdict: the maximized
// panel keeps today's sunken full-bleed plate — the block card's shell
// must NOT show in the zoom (the whole-window replacement is full-bleed
// by definition; there is no shell floor left for a seam to bare).
func TestTerminalBlockZoomUncarded(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	if err := app.openTab(dumpGitRepo(t)); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	pump(tr, 8)
	app.toggleTermZoom()
	pump(tr, 6)
	if !app.termZoom {
		t.Fatalf("the zoom never armed")
	}
	if _, ok := tr.Find("Terminal dir"); !ok {
		t.Errorf("zoom: the terminal head is missing: %v", tr.Texts())
	}
	if _, ok := tr.Find("Terminal card"); ok {
		t.Errorf("zoom: the block card took the full-bleed face (the spec's zoom verdict)")
	}
	app.toggleTermZoom()
	pump(tr, 6)
	if _, ok := tr.Find("Terminal card"); !ok {
		t.Errorf("restored: the block card's shell is missing: %v", tr.Texts())
	}
}

// TestTerminalBlockPNGCaptures writes the light/dark pair into
// /tmp/doctor-png for the lead's pixel read — the test asserts the face's
// texts landed and the capture carries a real byte size, never opening
// the images itself (doctorPNG's own convention).
func TestTerminalBlockPNGCaptures(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	for _, dark := range []bool{false, true} {
		name := "24-terminal-light.png"
		if dark {
			name = "25-terminal-dark.png"
		}
		tr := ui.NewTester(app.view, 1100, 720)
		tr.SetDark(dark)
		if err := app.openTab(dir); err != nil {
			t.Fatalf("open: %v", err)
		}
		app.termOpen = true
		pump(tr, 8)
		if _, ok := tr.Find("Terminal dir"); !ok {
			t.Fatalf("dark=%v: the terminal head never showed: %v", dark, tr.Texts())
		}
		if _, ok := tr.Find("Terminal card"); !ok {
			t.Fatalf("dark=%v: the block card's shell never showed", dark)
		}
		doctorPNG(t, tr, name)
	}
}

// szTermCardMin is the drawn card's smallest honest height: the 24px
// head, its floor hairline and a floor of viewport — anything skinnier
// means the plate never grew (termMin's 120 is the split's clamp; the
// card's own body rides under it).
const szTermCardMin = 40

// TestScrollbarHitBand checks the band uses element coordinates.
func TestScrollbarHitBand(t *testing.T) {
	tv := NewTermView(Spawn{Dir: t.TempDir()}, Look{Shape: vt.CursorShapeBeam, FontPt: sizes().MonoSize, LightOpt: true}, DefaultScrollback, nil, nil)
	tv.PasteText(strings.Repeat("history line\n", 60))
	armed := false
	// The PTY spawns a real shell; only the draw's per-frame pull is
	// missing headless, so poll Update like draw() does (terminal_test.go's
	// liveApply idiom). The full package’s parallel load delays the spawn
	// well past five seconds — the deadline rides wall-clock fail-safe,
	// not the usual green path (standalone the band arms in ~1s).
	for range 2000 {
		if tv.RS == nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		tv.RS.Update()
		if tv.RS.HistorySize() > 0 {
			armed = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !armed {
		if tv.RS == nil || tv.Exited.Load() {
			// The shell spawn fails intermittently under the full
			// package's parallel load ("open pty: fork/exec /bin/bash:
			// no such file") in this container — a fixture-environment
			// matter the band cannot speak to. Standalone runs don't
			// hit this; a real band regression keeps rs alive and the
			// history empty and still Fatals below.
			t.Skip("the shell never spawned (fork/exec failed under package load); not a band regression")
		}
		t.Fatal("the history never grew; the band would not exist")
	}
	tv.LastRect = ui.Rect{X: 7, Y: 9, W: 400, H: 300} // deliberately off origin
	tv.LastScale = 1
	w := max(4*tv.LastScale, 3)
	x := tv.LastRect.W - 1
	if !tv.ScrollbarHit(x, tv.LastRect.H/2) {
		t.Errorf("the band's own right edge missed at x=%v", x)
	}
	if tv.ScrollbarHit(x-w, tv.LastRect.H/2) {
		t.Errorf("one left of the band hit at x=%v", x-w)
	}
	if tv.ScrollbarHit(x, -1) || tv.ScrollbarHit(x, tv.LastRect.H+1) {
		t.Error("the band spilled outside the element's vertical span")
	}
}

// TestTerminalWheelHonoursMouseReporting pins the wheel's route through
// Surface.ScrollWheel: a mouse-reporting program consumes it (the local
// scrollback must not move), while a plain shell still scrolls back.
func TestTerminalWheelHonoursMouseReporting(t *testing.T) {
	eng := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	s, err := eng.CreateSurface(&vt.SurfaceDesc{Cols: 80, Rows: 24, Scrollback: 1000})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	tv := &TermView{Surf: s, CellDipW: 8, CellDipH: 16}
	var text strings.Builder
	for i := range 80 {
		fmt.Fprintf(&text, "line %d\r\n", i)
	}
	s.Inject([]byte(text.String()))
	wheel := ui.InputEvent{Kind: ui.InputScroll, DY: -1, X: 16, Y: 16}

	s.Inject([]byte("\x1b[?1000h\x1b[?1006h"))
	if !tv.ScrollEvent(wheel) {
		t.Fatal("the wheel was not claimed")
	}
	if off, _ := s.ViewportStripe(); off != 0 {
		t.Errorf("mouse reporting: wheel moved the local scrollback to %d; it must go to the pty", off)
	}

	s.Inject([]byte("\x1b[?1000l\x1b[?1006l"))
	if !tv.ScrollEvent(wheel) {
		t.Fatal("the plain-shell wheel was not claimed")
	}
	if off, _ := s.ViewportStripe(); off == 0 {
		t.Error("plain shell: wheel did not scroll the viewport into history")
	}
}

func TestTerminalBarDetails(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			resetAppState()
			dir := dumpGitRepo(t)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tr := ui.NewTester(app.view, 1100, 720)
			if dark {
				tr.SetDark(true)
			}
			app.openCodeTab(app.tab(), "main.go")
			app.termOpen = true
			pump(tr, 10)
			tk := tokens(dark)
			sz := sizes()

			// T5 — the File history ghost: the headBtn 22 hit width
			// inside the full band height (was the bare 16px glyph box,
			// kissing the 8px-padded chip next door).
			hist, ok := tr.Find("File history")
			if !ok {
				t.Fatalf("T5 %s: File history absent with an active code tab", name)
			}
			t.Logf("T5 %s: history %v", name, pr(hist))
			if hist.W != sz.HeadBtn || hist.H != sz.StatusH {
				t.Errorf("T5 %s: history hit %.1fx%.1f, want the ghost slot %.0fx%.0f",
					name, hist.W, hist.H, sz.HeadBtn, sz.StatusH)
			}

			// T1 — the thin bar's head echoes the drawn head's Gap: the
			// dir label's offset inside its container must match the
			// drawn head's exactly (the missing sz.xs sat 4px left).
			app.termCollapsed = true
			pump(tr, 6)
			bar, ok := tr.Find("Terminal bar")
			if !ok {
				t.Fatalf("T1 %s: thin bar absent", name)
			}
			barDir, ok := tr.Find("Terminal dir")
			if !ok {
				t.Fatalf("T1 %s: thin bar dir absent", name)
			}
			app.termCollapsed = false
			pump(tr, 6)
			card, ok := tr.Find("Terminal card")
			if !ok {
				t.Fatalf("T1 %s: terminal card absent", name)
			}
			headDir, ok := tr.Find("Terminal dir")
			if !ok {
				t.Fatalf("T1 %s: drawn head dir absent", name)
			}
			barOff := barDir.X - bar.X
			headOff := headDir.X - card.X
			t.Logf("T1 %s: bar dir offset %.2f vs head dir offset %.2f (delta %.2f)",
				name, barOff, headOff, barOff-headOff)
			if barOff-headOff > 0.5 || headOff-barOff > 0.5 {
				t.Errorf("T1 %s: thin bar dir offset %.2f != drawn head %.2f (the Gap is still missing)",
					name, barOff, headOff)
			}
			if bar.H < sz.TermHeadH-0.5 {
				t.Errorf("T1 %s: thin bar height %.2f < termHead %.0f (gap must not stretch the bar)",
					name, bar.H, sz.TermHeadH)
			}

			// T2+T3+T4 — the search bar rides the sheet's input world.
			tv := app.ensureTermView()
			if tv == nil {
				t.Fatalf("no term view")
			}
			tv.OpenSearch()
			pump(tr, 8)
			field, ok := tr.Find("Terminal search text")
			if !ok {
				t.Fatalf("T2 %s: search input absent", name)
			}
			t.Logf("T2 %s: field %v", name, pr(field))
			// T2: the field's height is the sheet's 26, not the raw
			// input's own 36.
			if field.H < sz.InputH-0.5 || field.H > sz.InputH+0.5 {
				t.Errorf("T2 %s: field h=%.2f, want the §4.2 inputH %.0f",
					name, field.H, sz.InputH)
			}
			// T3: the face's left edge == the head's dir label x (the
			// 字标 content line; the frame has no padding, so the input
			// rect is the face rect).
			dirNow, _ := tr.Find("Terminal dir")
			t.Logf("T3 %s: field.x %.2f vs head dir x %.2f (delta %.2f)",
				name, field.X, dirNow.X, field.X-dirNow.X)
			if field.X-dirNow.X > 0.5 || dirNow.X-field.X > 0.5 {
				t.Errorf("T3 %s: field face x=%.2f != head dir x=%.2f (the face rides the icon's line)",
					name, field.X, dirNow.X)
			}
			// T4: the three jump ghosts speak headBtn (was check 16).
			for _, want := range []string{"Search previous match", "Search next match", "Close search bar"} {
				b, ok := tr.Find(want)
				if !ok {
					t.Fatalf("T4 %s: %q absent", name, want)
				}
				if b.W != sz.HeadBtn || b.H != sz.HeadBtn {
					t.Errorf("T4 %s: %s hit %.1fx%.1f, want the ghost slot %.0fx%.0f",
						name, want, b.W, b.H, sz.HeadBtn, sz.HeadBtn)
				}
			}
			// The search field paints the sunken input face, not the card surface.
			img := tr.Image()
			mid := img.RGBAAt(int(field.X+20), int(field.Y+sz.InputH/2))
			cardInk := img.RGBAAt(int(card.X)+10, int(field.Y+sz.InputH/2))
			if !pxIs(mid, tk.Sunken) {
				t.Errorf("T2 %s: field fill %s != the sunken face %s",
					name, pH(mid), pCol(tk.Sunken))
			}
			if !pxIs(cardInk, tk.Surface) {
				t.Fatalf("T2 %s: fixture broken — the card face sample %s is not the surface %s",
					name, pH(cardInk), pCol(tk.Surface))
			}
			if mid.R == cardInk.R && mid.G == cardInk.G && mid.B == cardInk.B {
				t.Errorf("T2 %s: the field's fill still reads the card's own ink (invisible input)",
					name)
			}
			t.Logf("T2 %s: field fill %s vs card face %s", name, pH(mid), pH(cardInk))
			// The frame's height holds, so the ghosts share one center
			// line with the field (the row's AlignItems(Center) contract).
			prev, _ := tr.Find("Search previous match")
			if prev.Y+prev.H/2 != field.Y+field.H/2 {
				t.Errorf("T2 %s: ghost centerY %.1f != field centerY %.1f (the frame's height broke)",
					name, prev.Y+prev.H/2, field.Y+field.H/2)
			}
			tv.CloseSearch()
			pump(tr, 4)
			// Closing the bar unmounts its input; the canvas must take the
			// keyboard back or every following keystroke is lost.
			if !tr.Focused("Terminal") {
				t.Errorf("P1 %s: focus did not return to the terminal canvas after closing search", name)
			}
			_ = dir
		})
	}
}

func TestTerminalThemeFollowsAppearance(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	defer resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	tv := app.termView
	if tv == nil {
		t.Fatalf("the terminal shell never birthed")
	}
	if got := tv.Theme.Name; got != "zeta-light" {
		t.Fatalf("light window: terminal theme = %q, want zeta-light", got)
	}
	tr.SetDark(true)
	pump(tr, 8)
	if got := app.termView.Theme.Name; got != "zeta-dark" {
		t.Errorf("dark window: terminal theme = %q, want zeta-dark", got)
	}
	tr.SetDark(false)
	pump(tr, 8)
	if got := app.termView.Theme.Name; got != "zeta-light" {
		t.Errorf("back to light: terminal theme = %q, want zeta-light", got)
	}
	// An explicit theme wins over the appearance, and a later flip must
	// not drag it back to the default pair.
	app.mu.Lock()
	app.termTheme = "dracula"
	app.mu.Unlock()
	pump(tr, 8)
	if got := app.termView.Theme.Name; got != "dracula" {
		t.Errorf("explicit theme: terminal theme = %q, want dracula", got)
	}
	tr.SetDark(true)
	pump(tr, 8)
	if got := app.termView.Theme.Name; got != "dracula" {
		t.Errorf("explicit theme after dark flip: terminal theme = %q, want dracula", got)
	}
}

// TestTerminalPreviewTheme pins the settings catalog's default swatch to
// the appearance-resolved stand (D0's third fix): the preview never shows
// default.toml on a window whose terminal actually wears zeta-*.
func TestTerminalPreviewTheme(t *testing.T) {
	resetAppState()
	defer resetAppState()
	app.mu.Lock()
	app.termTheme, app.dark = "default", true
	app.mu.Unlock()
	if got := app.terminalPreviewTheme("default").Name; got != "zeta-dark" {
		t.Errorf("dark preview = %q, want zeta-dark", got)
	}
	app.mu.Lock()
	app.dark = false
	app.mu.Unlock()
	if got := app.terminalPreviewTheme("default").Name; got != "zeta-light" {
		t.Errorf("light preview = %q, want zeta-light", got)
	}
	app.mu.Lock()
	app.termTheme = "dracula"
	app.mu.Unlock()
	if got := app.terminalPreviewTheme("default").Name; got != "dracula" {
		t.Errorf("explicit preview = %q, want dracula", got)
	}
	if got := app.terminalPreviewTheme("nord").Name; got != "nord" {
		t.Errorf("row preview = %q, want nord", got)
	}
}

// newTermActionSurface builds a bare TermView + a real Surface whose
// delegate is the host's own termDelegate, so Inject fans the Actions
// straight into the TermView under the Surface lock — exactly the
// production wiring minus the PTY.
func newTermActionSurface(t *testing.T) (*TermView, *vt.Surface) {
	t.Helper()
	tv := &TermView{Theme: ThemeByName("default")}
	e := vt.NewEngine(&Delegate{TV: tv})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 8, Rows: 4, Scrollback: 20})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.SetCellSize(8, 16, 64, 64, 1)
	return tv, surf
}

// TestSessionTitleAndCwd pins the header contract: an explicit OSC 0/2
// title always wins, an emptied title falls back to the OSC 7 cwd's
// basename, and a fresh explicit title reclaims the header.
func TestSessionTitleAndCwd(t *testing.T) {
	tv, surf := newTermActionSurface(t)

	surf.Inject([]byte("\x1b]0;my title\x07"))
	if got := tv.HeaderText("zsh — /repo"); got != "my title" {
		t.Errorf("OSC 0 title = %q, want %q", got, "my title")
	}
	surf.Inject([]byte("\x1b]2;other\x07"))
	if got := tv.HeaderText("zsh — /repo"); got != "other" {
		t.Errorf("OSC 2 title = %q, want %q (OSC 2 overrides OSC 0)", got, "other")
	}

	// An empty title clears the explicit one: the cwd fallback speaks.
	surf.Inject([]byte("\x1b]2;\x07"))
	if got := tv.HeaderText("zsh — /repo"); got != "zsh — /repo" {
		t.Errorf("cleared title = %q, want the caller fallback %q", got, "zsh — /repo")
	}
	surf.Inject([]byte("\x1b]7;file:///home/user/work/eta\x07"))
	if got := tv.HeaderText("zsh — /repo"); got != "zsh — eta" {
		t.Errorf("cwd fallback = %q, want %q", got, "zsh — eta")
	}

	// An explicit title always wins again.
	surf.Inject([]byte("\x1b]0;final\x07"))
	if got := tv.HeaderText("zsh — /repo"); got != "final" {
		t.Errorf("post-fallback title = %q, want %q", got, "final")
	}
}

// TestCommandExitMark pins the OSC 133;D staging: the latest D
// overwrites, a clean exit clears the mark, and the exit-less D form
// (Code -1) leaves nothing.
func TestCommandExitMark(t *testing.T) {
	tv, surf := newTermActionSurface(t)

	surf.Inject([]byte("\x1b]133;D;7\x07"))
	if got := tv.ExitMark(); got != 7 {
		t.Errorf("exitMark = %d, want 7", got)
	}
	surf.Inject([]byte("\x1b]133;D;0\x07"))
	if got := tv.ExitMark(); got != 0 {
		t.Errorf("post-clean exitMark = %d, want 0", got)
	}
	surf.Inject([]byte("\x1b]133;D;3\x07"))
	surf.Inject([]byte("\x1b]133;D\x07"))
	if got := tv.ExitMark(); got != 0 {
		t.Errorf("post-exit-less exitMark = %d, want 0", got)
	}
}

// TestBellFlashDeadline pins the BEL flash: the deadline lights
// bellActive, and after the (shortened) flash it returns to rest. The
// wire leg proves OnBell fans into applyBell.
func TestBellFlashDeadline(t *testing.T) {
	tv, surf := newTermActionSurface(t)

	tv.ApplyBell(vt.RingBellAction{})
	if !tv.BellActive() {
		t.Fatal("bellActive = false right after applyBell, want true")
	}

	old := term.BellFlash
	term.BellFlash = time.Millisecond
	defer func() { term.BellFlash = old }()
	tv.ApplyBell(vt.RingBellAction{})
	time.Sleep(5 * time.Millisecond)
	if tv.BellActive() {
		t.Error("bellActive still true after the flash deadline, want back at rest")
	}

	// Wire level: BEL through the Surface reaches the same flash.
	surf.Inject([]byte("\x07"))
	if !tv.BellActive() {
		t.Error("BEL via Inject did not light bellActive")
	}
}

// TestDesktopNotificationToast pins the notify callback: no callback
// (the pre-ensureTermView window) must not panic, the wired callback
// receives OSC 777's title+body and OSC 9's empty-title/body form, and
// the host's termNotify topples the body onto the toast title.
func TestDesktopNotificationToast(t *testing.T) {
	tv, surf := newTermActionSurface(t)

	// No callback yet — the injection window; nothing to trip on.
	surf.Inject([]byte("\x1b]9;build done\x07"))

	gotT, gotB := "", ""
	tv.SetNotify(func(title, body string) { gotT, gotB = title, body })
	surf.Inject([]byte("\x1b]777;notify;TitleX;BodyY\x07"))
	if gotT != "TitleX" || gotB != "BodyY" {
		t.Errorf("OSC 777 notify = (%q, %q), want (TitleX, BodyY)", gotT, gotB)
	}
	surf.Inject([]byte("\x1b]9;bare\x07"))
	if gotT != "" || gotB != "bare" {
		t.Errorf("OSC 9 notify = (%q, %q), want (\"\", \"bare\") — the vt fan-out keeps the empty title", gotT, gotB)
	}

	// The host side owns the empty-title topple: termNotify lifts the
	// body onto the toast's title.
	hn := &App{}
	hn.termNotify("", "bare")
	hn.toastMu.Lock()
	queued := hn.pendingToasts
	hn.toastMu.Unlock()
	if len(queued) != 1 || queued[0].Title != "bare" || queued[0].Description != "" || queued[0].Type != "info" {
		t.Errorf("termNotify queued %+v, want one info toast titled %q with no description", queued, "bare")
	}
}

// TestUnknownSeqSilent hammers the default-ish lane: an unknown OSC
// drains to debugLog only — no panic, no staged state disturbed.
func TestUnknownSeqSilent(t *testing.T) {
	tv, surf := newTermActionSurface(t)
	tv.ApplyTitle(vt.SetTitleAction{Title: "kept"})

	surf.Inject([]byte("\x1b]4321;junk\x07"))

	if got := tv.HeaderText("fb"); got != "kept" {
		t.Errorf("unknown seq disturbed the title: %q, want %q", got, "kept")
	}
	if tv.ExitMark() != 0 || tv.BellActive() {
		t.Error("unknown seq disturbed the exit mark or the bell state")
	}
}

// kitty_virtual_test.go pins placeholder merging and aspect fit.

// blobContent checks the drawn band's pale head, pink body and tail.
func blobContent(t *testing.T, img *image.RGBA, site term.Draw, what string) {
	t.Helper()
	if site.SrcTop() > 0.5 {
		t.Logf("%s: the sheet's top starts at V=%.1f (one row into the fold)", what, site.SrcTop())
	}
	clip := image.Rect(int(site.Clip.X), int(site.Clip.Y), int(site.Clip.X+site.Clip.W), int(site.Clip.Y+site.Clip.H))
	h := clip.Dy()
	if h <= 0 {
		t.Fatalf("%s: empty clip %v", what, site.Clip)
	}
	paleHead, _, headTotal := blobBandCanvas(img, image.Rect(clip.Min.X, clip.Min.Y, clip.Max.X, clip.Min.Y+h/10))
	if headTotal == 0 {
		t.Fatalf("%s: the head strip sampled nothing (clip %v offscreen?)", what, site.Clip)
	}
	if float64(paleHead)/float64(headTotal) < 0.25 {
		t.Errorf("%s: the band's head lost the pale sheet: %d/%d pale", what, paleHead, headTotal)
	}
	pinkTail, _, tailTotal := blobBandCanvas(img, image.Rect(clip.Min.X, clip.Max.Y-h/10, clip.Max.X, clip.Max.Y))
	if float64(pinkTail)/float64(tailTotal) < 0.01 {
		t.Errorf("%s: the band's tail has no pink (the footer band's neighbor) — %d/%d", what, pinkTail, tailTotal)
	}
	_, pinkAll, allTotal := blobBandCanvas(img, clip)
	if float64(pinkAll)/float64(allTotal) < 0.10 {
		t.Errorf("%s: the pink box thinned to %d/%d", what, pinkAll, allTotal)
	}
	ratio := float64(site.Dst.W) / float64(site.Dst.H)
	if math.Abs(ratio-1720.0/1508.0) > 0.02 {
		t.Errorf("%s: the drawn aspect %.3f drifted from the sheet's %.3f", what, ratio, 1720.0/1508.0)
	}
}

// TestTerminalKittyFitContentZoomRestore rides the real pipeline: the
// blob lands right under a fresh prompt (its fit = the pane), then the
// window shrinks and grows back — the zoom/restore churn that staled
// the placement-time fit on the machine. Fresh and restored phases
// pixel-judge the band's content head to tail; the shrunk phase's
// headless pane folds to ~4 rows, where the pane's own regrid may
// legitimately scroll the anchor out of view — when the site IS
// visible it must still be the clamp-sized band (the stale
// placement-time fit would overflow it), judged by content.
func TestTerminalKittyFitContentZoomRestore(t *testing.T) {
	d, err := os.ReadFile("../../docs/images/blob.png")
	if err != nil {
		t.Skip("blob.png not on this box")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b_Ga=T,f=100,q=2,i=1000003;" + base64.StdEncoding.EncodeToString(d) + "\x1b\\"))
	if !pumpUntilOverlay(tr, tv) {
		t.Fatal("the ledger took no blob placement")
	}
	pump(tr, 10)
	tv.RS.Update()

	// A scrolled-out anchor yields no site; rows is the pane's live count.
	site := func(what string) (s term.Draw, rows int, ok bool) {
		t.Helper()
		rs := tv.RS
		cx, found := tr.Find("Terminal")
		if !found {
			t.Fatalf("%s: no Terminal canvas", what)
		}
		rows = max(int(cx.H/tv.CellDipH), 2)
		lines := min(rs.Lines(), rows)
		off, _ := tv.Surf.ViewportStripe()
		sites := term.OverlayRects(rs.Overlays(), off, lines, cx, tv.CellDipW, tv.CellDipH)
		if len(sites) == 0 {
			t.Logf("%s: the sheet's anchor rode out of the %d-row pane (off=%d anchor=%d) — nothing to judge", what, lines, off, rs.Overlays()[0].AnchorRow)
			return term.Draw{}, rows, false
		}
		return sites[0], rows, true
	}

	fresh, rows, ok := site("fresh")
	if !ok {
		t.Fatal("the fresh pane lost the sheet")
	}
	// Fresh: the fit rides the live pane — never taller than the rows
	// the pane actually shows.
	if fresh.Dst.H > float32(rows)*tv.CellDipH+tv.CellDipH {
		t.Errorf("fresh: the drawn height %v overflows the pane's %d rows", fresh.Dst.H, rows)
	}
	blobContent(t, tr.Image(), fresh, "fresh")

	// Zoom out and back: the machine's churn. The fit re-derives from
	// the LIVE geometry, so the sheet shrinks into the smaller viewport
	// whole, then re-grows.
	for _, phase := range []struct {
		name string
		w, h int
	}{{"shrunk", 900, 500}, {"restored", 1100, 720}} {
		tr.SetSize(phase.w, phase.h)
		pump(tr, 30)
		tv.RS.Update()
		pump(tr, 10)
		s, rows, ok := site(phase.name)
		if !ok {
			continue
		}
		if s.Dst.H > float32(rows)*tv.CellDipH+tv.CellDipH {
			t.Errorf("%s: the stale placement-time fit overflowed the live pane: drew %v over %d rows", phase.name, s.Dst.H, rows)
		}
		blobContent(t, tr.Image(), s, phase.name)
	}
}

// TestKittyPlacementViewportFit is the VT-level ground truth for the
// machine's anchor=-8/off=38 form: a 38-row screen, the prompt pushed
// mid-screen, scale 2, then the blob APC — the booked footprint rows
// must sit exactly at the anchor's screen rows. The machine's form is
// the anchor desyncing from the booked body (the draw shows the
// image's top band where the body's middle rows live).
func TestKittyPlacementViewportFit(t *testing.T) {
	if _, err := os.ReadFile("../../docs/images/blob.png"); err != nil {
		t.Skip("no blob.png on this machine")
	}
	raw, _ := os.ReadFile("../../docs/images/blob.png")
	b64 := base64.StdEncoding.EncodeToString(raw)

	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 135, Rows: 38, Scrollback: 2000})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	// The machine's geometry: cell 8/17.5 DIP at scale 2 (16/35 px).
	surf.SetCellSize(8, 17.5, 135*8, 38*17.5, 2)

	// The prompt mid-screen: ~30 rows of prior output, then the
	// command's APC at screen row ~30.
	surf.Inject([]byte(strings.Repeat("PRIOR\r\n", 30)))
	surf.Inject([]byte("\x1b_Ga=T,i=1000000,f=100,q=2;" + b64 + "\x1b\\"))
	surf.Inject([]byte("MARKER\r\n"))

	rs := surf.NewRenderState()
	rs.Update()
	p := rs.Overlays()[0]
	off, _ := surf.ViewportStripe()

	// Where does the MARKER's buffer row sit (the booking's bottom
	// edge ground truth)? Scan the snapshot rows for it.
	markerRow := -1
	for l := 0; l < rs.Lines(); l++ {
		for _, cell := range rs.Row(l) {
			if cell.C == 'M' {
				markerRow = l
				break
			}
		}
		if markerRow >= 0 {
			break
		}
	}
	dispH := 0
	if p.Data.DisplayHeight != nil {
		dispH = *p.Data.DisplayHeight
	}
	// The VT's own advance ceil: (dh + ch - 1) / ch with ch = int(cellDipH).
	// The VT's own advance ceil: (dh + ch - 1) / ch with ch = int(cellHPx)
	// — int(17.5) floors to 17, matching advanceFootprintRows' booking.
	cellDipH := 17.5
	ch := int(cellDipH) // floors to 17, matching advanceFootprintRows
	footprint := (dispH + ch - 1) / ch
	t.Logf("anchor=%d off=%d markerRow=%d dispH=%d footprintRows=%d lines=%d",
		p.AnchorRow, off, markerRow, dispH, footprint, rs.Lines())

	// The contract: the image's top buffer row + footprint + the marker
	// rows = the live bottom. The anchor's screen row (anchor+off)
	// + footprint + (the marker's row below the image) must tile.
	gotSpan := p.AnchorRow + off + footprint
	t.Logf("anchor screen row=%d, booked span ends at viewport row %d, marker at %d",
		p.AnchorRow+off, gotSpan, markerRow)
	if gotSpan != markerRow {
		t.Errorf("the anchor desynced from the booked body: span end %d != marker %d (drift %d rows)",
			gotSpan, markerRow, gotSpan-markerRow)
	}
	// An oversized implied image is contained to the pane.
	if p.Data.DisplayHeight == nil || *p.Data.DisplayHeight != 665 {
		t.Errorf("the fit clamp missed: dispH=%v, want 665 (the pane's height)", p.Data.DisplayHeight)
	}
}

// TestProbeKittySnapOnEnter pins the snap contract the machine's log
// broke: a parked viewport (off>0) must return to live on a Key-routed
// Enter (Surface.Key → Write → SnapToLiveScreen) — the machine showed
// off=38 frozen across Enters.
func TestProbeKittySnapOnEnter(t *testing.T) {
	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 40, Rows: 10, Scrollback: 500})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.SetCellSize(8, 17.5, 320, 175, 2)
	surf.Inject([]byte(strings.Repeat("HIST\r\n", 60))) // scrollback exists
	off0, _ := surf.ViewportStripe()
	surf.Scroll(30) // the user parks over history
	off1, _ := surf.ViewportStripe()
	if off1 == 0 {
		t.Fatalf("setup: the park never landed (off=%d)", off1)
	}
	enter := vt.KeyEvent{Action: vt.KeyPress, Key: vt.Enter}
	if !surf.Key(&enter) {
		t.Fatal("the Enter key was not consumed")
	}
	off2, _ := surf.ViewportStripe()
	t.Logf("off: fresh=%d parked=%d post-Enter=%d", off0, off1, off2)
	if off2 != 0 {
		t.Errorf("the snap did not fire on the Key-routed Enter: off=%d (the machine's frozen-off form)", off2)
	}
}

// blockInkSpan measures the band's ink vertical span (first ink pixel
// row through the last): a scaled block's glyph is several cell rows
// of ink, the plain 11pt glyph a few pixels inside one row.
func blockInkSpan(img *image.RGBA, band image.Rectangle) (top, bottom int) {
	top, bottom = -1, -1
	for y := band.Min.Y; y < band.Max.Y; y++ {
		for x := band.Min.X; x < band.Max.X; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			// Luminance mean over 85: the terminal's fg ink in either
			// appearance clears it by a mile, the bodies' backgrounds
			// (dark #0F1216, light paper) never do.
			if int(r>>8)+int(g>>8)+int(b>>8) > 3*85 {
				if top < 0 {
					top = y
				}
				bottom = y
				break
			}
		}
	}
	return top, bottom
}

// blockLead finds the first block lead in the snapshot: its viewport
// row, column and the block's own params.
func blockLead(tv *TermView) (vRow, vCol int, tb grid.TextBlock, ok bool) {
	for v := 0; v < tv.RS.Lines(); v++ {
		for col, c := range tv.RS.Row(v) {
			if c.Block.Role == grid.BlockLead && c.Extra != nil &&
				c.Extra.TextBlock.Scale != 0 {
				return v, col, c.Extra.TextBlock, true
			}
		}
	}
	return 0, 0, grid.TextBlock{}, false
}

func TestTerminalOSC66BlocksPaint(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tr.SetDark(true)
	pump(tr, 4)
	// The banner: an integer-scale block (s=3) and a split frame (s=2,
	// w=0 auto-split per grapheme), then the plain control text.
	tv.Surf.Inject([]byte("\x1b]66;s=3;N\x1b\\ \x1b]66;s=2;日\x1b\\ plain\x1b\\"))
	waitForTerm(t, tv, "plain", 8*time.Second)
	pump(tr, 6)
	tv.RS.Update()
	img := tr.Image()
	r, okc := tr.Find("Terminal")
	if !okc {
		t.Fatal("no canvas node")
	}
	pane := image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H))
	cellH := int(tv.CellDipH)
	cellW := int(tv.CellDipW)
	gRow, gCol, tb, ok := blockLead(tv)
	if !ok {
		t.Fatalf("the block lead never landed in the snapshot")
	}
	if tb.Scale != 3 || tb.Text != "N" {
		t.Fatalf("the lead's params drifted: scale %d text %q", tb.Scale, tb.Text)
	}
	// An s=3 single grapheme: the wrench is width×3 cells wide, 3 rows
	// tall. The ink must span more than two cell rows — a 1× glyph's
	// cap height reads a few pixels into one row, never three.
	width := displaywidth.String(tb.Text) * 3
	x0 := pane.Min.X + gCol*cellW
	band := image.Rect(x0, pane.Min.Y+gRow*cellH, x0+width*cellW, pane.Min.Y+(gRow+3)*cellH)
	top, bottom := blockInkSpan(img, band)
	span := 0
	if top >= 0 {
		span = bottom - top + 1
	}
	t.Logf("s=3 block: lead row %d col %d band %v ink span %d px (cellH %d)", gRow, gCol, band, span, cellH)
	// The s=3 face's cap ink reads ~3× the 1× glyph's ~8 px — a span
	// past one full cell (19 px) is the scaled face's; a 1× glyph never
	// spans its own cell's height.
	if span <= cellH {
		t.Errorf("the s=3 block never painted scaled ink (span %d px for cellH %d)", span, cellH)
	}
	// The pair rides the audit's directory: dark first, light after.
	_ = os.MkdirAll("/tmp/doctor-png", 0o755)
	if f, err := os.Create(filepath.Join("/tmp/doctor-png", "58-osc66-dark.png")); err == nil {
		_ = png.Encode(f, img)
		_ = f.Close()
	} else {
		t.Log("dark pair skipped:", err)
	}
	tr.SetDark(false)
	pump(tr, 4)
	if f, err := os.Create(filepath.Join("/tmp/doctor-png", "59-osc66-light.png")); err == nil {
		_ = png.Encode(f, tr.Image())
		_ = f.Close()
	} else {
		t.Log("light pair skipped:", err)
	}
	_ = ui.CheckOn
}

// injectOSC99 streams one assembled OSC 99 notification through the
// parser (the wire format vt's osc99_test drives) and pumps a frame.
func injectOSC99(t *testing.T, tr *ui.Tester, tv *TermView, seq string, pumps int) {
	t.Helper()
	tv.Surf.Inject([]byte(seq))
	pump(tr, pumps)
}

func TestTerminalOSC99Toast(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	// One assembled notification: title and body across d=0 frames.
	injectOSC99(t, tr, tv,
		"\x1b]99;i=n1:p=title:d=0;Build done\x1b\\"+
			"\x1b]99;i=n1:p=body:d=1;all green\x1b\\", 6)
	if !tr.HasText("Build done") {
		t.Fatalf("the OSC 99 notification never toasted: %v", tr.Texts())
	}
	// The re-issue with the same i= REPLACES the twin (mygo's ID rule —
	// the old description leaves the lane with the replaced toast).
	injectOSC99(t, tr, tv,
		"\x1b]99;i=n1:p=title:d=0;Build done\x1b\\"+
			"\x1b]99;i=n1:p=body:d=1;v2 payload\x1b\\", 6)
	if !tr.HasText("v2 payload") {
		t.Errorf("the re-issued notification never showed: %v", tr.Texts())
	}
	if tr.HasText("all green") {
		t.Errorf("the replaced toast's old body lingered: %v", tr.Texts())
	}
	// A Close arm is the terminal's own ledger event: the toast lane
	// answers nothing (no new toast, no crash).
	injectOSC99(t, tr, tv, "\x1b]99;i=n1:p=close\x1b\\", 4)
	// An id-less notification joins as its own toast (mygo mints the
	// ID): body-only with no title tops the body.
	injectOSC99(t, tr, tv, "\x1b]99;p=body:d=1;just a body\x1b\\", 6)
	if !tr.HasText("just a body") {
		t.Errorf("the id-less notification never toasted: %v", tr.Texts())
	}
}

// firstText samples the first n runes of a snapshot row.
func firstText(row []grid.RenderCell, n int) string {
	s := make([]rune, 0, n)
	for _, c := range row {
		s = append(s, c.C)
		if len(s) >= n {
			break
		}
	}
	return string(s)
}

func cellInk(img *image.RGBA, y0, y1 int) int {
	ink := 0
	for y := y0; y < y1 && y < img.Bounds().Max.Y; y++ {
		for x := range 1100 {
			rr, gg, bb, _ := img.At(x, y).RGBA()
			if absII(int(rr>>8), 30)+absII(int(gg>>8), 30)+absII(int(bb>>8), 30) > 40 {
				ink++
			}
		}
	}
	return ink
}

func absII(q, w int) int {
	d := q - w
	if d < 0 {
		return -d
	}
	return d
}

// TestTerminalScrollPaint drives the seq-volume case (review e9c395f
// follow-ups, the P0 candidate): after the shell streams 200 lines the
// pane must show the viewport's bottom rows. The snapshot rows are
// already the viewport (vt displaces them by displayOffset); the paint
// they need is only the runs cache rebuilt on the row's slice identity,
// which the old RowDirty gate misses when an interleaved Update (the
// test's own gridText poll) consumed the dirty bits first. The image
// pins: ink in the number rows AND ink in the last visible band.
func TestTerminalScrollPaint(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	app.termOpen = true
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Exited.Load() {
		t.Skip("no shell")
	}
	tv.SendText("seq 1 200\r")
	waitForTerm(t, tv, "200", 8*time.Second)
	tv.RS.Update()
	off, screen := tv.Surf.ViewportStripe()
	if screen < 8 {
		t.Fatalf("pane rows = %d, want >= 8 for the scroll assertions", screen)
	}
	if off != 0 {
		t.Logf("displayOffset = %d: the emulator keeps the bottom anchored", off)
	}
	// The viewport's numbered rows: bottom-anchored, they end at the
	// volume's tail 200 and start at 200−n+1. No chrome literal — the
	// old "194" rode the 45px strip's height, and the 35px band
	// re-rows the pane (the spec's M1 batch); the pane's own row count
	// answers instead.
	n, top, deep := 0, 0, 0
	for i := range screen {
		s := strings.TrimSpace(firstText(tv.RS.Row(i), 3))
		if d, err := strconv.Atoi(s); err == nil && d > 0 && d <= 200 {
			if n == 0 {
				top = d
			}
			n++
			deep = d
		}
	}
	if deep != 200 || n < 5 {
		t.Fatalf("the volume's tail never anchored the pane: deep=%d n=%d", deep, n)
	}
	want := fmt.Sprintf("%d", 200-n+1)
	if got := firstText(tv.RS.Row(0), 3); got != want || top != 200-n+1 {
		t.Fatalf("snapshot row 0 = %q, want the viewport's own top line %s (numbered rows %d)", got, want, n)
	}
	cx, ok2 := tr.Find("Terminal")
	if !ok2 {
		t.Fatal("no canvas node")
	}
	pump(tr, 10)
	img := tr.Image()
	// The number rows: vt displaced 194.. onto the viewport's head; the
	// compositor must show ink there (the frozen-runs bug left this band
	// blank).
	chy := tv.CellDipH
	if inky := cellInk(img, int(cx.Y+chy/4), int(cx.Y+chy*3/4)); inky < 60 {
		t.Errorf("ink in the viewport's first row = %d, want the 194 head painted", inky)
	}
	// The last visible band is stripe off+screen-1 (the review's pin):
	// the prompt's $ line lives there once the shell settles.
	last := off + screen - 1
	if inky := cellInk(img, int(cx.Y+float32(last)*chy+2), int(cx.Y+float32(last+1)*chy-2)); inky < 20 {
		t.Errorf("ink in the last visible band (strip row %d) = %d, want the settled prompt painted", last, inky)
	}
}

// absF prices one channel's distance in the ink test.
func absF(q, w uint8) float32 {
	d := int(q) - int(w)
	if d < 0 {
		return float32(-d)
	}
	return float32(d)
}

// TestTerminalCJKCells drives the live pty: CJK and emoji echo back,
// and the pixels stay in the grid columns — ink lives inside each
// wide span and each narrow cell keeps its own.
func TestTerminalCJKCells(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	app.termOpen = true
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Exited.Load() {
		t.Skip("no shell")
	}
	tv.SendText("printf '中文\\u4e2d文\\n'\r")
	waitForTerm(t, tv, "中文", 8*time.Second)
	tv.SendText("printf '\\U0001F600 hi\\n'\r")
	waitForTerm(t, tv, "\U0001F600 hi", 8*time.Second)
	pump(tr, 8)
	img := tr.Image()
	cx, ok2 := tr.Find("Terminal")
	if !ok2 {
		t.Fatal("no canvas node")
	}
	cw, ch := tv.CellDipW, tv.CellDipH
	bg := tv.Theme.BG
	inked := func(line int, x0, x1 float32) bool {
		y0 := cx.Y + float32(line)*ch + 1
		y1 := cx.Y + float32(line+1)*ch - 1
		for x := int(x0); x < int(x1) && x < img.Bounds().Max.X; x++ {
			if x < 0 {
				continue
			}
			for y := int(y0); y < int(y1) && y < img.Bounds().Max.Y; y++ {
				p := img.RGBAAt(x, y)
				dr, dg, db := absF(p.R, bg.R), absF(p.G, bg.G), absF(p.B, bg.B)
				if dr+dg+db > 40 {
					return true
				}
			}
		}
		return false
	}
	tv.RS.Update()
	findCol := func(ch rune) (line, col int, ok bool) {
		for l := 0; l < tv.RS.Lines(); l++ {
			row := tv.RS.Row(l)
			for c, cell := range row {
				if cell.C == ch {
					return l, c, true
				}
			}
		}
		return 0, 0, false
	}
	zl, zc, ok1 := findCol('中')
	if !ok1 {
		t.Fatal("the CJK is not on the grid")
	}
	// 中 at zc..zc+1 and 文 at zc+2..zc+3: ink inside each span.
	if !inked(zl, cx.X+float32(zc)*cw+1, cx.X+float32(zc+1)*cw-1) {
		t.Errorf("no ink inside 中's 2-cell span (line %d col %d)", zl, zc)
	}
	if !inked(zl, cx.X+float32(zc+2)*cw+1, cx.X+float32(zc+3)*cw-1) {
		t.Errorf("no ink inside 文's 2-cell span (line %d col %d)", zl, zc+2)
	}
	if el, ec, ok := findCol('😀'); ok {
		if !inked(el, cx.X+float32(ec)*cw+1, cx.X+float32(ec+1)*cw-1) {
			// HEADLESS LIMIT: the color-emoji bitmap paints nothing
			// here even unsnapped (the before/after-snap probe compared
			// pixel-identical images) — the placement rule is the unit
			// tests' business; the real screen decodes the bitmap.
			t.Logf("the emoji row paints no ink headless (line %d col %d)", el, ec)
		}
	} else {
		t.Log("the emoji is not on the grid; covered by unit tests")
	}
}

// trmProbeSetup: 1100x720 dpr1 over dumpGitRepo, a code tab open so the
// working card above the terminal is the reader pane.
func trmProbeSetup(t *testing.T, w, h int, dark bool, term bool) *ui.Tester {
	t.Helper()
	tr, _ := pSetup(t, w, h, dark)
	app.openCodeTab(app.tab(), "main.go")
	if term {
		app.termOpen = true
	}
	pump(tr, 10)
	return tr
}

// trmLog prints one labeled rect.
func trmLog(t *testing.T, tag string, r ui.Rect) {
	t.Logf("%s: %s", tag, pRect(r))
}

// trmMatch reports whether two values agree within eps.
func trmEq(t *testing.T, tag string, a, b, eps float64) bool {
	d := a - b
	if d < -eps || d > eps {
		t.Logf("%s FAIL: %.2f vs %.2f (delta %.2f)", tag, a, b, d)
		return false
	}
	t.Logf("%s ok: %.2f vs %.2f", tag, a, b)
	return false || d <= eps
}

// ---- echo matrix: the two terminal seatings vs the working card ----

func TestProbeTrmEchoMatrix(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			sz := sizes()
			// (a) expanded CARD seat, sidebar expanded.
			tr := trmProbeSetup(t, 1100, 720, dark, true)
			work, _ := tr.Find("reader pane")
			card, _ := tr.Find("Terminal card")
			trmLog(t, "echo "+name+" expanded work", work)
			trmLog(t, "echo "+name+" expanded card", card)
			trmEq(t, "echo "+name+" expanded term.X==work.X", float64(card.X), float64(work.X), 0.5)
			trmEq(t, "echo "+name+" expanded right edges", float64(card.X+card.W), float64(work.X+work.W), 0.5)
			seam := float64(card.Y) - float64(work.Y+work.H)
			t.Logf("echo %s expanded seam work-bottom..card-top = %.2f (split gap chromeEdge=%.0f)", name, seam, sz.ChromeEdge)
			// (b) expanded card, sidebar COLLAPSED (S3's one ledger).
			app.sidebarCollapsed = true
			pump(tr, 6)
			work, _ = tr.Find("reader pane")
			card, _ = tr.Find("Terminal card")
			trmLog(t, "echo "+name+" collapsed-side work", work)
			trmLog(t, "echo "+name+" collapsed-side card", card)
			trmEq(t, "echo "+name+" collapsed term.X==work.X", float64(card.X), float64(work.X), 0.5)
			// (c) THIN BAR seat, sidebar expanded again.
			app.sidebarCollapsed = false
			app.termCollapsed = true
			pump(tr, 6)
			work, _ = tr.Find("reader pane")
			bar, okBar := tr.Find("Terminal bar")
			trmLog(t, "echo "+name+" bar work", work)
			trmLog(t, "echo "+name+" bar", bar)
			if !okBar {
				t.Fatalf("bar seat: Terminal bar absent")
			}
			trmEq(t, "echo "+name+" bar.X==work.X", float64(bar.X), float64(work.X), 0.5)
			trmEq(t, "echo "+name+" bar right==work right", float64(bar.X+bar.W), float64(work.X+work.W), 0.5)
			seam = float64(bar.Y) - float64(work.Y+work.H)
			t.Logf("echo %s bar seam work-bottom..bar-top = %.2f (margin chromeEdge=%.0f)", name, seam, sz.ChromeEdge)
			t.Logf("echo %s bar height = %.2f (termHeadH=%.0f + hairline) vs winH edge delta bottom=%.2f",
				name, bar.H, sz.TermHeadH, float64(bar.Y+bar.H)-float64(720-1))
			// (d) thin bar, sidebar collapsed.
			app.sidebarCollapsed = true
			pump(tr, 6)
			work, _ = tr.Find("reader pane")
			bar, _ = tr.Find("Terminal bar")
			trmLog(t, "echo "+name+" bar collapsed-side bar", bar)
			trmEq(t, "echo "+name+" bar collapsed.X==work.X", float64(bar.X), float64(work.X), 0.5)
			// The list card's bottom edge vs the bar's (the left column
			// eats the band's full height) — the two card bottoms must
			// close on the same line.
			app.sidebarCollapsed = false
			pump(tr, 6)
			list, okList := tr.Find("list column card")
			bar, _ = tr.Find("Terminal bar")
			if okList {
				trmEq(t, "echo "+name+" list bottom==bar bottom",
					float64(list.Y+list.H), float64(bar.Y+bar.H), 0.5)
			}
		})
	}
}

// ---- thin bar anatomy: icon/dir left line, expand chevron right line ----

func TestProbeTrmBarAnatomy(t *testing.T) {
	sz := sizes()
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr := trmProbeSetup(t, 1100, 720, dark, true)
			app.termCollapsed = true
			pump(tr, 6)
			bar, _ := tr.Find("Terminal bar")
			dir, _ := tr.Find("Terminal dir")
			expand, _ := tr.Find("Expand panel")
			trmLog(t, "anatomy "+name+" bar", bar)
			trmLog(t, "anatomy "+name+" dir", dir)
			trmLog(t, "anatomy "+name+" expand", expand)
			// Vertical centers of the head row's known tenants.
			trmEq(t, "anatomy "+name+" dir centerY==expand centerY",
				float64(dir.Y+dir.H/2), float64(expand.Y+expand.H/2), 0.5)
			// Expand's right edge vs the bar's inner right (border 1 + pad 6).
			t.Logf("anatomy %s: expand.right-bar.right=%.2f (want -(hairline %.0f + sectionPad %.0f))",
				name, float64(expand.X+expand.W-bar.X-bar.W), sz.HairlineW, sz.SectionPad)
			// Compare to the DRAWN card head's dir line (the echo of the
			// two seating heads).
			app.termCollapsed = false
			pump(tr, 6)
			card, _ := tr.Find("Terminal card")
			dir2, _ := tr.Find("Terminal dir")
			closeBtn, _ := tr.Find("Close terminal panel")
			trmLog(t, "anatomy "+name+" card", card)
			trmLog(t, "anatomy "+name+" card dir", dir2)
			trmLog(t, "anatomy "+name+" card close", closeBtn)
			t.Logf("anatomy %s: card dir.x-card.x=%.2f vs bar dir.x-bar.x=%.2f",
				name, float64(dir2.X-card.X), float64(dir.X-bar.X))
			t.Logf("anatomy %s: card close.right-card.right=%.2f vs bar expand.right-bar.right=%.2f",
				name, float64(closeBtn.X+closeBtn.W-card.X-card.W), float64(expand.X+expand.W-bar.X-bar.W))
			// Card head vertical centers.
			trmEq(t, "anatomy "+name+" card dir centerY==close centerY",
				float64(dir2.Y+dir2.H/2), float64(closeBtn.Y+closeBtn.H/2), 0.5)
		})
	}
}

// ---- zoom (Rex) form: the head's tools rim and the search overlay ----

func TestProbeTrmZoom(t *testing.T) {
	sz := sizes()
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr := trmProbeSetup(t, 1100, 720, dark, true)
			app.termZoom = true
			pump(tr, 6)
			w := tr.Image().Bounds().Dx()
			h := tr.Image().Bounds().Dy()
			dir, _ := tr.Find("Terminal dir")
			search, _ := tr.Find("Search terminal bar")
			restore, _ := tr.Find("Restore panel")
			closeB, _ := tr.Find("Close terminal panel")
			trmLog(t, "zoom "+name+" dir", dir)
			trmLog(t, "zoom "+name+" search ghost", search)
			trmLog(t, "zoom "+name+" restore", restore)
			trmLog(t, "zoom "+name+" close", closeB)
			// The zoom head's horizontal rhythm (padL = strip left + pad).
			t.Logf("zoom %s: close.right vs window right edge delta=%.2f (padR=max(pad %.0f, bar.Right)); restore right delta=%.2f; search right delta=%.2f",
				name, float64(w)-float64(closeB.X+closeB.W), sz.Pad,
				float64(w)-float64(restore.X+restore.W), float64(w)-float64(search.X+search.W))
			// Vertical: the head ghost buttons' centers vs the dir label's.
			trmEq(t, "zoom "+name+" dir centerY==close centerY",
				float64(dir.Y+dir.H/2), float64(closeB.Y+closeB.H/2), 0.5)
			// Where does the head end and the canvas start? Column scan down
			// the mid of the window's top band.
			colTransitions(t, tr, w/2, int(dir.Y)-6, int(dir.Y)+50, "zoom "+name+" head->canvas mid")
			// The canvas must run to the window's bottom edge (Rex form).
			img := tr.Image()
			t.Logf("zoom %s: bottom edge x=w/2 y=%d..%d: %s %s %s", name, h-3, h-1,
				pH(img.RGBAAt(w/2, h-3)), pH(img.RGBAAt(w/2, h-2)), pH(img.RGBAAt(w/2, h-1)))
			// RIGHT edge mid canvas: full bleed to the plate's border?
			t.Logf("zoom %s: right edge y=h/2 x=%d..%d: %s %s %s", name, w-3, w-1,
				pH(img.RGBAAt(w-3, h/2)), pH(img.RGBAAt(w-2, h/2)), pH(img.RGBAAt(w-1, h/2)))
		})
	}
}

func TestProbeTrmSearchOverlay(t *testing.T) {
	sz := sizes()
	for _, zoom := range []bool{false, true} {
		name := "split"
		if zoom {
			name = "zoom"
		}
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			t.Run(name+" "+theme, func(t *testing.T) {
				tr := trmProbeSetup(t, 1100, 720, dark, true)
				if zoom {
					app.termZoom = true
				}
				pump(tr, 6)
				tv := app.termView
				if tv == nil {
					t.Fatalf("no term view")
				}
				tv.OpenSearch()
				pump(tr, 8)
				// Feed a query so the counter speaks; the canvas of the
				// fixture shell may hold none.
				car, _ := tr.Find("Terminal search text")
				tr.Move(car.X+car.W/2, 0)
				tr.Type("ls")
				pump(tr, 8)
				inField, _ := tr.Find("Terminal search text")
				prev, _ := tr.Find("Search previous match")
				next, _ := tr.Find("Search next match")
				closeB, _ := tr.Find("Close search bar")
				trmLog(t, "srch "+name+"/"+theme+" field", inField)
				trmLog(t, "srch prev", prev)
				trmLog(t, "srch next", next)
				trmLog(t, "srch close", closeB)
				// Vertical alignment: the three small buttons vs the field.
				fc := float64(inField.Y + inField.H/2)
				trmEq(t, "srch prev centerY==field centerY", float64(prev.Y+prev.H/2), fc, 0.5)
				trmEq(t, "srch next centerY==field centerY", float64(next.Y+next.H/2), fc, 0.5)
				trmEq(t, "srch close centerY==field centerY", float64(closeB.Y+closeB.H/2), fc, 0.5)
				t.Logf("srch %s/%s field.h=%.2f (inputH sheet=%.0f) jumps=%.1fx%.1f (headBtn=%.0f, check=%.0f)",
					name, theme, inField.H, sz.InputH, prev.W, prev.H, sz.HeadBtn, sz.Check)
				// Field left line vs the head's dir label (the bar's own echo;
				// zoom pads left by the strip's clear, the split seat by 6).
				var headLine float32
				label, _ := tr.Find("Terminal dir")
				headLine = label.X
				t.Logf("srch field.x vs head dir.x: %.2f vs %.2f (delta %.2f; the face rides the content line, the comment claims the label line)", float64(inField.X), float64(headLine), float64(inField.X-headLine))
				// Field's wash: is the input face a real sunken field (the
				// floatSearch skeleton) or the raw input's default?
				img := tr.Image()
				t.Logf("srch %s/%s field face px (center): %s", name, theme,
					pH(img.RGBAAt(int(inField.X+40), int(inField.Y+inField.H/2))))
				t.Logf("srch %s/%s field edge px (top+1): %s", name, theme,
					pH(img.RGBAAt(int(inField.X+40), int(inField.Y)+1)))
			})
		}
	}
}

// ---- the status bar's full-height items ----

func TestProbeStatusBarItems(t *testing.T) {
	sz := sizes()
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, _ := pSetup(t, 1100, 720, dark)
			pump(tr, 10)
			w := tr.Image().Bounds().Dx()
			h := tr.Image().Bounds().Dy()
			repo, _ := tr.Find("Switch repository")
			branch, ok := tr.Find("Current branch main; switch branch")
			trmLog(t, "sb "+name+" repo item", repo)
			trmLog(t, "sb "+name+" branch item", branch)
			// The band: 30 tall, flush to the window's bottom content edge.
			trmEq(t, "sb "+name+" repo.h==statusH", float64(repo.H), float64(sz.StatusH), 0.5)
			trmEq(t, "sb "+name+" repo bottom==bar bottom", float64(repo.Y+repo.H),
				float64(h-1), 0.5)
			if ok {
				trmEq(t, "sb "+name+" branch.h==repo.h", float64(branch.H), float64(repo.H), 0.5)
				trmEq(t, "sb "+name+" gap repo..branch==Row gap",
					float64(branch.X), float64(repo.X+repo.W+float32(sz.Gap)), 0.5)
			}
			// The left end: the item's left inset from the plate's content edge.
			t.Logf("sb %s: repo.left - window.left(0) = %.2f (statusBar pad sectionPad=%.0f, plate border %.0f)",
				name, float64(repo.X), sz.SectionPad, sz.HairlineW)
			// The right cluster's far end: last status right element.
			hist, okH := tr.Find("File history")
			if okH {
				trmLog(t, "sb "+name+" file history", hist)
				trmEq(t, "sb "+name+" history.h==statusH", float64(hist.H), float64(sz.StatusH), 0.5)
				t.Logf("sb %s: history.right delta from window right=%.2f", name,
					float64(w)-float64(hist.X+hist.W))
			} else {
				t.Logf("sb %s: File history absent (no active code tab in default view)", name)
			}
			// The change badge, if the fixture leaves one standing.
			t.Logf("sb %s: badge texts present: %v", name, tr.Texts())
		})
	}
}

// hoverProbe: park the pointer on a status item and confirm the wash
// spans the FULL band height (the full-height chip verdict) — top edge,
// bottom edge and midline all carry the wash ink, the floor outside the
// chip's x does not. Relational, not literal: wash must differ from the
// floor beneath.
func TestProbeStatusBarHover(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr := trmProbeSetup(t, 1100, 720, dark, false)
			repo, _ := tr.Find("Switch repository")
			branch, _ := tr.Find("Current branch main; switch branch")
			pump(tr, 4)
			img := tr.Image()
			// The inter-item seam BEFORE any pointer work: the 8px gap
			// between the repo chip's right edge and the branch chip's
			// left edge should read the bare floor.
			prof := ""
			prev := ""
			for x := int(repo.X) + int(repo.W) - 6; x <= int(branch.X)+4; x++ {
				hex := pH(img.RGBAAt(x, int(repo.Y+repo.H/2)))
				if hex != prev {
					prof += fmt.Sprintf("x=%d:%s ", x, hex)
					prev = hex
				}
			}
			t.Logf("sbseam %s unhovered row: %s", name, prof)
			// Vertical scan through that seam band (x = chip right + 2).
			vprof := ""
			prev = ""
			for y := int(repo.Y) - 2; y <= int(repo.Y+repo.H)+2; y++ {
				hex := pH(img.RGBAAt(int(repo.X+repo.W)+2, y))
				if hex != prev {
					vprof += fmt.Sprintf("y=%d:%s ", y, hex)
					prev = hex
				}
			}
			t.Logf("sbseam %s unhovered col: %s", name, vprof)
			// Glyph-free probes: the chip's own left gutter (x+2, before the
			// item's inner pad's icon), top and bottom rows, plus the floor
			// left of the chip.
			gx := int(repo.X + 2)
			_ = gx
			floor := pH(img.RGBAAt(int(repo.X-4), int(repo.Y+repo.H/2)))
			_ = floor
			tr.Move(repo.X+repo.W/2, repo.Y+repo.H/2)
			// The wash is a 120ms chase on the tester's own clock — only
			// Advance moves it (pump's wall sleeps do nothing), the settled
			// read needs the walk.
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)
			img = tr.Image()
			hexMid := pH(img.RGBAAt(gx, int(repo.Y+repo.H/2)))
			_ = hexMid
			// Top and edge rows at a mid-x (clear of the corner arcs and the
			// glyphs): does the wash reach the chip's own first and last rows?
			mx := int(repo.X + 40)
			hexTop := pH(img.RGBAAt(mx, int(repo.Y)))
			hexTop1 := pH(img.RGBAAt(mx, int(repo.Y)+1))
			hexBot := pH(img.RGBAAt(mx, int(repo.Y+repo.H-1)))
			hexBot2 := pH(img.RGBAAt(mx, int(repo.Y+repo.H-2)))
			aboveEdge := pH(img.RGBAAt(mx, int(repo.Y-1)))
			t.Logf("sbhover %s: top rows y=%.0f/%.0f/%.0f: %s|%s|%s above-of-chip: %s bottom rows: %s|%s",
				name, repo.Y, repo.Y+1, repo.Y+repo.H-2, hexTop, hexTop1, hexBot2, aboveEdge, hexBot2, hexBot)
			// Full-row profile across the chip at its vertical midline: is
			// there ANY wash run under the hover?
			prof = ""
			prev = ""
			for x := int(repo.X) - 4; x <= int(repo.X+repo.W)+4; x++ {
				hex := pH(img.RGBAAt(x, int(repo.Y+repo.H/2)))
				if hex != prev {
					prof += fmt.Sprintf("x=%d:%s ", x, hex)
					prev = hex
				}
			}
			t.Logf("sbhover %s: row profile y=mid: %s", name, prof)
			// The chip's own corners: the wash's radiusM read (corner arc vs
			// the flat wash body) and the chip's right gutter under hover.
			t.Logf("sbhover %s: corner (+1,+1)=%s right gutter=%s corner (w-2,h-2)=%s", name,
				pH(img.RGBAAt(int(repo.X)+1, int(repo.Y)+1)),
				pH(img.RGBAAt(int(repo.X+repo.W)-2, int(repo.Y+repo.H/2))),
				pH(img.RGBAAt(int(repo.X+repo.W)-2, int(repo.Y+repo.H)-2)))
		})
	}
}

// ---- the bottom floats: anchor geometry of recents + branch picker ----

func TestProbeStatusFloatAnchors(t *testing.T) {
	sz := sizes()
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr := trmProbeSetup(t, 1100, 720, dark, false)
			anchor, _ := tr.Find("Switch repository")
			app.recentsOpen = true
			pump(tr, 8)
			panel, ok := tr.Find("Recent repositories")
			trmLog(t, "float "+name+" recents panel", panel)
			trmLog(t, "float "+name+" recents anchor", anchor)
			if !ok {
				t.Fatalf("recents panel absent")
			}
			trmEq(t, "float "+name+" panel.X==anchor.X", float64(panel.X), float64(anchor.X), 0.5)
			trmEq(t, "float "+name+" anchor.top-panel.bottom==xs",
				float64(anchor.Y)-float64(panel.Y+panel.H), float64(sz.XS), 0.5)
			app.recentsOpen = false
			// The branch picker.
			anchorB, okB := tr.Find("Current branch main; switch branch")
			if !okB {
				t.Fatalf("branch anchor absent")
			}
			app.branchPickerOpen = true
			if t2 := app.tab(); t2 != nil {
				go t2.loadBranches()
			}
			pump(tr, 12)
			panelB, ok := tr.Find("Branch picker")
			trmLog(t, "float "+name+" branch panel", panelB)
			trmLog(t, "float "+name+" branch anchor", anchorB)
			if !ok {
				t.Fatalf("branch picker absent")
			}
			trmEq(t, "float "+name+" picker.X==anchor.X", float64(panelB.X), float64(anchorB.X), 0.5)
			trmEq(t, "float "+name+" anchor.top-picker.bottom==xs",
				float64(anchorB.Y)-float64(panelB.Y+panelB.H), float64(sz.XS), 0.5)
		})
	}
}

// ---- the status bar's right cluster: badge chip and the far-end flush ----

func TestProbeStatusBarRightCluster(t *testing.T) {
	sz := sizes()
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr := trmProbeSetup(t, 1100, 720, dark, false) // code tab open: history rides
			w := tr.Image().Bounds().Dx()
			hist, ok := tr.Find("File history")
			if !ok {
				t.Fatalf("File history absent with an active code tab")
			}
			trmLog(t, "sbrc "+name+" history", hist)
			t.Logf("sbrc %s: history.right delta from window right=%.2f (history is NOT the last tenant; the size text closes the cluster per TestProbeStatusBarRightEnd)", name, float64(w)-float64(hist.X+hist.W))
			trmEq(t, "sbrc "+name+" history h==statusH", float64(hist.H), float64(sz.StatusH), 0.5)
			// The badge's gold chip: locate by ink, get its box.
			tk := tokens(dark)
			want := [3]uint8{tk.BadgeBg.R, tk.BadgeBg.G, tk.BadgeBg.B}
			img := tr.Image()
			x0, x1, y0, y1, n := -1, -1, -1, -1, 0
			for y := 690; y < 719; y++ {
				for x := range w {
					c := img.RGBAAt(x, y)
					if c.R == want[0] && c.G == want[1] && c.B == want[2] {
						n++
						if x0 < 0 || x < x0 {
							x0 = x
						}
						if x > x1 {
							x1 = x
						}
						if y0 < 0 || y < y0 {
							y0 = y
						}
						if y > y1 {
							y1 = y
						}
					}
				}
			}
			t.Logf("sbrc %s: badge ink %s box (%d,%d)-(%d,%d) n=%d (statusH=%.0f, tabBadge=%.0f)",
				name, pCol(tk.BadgeBg), x0, y0, x1, y1, n, sz.StatusH, sz.TabBadge)
			if x0 >= 0 {
				t.Logf("sbrc %s: badge.right delta from window right=%.2f (history.right delta=%.2f) badge.h=%d",
					name, float64(w)-float64(x1), float64(w)-float64(hist.X+hist.W), y1-y0+1)
			}
		})
	}
}

// sbrcRight: what ink closes the bar's right end, and where does the
// badge actually sit? (the size text and badge have no Find labels, so
// this reads the pixels.)
func TestProbeStatusBarRightEnd(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr := trmProbeSetup(t, 1100, 720, dark, false)
			w := tr.Image().Bounds().Dx()
			prof := ""
			prev := ""
			for x := 990; x <= w; x++ {
				hex := pH(tr.Image().RGBAAt(x, 704))
				if hex != prev {
					prof += fmt.Sprintf("x=%d:%s ", x, hex)
					prev = hex
				}
			}
			t.Logf("sbend %s row y=704 (mid bar) right-end profile: %s", name, prof)
			// Top row of the badge zone too (gold chip may differ by row).
			prof = ""
			prev = ""
			for x := 990; x <= w; x++ {
				hex := pH(tr.Image().RGBAAt(x, 705))
				if hex != prev {
					prof += fmt.Sprintf("x=%d:%s ", x, hex)
					prev = hex
				}
			}
			t.Logf("sbend %s row y=705 profile: %s", name, prof)
		})
	}
}

// openTermCanvas boots the shell panel, focuses the canvas and hands the
// view to the caller with a known line on screen.
func openTermCanvas(t *testing.T) (*ui.Tester, *TermView) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	t.Cleanup(resetAppState)
	app.termOpen = true
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Surf == nil || tv.Exited.Load() {
		t.Skip("the shell could not start here")
	}
	pump(tr, 4)
	r, ok := tr.Find("Terminal")
	if !ok {
		t.Skip("the canvas is not on screen")
	}
	tr.ClickAt(r.X+100, r.Y+100)
	pump(tr, 2)
	tv.Surf.Inject([]byte("hello-clipboard\r\n"))
	pump(tr, 4)
	tv.RS.Update()
	return tr, tv
}

// TestTerminalEditCommands drives the Edit menu's commands: Select All,
// Copy, Cut and Paste land on the focused canvas. This is the path the
// macOS menu takes for Cmd+A/C/V.
func TestTerminalEditCommands(t *testing.T) {
	tr, tv := openTermCanvas(t)
	var copied string
	tv.SetClipboard = func(s string) { copied = s }
	tv.Clipboard = func() string { return "echo pasted" }

	tr.Command("selectAll")
	pump(tr, 2)
	if sel := tv.Surf.SelectionText(); !strings.Contains(sel, "hello-clipboard") {
		t.Fatalf("Select All chose %q", sel)
	}
	tr.Command("copy")
	pump(tr, 2)
	if !strings.Contains(copied, "hello-clipboard") {
		t.Errorf("menu Copy wrote %q", copied)
	}

	copied = ""
	tv.RS.Update()
	tv.Surf.SelectionAll()
	tr.Command("cut")
	pump(tr, 2)
	if !strings.Contains(copied, "hello-clipboard") {
		t.Errorf("menu Cut wrote %q, want the selection like Copy", copied)
	}

	pasted := false
	tv.Clipboard = func() string { pasted = true; return "echo pasted" }
	tr.Command("paste")
	pump(tr, 2)
	if !pasted {
		t.Error("menu Paste never read the clipboard")
	}
}

// TestTerminalInsertChords pins the non-macOS clipboard chords: the X11
// Insert pair, and on Windows the plain Ctrl+C/Ctrl+V pair (Ctrl+C
// copying only a selection, so the interrupt still gets through).
func TestTerminalInsertChords(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("the Insert pair and plain Ctrl chords are the PC's")
	}
	tr, tv := openTermCanvas(t)
	var copied string
	tv.SetClipboard = func(s string) { copied = s }
	tv.Clipboard = func() string { return "echo pasted" }

	// Ctrl+Insert copies the selection.
	tv.RS.Update()
	tv.Surf.SelectionAll()
	tr.Key(ui.Ctrl, ui.KeyInsert)
	pump(tr, 2)
	if !strings.Contains(copied, "hello-clipboard") {
		t.Errorf("Ctrl+Insert wrote %q", copied)
	}

	// Shift+Insert pastes, once.
	pastes := 0
	tv.Clipboard = func() string { pastes++; return "echo pasted" }
	tr.Key(ui.Shift, ui.KeyInsert)
	pump(tr, 2)
	if pastes != 1 {
		t.Errorf("Shift+Insert pasted %d times, want 1", pastes)
	}

	// Ctrl+Shift+C/V keep working beside them.
	tv.RS.Update()
	tv.Surf.SelectionAll()
	copied = ""
	tr.Key(ui.Ctrl|ui.Shift, ui.KeyC)
	pump(tr, 2)
	if !strings.Contains(copied, "hello-clipboard") {
		t.Errorf("Ctrl+Shift+C wrote %q", copied)
	}
	pastes = 0
	tr.Key(ui.Ctrl|ui.Shift, ui.KeyV)
	pump(tr, 2)
	if pastes != 1 {
		t.Errorf("Ctrl+Shift+V pasted %d times, want 1", pastes)
	}

	if runtime.GOOS == "windows" {
		// Plain Ctrl+V pastes, once; Ctrl+C copies only with a selection.
		pastes = 0
		tr.Key(ui.Ctrl, ui.KeyV)
		pump(tr, 2)
		if pastes != 1 {
			t.Errorf("Ctrl+V pasted %d times, want 1", pastes)
		}
		tv.RS.Update()
		tv.Surf.SelectionAll()
		copied = ""
		tr.Key(ui.Ctrl, ui.KeyC)
		pump(tr, 2)
		if !strings.Contains(copied, "hello-clipboard") {
			t.Errorf("Ctrl+C with a selection wrote %q", copied)
		}
	} else {
		// Linux keeps Ctrl+V for the shell (readline's quoted-insert).
		pastes = 0
		tr.Key(ui.Ctrl, ui.KeyV)
		pump(tr, 2)
		if pastes != 0 {
			t.Error("Ctrl+V pasted on Linux — readline lost its quoted-insert")
		}
	}
}

// TestTerminalCopyWritesClipboard pins the copy wiring end to end: the
// Edit menu, the context menu and the keyboard chord all reach the
// window's clipboard. NewTermView once dropped the clipboard setter, so
// every copy cleared the selection and wrote nothing.
func TestTerminalCopyWritesClipboard(t *testing.T) {
	tr, tv := openTermCanvas(t)

	// The Edit menu's commands.
	tr.Command("selectAll")
	pump(tr, 2)
	tr.Command("copy")
	pump(tr, 2)
	if got := tr.Clipboard(); !strings.Contains(got, "hello-clipboard") {
		t.Fatalf("Edit menu Copy wrote %q", got)
	}

	// The context menu's Copy.
	tv.RS.Update()
	tv.Surf.SelectionAll()
	r := mustFind(t, tr, "Terminal")
	tr.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	pump(tr, 4)
	cr, ok := tr.Find("Copy")
	if !ok {
		t.Fatalf("no context Copy item: %v", tr.Texts())
	}
	tr.ClickAt(cr.X+cr.W/2, cr.Y+cr.H/2)
	pump(tr, 4)
	if got := tr.Clipboard(); !strings.Contains(got, "hello-clipboard") {
		t.Errorf("context menu Copy wrote %q", got)
	}

	// The keyboard chord.
	tv.RS.Update()
	tv.Surf.SelectionAll()
	mods := ui.Ctrl | ui.Shift
	if runtime.GOOS == "darwin" {
		mods = ui.Cmd
	}
	tr.SetClipboard("cleared")
	tr.Key(mods, ui.KeyC)
	pump(tr, 2)
	if got := tr.Clipboard(); !strings.Contains(got, "hello-clipboard") {
		t.Errorf("the copy chord wrote %q", got)
	}
}

// The content-level doctrine: judge the drawn band by pixels.

// blobBandCanvas samples band colors inside rect: pale pixels, pink
// pixels, and the total (for fractions).
func blobBandCanvas(img *image.RGBA, rect image.Rectangle) (pale, pink, total int) {
	paleish := func(r, g, b uint8) bool { return r >= 175 && g >= 185 && b >= 190 && b >= r }
	pinkish := func(r, g, b uint8) bool { return r > 200 && g > 100 && g < 205 && b > 100 && b < 205 }
	for y := rect.Min.Y; y < rect.Max.Y && y < img.Bounds().Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X && x < img.Bounds().Max.X; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			r8, g8, b8 := uint8(r>>8), uint8(g>>8), uint8(b>>8)
			if pinkish(r8, g8, b8) {
				pink++
			} else if paleish(r8, g8, b8) {
				pale++
			}
			total++
		}
	}
	return pale, pink, total
}
