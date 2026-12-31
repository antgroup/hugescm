package term

// history_test.go covers the display readback's replay and its two
// restored start facts.

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

func TestTermRestoreReplaysHistory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	shell, err := exec.LookPath("/bin/sh")
	if err != nil {
		t.Skip("no /bin/sh")
	}
	dir := t.TempDir()
	tv := New(Options{
		Spawn: Spawn{Dir: dir, Shell: shell, Args: []string{"-c", "true"},
			Restore: &History{Cols: 40, Rows: 8, CWD: dir, Text: "saved-one\nsaved-two"}},
		Look:       Look{Shape: vt.CursorShapeBeam, FontPt: 11, LightOpt: true},
		Scrollback: 100,
	})
	defer tv.Close()
	if tv.Surf == nil {
		t.Skip("no surface on this machine")
	}
	tv.RS.Update()
	got := tv.GridText()
	for _, want := range []string{"saved-one", "saved-two", "fresh shell"} {
		if !strings.Contains(got, want) {
			t.Errorf("restored display lacks %q:\n%s", want, got)
		}
	}
	// The capture reads the restored display back.
	h := tv.History()
	if h == nil || !strings.Contains(h.Text, "saved-one") || !strings.Contains(h.Text, "saved-two") {
		t.Errorf("capture = %+v", h)
	}
	if h.Cols != 40 || h.Rows != 8 {
		t.Errorf("capture geometry = %dx%d, want 40x8", h.Cols, h.Rows)
	}
}

func TestRestoreDirAndShell(t *testing.T) {
	dir := t.TempDir()
	if got := restoreDir("/spec", dir); got != dir {
		t.Errorf("restoreDir(saved) = %q, want %q", got, dir)
	}
	if got := restoreDir("/spec", "relative/path"); got != "/spec" {
		t.Errorf("restoreDir(relative) = %q, want the spec", got)
	}
	if got := restoreDir("/spec", filepath.Join(dir, "gone")); got != "/spec" {
		t.Errorf("restoreDir(missing) = %q, want the spec", got)
	}
	shell, err := exec.LookPath("/bin/sh")
	if err != nil {
		t.Skip("no /bin/sh")
	}
	if got := restoreShell("", shell); got != shell {
		t.Errorf("restoreShell(saved) = %q, want %q", got, shell)
	}
	if got := restoreShell("/spec/shell", shell); got != "/spec/shell" {
		t.Errorf("restoreShell(spec) = %q, want the spec", got)
	}
	if got := restoreShell("", filepath.Join(dir, "missing")); got != "" {
		t.Errorf("restoreShell(missing) = %q, want empty", got)
	}
}

// TestTerminalHistoryKeepsSGR pins the color-preserving replay: the saved
// text carries the prompt's SGR, and the restored grid cell still wears it.
func TestTerminalHistoryKeepsSGR(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	shell, err := exec.LookPath("/bin/sh")
	if err != nil {
		t.Skip("no /bin/sh")
	}
	tv := New(Options{
		Spawn:      Spawn{Dir: t.TempDir(), Shell: shell, Args: []string{"-c", "true"}},
		Look:       Look{Shape: vt.CursorShapeBeam, FontPt: 11, LightOpt: true},
		Scrollback: 100,
	})
	defer tv.Close()
	if tv.Surf == nil {
		t.Skip("no surface on this machine")
	}
	tv.Surf.Inject([]byte("\x1b[32mgreen-prompt$ \x1b[0m\r\nplain line\r\n"))
	tv.RS.Update()
	h := tv.History()
	if h == nil || !h.Styled {
		t.Fatalf("history not styled: %+v", h)
	}
	if !strings.Contains(h.Text, "\x1b[") {
		t.Fatalf("history carried no SGR: %q", h.Text)
	}

	next := New(Options{
		Spawn:      Spawn{Dir: t.TempDir(), Shell: shell, Args: []string{"-c", "true"}, Restore: h},
		Look:       Look{Shape: vt.CursorShapeBeam, FontPt: 11, LightOpt: true},
		Scrollback: 100,
	})
	defer next.Close()
	next.RS.Update()
	for line := 0; line < next.RS.Lines(); line++ {
		row := next.RS.Row(line)
		for col := range row {
			if row[col].C != 'g' {
				continue
			}
			if got := string(row[col].C) + string(next.RS.Row(line)[min(col+1, len(row)-1)].C); got != "gr" {
				continue
			}
			fg := row[col].FG
			if fg.Kind() != grid.ColorNamed || fg.Named() != grid.NamedGreen {
				t.Fatalf("restored prompt ink = %+v, want named green", fg)
			}
			return
		}
	}
	t.Fatalf("restored prompt cell never appeared:\n%s", next.GridText())
}
