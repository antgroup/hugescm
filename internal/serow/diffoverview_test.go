package serow

// diffoverview_test.go covers the diff overview lane (A1): its column,
// the two change lanes' inks, and scrolling by wheel and slider.

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/views"
)

// tallDiffRepo builds a 300-line file changed every 30 lines: ten hunks
// the viewport cannot show at once, so the overview scrolls.
func tallDiffRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	var b strings.Builder
	b.WriteString("package tall\n\n")
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&b, "func f%d() string { return \"line %d\" }\n", i, i)
	}
	if err := writeWorktreeFile(dir+"/tall.go", b.String()); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "tall")
	body := b.String()
	for i := 30; i <= 300; i += 30 {
		body = strings.Replace(body, fmt.Sprintf("func f%d()", i), fmt.Sprintf("func f%drenamed()", i), 1)
	}
	if err := writeWorktreeFile(dir+"/tall.go", body); err != nil {
		t.Fatal(err)
	}
	return dir
}

// openTallDiff boots the app on the tall fixture and waits for its diff.
func openTallDiff(t *testing.T, dark bool) (*ui.Tester, *workspaceTab) {
	t.Helper()
	resetAppState()
	if err := app.openTab(tallDiffRepo(t)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(dark)
	pump(tr, 10)
	wt := app.tab()
	if wt == nil {
		t.Fatal("no tab")
	}
	wt.selFile, wt.pickedFile = "tall.go", "tall.go"
	app.invalidate()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if wt.diffSeat.State != nil && len(wt.diffSeat.State.Hunks()) >= 10 {
			break
		}
		pump(tr, 3)
	}
	if wt.diffSeat.State == nil || len(wt.diffSeat.State.Hunks()) < 10 {
		t.Fatalf("the tall diff never landed: %v", tr.Texts())
	}
	pump(tr, 4)
	return tr, wt
}

// TestDiffOverviewLanes renders a scrolling diff and reads the overview
// back: the track sits at its width, the removed lane reads red and the
// inserted one green, and the wheel, a slider drag and a press at the
// track's head scroll the viewer without moving its caret.
func TestDiffOverviewLanes(t *testing.T) {
	for _, dark := range []bool{true, false} {
		tr, wt := openTallDiff(t, dark)
		st := wt.diffSeat.State
		r, ok := tr.Find("diff overview")
		if !ok {
			t.Fatalf("dark=%v: the overview never showed: %v", dark, tr.Texts())
		}
		if r.W != views.DiffOverviewW {
			t.Errorf("dark=%v: the overview is %.1f DIPs wide, want %d", dark, r.W, views.DiffOverviewW)
		}
		if r.H <= 0 {
			t.Fatalf("dark=%v: the overview has no height", dark)
		}
		if st.ViewportHeight() >= st.LineTop(editor.DiffNew, st.New.LineCount()) {
			t.Fatalf("dark=%v: the fixture fits the viewport, nothing to scroll", dark)
		}
		// Below the resting slider, both lanes must carry their ink: red
		// in the removed lane and green in the inserted one.
		img := tr.Image()
		remX := int(r.X) + 7
		insX := int(r.X) + 22
		y0 := int(r.Y + r.H*0.5)
		y1 := int(r.Y+r.H) - 2
		removed, inserted := false, false
		for y := y0; y <= y1; y++ {
			if c := img.RGBAAt(remX, y); int(c.R) > int(c.G)+12 && int(c.R) > int(c.B)+12 {
				removed = true
			}
			if c := img.RGBAAt(insX, y); int(c.G) > int(c.R)+12 && int(c.G) > int(c.B)+12 {
				inserted = true
			}
		}
		if !removed {
			t.Errorf("dark=%v: the removed lane carries no red mark", dark)
		}
		if !inserted {
			t.Errorf("dark=%v: the inserted lane carries no green mark", dark)
		}

		caret := st.Cursor()
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		// The wheel over the lane scrolls the viewer.
		tr.Scroll(ui.Point{X: cx, Y: cy}, 0, 300)
		pump(tr, 3)
		if st.ScrollY() <= 0 {
			t.Fatalf("dark=%v: the wheel over the overview did not scroll (%.1f)", dark, st.ScrollY())
		}
		// A slider drag scrolls it further down.
		tr.Press(ui.Point{X: cx, Y: cy}, 0)
		pump(tr, 2)
		tr.MoveTo(ui.Point{X: cx, Y: r.Y + r.H - 10})
		pump(tr, 2)
		tr.Release(ui.Point{X: cx, Y: r.Y + r.H - 10})
		pump(tr, 3)
		if dragged := st.ScrollY(); dragged <= 0 {
			t.Errorf("dark=%v: the slider drag never scrolled", dark)
		}
		// A press at the track's head returns to the top.
		tr.Press(ui.Point{X: cx, Y: r.Y + 2}, 0)
		pump(tr, 2)
		tr.Release(ui.Point{X: cx, Y: r.Y + 2})
		pump(tr, 3)
		if got := st.ScrollY(); got != 0 {
			t.Errorf("dark=%v: a press at the head left scrollY %.1f, want 0", dark, got)
		}
		if got := st.Cursor(); got != caret {
			t.Errorf("dark=%v: the overview moved the caret from %d to %d", dark, caret, got)
		}
	}
}

// openShortDiff boots a worktree diff that fits the viewport: one small
// change near the top, nothing to scroll.
func openShortDiff(t *testing.T, dark bool) (*ui.Tester, *workspaceTab) {
	t.Helper()
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{"short.go": "package short\n\nfunc a() {}\n"})
	if err := writeWorktreeFile(dir+"/short.go", "package short\n\nfunc b() {}\n"); err != nil {
		t.Fatal(err)
	}
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(dark)
	pump(tr, 10)
	wt := app.tab()
	if wt == nil {
		t.Fatal("no tab")
	}
	wt.selFile, wt.pickedFile = "short.go", "short.go"
	app.invalidate()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if wt.diffSeat.State != nil && len(wt.diffSeat.State.Hunks()) > 0 {
			break
		}
		pump(tr, 3)
	}
	if wt.diffSeat.State == nil || len(wt.diffSeat.State.Hunks()) == 0 {
		t.Fatalf("the short diff never landed: %v", tr.Texts())
	}
	pump(tr, 4)
	return tr, wt
}

// TestDiffOverviewHidesTheIdleSlider pins the overview's slider to the
// scrollable case: a diff that fits paints its marks on the bare track,
// not under a full-height thumb that has nothing to move.
func TestDiffOverviewHidesTheIdleSlider(t *testing.T) {
	for _, dark := range []bool{true, false} {
		tr, wt := openShortDiff(t, dark)
		st := wt.diffSeat.State
		if st.ViewportHeight() < st.LineTop(editor.DiffNew, st.New.LineCount()) {
			t.Fatalf("dark=%v: the fixture scrolls, so it cannot pin the idle slider", dark)
		}
		r, ok := tr.Find("diff overview")
		if !ok {
			t.Fatalf("dark=%v: the overview never showed: %v", dark, tr.Texts())
		}
		// The change sits at the top; the lane's lower half carries no
		// mark, so only the thumb could tint it.
		tk := tokens(dark)
		x, y := int(r.X)+7, int(r.Y+r.H*0.75)
		if got := tr.Image().RGBAAt(x, y); !pxIs(got, tk.DiffOverviewBg) {
			t.Errorf("dark=%v: the idle lane reads %v at (%d,%d), want the track %v — an unscrollable thumb washed the marks",
				dark, got, x, y, tk.DiffOverviewBg)
		}
	}
}

// TestDiffOverviewPNGCaptures writes the overview on both appearances to
// bin/serow for the lead's pixel read.
func TestDiffOverviewPNGCaptures(t *testing.T) {
	out := "../../bin/serow"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{true, false} {
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		tr, _ := openTallDiff(t, dark)
		writeShot(t, out+"/diff-overview-"+suffix+".png", tr)
	}
}
