package serow

// surface_test.go covers the single-form windows and the diagnostics CLI face.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestDiagnosticSurfaceRender paints the diagnostics-only window and pins the
// absence of the workbench furniture.
func TestDiagnosticSurfaceRender(t *testing.T) {
	tr, tab, _ := openDiagnosticsFlow(t, diagnosticsWarnReport(), nil, nil)
	app.surface = surfaceDiagnostics
	app.invalidate()
	waitDiagnostics(t, tab)
	pump(tr, 6)

	if !tr.HasText("Repository Diagnostics") {
		t.Errorf("the diagnostics surface lost its header: %v", tr.Texts())
	}
	root := tab.root
	pathShown := false
	for _, text := range tr.Texts() {
		if strings.Contains(text, filepath.Base(root)) {
			pathShown = true
			break
		}
	}
	if !pathShown {
		t.Errorf("the diagnostics header lost its repository path %q: %v", root, tr.Texts())
	}
	if !tr.HasText("2 to fix · 2 notices") {
		t.Errorf("the diagnostics surface lost its summary: %v", tr.Texts())
	}
	if !tr.HasText("Large files in history") {
		t.Errorf("the diagnostics surface lost its findings: %v", tr.Texts())
	}
	if !tr.HasText("No repository map") {
		t.Errorf("the no-map stage lost its standing placeholder: %v", tr.Texts())
	}
	if _, ok := tr.Find("rail card"); ok {
		t.Errorf("the diagnostics surface still paints the rail")
	}
	if _, ok := tr.Find("status card"); ok {
		t.Errorf("the diagnostics surface still paints the status bar")
	}

	out := "../../bin/serow"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{true, false} {
		tr.SetDark(dark)
		pump(tr, 4)
		name := "surface-diagnostics-light.png"
		if dark {
			name = "surface-diagnostics-dark.png"
		}
		path := filepath.Join(out, name)
		writeShot(t, path, tr)
		if !shotsEnabled() {
			continue
		}
		if st, err := os.Stat(path); err != nil || st.Size() < 2000 {
			t.Errorf("%s looks empty (%v, %v)", name, st, err)
		}
	}

	// The identity band clears the window controls' band.
	tr.SetTitleBar(ui.TitleBar{Height: 38, Left: 64})
	pump(tr, 4)
	if r, ok := tr.Find("Repository Diagnostics"); !ok || r.X < 64 {
		t.Errorf("the diagnostics header starts at %v, inside the window controls (left=64)", r.X)
	}
}

// TestDiagnosticSurfaceMap covers the split face: the bubble map and panel
// fill the window without the rail or status bar.
func TestDiagnosticSurfaceMap(t *testing.T) {
	tr, tab, _ := openDiagnosticsFlow(t, diagnosticsMapReport(), nil, nil)
	app.surface = surfaceDiagnostics
	app.invalidate()
	waitDiagnostics(t, tab)
	tr.SetDark(true)
	pump(tr, 8)

	if !tr.HasText("zeta-fixture") || !tr.HasText("Largest") {
		t.Errorf("the map face lost its panel: %v", tr.Texts())
	}
	if !tr.HasText("2 to fix · 2 notices") {
		t.Errorf("the map face lost its summary: %v", tr.Texts())
	}
	if _, ok := tr.Find("rail card"); ok {
		t.Errorf("the map face still paints the rail")
	}
	if _, ok := tr.Find("status card"); ok {
		t.Errorf("the map face still paints the status bar")
	}
	out := "../../bin/serow"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	writeShot(t, filepath.Join(out, "surface-diagnostics-map-dark.png"), tr)
}

// TestShortRepoPath pins the header path shortening: home reads as ~,
// short paths stay whole, and long ones keep the tail where the
// repository directory sits.
func TestShortRepoPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		if got := shortRepoPath(home+"/work/zeta", 80); got != "~/work/zeta" {
			t.Errorf("home path = %q, want ~/work/zeta", got)
		}
	}
	if got := shortRepoPath("/tmp/repo", 80); got != "/tmp/repo" {
		t.Errorf("short path = %q, want /tmp/repo", got)
	}
	if got := shortRepoPath("/a/b/c/d/e/zeta", 12); !strings.HasSuffix(got, "zeta") || !strings.Contains(got, "…/") {
		t.Errorf("long path = %q, want a shortened tail", got)
	}
}

// TestShortRepoPathPlatforms pins the separator-aware core: Windows
// backslash paths shorten with their own separator and home form, and
// rune counts keep CJK tails intact.
func TestShortRepoPathPlatforms(t *testing.T) {
	if got := shortenRepoPath(`C:\Users\me\work\repo`, `C:\Users\me`, `\`, 8); got != `~\…\repo` {
		t.Errorf("windows home path = %q, want %s", got, `~\…\repo`)
	}
	if got := shortenRepoPath(`C:\a\b\c\d\repo`, "", `\`, 9); got != `C:\…\repo` {
		t.Errorf("windows drive path = %q, want %s", got, `C:\…\repo`)
	}
	if got := shortenRepoPath("/a/中文目录/仓库", "", "/", 8); got != "/…/仓库" {
		t.Errorf("cjk path = %q, want /…/仓库", got)
	}
}

// TestBootDiagnosticsForm wires the plan to the app: the diagnostics surface opens
// on the diagnostics view and never restores the workbench session.
func TestBootDiagnosticsForm(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, map[string]string{"seed.txt": "seed\n"})
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.boot(bootPlan{form: surfaceDiagnostics, path: dir}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	if app.surface != surfaceDiagnostics {
		t.Errorf("surface = %v, want diagnostics", app.surface)
	}
	if title := app.windowOptions().Title; !strings.Contains(title, "Repository Diagnostics") || !strings.Contains(title, dir) {
		t.Errorf("window title = %q, want diagnostics and repository path", title)
	}
	if wt := app.tab(); wt == nil || !sameRepoPath(wt.root, dir) {
		t.Fatalf("the diagnostics boot opened no repository tab")
	} else if wt.viewSel != viewDiagnostics {
		t.Errorf("viewSel = %v, want diagnostics", wt.viewSel)
	}
}

// TestBootDiagnosticsFormStartsTheSweep pins the diagnostics-only window's lazy
// load: the surface has no list column, so it must start the sweep itself
// instead of standing on the placeholder forever.
func TestBootDiagnosticsFormStartsTheSweep(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, map[string]string{"seed.txt": "seed\n"})
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.boot(bootPlan{form: surfaceDiagnostics, path: dir}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1040), float32(760))
	tr.SetDark(true)
	pump(tr, 6)
	waitDiagnostics(t, app.tab())
	if !tr.HasText("Repository Diagnostics") {
		t.Errorf("the diagnostics header vanished after the sweep landed: %v", tr.Texts())
	}
	if out := "../../bin/serow"; os.MkdirAll(out, 0o755) == nil {
		writeShot(t, out+"/diagnostics-form-dark.png", tr)
	}
}

// TestDiagnosticJSON pins the CLI report contract: words for severities and
// the same checks the window shows.
func TestDiagnosticJSON(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, map[string]string{"seed.txt": "seed\n"})
	var buf bytes.Buffer
	if err := writeDiagnosticsJSON(dir, &buf); err != nil {
		t.Fatalf("diagnostics json: %v", err)
	}
	var doc struct {
		Checks []struct {
			ID       string `json:"id"`
			Status   string `json:"status"`
			Findings []struct {
				Severity string `json:"severity"`
				Title    string `json:"title"`
				Action   *struct {
					Kind string `json:"kind"`
				} `json:"action"`
			} `json:"findings"`
		} `json:"checks"`
		Summary *struct {
			StoreBytes int64 `json:"store_bytes"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("decode: %v\n%s", err, buf.String())
	}
	if len(doc.Checks) != 7 {
		t.Fatalf("checks = %d, want the git backend's seven: %s", len(doc.Checks), buf.String())
	}
	seen := map[string]bool{}
	for _, c := range doc.Checks {
		seen[c.ID] = true
		switch c.Status {
		case "ok", "warn", "info":
		default:
			t.Errorf("check %q status = %q, want a word", c.ID, c.Status)
		}
		for _, f := range c.Findings {
			switch f.Severity {
			case "ok", "warn", "info":
			default:
				t.Errorf("check %q finding severity = %q", c.ID, f.Severity)
			}
			if f.Action != nil && f.Action.Kind == "" {
				t.Errorf("check %q carries an action without a kind", c.ID)
			}
		}
	}
	if !seen["largeblobs"] || !seen["lfs"] {
		t.Errorf("the report lacks expected checks: %v", seen)
	}
	if doc.Summary == nil {
		t.Error("the report carries no summary")
	}
}

func TestDiagnosticJSONRejectsNonRepo(t *testing.T) {
	var buf bytes.Buffer
	if err := writeDiagnosticsJSON(t.TempDir(), &buf); err == nil {
		t.Fatalf("a plain directory produced a report: %s", buf.String())
	}
	if buf.Len() != 0 {
		t.Errorf("a failed run wrote %d bytes to the caller", buf.Len())
	}
}
