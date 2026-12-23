package serow

// terminal_form_test.go covers the terminal-only window and the
// first-run profile discovery.

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	configpkg "github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/modules/vt"
)

// clearTermTitles drops the shells' OSC titles so a test can address the
// tabs by their seat names (the environment's bashrc titles the window).
func clearTermTitles(t *testing.T) {
	t.Helper()
	for _, tv := range app.termTabs {
		tv.ApplyTitle(vt.SetTitleAction{})
	}
}

func TestLoadConfigSeedsProfiles(t *testing.T) {
	if len(configpkg.SearchProfiles()) == 0 {
		t.Skip("no shell installed to discover")
	}
	old := configFilePath
	configFilePath = func() (string, error) {
		return filepath.Join(t.TempDir(), "serow.toml"), nil
	}
	t.Cleanup(func() { configFilePath = old })
	resetAppState()
	t.Cleanup(resetAppState)

	if err := app.loadConfig(); err != nil {
		t.Fatalf("load: %v", err)
	}
	app.mu.Lock()
	got := append([]ProfileConfig(nil), app.cfg.Terminal.Profiles...)
	app.mu.Unlock()
	if len(got) != len(configpkg.SearchProfiles()) {
		t.Fatalf("seeded %d profiles, want %d: %+v", len(got), len(configpkg.SearchProfiles()), got)
	}
	for _, p := range got {
		if p.Name == "" || p.Shell == "" {
			t.Errorf("seeded profile lacks identity: %+v", p)
		}
	}
}

func TestLoadConfigKeepsExplicitProfiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "serow.toml")
	if err := os.WriteFile(path, []byte("[[terminal.profiles]]\nname = \"mine\"\nshell = \"/bin/sh\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := configFilePath
	configFilePath = func() (string, error) { return path, nil }
	t.Cleanup(func() { configFilePath = old })
	resetAppState()
	t.Cleanup(resetAppState)

	if err := app.loadConfig(); err != nil {
		t.Fatalf("load: %v", err)
	}
	app.mu.Lock()
	got := append([]ProfileConfig(nil), app.cfg.Terminal.Profiles...)
	app.mu.Unlock()
	if len(got) != 1 || got[0].Name != "mine" {
		t.Fatalf("an explicit list was merged or replaced: %+v", got)
	}
}

// TestTerminalSpawnOverrides pins the precedence: the default profile
// supplies shell/args/env, --shell replaces the executable and argv, and
// the launch directory beats every cwd policy.
func TestTerminalSpawnOverrides(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	app.cfg.Terminal.Profiles = []ProfileConfig{{
		Name: "Work", Shell: "/bin/zsh", Args: []string{"-l"}, CWD: "home", Env: []string{"WORK=1"},
	}}
	app.termDefaultProfile = "Work"
	sp := app.termSpawnSpec()
	if sp.Shell != "/bin/zsh" || len(sp.Args) != 1 || sp.Args[0] != "-l" {
		t.Errorf("profile spawn = %q %v", sp.Shell, sp.Args)
	}
	if !slicesContains(sp.Env, "WORK=1") {
		t.Errorf("profile env lost: %v", sp.Env)
	}

	app.termShellOverride = "/bin/bash"
	app.invalidate()
	app.termCWDOverride = "/tmp"
	sp = app.termSpawnSpec()
	if sp.Shell != "/bin/bash" {
		t.Errorf("--shell did not beat the profile: %q", sp.Shell)
	}
	if len(sp.Args) != 0 {
		t.Errorf("--shell kept the profile's argv: %v", sp.Args)
	}
	if sp.Dir != "/tmp" {
		t.Errorf("launch dir = %q, want /tmp", sp.Dir)
	}
	if !slicesContains(sp.Env, "WORK=1") {
		t.Errorf("the profile's env did not survive the override: %v", sp.Env)
	}
}

func slicesContains(rows []string, want string) bool {
	return slices.Contains(rows, want)
}

// TestBootTerminalForm checks the form's boot: profile pinning, unknown
// profile refusal, the zoomed panel and the launch directory.
func TestBootTerminalForm(t *testing.T) {
	dir := t.TempDir()
	resetAppState()
	t.Cleanup(resetAppState)
	app.cfg.Terminal.Profiles = []ProfileConfig{{Name: "Work", Shell: "/bin/sh"}}
	if err := app.boot(bootPlan{form: surfaceTerminal, path: dir, profile: "Work"}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	if app.surface != surfaceTerminal || app.surfaceDir != dir {
		t.Errorf("surface = %v dir = %q", app.surface, app.surfaceDir)
	}
	if app.termProfileOverride != "Work" {
		t.Errorf("window profile override = %q, want Work", app.termProfileOverride)
	}
	if sp := app.termSpawnSpec(); sp.Profile != "Work" {
		t.Errorf("spawn profile = %q, want Work", sp.Profile)
	}
	if !app.termOpen || !app.termZoom || app.termCollapsed {
		t.Errorf("panel state = open %v zoom %v folded %v", app.termOpen, app.termZoom, app.termCollapsed)
	}
	if app.termCWDOverride != dir {
		t.Errorf("launch dir = %q, want %q", app.termCWDOverride, dir)
	}

	if err := app.boot(bootPlan{form: surfaceTerminal, path: dir, profile: "Nope"}); err == nil ||
		!strings.Contains(err.Error(), "Nope") {
		t.Fatalf("unknown profile error = %v", err)
	}
}

// TestBootBeforeMountHasSignals pins the production order: boot opens a
// repository before any window mounts, so the flags the open/close gates
// read must exist then. Tests that call resetAppState hide the gap, as
// it makes the signals early; this one drops them as a fresh process has.
func TestBootBeforeMountHasSignals(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	app.dropViewSignals() // a fresh process: no window has mounted yet
	if err := app.boot(bootPlan{form: surfaceTerminal, path: dir}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	if app.tab() == nil {
		t.Fatal("boot did not open the repository")
	}
}

// TestTerminalSurfaceLeavesNoUntrackedReads pins that the terminal form's
// session strip and panel read the window's title bar and size in
// bindings. A read left in a component body lands once as the view is
// made: it logs on the real machine and never follows a resize.
func TestTerminalSurfaceLeavesNoUntrackedReads(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.boot(bootPlan{form: surfaceTerminal, path: t.TempDir()}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1000), float32(700))
	pump(tr, 4)
	if u := tr.Untracked(); len(u) > 0 {
		t.Fatalf("the terminal form reads signals outside a binding: %v", u)
	}
	wide, ok := tr.Find("Terminal 1")
	if !ok {
		t.Fatalf("the first pill is missing: %v", tr.Texts())
	}

	// The strip's equal-width pills follow the window in a binding: a
	// narrower window shrinks them instead of keeping the old geometry.
	tr.Resize(200, 700)
	pump(tr, 4)
	narrow, ok := tr.Find("Terminal 1")
	if !ok {
		t.Fatalf("the first pill vanished on resize: %v", tr.Texts())
	}
	if narrow.W >= wide.W {
		t.Errorf("the pill kept its width across the resize: %v -> %v", wide, narrow)
	}
	if u := tr.Untracked(); len(u) > 0 {
		t.Fatalf("the terminal form reads signals outside a binding after resize: %v", u)
	}
}

// TestTerminalSurfaceRender paints the terminal-only window: a session
// strip over the zoomed panel, no rail or status bar, and neither a zoom
// nor a panel-close verb (the strip owns tabs; the window chrome closes).
func TestTerminalSurfaceRender(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.boot(bootPlan{form: surfaceTerminal, path: t.TempDir()}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1000), float32(700))
	pump(tr, 6)
	tv := app.ensureTermView()
	if tv == nil || tv.Exited.Load() {
		t.Skip("no shell on this machine")
	}
	tv.SendText("echo SEROW_TERM_SURFACE\r")
	waitForTerm(t, tv, "SEROW_TERM_SURFACE", 8*time.Second)
	pump(tr, 4)
	clearTermTitles(t)
	pump(tr, 2)

	for _, gone := range []string{"Maximize panel", "Restore panel", "Close terminal panel"} {
		if tr.HasText(gone) {
			t.Errorf("the terminal form still offers %q", gone)
		}
	}
	if !tr.HasText("Terminal 1") || !tr.HasText("New terminal tab") {
		t.Errorf("the session strip is missing: %v", tr.Texts())
	}
	if _, ok := tr.Find("rail card"); ok {
		t.Error("the terminal form still paints the rail")
	}
	if _, ok := tr.Find("status card"); ok {
		t.Error("the terminal form still paints the status bar")
	}
	if _, ok := tr.Find("Terminal dir"); !ok {
		t.Errorf("the head lost its directory label: %v", tr.Texts())
	}

	// A second session: its own shell, and the first keeps running.
	if err := tr.Click("New terminal tab"); err != nil {
		t.Fatalf("new tab: %v", err)
	}
	pump(tr, 6)
	if len(app.termTabSet) != 2 || app.termView == tv {
		t.Fatalf("the new tab did not take a fresh shell: tabs=%d", len(app.termTabSet))
	}
	if tv.Exited.Load() {
		t.Error("the hidden session's shell was closed")
	}
	tv2 := app.termView
	tv2.SendText("echo SEROW_TAB_2\r")
	waitForTerm(t, tv2, "SEROW_TAB_2", 8*time.Second)
	pump(tr, 4)
	clearTermTitles(t)
	pump(tr, 2)

	out := "../../bin/serow"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{true, false} {
		tr.SetDark(dark)
		pump(tr, 4)
		name := "surface-terminal-light.png"
		if dark {
			name = "surface-terminal-dark.png"
		}
		writeShot(t, filepath.Join(out, name), tr)
	}

	// The lone shell keeps the window's breathing pad: a floor gutter on
	// every side of the paper, never a full-bleed sheet. The top breathing
	// borrows the strip band's slack under the tab track, so the air from
	// the track's lower edge to the paper equals the bottom pad instead of
	// the pad plus the slack.
	img := tr.Image()
	tkl := tokens(false)
	sz := sizes()
	for _, at := range [][2]int{
		{4, 350}, {995, 350}, {500, 696},
	} {
		if got := img.RGBAAt(at[0], at[1]); !pxIs(got, tkl.Floor) {
			t.Errorf("the terminal paper's breathing pad at %v reads %v, want the floor %v",
				at, got, tkl.Floor)
		}
	}
	pill, ok := tr.Find("Terminal 1")
	if !ok {
		t.Fatalf("the first tab pill is missing: %v", tr.Texts())
	}
	trackBottom := pill.Y + pill.H + chrome.TabTrackPad
	paperTop := -1
	for y := int(trackBottom) + 1; y < img.Bounds().Max.Y; y++ {
		if !pxIs(img.RGBAAt(500, y), tkl.Floor) {
			paperTop = y
			break
		}
	}
	if paperTop < 0 {
		t.Fatal("the terminal paper never appeared below the tab track")
	}
	if got := float32(paperTop) - trackBottom; got != sz.Pad {
		t.Errorf("the paper's air below the tab track = %.1f, want the bottom pad %.1f", got, sz.Pad)
	}
	if got := img.RGBAAt(100, 350); !pxIs(got, app.termView.Theme.BG) {
		t.Errorf("the terminal paper at (100,350) reads %v, want its own background %v",
			got, app.termView.Theme.BG)
	}

	// Switching back restores the first tab's tree and shell.
	if err := tr.Click("Terminal 1"); err != nil {
		t.Fatalf("switch tab: %v", err)
	}
	pump(tr, 4)
	if app.termView != tv {
		t.Fatalf("switching tabs did not restore the first shell")
	}
	if app.termRoot != app.termTabSet[0].root {
		t.Errorf("the first tab's pane tree was not restored")
	}
	// Closing the second tab leaves the first running.
	clickRevealed(t, tr, "Close Terminal 2")
	pump(tr, 4)
	if len(app.termTabSet) != 1 || app.termView != tv {
		t.Fatalf("closing the second tab left tabs=%d view=%v", len(app.termTabSet), app.termView == tv)
	}
	if tv2.Exited.Load() == false {
		// Close is asynchronous on some platforms; poll briefly.
		deadline := time.Now().Add(4 * time.Second)
		for !tv2.Exited.Load() && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if !tv2.Exited.Load() {
		t.Error("the closed tab's shell kept running")
	}

	// The session strip clears the window controls' band.
	tr.SetTitleBar(ui.TitleBar{Height: 38, Left: 64})
	pump(tr, 4)
	if r, ok := tr.Find("Terminal 1"); !ok || r.X < 64 {
		t.Errorf("the session strip starts at %v, inside the window controls (left=64)", r.X)
	}
}

// TestTerminalTabTrackGeometry pins the basco-style strip: three equal-width
// tabs on one rounded track, the middle one lifted as the selection.
func TestTerminalTabTrackGeometry(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	app.termTabSet = []*termTabState{
		{label: "Terminal 1"}, {label: "Terminal 2"}, {label: "Terminal 3"},
	}
	app.termTabActive = 1
	app.invalidate()
	app.termShellOverride = "bash"
	// Portrait the persona tiles: a split tab stacks three personas, the
	// next tab runs an editor, the last sits at an idle shell.
	v1a, v1b, v1c := &term.View{}, &term.View{}, &term.View{}
	v2, v3 := &term.View{}, &term.View{}
	p1a, p1b, p1c := &termPane{tv: v1a}, &termPane{tv: v1b}, &termPane{tv: v1c}
	app.termTabSet[0].root = &termPane{
		axis: termAxisCols, first: p1a,
		second: &termPane{axis: termAxisRows, first: p1b, second: p1c},
	}
	app.termTabSet[0].focus, app.termTabSet[0].view = p1a, v1a
	app.termTabSet[1].view = v2
	app.termTabSet[2].view = v3
	app.termView = v2
	app.invalidate()
	app.personas = map[*term.View]personaSnapshot{
		v1a: {Available: true, Agent: "claude", Program: "claude"},
		v1b: {Available: true, Program: "node"},
		v1c: {Available: true, Idle: true, Program: "bash"},
		v2:  {Available: true, Program: "vim"},
		v3:  {Available: true, Program: "git"},
	}

	view := func() {
		c := ui.Current()
		tk := tokens(c.Theme().Dark)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(tk.Floor)).Children(func() {
			app.terminalTabBar(tk, sizes())
		})
	}
	tr := ui.NewTester(view, float32(900), float32(60))
	pump(tr, 3)

	var xs []float32
	for _, name := range []string{"Claude Code", "Vim", "Git"} {
		r, ok := tr.Find(name)
		if !ok {
			t.Fatalf("%s is not painted: %v", name, tr.Texts())
		}
		xs = append(xs, r.X)
	}
	// Equal-width pills: every label starts one pill width after its neighbour.
	if d1, d2 := xs[1]-xs[0], xs[2]-xs[1]; d1 != d2 || d1 != chrome.TabPillMaxW {
		t.Errorf("tab pills are not equal-width: label gaps %.1f, %.1f (want %.1f)", d1, d2, chrome.TabPillMaxW)
	}
	if !tr.HasText("New terminal tab") {
		t.Error("the strip lost its new-tab verb")
	}

	out := "../../bin/serow"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{true, false} {
		tr.SetDark(dark)
		pump(tr, 3)
		name := "surface-terminal-tabs-light.png"
		if dark {
			name = "surface-terminal-tabs-dark.png"
		}
		writeShot(t, filepath.Join(out, name), tr)
	}
}

// TestTermTabGlyph pins basco's tab persona mapping: fish keeps its brand
// silhouette, the other shells share the terminal mark, unknown programs
// fall back to the generic square terminal.
func TestTermTabGlyph(t *testing.T) {
	cases := map[string]string{
		"fish":                "fishshell",
		"/usr/local/bin/fish": "fishshell",
		"zsh":                 "terminal",
		"/bin/bash":           "terminal",
		"sh":                  "terminal",
		"pwsh":                "terminal",
		"":                    "square-terminal",
		"my-program":          "square-terminal",
	}
	for shell, want := range cases {
		if got := termTabGlyph(shell); got != want {
			t.Errorf("termTabGlyph(%q) = %q, want %q", shell, got, want)
		}
	}
}

// TestPersonaBeatTracksForeground proves the whole lane: a real shell runs
// a foreground job, the pty probe names it, and the pane header adopts it.
func TestPersonaBeatTracksForeground(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	oldMain := personaOnMain
	t.Cleanup(func() { personaOnMain = oldMain })
	personaOnMain = func(fn func()) { fn() }

	if err := app.boot(bootPlan{form: surfaceTerminal, path: t.TempDir()}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tr := ui.NewTester(app.view, float32(900), float32(600))
	pump(tr, 6)
	tv := app.ensureTermView()
	if tv == nil || tv.Exited.Load() {
		t.Skip("no shell on this machine")
	}
	tv.SendText("/bin/sleep 30\r")

	deadline := time.Now().Add(10 * time.Second)
	for {
		app.personaBeat()
		if app.paneName(tv) == "sleep" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the pane header never adopted the foreground sleep: %q (shell %q snap %+v inspect %+v)",
				app.paneName(tv), tv.ShellName(), app.personaSnap(tv), tv.Inspect())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestShortTabTitle pins the title head: whitespace folds, and anything
// over the rune budget is cut once with an ellipsis.
func TestShortTabTitle(t *testing.T) {
	if got := shortTabTitle("  a \n b  "); got != "a b" {
		t.Errorf("whitespace fold = %q", got)
	}
	long := strings.Repeat("a", 100)
	got := shortTabTitle(long)
	if n := len([]rune(got)); n != termTabTitleMax {
		t.Errorf("capped title has %d runes, want %d", n, termTabTitleMax)
	}
	if !strings.HasSuffix(got, "…") || !strings.HasPrefix(long, strings.TrimSuffix(got, "…")) {
		t.Errorf("capped title = %q, want the head plus an ellipsis", got)
	}
	if got := shortTabTitle("vim main.go"); got != "vim main.go" {
		t.Errorf("a short title changed: %q", got)
	}
}

// TestTerminalTabLongTitleKeepsEqualWidth: a long OSC title truncates and
// does not widen its pill — every tab keeps the same seat width.
func TestTerminalTabLongTitleKeepsEqualWidth(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	v1, v2 := &term.View{}, &term.View{}
	app.surface = surfaceTerminal
	app.invalidate()
	app.termTabSet = []*termTabState{
		{label: "Terminal 1", view: v1}, {label: "Terminal 2", view: v2},
	}
	app.termTabActive, app.termView = 0, v1
	v1.ApplyTitle(vt.SetTitleAction{Title: strings.Repeat("a", 100)})
	v2.ApplyTitle(vt.SetTitleAction{Title: "short"})

	view := func() {
		c := ui.Current()
		tk := tokens(c.Theme().Dark)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(tk.Floor)).Children(func() {
			app.terminalTabBar(tk, sizes())
		})
	}
	tr := ui.NewTester(view, float32(900), float32(60))
	pump(tr, 3)

	fitted := ""
	for _, s := range tr.Texts() {
		if strings.HasPrefix(s, "aaaa") && strings.HasSuffix(s, "…") {
			fitted = s
		}
	}
	if fitted == "" {
		t.Fatalf("the long title was not truncated: %v", tr.Texts())
	}
	if n := len([]rune(fitted)); n > termTabTitleMax {
		t.Errorf("rendered title has %d runes, want <= %d", n, termTabTitleMax)
	}
	// The pill's accessible label carries the capped head; the rendered
	// text is the pixel-fitted slice of it.
	capped := shortTabTitle(strings.Repeat("a", 100))
	r1, ok1 := tr.Find(capped)
	r2, ok2 := tr.Find("short")
	if !ok1 || !ok2 {
		t.Fatalf("tab pills missing: %v", tr.Texts())
	}
	if got := r2.X - r1.X; got != chrome.TabPillMaxW {
		t.Errorf("natural-width tabs differ: pill gap %.1f, want %.1f", got, chrome.TabPillMaxW)
	}

	out := "../../bin/serow"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	tr.SetDark(true)
	pump(tr, 2)
	writeShot(t, filepath.Join(out, "surface-terminal-tabs-longtitle-dark.png"), tr)
}

// TestTerminalFormSplitDropsThePanelHead pins the form's split chrome:
// the session strip names the tab, every pane head carries its own verbs,
// and no full-width panel head (or window-edge search) stands above the
// papers.
func TestTerminalFormSplitDropsThePanelHead(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.boot(bootPlan{form: surfaceTerminal, path: t.TempDir()}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1000), float32(700))
	tr.SetDark(true)
	pump(tr, 8)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 10)
	if leaves := termLeaves(app.termRoot); len(leaves) != 2 {
		t.Fatalf("leaves = %d, want 2", len(leaves))
	}
	// The panel head is the only element labeled "Terminal dir"; the pane
	// heads carry their directory as plain text.
	if _, ok := tr.Find("Terminal dir"); ok {
		t.Fatalf("the form split kept the full-width panel head: %v", tr.Texts())
	}
	searches := 0
	for _, s := range tr.Texts() {
		if s == "Find in this pane" {
			searches++
		}
	}
	if searches != 2 {
		t.Fatalf("pane search verbs = %d, want 2: %v", searches, tr.Texts())
	}
	if _, ok := tr.Find("Split pane right"); !ok {
		t.Errorf("a pane head lost its split verb: %v", tr.Texts())
	}
	if _, ok := tr.Find("Close terminal pane"); !ok {
		t.Errorf("a pane head lost its close: %v", tr.Texts())
	}
	if _, ok := tr.Find("New terminal tab"); !ok {
		t.Errorf("the session strip lost its new-tab button: %v", tr.Texts())
	}
	if out := "../../bin/serow"; os.MkdirAll(out, 0o755) == nil {
		writeShot(t, filepath.Join(out, "surface-terminal-split-dark.png"), tr)
		tr.SetDark(false)
		pump(tr, 3)
		writeShot(t, filepath.Join(out, "surface-terminal-split-light.png"), tr)
		tr.SetDark(true)
		pump(tr, 3)
	}
	// The pane's own find bar opens inside that paper, not at the window.
	if err := tr.Click("Find in this pane"); err != nil {
		t.Fatalf("pane search click: %v", err)
	}
	pump(tr, 5)
	if _, ok := tr.Find("Terminal search"); !ok {
		t.Fatalf("the pane search bar never opened: %v", tr.Texts())
	}
	if out := "../../bin/serow"; os.MkdirAll(out, 0o755) == nil {
		writeShot(t, filepath.Join(out, "surface-terminal-split-search-dark.png"), tr)
	}
}

// TestTerminalWindowOptions checks the terminal form's window identity.
func TestTerminalWindowOptions(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	app.surface = surfaceTerminal
	app.invalidate()
	app.surfaceDir = filepath.Join(t.TempDir(), "work")
	opts := app.windowOptions()
	if opts.StateKey != "serow-terminal" {
		t.Errorf("StateKey = %q", opts.StateKey)
	}
	if !strings.Contains(opts.Title, "work") {
		t.Errorf("Title = %q, want the directory name", opts.Title)
	}
}

// TestTerminalBreathingLines pins the pane breathing lines: the form's
// split keeps the same visual air under the strip track as its sides and
// bottom, every grid leaves an 8px paper line at the bottom inside its
// card, and a restored float also breathes off both sides and twice off
// the bottom inside its card (sostac's float inset + docked line).
func TestTerminalBreathingLines(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.boot(bootPlan{form: surfaceTerminal, path: t.TempDir()}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	const winW, winH = 1000, 700
	tr := ui.NewTester(app.view, winW, winH)
	tr.SetDark(true)
	pump(tr, 8)
	tv := app.ensureTermView()
	if tv == nil {
		t.Skip("no terminal view on this machine")
	}
	sz := sizes()

	// The lone shell's grid leaves the docked bottom breathing line inside
	// its paper, under the window's outer floor pad (plus the window rim).
	lone := tv.LastRect
	if got := float32(winH) - (lone.Y + lone.H); got != 2*sz.Pad+sz.HairlineW {
		t.Errorf("lone shell bottom air = %.1f, want %.1f (outer pad + breathing line + window rim)", got, 2*sz.Pad+sz.HairlineW)
	}

	// A split borrows the strip band's slack as top breathing, so the air
	// from the track's lower edge to the card top equals the side pad.
	app.splitFocusedPane(termAxisCols)
	pump(tr, 10)
	leaves := termLeaves(app.termRoot)
	if len(leaves) != 2 {
		t.Fatalf("leaves = %d, want 2", len(leaves))
	}
	pill, ok := tr.Find("Terminal 1")
	if !ok {
		t.Fatalf("the first tab pill is missing: %v", tr.Texts())
	}
	trackBottom := pill.Y + pill.H + chrome.TabTrackPad
	closeBtn, ok := tr.Find("Close terminal pane")
	if !ok {
		t.Fatalf("the pane head close verb is missing: %v", tr.Texts())
	}
	cardTop := closeBtn.Y - sz.HairlineW
	if got := cardTop - trackBottom; got != sz.Pad {
		t.Errorf("split air below the track = %.1f, want the side pad %.1f", got, sz.Pad)
	}
	left, right := leaves[0].tv.LastRect, leaves[1].tv.LastRect
	if got := left.X; got != sz.HairlineW+sz.Pad+sz.HairlineW {
		t.Errorf("left pane grid starts at %.1f, want window rim + outer pad + pane rim %.1f", got, sz.HairlineW+sz.Pad+sz.HairlineW)
	}
	if got := float32(winW) - (right.X + right.W); got != sz.HairlineW+sz.Pad+sz.HairlineW {
		t.Errorf("right pane grid leaves %.1f, want window rim + outer pad + pane rim %.1f", got, sz.HairlineW+sz.Pad+sz.HairlineW)
	}
	if got := float32(winH) - (left.Y + left.H); got != 2*sz.Pad+2*sz.HairlineW {
		t.Errorf("split grid bottom air = %.1f, want window rim + outer pad + pane rim + breathing line %.1f", got, 2*sz.Pad+2*sz.HairlineW)
	}

	// A restored float breathes off both sides and twice off the bottom
	// inside its card.
	app.floatFocusedPane()
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	card, ok := tr.Find("Floated terminal pane")
	if !ok {
		t.Fatalf("the float card never showed: %v", tr.Texts())
	}
	f := app.termFloats[0]
	grid := f.root.tv.LastRect
	if got := grid.X - card.X; got != sz.HairlineW+sz.Pad {
		t.Errorf("float grid side inset = %.1f, want rim + breathing %.1f", got, sz.HairlineW+sz.Pad)
	}
	if got := card.Y + card.H - (grid.Y + grid.H); got != sz.HairlineW+2*sz.Pad {
		t.Errorf("float grid bottom inset = %.1f, want rim + float inset + breathing %.1f", got, sz.HairlineW+2*sz.Pad)
	}

	// A maximized float keeps only the docked bottom breathing line; its
	// card already sits in the window gutter.
	app.toggleTermFloatMaximize(f)
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	maxCard, ok := tr.Find("Floated terminal pane")
	if !ok {
		t.Fatalf("the maximized float card never showed: %v", tr.Texts())
	}
	maxGrid := f.root.tv.LastRect
	if got := maxGrid.X - maxCard.X; got != sz.HairlineW {
		t.Errorf("maximized float grid side inset = %.1f, want rim only %.1f", got, sz.HairlineW)
	}
	if got := maxCard.Y + maxCard.H - (maxGrid.Y + maxGrid.H); got != sz.HairlineW+sz.Pad {
		t.Errorf("maximized float grid bottom inset = %.1f, want rim + breathing %.1f", got, sz.HairlineW+sz.Pad)
	}
}

// tabLabels lists the session strip's seat labels in strip order.
func tabLabels() []string {
	out := make([]string, len(app.termTabSet))
	for i, st := range app.termTabSet {
		out[i] = st.label
	}
	return out
}

// TestTerminalTabMiddleClickCloses pins the middle-click gesture on a
// session pill: the clicked tab closes without changing the active one.
func TestTerminalTabMiddleClickCloses(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.newTermTab()
	pump(tr, 8)
	app.newTermTab()
	pump(tr, 8)
	clearTermTitles(t)
	app.invalidate()
	pump(tr, 6)
	if got := tabLabels(); !slices.Equal(got, []string{"Terminal 1", "Terminal 2", "Terminal 3"}) {
		t.Fatalf("tabs = %v, want seats 1..3", got)
	}
	pill, ok := tr.Find("Terminal 2")
	if !ok {
		t.Fatalf("the second tab pill is missing: %v", tr.Texts())
	}
	tr.PressButton(pill.Center(), 2, 1)
	tr.ReleaseButton(pill.Center(), 2)
	pump(tr, 8)
	if got := tabLabels(); !slices.Equal(got, []string{"Terminal 1", "Terminal 3"}) {
		t.Fatalf("tabs after middle click = %v, want 1 and 3", got)
	}
	if app.termTabActive != 1 || app.termTabSet[app.termTabActive].label != "Terminal 3" {
		t.Errorf("active = %d (%q), want the Terminal 3 session", app.termTabActive, app.termTabSet[app.termTabActive].label)
	}
}

// TestTerminalTabDragReorders pins dragging a session pill across the
// strip: the release moves the tab to the computed slot, the active
// session stays current, and the saved session keeps the new order.
func TestTerminalTabDragReorders(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	app.newTermTab()
	pump(tr, 8)
	app.newTermTab()
	pump(tr, 8)
	clearTermTitles(t)
	app.invalidate()
	pump(tr, 6)
	first, ok := tr.Find("Terminal 1")
	if !ok {
		t.Fatalf("the first tab pill is missing: %v", tr.Texts())
	}
	third, ok := tr.Find("Terminal 3")
	if !ok {
		t.Fatalf("the third tab pill is missing: %v", tr.Texts())
	}
	tr.Drag(third.Center(), first.Center())
	pump(tr, 8)
	if got := tabLabels(); !slices.Equal(got, []string{"Terminal 3", "Terminal 1", "Terminal 2"}) {
		t.Fatalf("tabs after drag = %v, want 3, 1, 2", got)
	}
	if app.termTabActive != 0 || app.termTabSet[app.termTabActive].label != "Terminal 3" {
		t.Errorf("active = %d (%q), want the dragged Terminal 3 session", app.termTabActive, app.termTabSet[app.termTabActive].label)
	}
	rec := app.termFormSnapshot()
	var saved []string
	for _, tab := range rec.Tabs {
		saved = append(saved, tab.Label)
	}
	if !slices.Equal(saved, []string{"Terminal 3", "Terminal 1", "Terminal 2"}) {
		t.Errorf("saved tab order = %v, want the dragged order", saved)
	}
}

// TestTerminalTabDoubleClickRename pins the session pill's inline name
// editor: double-click opens it over the visible label, typing replaces
// the selection, Enter commits and a custom name overrides OSC titles;
// Escape cancels, and clearing the field returns to automatic naming.
func TestTerminalTabDoubleClickRename(t *testing.T) {
	tr := openFloatForm(t, 1000, 700)
	clearTermTitles(t)
	app.invalidate()
	pump(tr, 6)
	doubleClick := func(p ui.Point) {
		tr.ClickCount(p, 1)
		tr.ClickCount(p, 2)
	}
	pill, ok := tr.Find("Terminal 1")
	if !ok {
		t.Fatalf("the first tab pill is missing: %v", tr.Texts())
	}
	doubleClick(pill.Center())
	pump(tr, 6)
	if app.termTabEdit != 1 {
		t.Fatalf("double click did not open the rename editor (edit=%d)", app.termTabEdit)
	}
	if active, _ := tr.TextInputActive(); !active {
		t.Fatalf("the rename field did not take the keyboard")
	}
	if got := app.termTabEditText.Peek(); got != "Terminal 1" {
		t.Fatalf("rename field text = %q, want the visible label", got)
	}
	floatShots(t, tr, "terminal-tab-rename-dark.png")
	tr.SetDark(false)
	pump(tr, 4)
	floatShots(t, tr, "terminal-tab-rename-light.png")
	tr.SetDark(true)
	pump(tr, 4)
	// A theme flip rebuilds the tester's window and drops the field's
	// focus; re-arm the one-shot focus request before typing.
	app.termTabEditFocus = true
	app.invalidate()
	pump(tr, 4)
	tr.Type("work")
	pump(tr, 2)
	if got := app.termTabEditText.Peek(); got != "work" {
		t.Fatalf("typed text = %q, want the selected label replaced", got)
	}
	tr.Key(0, ui.KeyEnter)
	pump(tr, 6)
	if app.termTabEdit != 0 || app.termTabLabel(0) != "work" {
		t.Fatalf("Enter commit left edit=%d label=%q", app.termTabEdit, app.termTabLabel(0))
	}
	if !tr.HasText("work") {
		t.Errorf("the renamed pill did not show its custom name: %v", tr.Texts())
	}
	// A custom name overrides a later OSC title.
	tv := app.ensureTermView()
	tv.ApplyTitle(vt.SetTitleAction{Title: "bash-title"})
	app.invalidate()
	pump(tr, 6)
	if got := app.termTabLabel(0); got != "work" {
		t.Errorf("OSC title overrode the custom tab name: %q", got)
	}

	// Escape cancels the edit without changing the name.
	pill, ok = tr.Find("work")
	if !ok {
		t.Fatalf("the renamed pill is missing: %v", tr.Texts())
	}
	doubleClick(pill.Center())
	pump(tr, 6)
	if app.termTabEdit != 1 {
		t.Fatalf("second double click did not open the editor")
	}
	tr.Type("draft")
	pump(tr, 2)
	tr.Key(0, ui.KeyEscape)
	pump(tr, 6)
	if app.termTabEdit != 0 || app.termTabLabel(0) != "work" {
		t.Fatalf("Escape left edit=%d label=%q", app.termTabEdit, app.termTabLabel(0))
	}

	// Clearing the field drops the custom name, returning to the OSC title.
	pill, ok = tr.Find("work")
	if !ok {
		t.Fatalf("the pill is missing before clearing: %v", tr.Texts())
	}
	doubleClick(pill.Center())
	pump(tr, 6)
	if app.termTabEdit != 1 {
		t.Fatalf("third double click did not open the editor")
	}
	tr.Key(0, ui.KeyBackspace)
	pump(tr, 2)
	tr.Key(0, ui.KeyEnter)
	pump(tr, 6)
	if got := app.termTabLabel(0); got != "bash-title" {
		t.Errorf("clearing the custom name did not restore the automatic title: %q", got)
	}

	// Losing focus commits the typed text, as clicking the terminal does.
	pill, ok = tr.Find("bash-title")
	if !ok {
		t.Fatalf("the pill is missing before blur commit: %v", tr.Texts())
	}
	doubleClick(pill.Center())
	pump(tr, 6)
	tr.Type("ops")
	pump(tr, 2)
	canvas := app.ensureTermView().LastRect
	tr.ClickAt(ui.Point{X: canvas.X + canvas.W/2, Y: canvas.Y + canvas.H/2})
	pump(tr, 6)
	if app.termTabEdit != 0 || app.termTabLabel(0) != "ops" {
		t.Fatalf("blur left edit=%d label=%q, want ops", app.termTabEdit, app.termTabLabel(0))
	}
}
