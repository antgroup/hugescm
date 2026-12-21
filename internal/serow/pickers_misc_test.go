package serow

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/internal/serow/ui/diagnostics"
)

// TestGraphOverflow fixtures an octopus merge (nine names converge
// in one row: eight branch parents + the trunk) with LONG branch names,
// rides the Graph view at the real window and a narrow one, and dumps
// both — the overflow report's winner is in the pixels.
func TestGraphOverflow(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if o, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, o)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Charlie")
	run("config", "user.email", "cha***@example.com")
	run("config", "commit.gpgsign", "false")
	if err := os.WriteFile(dir+"/trunk.go", []byte("module octo\n\nfunc trunk() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "the trunk's base")
	// Eight strands, one disjoint file each, then a REAL octopus put
	// together by hand — `git merge` with many heads declines often
	// (the octopus strategy answers "not something we can merge" on
	// anything ort cannot chain), and the report needs a row whose
	// parents bill ten lanes. commit-tree takes the parents verbatim.
	parents := []string{"HEAD"}
	for i := 1; i <= 8; i++ {
		name := fmt.Sprintf("feature/parallel-work-branch-%02d-long-slug", i)
		run("checkout", "-qb", name)
		if err := os.WriteFile(dir+fmt.Sprintf("/b%02d.go", i), fmt.Appendf(nil, "module octo\n\nfunc b%d() {}\n", i), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
		run("commit", "-q", "-m", fmt.Sprintf("branch %02d: one parallel strand of the octopus", i))
		out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		parents = append(parents, strings.TrimSpace(string(out)))
	}
	// The octopus's tree: the base plus every strand's own file.
	run("checkout", "-q", "main")
	for i := 1; i <= 8; i++ {
		run("checkout", fmt.Sprintf("feature/parallel-work-branch-%02d-long-slug", i), "--", fmt.Sprintf("b%02d.go", i))
	}
	out, err := exec.Command("git", "-C", dir, "write-tree").CombinedOutput()
	if err != nil {
		t.Fatalf("write-tree: %v\n%s", err, out)
	}
	tree := strings.TrimSpace(string(out))
	args := []string{"commit-tree", tree, "-m", "merge the octopus: eight strands land together"}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	out, err = exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("commit-tree: %v\n%s", err, out)
	}
	oct := strings.TrimSpace(string(out))
	if o, serr := exec.Command("git", "-C", dir, "update-ref", "refs/heads/main", oct).CombinedOutput(); serr != nil {
		t.Fatalf("update-ref: %v\n%s", serr, o)
	}
	run("reset", "--hard", "-q", "main")
	if err := os.WriteFile(dir+"/tail.go", []byte("module octo\n\nfunc tail() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "the trunk's tail after the octopus")

	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	t.Cleanup(resetAppState)
	tab.viewSel = viewGraph
	app.invalidate()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	probeWaitCommits(t, tr, tab)
	pump(tr, 4)
	tab.mu.Lock()
	lanes := 0
	if len(tab.graphData.g) > 0 {
		lanes = tab.graphData.g[0].lanes
	}
	tab.mu.Unlock()
	t.Logf("the octopus walk answers %d lanes", lanes)
	if lanes < 9 {
		t.Errorf("the fixture never grew wide: %d lanes (a nine-parent merge should bill ten)", lanes)
	}
	if !tr.HasText("merge the octopus") {
		t.Errorf("the graph rows never showed the merge subject: %v", tr.Texts())
	}
	probeShot(t, tr, "probe-graph-1100")
	// The narrow window: the list column is where the overflow lives.
	tr2 := ui.NewTester(app.view, float32(740), float32(560))
	tr2.SetDark(true)
	for range 8 {
		tr2.Frame()
		time.Sleep(30 * time.Millisecond)
	}
	probeWaitCommits(t, tr2, tab)
	pump(tr2, 4)
	probeShot(t, tr2, "probe-graph-740")
}

// TestSettingsAppearancePane re-shreds the settings window's
// appearance pane at the real window — the third report head's pixel
// input (the design-language pass reads the PNG, not the build).
func TestSettingsAppearancePane(t *testing.T) {
	resetAppState()
	app.settingsPane.Set(0)
	tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWinH))
	tr.SetDark(true)
	for range 8 {
		tr.Frame()
		time.Sleep(20 * time.Millisecond)
	}
	if !tr.HasText("Interface") {
		t.Errorf("the pane never landed: %v", tr.Texts())
	}
	probeShot(t, tr, "probe-settings-appearance")
}

// ---- doc-N2 + doc-N4: the settings catalog's rows ----

func TestSettingsRows(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	for _, dark := range []bool{false, true} {
		name := dThemeName(dark)
		t.Run(name, func(t *testing.T) {
			resetAppState()
			if err := app.loadConfig(); err != nil {
				t.Fatal(err)
			}
			names := term.ThemeNames()
			if len(names) < 2 {
				t.Fatalf("catalog too small: %v", names)
			}
			app.settingsPane.Set(1)
			tr := ui.NewTester(app.settingsWindowView, float32(settingsWinW), float32(settingsWindowBook()))
			tr.SetDark(dark)
			pump(tr, 8)
			reveal(t, tr, "Theme preview")
			if !tr.HasText("Theme preview") {
				t.Fatalf("%s: theme preview missing: %v", name, tr.Texts())
			}
			target := "nord"
			if app.termTheme == target {
				target = "dracula"
			}
			sel := reveal(t, tr, "Theme select")
			tr.ClickAt(ui.Point{X: sel.X + sel.W/2, Y: sel.Y + sel.H/2})
			pump(tr, 4)
			clickText(t, tr, target)
			pump(tr, 4)
			if app.termTheme != target {
				t.Errorf("%s: theme pick left %q, want %q", name, app.termTheme, target)
			}
			path, _ := configFilePath()
			if body, err := os.ReadFile(path); err != nil || !strings.Contains(string(body), "theme = '"+target+"'") {
				t.Errorf("%s: theme not persisted: %v\n%s", name, err, body)
			}
		})
	}
}

// ---- doc-N3: the diagnostics ghost family ----

func TestDiagnosticGhostHoverFace(t *testing.T) {
	// diagnosticsMapReport gives the stage a map root so the crumb band
	// mounts (the fallback face — no map — takes the stage whole, and
	// the crumb's seat never appears); the verbs report's checkups ride
	// along with the map.
	tr, tab, fake := openDiagnosticsFlow(t, diagnosticsMapReport(), nil, nil)
	_ = fake
	waitDiagnostics(t, tab)
	tr.Advance(800 * time.Millisecond)
	// The map's presence flips the panel's 双 tab default to 最大的 —
	// the findings body (the verb's seat) only mounts on diagnostics.
	tab.mu.Lock()
	tab.diagnosticsUI.PanelTab = diagnostics.TabCheckup
	tab.mu.Unlock()
	// A retained view reads the tab at build time; a direct write needs a frame.
	app.invalidate()
	pump(tr, 6)
	type seat struct {
		name string
		rect ui.Rect
	}
	seats := []seat{}
	for _, s := range []string{"Re-run the health checks", "Diagnostics: Clean up"} {
		if a, ok := tr.AccessNamed(s); ok && a.Bounds.W > 0 {
			seats = append(seats, seat{s, a.Bounds})
		} else {
			t.Fatalf("diagnostics ghost %q missing", s)
		}
	}
	// The crumb band only mounts off the root (G5): drill first.
	tab.mu.Lock()
	tab.diagnosticsFocusPath = "assets"
	tab.mu.Unlock()
	app.invalidate()
	pump(tr, 6)
	if a, ok := tr.AccessNamed("Map focus assets"); ok && a.Bounds.W > 0 {
		seats = append(seats, seat{"crumb assets", a.Bounds})
	} else {
		t.Fatalf("the breadcrumb segment missing: %v", tr.Texts())
	}
	for _, s := range seats {
		// The seat's own left edge, mid-line: the chase paints the
		// button's full box, the radius corners live at the ends.
		px, py := int(s.rect.X)+1, int(s.rect.Y+s.rect.H/2)
		quiet, washed := r8HoverAt(t, tr, s.rect, px, py)
		r8WashSpeaks(t, "diagnostics ghost "+s.name, true, quiet, washed)
		t.Logf("R8 diagnostics ghost %-28s left-edge %v -> %v", s.name, quiet, washed)
	}
	// The pin rides openDiagnosticsFlow's t.Cleanup(resetAppState).
}

// ---- float-4: the three floats' rows ----

func TestRecentsRows(t *testing.T) {
	dir := flt2Repo(t, 0)
	other := filepath.Join(t.TempDir(), "second-repo")
	resetAppState()
	app.mu.Lock()
	app.recentRepos = []string{dir, other}
	app.mu.Unlock()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 4)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	pump(tr, 6)
	if err := tr.Click("Switch repository"); err != nil {
		t.Fatalf("repo item missing")
	}
	pump(tr, 6)
	rrowEl, okR := tr.AccessNamed("Recent " + other)
	rrow := rrowEl.Bounds
	chooser, okC := tr.Find("Choose directory…")
	if !okR || !okC {
		t.Fatalf("recents rows missing (row %v chooser %v): %v", okR, okC, tr.Texts())
	}
	for _, s := range []struct {
		name string
		rect ui.Rect
	}{{"recents row", rrow}, {"chooser row", chooser}} {
		px, py := int(s.rect.X)+3, int(s.rect.Y+s.rect.H/2)
		quiet, washed := r8HoverAt(t, tr, s.rect, px, py)
		r8WashSpeaks(t, s.name, true, quiet, washed)
		t.Logf("R8 %s: quiet=%v washed=%v", s.name, quiet, washed)
	}
	resetAppState()
}
