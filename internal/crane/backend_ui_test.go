package crane

// backend_ui_test.go keeps the backend tests that boot a window.

import (
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/crane/term"
	"github.com/egoist/mygo/ui"
)

// TestSyncReadoutPinsTheScreen drives the git fixture through the view:
// the status bar's arrows speak the landed triple, the picker opens
// with the upstream line and the recent-first ordering, and the
// current branch stays pinned at the top.
func TestSyncReadoutPinsTheScreen(t *testing.T) {
	dir := syncGitRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 12)
	wt := app.tab()
	if wt == nil {
		t.Fatal("no tab")
	}
	if upstream, ahead, behind, ok := wt.branchSync(); !ok || upstream != "origin/main" || ahead != 1 || behind != 1 {
		t.Fatalf("the tab's sync state = %q %d/%d ok=%v", upstream, ahead, behind, ok)
	}
	if !tr.HasText("↑1") || !tr.HasText("↓1") {
		t.Fatalf("the status bar's arrows missing: %v", tr.Texts())
	}

	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("chip click: %v", err)
	}
	pump(tr, 10)
	if !tr.HasText("origin/main") {
		t.Fatalf("the picker's upstream line missing: %v", tr.Texts())
	}
	if !tr.HasText("↑1") || !tr.HasText("↓1") {
		t.Fatalf("the picker's arrows missing: %v", tr.Texts())
	}
	// Recent-first: main (newest) pinned, older (the first commit)
	// after it — the picker's list order is the tab's own.
	wt.mu.Lock()
	order := append([]string(nil), wt.branches...)
	wt.mu.Unlock()
	if len(order) < 2 || order[0] != "main" || order[1] != "older" {
		t.Fatalf("branch order = %v, want main then older", order)
	}
}

// TestDumpSyncReadout renders the two new faces for the eye: the
// status bar's arrows and the picker's upstream line, both themes.
func TestDumpSyncReadout(t *testing.T) {
	dir := syncGitRepo(t)
	out := "../../bin/crane"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{true, false} {
		resetAppState()
		if err := app.openTab(dir); err != nil {
			t.Fatalf("open: %v", err)
		}
		tr := ui.NewTester(app.view, 1100, 720)
		tr.SetDark(dark)
		pump(tr, 12)
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		writeShot(t, out+"/status-sync-"+suffix+".png", tr)
		if err := tr.Click("Current branch main; switch branch"); err != nil {
			t.Fatalf("chip click: %v", err)
		}
		pump(tr, 10)
		writeShot(t, out+"/branch-picker-sync-"+suffix+".png", tr)
	}
}

// writeShot is the dump lane's one shutter.
// shotsEnabled reports whether the tests write PNG evidence. Captures
// are opt-in (CRANE_SHOTS=1), so a run leaves only the frames of the
// batch under test in bin/crane, not the whole tree.
func shotsEnabled() bool { return os.Getenv("CRANE_SHOTS") != "" }

// settleShot lands the frame's animations before the capture: the
// tester's clock stands still between Advance calls, so without this a
// theme flip would leave the PNG on a transition's first frame.
func settleShot(tr *ui.Tester) {
	tr.Advance(500 * time.Millisecond)
	tr.Frame()
}

func writeShot(t *testing.T, path string, tr *ui.Tester) {
	t.Helper()
	if !shotsEnabled() {
		return
	}
	settleShot(tr)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tr.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestPtySpawnSeedsWinsize(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tv := &term.View{}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}
	cmd := exec.Command(shell, "-i")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	if err := tv.Pty.Start(cmd); err != nil {
		t.Fatalf("pty: %v", err)
	}
	defer tv.Pty.Close()
	var got strings.Builder
	stop := make(chan struct{})
	go func() {
		buf := make([]byte, 8192)
		for {
			n, err := tv.Pty.Read(buf)
			if n > 0 {
				got.Write(buf[:n])
			}
			if err != nil {
				close(stop)
				return
			}
		}
	}()
	time.Sleep(500 * time.Millisecond)
	tv.Pty.Write([]byte("\rstty size\r"))
	time.Sleep(400 * time.Millisecond)
	tv.Pty.Write([]byte("exit\r"))
	select {
	case <-stop:
	case <-time.After(2 * time.Second):
	}
	if !strings.Contains(got.String(), "24 80") {
		t.Errorf("the spawn did not seed 80x24: the shell saw %q at rc time — the headless-window race is back", got.String())
	}
}

// syncGitRepo builds a git worktree with an upstream that has drifted
// both ways: main is 1 ahead of origin/main and (after a sibling
// clone's push and a fetch) 1 behind. `older` sits at the first
// commit, so the tip-time ordering has something to order.
func syncGitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	origin := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, dir, "init", "-q", "--bare", "--initial-branch=main", origin)
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(dir+"/a.txt", "a\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRunEnv(t, dir, []string{
		"GIT_AUTHOR_DATE=2023-11-14T22:13:20 +0000",
		"GIT_COMMITTER_DATE=2023-11-14T22:13:20 +0000",
	}, "commit", "-q", "-m", "first")
	gitRun(t, dir, "branch", "older")
	gitRun(t, dir, "remote", "add", "origin", origin)
	gitRun(t, dir, "push", "-q", "-u", "origin", "main")
	// The local side's one commit past the upstream.
	gitRunEnv(t, dir, []string{
		"GIT_AUTHOR_DATE=2023-11-14T22:15:00 +0000",
		"GIT_COMMITTER_DATE=2023-11-14T22:15:00 +0000",
	}, "commit", "-q", "--allow-empty", "-m", "local one")
	// The remote side moves: a sibling clone commits and pushes, the
	// fetch brings origin/main back one commit further in.
	sibling := filepath.Join(t.TempDir(), "sibling")
	gitRun(t, dir, "clone", "-q", origin, sibling)
	gitRun(t, sibling, "config", "user.name", "Other")
	gitRun(t, sibling, "config", "user.email", "other@example.com")
	gitRun(t, sibling, "commit", "-q", "--allow-empty", "-m", "remote one")
	gitRun(t, sibling, "push", "-q", "origin", "main")
	gitRun(t, dir, "fetch", "-q", "origin")
	return dir
}

// gitRunEnv is gitRun with extra environment — the ordered commits
// below need deterministic committer dates (same-second tips made the
// recent-first assertion a coin flip).
func gitRunEnv(t *testing.T, dir string, env []string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// osWriteFile writes one repository file under dir, making parents.
func osWriteFile(dir, name, content string) error {
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
