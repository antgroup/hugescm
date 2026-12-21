package serow

// termhistory_ui_test.go covers the terminal menu's passive
// shell-integration verbs: copy last command/output, the recent command
// picker, explicit rerun, and opening a terminal at an observed recent
// directory (a workbench split or a terminal-form tab).

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/term"
)

// termHistoryScript emits two finished commands (the second failing with
// exit 3) with output, then two OSC 7 directories, and stays alive so
// the pane is usable while the test drives the menu.
func termHistoryScript(dirs ...string) string {
	var b strings.Builder
	b.WriteString(`printf '%b' '\033]133;A\007\033]133;B\007\033]133;C;cmdline_url=echo%20first\007'`)
	b.WriteString(`; printf 'first output\n'`)
	b.WriteString(`; printf '%b' '\033]133;D;0\007'`)
	b.WriteString(`; printf '%b' '\033]133;A\007\033]133;B\007\033]133;C;cmdline_url=echo%20second\007'`)
	b.WriteString(`; printf 'second output\n'`)
	b.WriteString(`; printf '%b' '\033]133;D;3\007'`)
	for _, d := range dirs {
		b.WriteString(`; printf '%b' '\033]7;file://'`)
		b.WriteString(`; printf '%s' '` + d + `'`)
		b.WriteString(`; printf '%b' '\007'`)
	}
	b.WriteString(`; sleep 5`)
	return b.String()
}

// waitTermHistory waits until the pane observed both commands, their
// output and both directories.
func waitTermHistory(t *testing.T, tr *ui.Tester, tv *term.View) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 1)
		caps := tv.ShellCapabilities()
		out, hasOut := tv.LastOutput()
		if len(caps.RecentCommands) >= 2 && len(caps.RecentDirs) >= 2 && hasOut &&
			strings.TrimSpace(out.Text) != "" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	out, _ := tv.LastOutput()
	t.Fatalf("terminal history never arrived: caps=%+v out=%+v", tv.ShellCapabilities(), out)
}

// TestTerminalMenuShellHistory drives the workbench panel's shell-history
// verbs over a marker-emitting shell: copy output, pick a recent
// command, explicit rerun and the recent-directory split.
func TestTerminalMenuShellHistory(t *testing.T) {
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
	dirOne, dirTwo := t.TempDir(), t.TempDir()
	app.termShellOverride = "/bin/sh"
	app.cfg.Terminal.Args = []string{"-c", termHistoryScript(dirOne, dirTwo)}
	tr, _ := openTermMenuPanel(t, nil, "")
	tv := app.focusPaneView()
	if tv == nil {
		t.Fatal("no focused terminal pane")
	}
	waitTermHistory(t, tr, tv)

	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("open terminal menu: %v", err)
	}
	pump(tr, 4)
	for _, label := range []string{
		"Copy last command", "Run last command", "Copy last output",
		"Recent commands", "Recent directories",
	} {
		if !menuShows(tr, label) {
			t.Errorf("terminal menu lost %q: %v", label, tr.Texts())
		}
	}
	if os.MkdirAll("../../bin/serow", 0o755) == nil {
		writeShot(t, "../../bin/serow/terminal-menu-shell-history.png", tr)
	}

	// Copy last output puts the captured second command's output on the
	// clipboard.
	if err := chooseMenu(tr, "Copy last output"); err != nil {
		t.Fatalf("copy last output: %v", err)
	}
	pump(tr, 3)
	if got := tr.Clipboard(); got != "second output\n" {
		if lane := app.clipboardFn(); lane != "second output\n" {
			t.Errorf("copy last output wrote %q (lane %q)", got, lane)
		}
	}

	// The recent-command picker lists newest first, marks the nonzero
	// exit, and copies the picked line.
	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("reopen terminal menu: %v", err)
	}
	pump(tr, 3)
	if err := tr.Hover("Recent commands"); err != nil {
		t.Fatalf("hover recent commands: %v", err)
	}
	pump(tr, 2)
	for _, want := range []string{"echo second", "echo first", "exit 3"} {
		if !menuShows(tr, want) {
			t.Errorf("recent commands submenu lost %q: %v", want, tr.Texts())
		}
	}
	if err := tr.Click("echo first"); err != nil {
		t.Fatalf("pick recent command: %v", err)
	}
	pump(tr, 3)
	if got := tr.Clipboard(); got != "echo first" {
		if lane := app.clipboardFn(); lane != "echo first" {
			t.Errorf("recent command copy wrote %q (lane %q)", got, lane)
		}
	}

	// Explicit rerun writes the last command plus Enter to the pty.
	oldHook := term.HookPtyWrite
	var rerunMu sync.Mutex
	var rerunBuf bytes.Buffer
	term.HookPtyWrite = func(p []byte) {
		rerunMu.Lock()
		rerunBuf.Write(p)
		rerunMu.Unlock()
	}
	t.Cleanup(func() { term.HookPtyWrite = oldHook })
	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("reopen terminal menu for rerun: %v", err)
	}
	pump(tr, 3)
	if err := chooseMenu(tr, "Run last command"); err != nil {
		t.Fatalf("run last command: %v", err)
	}
	pump(tr, 4)
	rerunMu.Lock()
	gotRerun := rerunBuf.String()
	rerunMu.Unlock()
	if !strings.Contains(gotRerun, "echo second\r") {
		t.Errorf("rerun wrote %q, want the last command plus CR", gotRerun)
	}

	// The recent-directory picker splits the open panel at that dir.
	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("reopen terminal menu for dirs: %v", err)
	}
	pump(tr, 3)
	if err := tr.Hover("Recent directories"); err != nil {
		t.Fatalf("hover recent directories: %v", err)
	}
	pump(tr, 2)
	label := compactHomePath(dirTwo)
	if !menuShows(tr, label) {
		t.Fatalf("recent directories submenu lost %q: %v", label, tr.Texts())
	}
	if err := tr.Click(label); err != nil {
		t.Fatalf("pick recent directory: %v", err)
	}
	pump(tr, 8)
	leaves := app.tabTermLeaves()
	if len(leaves) != 2 {
		t.Fatalf("recent-directory split leaves = %d, want 2", len(leaves))
	}
	if leaves[1].tv == nil || leaves[1].tv.StartDir() != dirTwo {
		got := ""
		if leaves[1].tv != nil {
			got = leaves[1].tv.StartDir()
		}
		t.Errorf("new split start dir = %q, want %q", got, dirTwo)
	}
}

// TestTerminalHistoryOpensTabAtRecentDir drives the terminal form's
// recent-directory pick: it opens a new tab started in that directory.
func TestTerminalHistoryOpensTabAtRecentDir(t *testing.T) {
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
	dirOne, dirTwo := t.TempDir(), t.TempDir()
	app.termShellOverride = "/bin/sh"
	app.cfg.Terminal.Args = []string{"-c", termHistoryScript(dirOne, dirTwo)}
	app.surface = surfaceTerminal
	app.surfaceDir = t.TempDir()
	app.termOpen, app.termZoom, app.termCollapsed = true, true, false
	app.termTabSet = []*termTabState{{label: "Terminal 1"}}
	app.termTabActive, app.termTabSeq = 0, 1
	tr := ui.NewTester(app.view, float32(1000), float32(700))
	pump(tr, 8)
	tv := app.termView
	if tv == nil {
		t.Fatal("no terminal view mounted")
	}
	waitTermHistory(t, tr, tv)

	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("open terminal form menu: %v", err)
	}
	pump(tr, 3)
	if err := tr.Hover("Recent directories"); err != nil {
		t.Fatalf("hover recent directories: %v", err)
	}
	pump(tr, 2)
	label := compactHomePath(dirTwo)
	if err := tr.Click(label); err != nil {
		t.Fatalf("pick recent directory: %v", err)
	}
	pump(tr, 8)
	if len(app.termTabSet) != 2 || app.termTabActive != 1 {
		t.Fatalf("tabs = %d active = %d, want the new second tab", len(app.termTabSet), app.termTabActive)
	}
	if app.termView == nil || app.termView.StartDir() != dirTwo {
		got := ""
		if app.termView != nil {
			got = app.termView.StartDir()
		}
		t.Errorf("new tab start dir = %q, want %q", got, dirTwo)
	}
}
