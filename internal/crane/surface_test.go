package crane

// surface_test.go covers the single-form windows and the doctor CLI face.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestDoctorSurfaceRender paints the doctor-only window and pins the
// absence of the workbench furniture.
func TestDoctorSurfaceRender(t *testing.T) {
	tr, tab, _ := openDoctorFlow(t, doctorWarnReport(), nil, nil)
	app.surface = surfaceDoctor
	waitDoctor(t, tab)
	pump(tr, 6)

	if !tr.HasText("DOCTOR") {
		t.Errorf("the doctor surface lost its header: %v", tr.Texts())
	}
	if !tr.HasText("2 to fix · 2 notices") {
		t.Errorf("the doctor surface lost its summary: %v", tr.Texts())
	}
	if !tr.HasText("Large files in history") {
		t.Errorf("the doctor surface lost its findings: %v", tr.Texts())
	}
	if !tr.HasText("No repository map") {
		t.Errorf("the no-map stage lost its standing placeholder: %v", tr.Texts())
	}
	if _, ok := tr.Find("rail card"); ok {
		t.Errorf("the doctor surface still paints the rail")
	}
	if _, ok := tr.Find("status card"); ok {
		t.Errorf("the doctor surface still paints the status bar")
	}

	out := "../../bin/crane"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{true, false} {
		tr.SetDark(dark)
		pump(tr, 4)
		name := "surface-doctor-light.png"
		if dark {
			name = "surface-doctor-dark.png"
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
	if r, ok := tr.Find("DOCTOR"); !ok || r.X < 64 {
		t.Errorf("the doctor header starts at %v, inside the window controls (left=64)", r.X)
	}
}

// TestDoctorSurfaceMap covers the split face: the bubble map and panel
// fill the window without the rail or status bar.
func TestDoctorSurfaceMap(t *testing.T) {
	tr, tab, _ := openDoctorFlow(t, doctorMapReport(), nil, nil)
	app.surface = surfaceDoctor
	waitDoctor(t, tab)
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
	out := "../../bin/crane"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	writeShot(t, filepath.Join(out, "surface-doctor-map-dark.png"), tr)
}

// TestBootDoctorForm wires the plan to the app: the doctor surface opens
// on the doctor view and never restores the workbench session.
func TestBootDoctorForm(t *testing.T) {
	doctorHasGit(t)
	dir := scratchGitRepo(t, map[string]string{"seed.txt": "seed\n"})
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.boot(bootPlan{form: surfaceDoctor, path: dir}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	if app.surface != surfaceDoctor {
		t.Errorf("surface = %v, want doctor", app.surface)
	}
	if wt := app.tab(); wt == nil || wt.root != dir {
		t.Fatalf("the doctor boot opened no repository tab")
	} else if wt.viewSel != viewDoctor {
		t.Errorf("viewSel = %v, want doctor", wt.viewSel)
	}
}

// TestBootDoctorFormStartsTheSweep pins the doctor-only window's lazy
// load: the surface has no list column, so it must start the sweep itself
// instead of standing on the placeholder forever.
func TestBootDoctorFormStartsTheSweep(t *testing.T) {
	doctorHasGit(t)
	dir := scratchGitRepo(t, map[string]string{"seed.txt": "seed\n"})
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.boot(bootPlan{form: surfaceDoctor, path: dir}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tr := ui.NewTester(app.view, 1040, 760)
	tr.SetDark(true)
	pump(tr, 6)
	waitDoctor(t, app.tab())
	if !tr.HasText("DOCTOR") {
		t.Errorf("the doctor header vanished after the sweep landed: %v", tr.Texts())
	}
	if out := "../../bin/crane"; os.MkdirAll(out, 0o755) == nil {
		writeShot(t, out+"/doctor-form-dark.png", tr)
	}
}

// TestDoctorJSON pins the CLI report contract: words for severities and
// the same checks the window shows.
func TestDoctorJSON(t *testing.T) {
	doctorHasGit(t)
	dir := scratchGitRepo(t, map[string]string{"seed.txt": "seed\n"})
	var buf bytes.Buffer
	if err := writeDoctorJSON(dir, &buf); err != nil {
		t.Fatalf("doctor json: %v", err)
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

func TestDoctorJSONRejectsNonRepo(t *testing.T) {
	var buf bytes.Buffer
	if err := writeDoctorJSON(t.TempDir(), &buf); err == nil {
		t.Fatalf("a plain directory produced a report: %s", buf.String())
	}
	if buf.Len() != 0 {
		t.Errorf("a failed run wrote %d bytes to the caller", buf.Len())
	}
}
