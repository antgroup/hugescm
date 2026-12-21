package serow

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/grid"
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
	runs, _, _ := term.BuildRuns(&term.View{Theme: term.ThemeByName("default")}, row, nil)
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
	if want := style.RGB(0x40, 0x74, 0xe4); r.BG != want {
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
		tv := term.New(term.Options{Spawn: term.Spawn{Dir: dir}, Look: term.Look{Shape: vt.CursorShapeBeam, FontPt: sizes().MonoSize, LightOpt: true}, Scrollback: config.DefaultScrollback}) // the beam default; blink off for the stress loop
		tv.PasteText(payload)
		tv.Close()
	}
	// Nothing to assert beyond survival: the -race build watches every
	// round, and a send into a closed queue panics the test binary.
	_ = rounds
}

// pasteText's guard: a dead surface never reaches Paste.
func TestTermPasteNilSurface(t *testing.T) {
	tv := &term.View{}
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
	tv := term.New(term.Options{Spawn: term.Spawn{Dir: dir}, Look: term.Look{Shape: vt.CursorShapeBeam, FontPt: sizes().MonoSize, LightOpt: true}, Scrollback: config.DefaultScrollback})
	defer tv.Close()
	if tv.Surf == nil {
		t.Skip("no shell on this machine")
	}
	name := ""
	for _, n := range term.ThemeNames() {
		if n != "default" {
			name = n
			break
		}
	}
	if name == "" {
		t.Skip("no alternate theme embedded")
	}
	tv.LiveApply(term.Look{Shape: vt.CursorShapeUnderline, Blink: true, Theme: name, FontPt: sizes().MonoSize, LightOpt: true})
	tv.RS.Update() // the draw()'s per-frame pull: the snapshot takes the surface's live truth
	if got := tv.RS.CursorShape(); got != vt.CursorShapeUnderline {
		t.Errorf("live shape = %v, want underline", got)
	}
	if tv.Theme.Name != name {
		t.Errorf("live theme = %q, want %q", tv.Theme.Name, name)
	}
	// A shell that lost its surface still takes the view-side half.
	dead := &term.View{}
	dead.LiveApply(term.Look{Shape: vt.CursorShapeUnderline, Theme: "default", FontPt: sizes().MonoSize, LightOpt: true})
	if dead.Theme.Name != "default" || dead.CursorShape != vt.CursorShapeUnderline {
		t.Errorf("dead shell's view-side apply ignored")
	}

	// Creation still seeds the shape (SurfaceDesc.CursorShape).
	tv2 := term.New(term.Options{Spawn: term.Spawn{Dir: dir}, Look: term.Look{Shape: vt.CursorShapeUnderline, FontPt: sizes().MonoSize, LightOpt: true}, Scrollback: config.DefaultScrollback})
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
	tr := ui.NewTester(app.view, float32(1000), float32(720))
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
	tr.ClickAt(ui.Point{X: 500, Y: 600})
	tr.Frame()
	tr.Key(ui.Ctrl, ui.KeyC)
	waitForTerm(t, tv, "^C", 6*time.Second)

	// Control-L: the marked answer disappears with the clear; the grid
	// (cleared, prompt homed) no longer carries it.
	tv.SendText("echo MARKER911\r")
	waitForTerm(t, tv, "MARKER911", 6*time.Second)
	tr.ClickAt(ui.Point{X: 500, Y: 600})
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

// TestSessionTitleAndCWD pins the header contract: an explicit OSC 0/2
// title always wins, an emptied title falls back to the OSC 7 cwd's
// basename, and a fresh explicit title reclaims the header.
func TestSessionTitleAndCWD(t *testing.T) {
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
	hn := &App{Host: newHost()}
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

// TestTerminalPrimarySelectionText pins the TextClient hook the system's
// PRIMARY selection reads (mygo 1.0: PrimarySelectionText on a
// TextClient): a Linux middle click in another app pastes the canvas
// selection, and a cleared selection offers nothing.
func TestTerminalPrimarySelectionText(t *testing.T) {
	_, tv := openTermCanvas(t)
	tv.RS.Update()
	tv.Surf.SelectionAll()
	if got := tv.PrimarySelectionText(); !strings.Contains(got, "hello-clipboard") {
		t.Errorf("PRIMARY text = %q, want the canvas selection", got)
	}
	tv.Surf.SelectionClear()
	if got := tv.PrimarySelectionText(); got != "" {
		t.Errorf("PRIMARY text after clear = %q, want empty", got)
	}
}

// TestTerminalCopyWritesClipboard pins the copy wiring end to end: the
// Edit menu, the context menu and the keyboard chord all reach the
// window's clipboard. term.New once dropped the clipboard setter, so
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
	tr.RightClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	pump(tr, 4)
	cr, ok := tr.Find("Copy")
	if !ok {
		t.Fatalf("no context Copy item: %v", tr.Texts())
	}
	tr.ClickAt(ui.Point{X: cr.X + cr.W/2, Y: cr.Y + cr.H/2})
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

// TestTerminalTreeParksPerRepository pins the workbench's workspace-scoped
// terminals: switching repositories hides the old tree (its shells keep
// running) and restores it on return.
func TestTerminalTreeParksPerRepository(t *testing.T) {
	a := &App{Host: newHost()}
	a.surface = surfaceFull
	leafA := &termPane{axis: termAxisLeaf}
	leafA.tv = &term.View{}
	a.termRoot, a.termFocus, a.termView = leafA, leafA, leafA.tv

	a.switchWorkbenchTerminals("/repo/a", "/repo/b")
	if a.termRoot != nil || a.termFocus != nil || a.termView != nil {
		t.Fatalf("switching left a live tree: root=%v focus=%v view=%v", a.termRoot, a.termFocus, a.termView)
	}
	if st := a.termRepos["/repo/a"]; st == nil || st.root != leafA || st.focus != leafA {
		t.Fatalf("repo a's tree was not parked: %+v", st)
	}

	leafB := &termPane{axis: termAxisLeaf}
	leafB.tv = &term.View{}
	a.termRoot, a.termFocus, a.termView = leafB, leafB, leafB.tv
	a.switchWorkbenchTerminals("/repo/b", "/repo/a")
	if a.termRoot != leafA || a.termView != leafA.tv {
		t.Fatalf("returning to a did not restore its tree: root=%v view=%v", a.termRoot, a.termView)
	}
	if st := a.termRepos["/repo/b"]; st == nil || st.root != leafB {
		t.Fatalf("repo b's tree was not parked: %+v", st)
	}

	// A repository opened for the first time starts with no tree; the
	// panel spawns its shell at that repository's root.
	a.switchWorkbenchTerminals("/repo/a", "/repo/c")
	if a.termRoot != nil || a.termView != nil {
		t.Fatalf("a new repository inherited a tree: root=%v view=%v", a.termRoot, a.termView)
	}
}

// TestTerminalPendingHistoryStaysWithItsRepository pins the replay binding:
// a session's scrollback must follow the repository it was captured in,
// not the next one opened.
func TestTerminalPendingHistoryStaysWithItsRepository(t *testing.T) {
	a := &App{Host: newHost()}
	a.surface = surfaceFull
	leaf := &termPane{axis: termAxisLeaf}
	a.termRoot, a.termFocus = leaf, leaf
	a.pendingTermHistories = []*term.History{{Text: "old display"}}

	a.switchWorkbenchTerminals("/repo/a", "/repo/b")
	if a.pendingTermHistories != nil {
		t.Fatal("the pending display stayed live after its repository was parked")
	}
	if leaf.history == nil || leaf.history.Text != "old display" {
		t.Fatalf("the pending display did not move with its leaf: %+v", leaf.history)
	}
}

// TestTerminalLegacyDisplayBindsSessionRepo pins the v1–v3 upgrade path:
// an unkeyed display still reaches the session repository's tree.
func TestTerminalLegacyDisplayBindsSessionRepo(t *testing.T) {
	a := &App{Host: newHost()}
	a.surface = surfaceFull
	leaf := &termPane{axis: termAxisLeaf}
	a.termRoot, a.termFocus = leaf, leaf
	a.bindRestoredHistories(termHistorySet{Legacy: []*term.History{{Text: "legacy"}}}, "")
	if leaf.history == nil || leaf.history.Text != "legacy" {
		t.Fatalf("the legacy display did not bind: %+v", leaf.history)
	}
}
