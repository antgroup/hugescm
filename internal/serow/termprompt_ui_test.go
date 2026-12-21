package serow

// termprompt_ui_test.go covers the terminal's prompt guide, sticky
// command header and command navigation keys over a marker-emitting shell.

import (
	"os/exec"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

const termPromptScript = `printf '%b' '\033]133;A\007$ \033]133;B\007echo first\r\n\033]133;C;cmdline_url=echo%20first\007'; ` +
	`printf 'first out 1\nfirst out 2\n'; printf '%b' '\033]133;D;0\007'; ` +
	`printf '%b' '\033]133;A\007$ \033]133;B\007make check\r\n\033]133;C;cmdline_url=make%20check\007'; ` +
	`i=0; while [ $i -lt 30 ]; do printf 'build line %02d\n' "$i"; i=$((i+1)); done; ` +
	`printf '%b' '\033]133;D;2\007'; sleep 5`

func TestTerminalCommandGuideStickyAndNavigation(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no POSIX sh on this machine")
	}
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	oldArgs, oldProfiles := app.cfg.Terminal.Args, app.cfg.Terminal.Profiles
	t.Cleanup(func() {
		app.cfg.Terminal.Args, app.cfg.Terminal.Profiles = oldArgs, oldProfiles
	})
	app.termShellOverride = "/bin/sh"
	app.cfg.Terminal.Args = []string{"-c", termPromptScript}
	tr, _ := openTermMenuPanel(t, nil, "")
	deadline := time.Now().Add(slowWait(8 * time.Second))
	var tv *term.View
	for time.Now().Before(deadline) {
		pump(tr, 1)
		tv = app.termView
		if tv != nil && tv.Surf != nil && len(tv.Surf.CommandMarks()) >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if tv == nil || tv.Surf == nil || len(tv.Surf.CommandMarks()) < 2 {
		t.Fatalf("terminal markers never landed: view=%v", tv)
	}
	if p := firstTermLeaf(app.termRoot); p != nil {
		app.setTermFocus(p)
	}
	pump(tr, 4)
	if !app.termPaneHasKeys() {
		t.Fatal("the terminal canvas never took the keyboard")
	}

	// Cmd+Shift+Up walks back to the second command's prompt and then the
	// first; Cmd+Shift+Down walks forward and returns to the live bottom.
	tr.Key(ui.Cmd|ui.Shift, ui.KeyUp)
	pump(tr, 4)
	off, _ := tv.Surf.ViewportStripe()
	if off == 0 {
		t.Fatal("previous command did not scroll the viewport")
	}
	rs := tv.RS
	rs.Update()
	if got := rs.RowMeta(0); got.Prompt != grid.SemanticPromptPrompt || got.CommandLine != "make check" || got.ExitCode != 2 {
		t.Fatalf("top prompt after previous = %+v", got)
	}
	if _, ok := rs.CommandAbove(); ok {
		t.Error("sticky header showed while the prompt row is visible at the top")
	}
	tr.Key(ui.Cmd|ui.Shift, ui.KeyUp)
	pump(tr, 4)
	rs.Update()
	if got := rs.RowMeta(0); got.Prompt != grid.SemanticPromptPrompt || got.CommandLine != "echo first" || got.ExitCode != 0 {
		t.Fatalf("first prompt after previous = %+v", got)
	}
	tr.Key(ui.Cmd|ui.Shift, ui.KeyDown)
	pump(tr, 4)
	tr.Key(ui.Cmd|ui.Shift, ui.KeyDown)
	pump(tr, 4)
	off, _ = tv.Surf.ViewportStripe()
	if off != 0 {
		t.Fatalf("next command did not return to the live bottom: offset %d", off)
	}

	// Park the second prompt two rows down so the first command's sticky
	// title sits above it while its guide (failed, red) is on screen.
	marks := tv.Surf.CommandMarks()
	hist := tv.Surf.HistorySize()
	want := max(2-int(marks[1].Line), 0)
	if want > hist {
		want = hist
	}
	tv.Surf.ScrollToOffset(want)
	pump(tr, 4)
	rs.Update()
	if meta, ok := rs.CommandAbove(); !ok || meta.CommandLine != "echo first" {
		t.Fatalf("sticky command = %+v / %v, want echo first", meta, ok)
	}
	if got := rs.RowMeta(2); got.Prompt != grid.SemanticPromptPrompt || got.CommandLine != "make check" || got.ExitCode != 2 {
		t.Fatalf("guide row = %+v, want the failed make check prompt", got)
	}
	writePNG(t, "terminal-command-guide", tr)
	tr.SetDark(true)
	pump(tr, 4)
	writePNG(t, "terminal-command-guide-dark", tr)
	tr.SetDark(false)
	pump(tr, 2)
}
