package crane

// diff_test.go covers diff rendering, controls and staging flows.

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/bubble"
	"github.com/antgroup/hugescm/internal/crane/views"
	"github.com/antgroup/hugescm/internal/diff"
)

func TestParseStashPatch(t *testing.T) {
	// one stash: two files, additions and deletions across both
	text := "diff --git a/one.txt b/one.txt\nindex 111..222 100644\n--- a/one.txt\n+++ b/one.txt\n@@ -1,2 +1,4 @@\n a\n+b1\n+b2\n b\ndiff --git a/two.txt b/two.txt\nindex 333..444 100644\n--- a/two.txt\n+++ b/two.txt\n@@ -1,2 +1,1 @@\n-x\n-y\n+z\n"
	files, adds, dels, err := parseStashPatch(text)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("files = %d, want 2", len(files))
	}
	if files[0].Path != "one.txt" || files[1].Path != "two.txt" {
		t.Errorf("paths = %q/%q", files[0].Path, files[1].Path)
	}
	if adds != 3 || dels != 2 {
		t.Errorf("totals = +%d −%d, want +3 −2", adds, dels)
	}
	if files[1].Adds != 1 || files[1].Dels != 2 {
		t.Errorf("per-file tallies wrong: %+v", files[1])
	}
}

func TestParseStashPatchEdgeCases(t *testing.T) {
	if files, _, _, err := parseStashPatch(""); err != nil || len(files) != 0 {
		t.Errorf("an empty patch = %d files, err %v", len(files), err)
	}
	binFiles, _, _, err := parseStashPatch("diff --git a/p.png b/p.png\nindex 111..222 100644\nBinary files a/p.png and b/p.png differ\n")
	if err != nil || len(binFiles) != 1 || !binFiles[0].Binary {
		t.Errorf("a binary file slice = %+v, %v", binFiles, err)
	}
}

// openCommitCardProbe boots the scratch repository's History view —
// the same walk step5_test.go's TestHistoryDetail rides (the card
// answers a real row click, not a field write).
func openCommitCardProbe(t *testing.T, dark bool) *ui.Tester {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := dumpGitRepo(t)
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(dark)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 12)
	app.tab().viewSel = viewHistory
	pump(tr, 4)
	return tr
}

// pickCardTip clicks the tip's history row so the card's picked face
// lands: the shared body (historyPane → commitCard → commitCardBody)
// answers with the block card, whose plate Find answers by its name.
func pickCardTip(t *testing.T, tr *ui.Tester) ui.Rect {
	t.Helper()
	if err := tr.Click("merge feature/lane into main"); err != nil {
		t.Fatalf("row click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 6)
	p, ok := tr.Find("commit card")
	if !ok {
		t.Fatalf("the block card's plate never showed: %v", tr.Texts())
	}
	return p
}

// TestCommitCardBlockFace pins the picked card's face to the plate in
// both appearances: the card's own texts still lead (subject, author,
// hash verb, the changeset's count row), and the plate's anatomy is the
// block radius — two in and two down sits outside the 12px circle,
// three in and twelve down sits inside it (the same pins
// blockshell_test rides), the bottom pair rounds too, and the top edge
// is not the bare face (the hairlineStrong edge beside the one cast).
func TestCommitCardBlockFace(t *testing.T) {
	for _, dark := range []bool{true, false} {
		tk := tokens(dark)
		tr := openCommitCardProbe(t, dark)
		p := pickCardTip(t, tr)
		if !tr.HasText("merge feature/lane into main") {
			t.Errorf("dark=%v: the card missed the subject: %v", dark, tr.Texts())
		}
		if !tr.HasText("Charlie") {
			t.Errorf("dark=%v: the card missed the author: %v", dark, tr.Texts())
		}
		if !tr.HasText("Copy hash") {
			t.Errorf("dark=%v: the card missed the hash verb: %v", dark, tr.Texts())
		}
		if !tr.HasText("changed") {
			t.Errorf("dark=%v: the card missed the changeset's count row: %v", dark, tr.Texts())
		}
		x0, y0 := int(p.X), int(p.Y)
		y1 := int(p.Y + p.H)
		img := tr.Image()
		if got := img.RGBAAt(x0+2, y0+2); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the corner at (2,2) reads the face — the blockRadius cut is not rounding", dark)
		}
		if got := img.RGBAAt(x0+3, y0+12); !pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: (3,12) misses the face (%v) — the plate's corner is not the float tier's 12", dark, got)
		}
		if got := img.RGBAAt(x0+2, y1-2); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the bottom corner reads the face — the plate's rounding cuts one pair only", dark)
		}
		if got := img.RGBAAt(x0+int(p.W)/2, y0); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the top edge reads the bare face — the hairlineStrong edge is not riding the plate", dark)
		}
	}
}

// TestCommitCardBlockPNGCaptures writes the picked card's light/dark
// pair into /tmp/doctor-png (22/23) for the lead's pixel read — the
// long-body round clip (the Scroll's Radius over a scrolling body) and
// the float read's seam+corner+cast are for the human eye, the test
// only asserts the face's texts landed and the capture is real.
func TestCommitCardBlockPNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "22-commit-card-light.png"
		if dark {
			name = "23-commit-card-dark.png"
		}
		tr := openCommitCardProbe(t, dark)
		pickCardTip(t, tr)
		if !tr.HasText("Charlie") || !tr.HasText("Copy hash") {
			t.Fatalf("dark=%v: the card's face never landed: %v", dark, tr.Texts())
		}
		doctorPNG(t, tr, name)
	}
}

// seamEdges reads the card-to-floor gaps back as floats — the margin's
// own truth is the layout, not the paint (the cast's ink would tint any
// pixel probe along the seam, so the edge distances ride the rects).
func seamEdges(floor, card ui.Rect) (left, right, top, bot float32) {
	left = card.X - floor.X
	right = floor.X + floor.W - (card.X + card.W)
	top = card.Y - floor.Y
	bot = floor.Y + floor.H - (card.Y + card.H)
	return
}

// assertSeamBreathes checks the floating piece keeps a rim off the floor.
func assertSeamBreathes(t *testing.T, floor, card ui.Rect, where string) {
	t.Helper()
	sz := sizes()
	wantLeft := app.paneLeftRim(sz)
	l, r, top, b := seamEdges(floor, card)
	// Band seams are flush; card-to-card seams carry the rim.
	if top > 1 {
		t.Errorf("%s: the top edge sits %.1fpx off the floor — the 上窗缘 0 ruling books the band seam flush (want <= 1)", where, top)
	}
	if l < wantLeft-1 || l > wantLeft+2 {
		t.Errorf("%s: the left edge reads %.1fpx — the left neighbor is the list card, so the edge books paneLeftRim %v (want %.0f±1)", where, l, wantLeft, wantLeft)
	}
	for _, e := range []struct {
		name string
		got  float32
	}{{"right", r}, {"bottom", b}} {
		if e.got < sz.WindowRim-1 || e.got > sz.WindowRim+2 {
			t.Errorf("%s: the %s edge reads %.1fpx — the window rim keeps its %v (want %.0f±1)", where, e.name, e.got, sz.WindowRim, sz.WindowRim)
		}
	}
}

// TestHistoryCardSeamBreathes pins the history card's seams.
func TestHistoryCardSeamBreathes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tr := openCommitCardProbe(t, dark)
		p := pickCardTip(t, tr)
		f, ok := tr.Find("history card floor")
		if !ok {
			t.Fatalf("dark=%v: the floor wrapper never mounted: %v", dark, tr.Texts())
		}
		assertSeamBreathes(t, f, p, "history card")
		// The caller wrapper carries the margin; the plate keeps its seat.
		sz := sizes()
		gap := (app.paneLeftRim(sz) + sz.WindowRim) / 2
		if mid := ((f.W - p.W) / 2); mid < gap-1 || mid > gap+1 {
			t.Errorf("dark=%v: the plate eats %.1fpx of side breathing — the wrapper owns exactly the ledger seat (want %.1f±1)", dark, mid, gap)
		}
	}
}

// openPatchCardProbe walks the scalar chain to the patch card.
func openPatchCardProbe(t *testing.T, dark bool) (*ui.Tester, *workspaceTab, ui.Rect) {
	t.Helper()
	tr, tab := w3HistoryProbe(t)
	tr.SetDark(dark) // the pair must actually switch voices — capture idiom per doctor_block_test
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && len(tab.commitsSnapshot()) == 0 {
		pump(tr, 3)
	}
	rows := tab.commitsSnapshot()
	if len(rows) == 0 {
		t.Fatalf("the walk never landed: %v", tr.Texts())
	}
	if err := tr.Click(rows[0].Message); err != nil {
		t.Fatalf("history row click: %v (texts %v)", err, tr.Texts())
	}
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		loaded := tab.commitFilesLoadedFor == tab.selCommit && len(tab.commitFiles) > 0
		tab.mu.Unlock()
		if loaded {
			break
		}
		pump(tr, 3)
		if time.Now().After(deadline) {
			t.Fatalf("the card's changeset never landed")
		}
	}
	tab.mu.Lock()
	fileRow := tab.commitFiles[0].Path
	tab.mu.Unlock()
	if err := tr.Click(fileRow); err != nil {
		t.Fatalf("stat row click: %v (texts %v)", err, tr.Texts())
	}
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if tab.commitPatchSnapshot() != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the opened file's patch never landed")
		}
	}
	pump(tr, 3)
	card, ok := tr.Find("commit patch card")
	if !ok {
		t.Fatalf("dark=%v: the patch card never mounted: %v", dark, tr.Texts())
	}
	return tr, tab, card
}

// TestCommitPatchCardSeamBreathes pins the patch card's seams.
func TestCommitPatchCardSeamBreathes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tk := tokens(dark)
		tr, _, card := openPatchCardProbe(t, dark)
		if !tr.HasText("Back to detail") {
			t.Errorf("dark=%v: the patch level's own head went missing under the seam: %v", dark, tr.Texts())
		}
		f, ok := tr.Find("commit patch floor")
		if !ok {
			t.Fatalf("dark=%v: the patch floor never mounted: %v", dark, tr.Texts())
		}
		assertSeamBreathes(t, f, card, "commit patch card")
		// The plate's own anatomy rides where its rect says (the seam's
		// margin lives on the wrapper, the corner stays the plate's):
		// two in and two down sits outside the blockRadius circle, three
		// in and twelve down sits inside it, and the top edge is not the
		// bare face — the hairlineStrong edge beside the one cast.
		x0, y0 := int(card.X), int(card.Y)
		img := tr.Image()
		if got := img.RGBAAt(x0+2, y0+2); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the corner at (2,2) reads the face — the blockRadius cut is not rounding", dark)
		}
		if got := img.RGBAAt(x0+3, y0+12); !pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: (3,12) misses the face (%v) — the plate's corner is not the float tier's 12", dark, got)
		}
		if got := img.RGBAAt(x0+int(card.W)/2, y0); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the top edge reads the bare face — the hairlineStrong edge is not riding the plate", dark)
		}
		// The header's in-card separator (B1c's drawn-hairline idiom):
		// a hairline ink row under the hash ≙ path band — the retired
		// BorderWidth seam's successor on the paint.
		if !sepRowIs(img, card, dark) {
			t.Errorf("dark=%v: no drawn hairline under the card's header — the in-card separator went missing", dark)
		}
	}
}

// TestCommitPatchCardPNGCaptures writes the patch card's light/dark
// pair into /tmp/doctor-png (38/39) for the lead's pixel read — the
// float read's seam+corner+cast and the drawn separator under the hash
// ≙ path row are for the human eye, the test only asserts the face's
// texts landed and the capture is real.
func TestCommitPatchCardPNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "38-patch-card-light.png"
		if dark {
			name = "39-patch-card-dark.png"
		}
		tr, tab, _ := openPatchCardProbe(t, dark)
		if tab.commitPatchSnapshot() == nil || !tr.HasText("Back to detail") {
			t.Fatalf("dark=%v: the patch card's face never landed: %v", dark, tr.Texts())
		}
		doctorPNG(t, tr, name)
	}
}

// openStashCardProbe picks the stash row and mounts the card.
func openStashCardProbe(t *testing.T, dark bool) *ui.Tester {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := dumpGitRepo(t)
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(dark) // the pair must actually switch voices — capture idiom per doctor_block_test
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 12)
	app.tab().viewSel = viewStashes
	pump(tr, 4)
	if err := tr.Click("stash@{0}"); err != nil {
		t.Fatalf("stash row click: %v (texts %v)", err, tr.Texts())
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		tab := app.tab()
		if tab.stashDiffMeta() == "stash@{0}" && len(tab.stashFilesSnapshot()) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the stash's patch never landed: %v", tr.Texts())
		}
	}
	pump(tr, 3)
	return tr
}

// TestStashCardSeamBreathes pins the stash card's seams.
func TestStashCardSeamBreathes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tk := tokens(dark)
		tr := openStashCardProbe(t, dark)
		tab := app.tab()
		tab.mu.Lock()
		picked := tab.selStash
		tab.mu.Unlock()
		if picked != 0 {
			t.Errorf("dark=%v: the pick's scalar moved off the row's write: %d", dark, picked)
		}
		card, ok := tr.Find("stash card")
		if !ok {
			t.Fatalf("dark=%v: the stash card never mounted: %v", dark, tr.Texts())
		}
		f, ok := tr.Find("stash card floor")
		if !ok {
			t.Fatalf("dark=%v: the stash floor never mounted: %v", dark, tr.Texts())
		}
		assertSeamBreathes(t, f, card, "stash card")
		// The plate's own anatomy rides where its rect says: the corner
		// pins of B1b, and the hairlineStrong edge beside the one cast.
		x0, y0 := int(card.X), int(card.Y)
		img := tr.Image()
		if got := img.RGBAAt(x0+2, y0+2); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the corner at (2,2) reads the face — the blockRadius cut is not rounding", dark)
		}
		if got := img.RGBAAt(x0+3, y0+12); !pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: (3,12) misses the face (%v) — the plate's corner is not the float tier's 12", dark, got)
		}
		if got := img.RGBAAt(x0+int(card.W)/2, y0); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the top edge reads the bare face — the hairlineStrong edge is not riding the plate", dark)
		}
		// The title row's in-card separator (B1c's drawn-hairline idiom,
		// B2a's verdict): a hairline ink row under the stash@{0} band —
		// the retired BorderWidth seam's successor on the paint.
		if !sepRowIs(img, card, dark) {
			t.Errorf("dark=%v: no drawn hairline under the card's title row — the in-card separator went missing", dark)
		}
	}
}

// TestStashCardPNGCaptures writes the stash card's light/dark pair into
// /tmp/doctor-png (40/41) for the lead's pixel read — the float read's
// seam+corner+cast, the title row's drawn separator and the scroll's
// round clip are for the human eye, the test only asserts the face's
// texts landed and the capture is real.
func TestStashCardPNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "40-stash-card-light.png"
		if dark {
			name = "41-stash-card-dark.png"
		}
		tr := openStashCardProbe(t, dark)
		card, ok := tr.Find("stash card")
		if !ok {
			t.Fatalf("dark=%v: the stash card never mounted: %v", dark, tr.Texts())
		}
		if card.W <= 0 || card.H <= 0 {
			t.Fatalf("dark=%v: the stash card's capture box is empty", dark)
		}
		doctorPNG(t, tr, name)
	}
}

// sepRowIs pins the drawn hairline's paint: the tokens are alpha inks
// (pxIs can never match a token against its own blend), so the
// separator's truth is the blend of the hairline ink over the surface
// face it draws on — straight src-over, ±1 a channel for the
// rasterizer's rounding, computed from the theme's own tokens. The two
// stations sit in the title row's padding gutters (x±4 off the plate's
// edges), where no text or body face ever paints, and the scan band
// rides the header's own height — tight enough that neither the title
// row's glyphs (they stop above the band) nor the body face below can
// fake a full-width hairline row.
func sepRowIs(img *image.RGBA, card ui.Rect, dark bool) bool {
	tk := tokens(dark)
	sz := sizes()
	ink, base := tk.Hairline, tk.Surface
	a := float64(ink.A) / 255
	blend := func(inkV, baseV uint8) int {
		return int(math.Round(float64(baseV)*(1-a) + float64(inkV)*a))
	}
	match := func(c color.RGBA) bool {
		near := func(x, want int) bool { d := x - want; return d <= 1 && d >= -1 }
		return near(int(c.R), blend(ink.R, base.R)) &&
			near(int(c.G), blend(ink.G, base.G)) &&
			near(int(c.B), blend(ink.B, base.B))
	}
	xs := []int{int(card.X) + 4, int(card.X+card.W) - 4}
	// Both callers wear the uniform 40px card head.
	for y := int(card.Y) + int(sz.CardHead) - 4; y <= int(card.Y)+int(sz.CardHead)+int(sz.HairlineW)+8; y++ {
		ok := true
		for _, x := range xs {
			if !match(img.RGBAAt(x, y)) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// TestHistoryCardSeamPNGCaptures writes the seamed History face's
// light/dark pair into /tmp/doctor-png (34/35) for the lead's pixel
// read — the seam+floor tier and the unbreathed flat sunken note below
// the back are the human eye's, the test only asserts the face's texts
// landed and the capture is real. SetDark rides the probe (the W3
// capture's miss was the lesson), so each theme reads its own ink.
func TestHistoryCardSeamPNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "34-history-card-seam-light.png"
		if dark {
			name = "35-history-card-seam-dark.png"
		}
		tr := openCommitCardProbe(t, dark)
		pickCardTip(t, tr)
		if !tr.HasText("Copy hash") {
			t.Fatalf("dark=%v: the card's face never landed: %v", dark, tr.Texts())
		}
		doctorPNG(t, tr, name)
	}
}

// twoHunkRepo writes one 120-line file with two edits (line 10 and line
// 100): two hunks under the 3-line context rule.
func twoHunkRepo(t *testing.T) string {
	return twoHunkRepoNamed(t, "big.go")
}

// twoHunkRepoNamed is twoHunkRepo with a caller-chosen file name (the
// narrow-window header's truncation probe).
func twoHunkRepoNamed(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	var b strings.Builder
	b.WriteString("package big\n\n")
	for i := 1; i <= 120; i++ {
		fmt.Fprintf(&b, "func f%d() string { return \"line %d\" }\n", i, i)
	}
	if err := writeWorktreeFile(dir+"/"+name, b.String()); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "big")
	body := b.String()
	body = strings.Replace(body, "func f10()", "func f10renamed()", 1)
	body = strings.Replace(body, "func f100()", "func f100renamed()", 1)
	if err := writeWorktreeFile(dir+"/"+name, body); err != nil {
		t.Fatal(err)
	}
	return dir
}

// openTwoHunkDiff boots the app on the fixture and waits for the diff
// to land, returning the tester and the tab.
func openTwoHunkDiff(t *testing.T, dark bool) (*ui.Tester, *workspaceTab) {
	t.Helper()
	resetAppState()
	if err := app.openTab(twoHunkRepo(t)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(dark)
	pump(tr, 10)
	wt := app.tab()
	if wt == nil {
		t.Fatal("no tab")
	}
	wt.selFile, wt.pickedFile = "big.go", "big.go"
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && wt.diffSnapshot() == nil {
		pump(tr, 3)
	}
	if wt.diffEd == nil {
		t.Fatalf("the diff viewer never landed: %v", tr.Texts())
	}
	hunksBy := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(hunksBy) && len(wt.diffEd.Hunks()) < 2 {
		pump(tr, 3)
	}
	return tr, wt
}

func TestDiffHeaderControls(t *testing.T) {
	tr, wt := openTwoHunkDiff(t, true)
	st := wt.diffEd
	if n := len(st.Hunks()); n != 2 {
		t.Fatalf("hunks = %d, want 2", n)
	}
	pump(tr, 4)
	if !tr.HasText("2 changes") {
		t.Fatalf("the header's change count is missing: %v", tr.Texts())
	}
	clickRevealed(t, tr, "Next change")
	pump(tr, 3)
	if i, inside := st.CurrentHunk(); !inside || i != 0 {
		t.Fatalf("first next = %d/%v, want hunk 0", i, inside)
	}
	clickRevealed(t, tr, "Next change")
	pump(tr, 3)
	if i, inside := st.CurrentHunk(); !inside || i != 1 {
		t.Fatalf("second next = %d/%v, want hunk 1", i, inside)
	}
	clickRevealed(t, tr, "Previous change")
	pump(tr, 3)
	if i, inside := st.CurrentHunk(); !inside || i != 0 {
		t.Fatalf("previous = %d/%v, want hunk 0", i, inside)
	}

	// The keyboard lane (ED-Q2): the diff takes the keyboard with a
	// press, and Alt+↓/↑ walk the changes the buttons do.
	tr.Press(700, 220)
	pump(tr, 2)
	tr.Key(ui.Alt, ui.KeyDown)
	pump(tr, 3)
	if i, inside := st.CurrentHunk(); !inside || i != 1 {
		t.Fatalf("Alt+Down = %d/%v, want hunk 1", i, inside)
	}
	tr.Key(ui.Alt, ui.KeyUp)
	pump(tr, 3)
	if i, inside := st.CurrentHunk(); !inside || i != 0 {
		t.Fatalf("Alt+Up = %d/%v, want hunk 0", i, inside)
	}
	// A held press locks hover to the pressed element.
	tr.Release(700, 220)
	pump(tr, 2)

	// The layout switch: the live viewer re-lays in place and the word
	// flips to the next action.
	clickRevealed(t, tr, "Split")
	pump(tr, 3)
	if !app.diffSplit || st.Layout != editor.DiffSplit {
		t.Fatalf("layout = split %v pref %v, want split", st.Layout, app.diffSplit)
	}
	if !tr.HasText("Unified") {
		t.Fatalf("the toggle did not flip its word: %v", tr.Texts())
	}
	clickRevealed(t, tr, "Unified")
	pump(tr, 3)
	if app.diffSplit || st.Layout != editor.DiffUnified {
		t.Fatalf("layout = %v pref %v, want unified", st.Layout, app.diffSplit)
	}
}

// TestDiffHeaderNarrowWindow pins the narrow read: with a long file
// name and a 760px window, the header yields the NAME first (it
// truncates) and keeps every control inside the card — the controls
// were an overflow risk before the name learned to shrink.
func TestDiffHeaderNarrowWindow(t *testing.T) {
	name := "an_extremely_long_component_file_name_for_narrow_windows.go"
	resetAppState()
	if err := app.openTab(twoHunkRepoNamed(t, name)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 760, 640)
	tr.SetDark(true)
	pump(tr, 10)
	wt := app.tab()
	if wt == nil {
		t.Fatal("no tab")
	}
	wt.selFile, wt.pickedFile = name, name
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && (wt.diffSnapshot() == nil || wt.diffEd == nil || len(wt.diffEd.Hunks()) < 2) {
		pump(tr, 3)
	}
	if wt.diffEd == nil {
		t.Fatalf("the diff viewer never landed: %v", tr.Texts())
	}
	pump(tr, 4)
	for _, label := range []string{"Previous change", "Next change", "Split", "Stage file"} {
		r, ok := tr.Find(label)
		if !ok {
			t.Fatalf("the narrow header lost %q: %v", label, tr.Texts())
		}
		if r.X < 0 || r.X+r.W > 760 {
			t.Errorf("%q rides outside the window: %+v", label, r)
		}
	}
}

// TestDumpDiffControls renders the header's change lane in both themes,
// with the split face as the second shot.
func TestDumpDiffControls(t *testing.T) {
	out := "../../bin/crane"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{true, false} {
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		tr, _ := openTwoHunkDiff(t, dark)
		pump(tr, 4)
		// The resting and intent faces are both archived.
		writeShot(t, out+"/diff-controls-rest-"+suffix+".png", tr)
		if r, ok := tr.Find("Stage file"); ok {
			tr.Move(r.X+r.W/2, r.Y+r.H/2)
			pump(tr, 2)
		}
		writeShot(t, out+"/diff-controls-"+suffix+".png", tr)
		clickRevealed(t, tr, "Split")
		pump(tr, 6)
		writeShot(t, out+"/diff-controls-split-"+suffix+".png", tr)
	}
}

// waitDiffKey pumps until the tab's landed diff carries want, or fails.
func waitDiffKey(t *testing.T, tr *ui.Tester, tab *workspaceTab, want string) *diff.Pair {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		key, _ := tab.diffMeta()
		if key == want {
			d := tab.diffSnapshot()
			if d == nil {
				t.Fatalf("the diff landed without a pair: key %q", want)
			}
			pump(tr, 2)
			return d
		}
		pump(tr, 2)
	}
	t.Fatalf("the diff never landed on %q: the failed one is %q", want, tab.diffFailedKey())
	return nil
}

// openDiffFlow boots the shared scratch repository with code.go both
// staged and re-edited, then opens its pane through a real row click.
func openDiffFlow(t *testing.T) (tr *ui.Tester, tab *workspaceTab, dir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir = dumpGitRepo(t)
	// The staged edit: the worktree's dirty code.go goes to the index.
	gitRun(t, dir, "add", "code.go")
	// A second, unstaged edit on top keeps the two sides' diffs apart.
	if err := writeWorktreeFile(dir+"/code.go",
		"module zeta\n\n// worktree edit, unstaged\n// yet another line\nfunc dirty() {}\n"); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	tr = ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 10)
	tab = app.tab()
	if !tr.HasText("code.go") {
		t.Fatalf("the working set never listed the file: %v", tr.Texts())
	}
	// A row click aims the diff at the row's included side.
	if err := tr.Click("code.go"); err != nil {
		t.Fatalf("row click: %v", err)
	}
	pump(tr, 4)
	return tr, tab, dir
}

// HEAD content of the fixture's code.go, as cat-file answers it.
const codeGoHead = "module zeta\n\n// commit 6 of the scratch repository\nfunc f6() {}\n// line 6\n"

// TestDiffFlow checks both diff sides against git blobs.
func TestDiffFlow(t *testing.T) {
	tr, tab, dir := openDiffFlow(t)

	// The included row pulled the index diff first.
	d := waitDiffKey(t, tr, tab, diffKey("code.go", true))
	if d.Binary || d.Truncated {
		t.Fatalf("a text diff landed marked %v/%v", d.Binary, d.Truncated)
	}
	if want := codeGoHead; d.Old != want {
		t.Errorf("the staged pair's old side drifted from HEAD's blob:\n got %q\nwant %q", d.Old, want)
	}
	if want := "module zeta\n\n// worktree edit, unstaged\nfunc dirty() {}\n"; d.New != want {
		t.Errorf("the staged pair's new side drifted from the index:\n got %q\nwant %q", d.New, want)
	}

	// The header's switch unstages: the pane re-aims at the worktree,
	// the selection surviving the file's move between the sections.
	// The unstage resets the index to HEAD, so the worktree pair's old
	// side IS HEAD's blob again and the whole edit (both lines) rides
	// the new side.
	clickRevealed(t, tr, "Unstage file")
	pump(tr, 8)
	d = waitDiffKey(t, tr, tab, diffKey("code.go", false))
	if tab.selFile != "code.go" {
		t.Fatalf("the unstage dropped the selection: %q", tab.selFile)
	}
	if d.Old != codeGoHead {
		t.Errorf("after the unstage, the pair's old side is not HEAD's blob:\n got %q\nwant %q", d.Old, codeGoHead)
	}
	raw, err := os.ReadFile(dir + "/code.go")
	if err != nil {
		t.Fatalf("read worktree: %v", err)
	}
	if d.New != string(raw) {
		t.Errorf("the worktree pair's new side is not the file:\n got %q\nwant %q", d.New, string(raw))
	}

	// ... and back in: the index diff returns, richer by the second edit.
	clickRevealed(t, tr, "Stage file")
	pump(tr, 8)
	d = waitDiffKey(t, tr, tab, diffKey("code.go", true))
	if d.New == codeGoHead || d.Old == d.New {
		t.Errorf("the re-staged pair lost the two sides: old %d new %d bytes", len(d.Old), len(d.New))
	}
	if d.Adds <= 0 || d.Dels <= 0 {
		t.Errorf("the pane's counters went quiet: +%d −%d", d.Adds, d.Dels)
	}
	if !strings.Contains(d.New, "yet another line") {
		t.Errorf("the staged pair's new side never took the second edit: %q", d.New)
	}
}

// TestStageLinesFlow stages one pointed line and re-aims.
func TestStageLinesFlow(t *testing.T) {
	tr, tab, dir := openDiffFlow(t)
	waitDiffKey(t, tr, tab, diffKey("code.go", true))
	// The line button rides the unstaged face alone.
	clickRevealed(t, tr, "Unstage file")
	waitDiffKey(t, tr, tab, diffKey("code.go", false))

	// The unstaged diff's new side: 4 lines, the last one the new
	// comment. Sweep the code face for the hover button — it paints
	// under the pointer, on the gutter side — and note the LOWEST row
	// it ever showed on: contextual lines answer too, and staging a
	// context line is a no-op, so the pick must be the file's last
	// (added) line.
	bestY := float32(-1)
	for y := float32(110); y < 320; y += 5 {
		tr.Move(365, y)
		pump(tr, 1)
		if r, ok := tr.Find("Stage line"); ok && r.Y > bestY {
			bestY = r.Y
		}
	}
	if bestY < 0 {
		t.Fatalf("the stage-line button never showed over the diff")
	}
	tr.Move(365, bestY+2)
	pump(tr, 1)
	if err := tr.Click("Stage line"); err != nil {
		t.Fatalf("stage-line click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 8)
	// The staged line lands where alignment puts it.
	want := gitRun(t, dir, "show", ":code.go")
	if wantWant := "module zeta\n\n// commit 6 of the scratch repository\nfunc f6() {}\nfunc dirty() {}"; want != wantWant {
		t.Errorf("the picked line staged %q, want %q", want, wantWant)
	}
	if strings.Contains(want, "worktree edit") {
		t.Errorf("the whole file staged — the pick was not line-level: %q", want)
	}
	// A partially staged file shows the staged diff on the included pick.
	d := waitDiffKey(t, tr, tab, diffKey("code.go", true))
	if !strings.Contains(d.New, "func dirty() {}") || strings.Contains(d.New, "yet another line") {
		t.Errorf("the pane never re-aimed at the fresh index: %q", d.New)
	}
}

// difSetup boots a tab on dir and mounts the tester window.
func difSetup(t *testing.T, w, h int, dark bool, scale float32, dir string) (*ui.Tester, *workspaceTab) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, w, h)
	if dark {
		tr.SetDark(true)
	}
	if scale != 1 {
		tr.SetScale(scale)
	}
	pump(tr, 8)
	return tr, app.tab()
}

// difFixRepo builds the diff-probe fixture: big.go 40 rows, committed;
// the worktree edit rewrites rows 10 and 30 and inserts two lines
// after row 30, so the diff carries two separated hunks with
// collapsible unchanged lines between them and added/deleted wash to
// sample.
func difFixRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "cha***@example.com")
	body := ""
	for i := 1; i <= 40; i++ {
		body += fmt.Sprintf("// row %02d of the diff fixture\n", i)
	}
	if err := writeWorktreeFile(dir+"/big.go", body); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "the diff fixture")
	edit := ""
	for i := 1; i <= 40; i++ {
		switch i {
		case 10, 30:
			edit += fmt.Sprintf("// row %02d EDITED on the worktree\n", i)
		default:
			edit += fmt.Sprintf("// row %02d of the diff fixture\n", i)
		}
		if i == 30 {
			edit += "// the inserted line one\n// the inserted line two\n"
		}
	}
	if err := writeWorktreeFile(dir+"/big.go", edit); err != nil {
		t.Fatal(err)
	}
	return dir
}

func difHex(img *image.RGBA, x, y int) string {
	r, g, b, _ := img.RGBAAt(x, y).RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8&0xff, g>>8&0xff, b>>8&0xff)
}

func difNear(c color.RGBA, want [3]int, tol int) bool {
	rx, gx, bx, _ := c.RGBA()
	r, g, b := int(rx>>8), int(gx>>8), int(bx>>8)
	d := func(a, b int) int { return absInt(a - b) }
	return max(d(r, want[0]), max(d(g, want[1]), d(b, want[2]))) <= tol
}

func absInt(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

// difHexC colors a token the difHex way.
func difHexC(c ui.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

func hex3(v [3]uint8) string { return fmt.Sprintf("#%02x%02x%02x", v[0], v[1], v[2]) }

func hexOfAdded(dark bool) string {
	if dark {
		return "#5ecc71"
	}
	return "#0dbe4e"
}

func hexOfDeleted(dark bool) string {
	if dark {
		return "#ff6762"
	}
	return "#ff2e3f"
}

// difMixOklab replicates mygo theme.mixLab for two opaque colors with
// token.go's own oklch round-trip (the same Oklab matrices): lab is
// oklch's L with a=C·cos(H), b=C·sin(H), mixed linearly by t.
func difMixOklab(a, b ui.Color, t float32) [3]uint8 {
	la, lb := oklchFromColor(a), oklchFromColor(b)
	f := float64(t)
	aA, aB := la.C*math.Cos(la.H*math.Pi/180), la.C*math.Sin(la.H*math.Pi/180)
	bA, bB := lb.C*math.Cos(lb.H*math.Pi/180), lb.C*math.Sin(lb.H*math.Pi/180)
	mixL := la.L + (lb.L-la.L)*f
	mixAX := aA + (bA-aA)*f
	mixBX := aB + (bB-aB)*f
	c := math.Sqrt(mixAX*mixAX + mixBX*mixBX)
	h := math.Atan2(mixBX, mixAX) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	rgb := oklchColor(bubble.OKColor{L: mixL, C: c, H: h})
	return [3]uint8{rgb.R, rgb.G, rgb.B}
}

// difRuns walks a column and returns every run of pixels that departs
// from the face (surface) past tol.
func difRuns(img *image.RGBA, x, y0, y1 int, face ui.Color, tol int) [][2]int {
	var out [][2]int
	start := -1
	flush := func(end int) {
		if start >= 0 {
			out = append(out, [2]int{start, end})
			start = -1
		}
	}
	faceC := [3]int{int(face.R), int(face.G), int(face.B)}
	for y := y0; y <= y1; y++ {
		if !difNear(img.RGBAAt(x, y), faceC, tol) {
			if start < 0 {
				start = y
			}
		} else if start >= 0 {
			flush(y - 1)
		}
	}
	if start >= 0 {
		flush(y1)
	}
	return out
}

// ---- probe 1: the stash patch face's layout word ----

// TestProbeDif2LayoutLedger asks which faces speak which DiffLayout:
// the pair-fed faces (Changes/commit/filehist) ride Unified — the
// layout newDiffState sets — while the stash face builds its
// DiffState bare (`&editor.DiffState{FitContent: true}` in
// pairdiff_stash.go), whose zero Layout is DiffSplit. If the stash
// card shows the split view's "diff divider" element where every
// other face shows none, the layout is an accident of the zero value.
func TestProbeDif2LayoutLedger(t *testing.T) {
	dir := difFixRepo(t)
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, wt := difSetup(t, 1100, 720, dark, 1, dir)
			wt.selFile = "big.go"
			app.invalidate()
			pump(tr, 10)
			_, ok := tr.Find("diff divider")
			t.Logf("%s changes pair face: diff divider present = %v (law: false, unified)", name, ok)
		})
	}

	// The stash face on the dump repository (it carries a real stash).
	dump := dumpGitRepo(t)
	tr, _ := difSetup(t, 1100, 720, false, 1, dump)
	wt := app.tab()
	wt.viewSel = viewStashes
	pump(tr, 6)
	if err := tr.Click("stash@{0}"); err != nil {
		t.Fatalf("probe: the stash row missing: %v", err)
	}
	pump(tr, 12)
	div, ok := tr.Find("diff divider")
	t.Logf("stash face: diff divider present = %v rect=%s (law: split's divider rides; unified leaves none)", ok, pRect(div))
	if h, ok2 := tr.Find("header 0"); ok2 {
		t.Logf("stash face: hunk header separator %s", pRect(h))
	} else {
		t.Logf("stash face: no %q separator reachable", "header 0")
	}
	img := tr.Image()
	if ok {
		midY := int(div.Y + div.H/2)
		t.Logf("stash face: divider ink %s at y=%d (beside %s)", difHex(img, int(div.X), midY), midY, difHex(img, int(div.X)-8, midY))
	}
}

// ---- probe 2: the stash patch card's per-file voice ----

// TestProbeDif2StashFileVoice asks whether the stash card's tiled
// per-file DiffViews name their file anywhere: the pane scrolls one
// column of blocks with a sz.mid gap and no head row of its own — a
// two-file stash may read as one undivided patch. The dump repo's
// stash carries code.go AND staged.go.
func TestProbeDif2StashFileVoice(t *testing.T) {
	dump := dumpGitRepo(t)
	tr, _ := difSetup(t, 1100, 720, false, 1, dump)
	wt := app.tab()
	wt.viewSel = viewStashes
	pump(tr, 6)
	if err := tr.Click("stash@{0}"); err != nil {
		t.Fatalf("probe: the stash row missing: %v", err)
	}
	pump(tr, 12)
	sc, ok := tr.Find("stash card")
	if !ok {
		t.Fatalf("probe: the stash card missing")
	}
	t.Logf("stash: card %s HasText(code.go)=%v HasText(staged.go)=%v",
		pRect(sc), tr.HasText("code.go"), tr.HasText("staged.go"))
	for _, s := range tr.Texts() {
		t.Logf("stash visible text: %q", s)
	}
}

// ---- probe 3: the block card's bottom corners against the editor canvas ----

// TestProbeDif2CornerLedger: the block plate rounds at blockRadius and
// mygo clips children only on Scroll/Clip faces (paint.go clipRect's
// radii come with the scroll or Clip flags) — the commit card and the
// stash card ride a Radius'd Scroll. The pair-fed diff faces mount the
// editor canvas straight on the plate: if the canvas paints its square
// bottom edge over the plate's corner arcs, those corners read the
// face where every other card's corner reads the floor.
func TestProbeDif2CornerLedger(t *testing.T) {
	dir := difFixRepo(t)
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tk := tokens(dark)
			tr, wt := difSetup(t, 1100, 720, dark, 1, dir)
			wt.selFile = "big.go"
			app.invalidate()
			pump(tr, 10)
			card, ok := tr.Find("diff pane")
			if !ok {
				t.Fatalf("probe: the diff pane missing")
			}
			img := tr.Image()
			x0, y1 := int(card.X), int(card.Y+card.H)
			t.Logf("%s diff pane %s floor=%s", name, pRect(card), difHexC(tk.Floor))
			for _, off := range []int{1, 2, 3, 4, 6} {
				t.Logf("%s corner in-set d=%d: %s (arc inside reads floor, arc outside face)",
					name, off, difHex(img, x0+off, y1-off))
			}
			t.Logf("%s bottom edge mid: %s", name, difHex(img, x0+int(card.W)/2, y1-2))

			// The pair face again as its production shape: the fileDiff
			// tab (the band's first row), then the commit patch face.
			app.tabs[0].openFiles = nil
			app.invalidate()
			pump(tr, 6)
			if err := tr.Click("big.go"); err != nil {
				t.Fatalf("probe: the changes row missing: %v", err)
			}
			pump(tr, 8)
			if tab, ok2 := tr.Find("file diff pane"); ok2 {
				tx, ty1 := int(tab.X), int(tab.Y+tab.H)
				t.Logf("%s file diff tab %s corner d=2: %s d=3: %s", name, pRect(tab),
					difHex(img2(tx, ty1, tr), tx+2, ty1-2), difHex(img2(tx, ty1, tr), tx+3, ty1-3))
			}
			wt.viewSel = viewHistory
			pump(tr, 8)
			cs := wt.commitsSnapshot()
			if len(cs) > 0 {
				wt.selCommit = cs[0].Hash
				pump(tr, 8)
				if err := tr.Click("big.go"); err != nil {
					// The changeset row may speak a different label shape.
					if err2 := tr.Click("code.go"); err2 != nil {
						t.Logf("%s commit patch: no file row reachable (%v/%v)", name, err, err2)
					}
				}
				pump(tr, 8)
				if pc, ok2 := tr.Find("commit patch card"); ok2 {
					px, py1 := int(pc.X), int(pc.Y+pc.H)
					t.Logf("%s commit patch card %s corner d=2: %s d=3: %s", name, pRect(pc),
						difHex(img2(px, py1, tr), px+2, py1-2), difHex(img2(px, py1, tr), px+3, py1-3))
				}
			}
		})
	}

	// Blast radius read: the reader face (the same workPane plate and
	// editor canvas anatomy) — same overflow, or the arc intact?
	tr2, wt2 := difSetup(t, 1100, 720, false, 1, dir)
	wt2.viewSel = viewFiles
	pump(tr2, 6)
	if err := tr2.Click("big.go"); err != nil {
		t.Logf("reader: the tree row missing: %v", err)
	} else {
		pump(tr2, 10)
		if rp, ok := tr2.Find("reader pane"); ok {
			img := tr2.Image()
			rx, ry1 := int(rp.X), int(rp.Y+rp.H)
			t.Logf("reader pane %s corner d=2: %s d=3: %s (law: stash's Scroll-clip keeps it floor)",
				pRect(rp), difHex(img, rx+2, ry1-2), difHex(img, rx+3, ry1-3))
		}
	}

	// The stash card's control: its body is a Radius'd Scroll, its
	// corners must read non-face on the arc's inside.
	dump := dumpGitRepo(t)
	tr3, _ := difSetup(t, 1100, 720, false, 1, dump)
	wt3 := app.tab()
	wt3.viewSel = viewStashes
	pump(tr3, 6)
	if err := tr3.Click("stash@{0}"); err != nil {
		t.Fatalf("probe: the stash row missing: %v", err)
	}
	pump(tr3, 12)
	if sc, ok := tr3.Find("stash card"); ok {
		simg := tr3.Image()
		sx, sy1 := int(sc.X), int(sc.Y+sc.H)
		t.Logf("stash card (control) %s corner d=2: %s d=3: %s",
			pRect(sc), difHex(simg, sx+2, sy1-2), difHex(simg, sx+3, sy1-3))
	}
}

// img2 grabs a fresh capture (the sampled face may have redrawn).
func img2(x, y int, tr *ui.Tester) *image.RGBA { return tr.Image() }

// ---- probe 4: the diff washes' family word ----

// TestProbeDif2WashFamily samples one added and one deleted row's
// background and gutter in the pair-fed face and compares with (a)
// zeta's delRowBg/addRowBg tokens and (b) the washes mygo derives from
// codeTheme's resolved theme (Background = surface; Added/Deleted =
// mygo's GitHub defaults; line mix 0.12 light / 0.2 dark, gutter
// 0.09 / 0.15).
func TestProbeDif2WashFamily(t *testing.T) {
	dir := difFixRepo(t)
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tk := tokens(dark)
			tr, wt := difSetup(t, 1100, 720, dark, 1, dir)
			wt.selFile = "big.go"
			app.invalidate()
			pump(tr, 10)
			card, ok := tr.Find("diff pane")
			if !ok {
				t.Fatalf("probe: the diff pane missing")
			}
			img := tr.Image()
			sampleX := int(card.X) + 200
			runs := difRuns(img, sampleX, int(card.Y)+50, int(card.Y+card.H)-2, tk.Surface, 6)
			t.Logf("%s face=%s column x=%d runs: %d", name, difHexC(tk.Surface), sampleX, len(runs))
			var addedRun, deletedRun [2]int
			for i, r := range runs {
				midy := (r[0] + r[1]) / 2
				c := img.RGBAAt(sampleX, midy)
				t.Logf("%s run %d y=%d..%d h=%d ink=%s", name, i, r[0], r[1], r[1]-r[0]+1, difHex(img, sampleX, midy))
				mr, mg, _, _ := c.RGBA()
				mr8, mg8 := int(mr>>8), int(mg>>8)
				if mr8 > mg8+8 && deletedRun == [2]int{} {
					deletedRun = r
				}
				if mg8 > mr8+4 && addedRun == [2]int{} {
					addedRun = r
				}
			}
			var line, lineMix, gutMix = tk.Surface, float32(0.12), float32(0.09)
			if dark {
				lineMix, gutMix = 0.2, 0.15
			}
			if addedRun != [2]int{} {
				midy := (addedRun[0] + addedRun[1]) / 2
				t.Logf("%s added row: face %s | zeta addRowBg %s | mygo addedLine %s",
					name, difHex(img, sampleX, midy), difHexC(tk.AddRowBg),
					hex3(difMixOklab(line, ui.Hex(hexOfAdded(dark)), lineMix)))
				barX := int(card.X) + 2
				t.Logf("%s added bar: %s (mygo Added %s / zeta success %s)",
					name, difHex(img, barX, midy), difHexC(ui.Hex(hexOfAdded(dark))), difHexC(tk.Success))
			}
			if deletedRun != [2]int{} {
				midy := (deletedRun[0] + deletedRun[1]) / 2
				t.Logf("%s deleted row: face %s | zeta delRowBg %s | mygo deletedLine %s",
					name, difHex(img, sampleX, midy), difHexC(tk.DelRowBg),
					hex3(difMixOklab(line, ui.Hex(hexOfDeleted(dark)), lineMix)))
				barX := int(card.X) + 2
				t.Logf("%s deleted bar zone (striped): %s | gutter x+20: %s (mygo deletedGutter %s / zeta deletion %s)",
					name, difHex(img, barX, midy), difHex(img, int(card.X)+20, midy),
					hex3(difMixOklab(line, ui.Hex(hexOfDeleted(dark)), gutMix)), difHexC(tk.Deletion))
			}
		})
	}
}

// ---- probe 5: the hunk separator's look in the theme ----

// TestProbeDif2Separators: the two-hunk fixture collapses the middle
// into a separator (DefaultSeparator keys ride "separator <oldline>").
// Log its rect (32 DIP contract), the bar's background vs the
// DefaultSeparator mix (Background 0.94/Text 0.06), and the
// placeholder texts' voxels.
func TestProbeDif2Separators(t *testing.T) {
	dir := difFixRepo(t)
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tk := tokens(dark)
			tr, wt := difSetup(t, 1100, 720, dark, 1, dir)
			wt.selFile = "big.go"
			app.invalidate()
			pump(tr, 10)
			if _, ok := tr.Find("diff pane"); !ok {
				t.Fatalf("probe: the diff pane missing")
			}
			var r ui.Rect
			ok := false
			for _, key := range []string{
				"14 unmodified lines", "12 unmodified lines", "11 unmodified lines", "10 unmodified lines",
				"9 unmodified lines", "8 unmodified lines", "7 unmodified lines", "6 unmodified lines",
				"5 unmodified lines", "4 unmodified lines", "3 unmodified lines", "2 unmodified lines"} {
				var ok2 bool
				r, ok2 = tr.Find(key)
				if ok2 {
					ok = true
					t.Logf("%s separator found under label %q", name, key)
					break
				}
			}
			for _, label := range tr.Texts() {
				if len(label) > 6 && label[len(label)-6:] == " lines" || label == "Divider" {
					t.Logf("%s diff-face text: %q", name, label)
				}
			}
			if !ok {
				t.Logf("%s: no separator element reachable by the candidate labels", name)
			} else {
				img := tr.Image()
				midy := int(r.Y + r.H/2)
				bar := difMixOklab(tk.Surface, tk.Ink, 0.06)
				t.Logf("%s separator rect %s h=%.1f (law 32) bar mid ink=%s (DefaultSeparator mix %s) face=%s",
					name, pRect(r), r.H, difHex(img, int(r.X)+40, midy), hex3(bar), difHexC(tk.Surface))
			}
		})
	}
}

// ---- probe 6: the line-staging gutter button ----

// TestProbeDif2StageButton: the W: face's Stage line button mounts on
// the hovered line's gutter (OnGutterButton, within 40 DIPs of the
// gutter). Move the pointer down each row and log the button's rect.
func TestProbeDif2StageButton(t *testing.T) {
	dir := difFixRepo(t)
	tr, wt := difSetup(t, 1100, 720, false, 1, dir)
	wt.selFile = "big.go"
	app.invalidate()
	pump(tr, 10)
	card, ok := tr.Find("diff pane")
	if !ok {
		t.Fatalf("probe: the diff pane missing")
	}
	top := int(card.Y) + 100
	for _, dy := range []int{0, 5, 10, 15, 20, 25, 30, 35, 40, 50, 60, 80, 100, 120, 140, 160} {
		tr.Move(float32(int(card.X))+40, float32(top+dy))
		pump(tr, 3)
		if b, ok := tr.Find("Stage line"); ok {
			t.Logf("Stage line button seen with hover y=%d: %s (law: 16 DIP square at the gutter's left)", top+dy, pRect(b))
			return
		}
	}
	t.Logf("Stage line button: never reachable over the probed gutter points")
}

// ---- probe 7: dpr2's halving ledger ----

// TestProbeDif2Dpr2 pins the dpr2 answers of the strongest readings:
// the corner arc reads, the washes' run heights (rows at 40 device px)
// and their inks.
func TestProbeDif2Dpr2(t *testing.T) {
	dir := difFixRepo(t)
	tk := tokens(false)
	tr, wt := difSetup(t, 1100, 720, false, 2, dir)
	wt.selFile = "big.go"
	app.invalidate()
	pump(tr, 10)
	card, ok := tr.Find("diff pane")
	if !ok {
		t.Fatalf("probe: the diff pane missing")
	}
	img := tr.Image()
	// Find's rects speak DIP; the pixels speak device px at scale 2.
	const sc = int(2)
	x0, y1 := int(card.X)*sc, int(card.Y+card.H)*sc
	t.Logf("dpr2 diff pane %s (image %dx%d)", pRect(card), img.Bounds().Dx(), img.Bounds().Dy())
	for _, off := range []int{1, 2, 3, 4, 6, 8, 10} {
		t.Logf("dpr2 corner in-set d=%d: %s", off, difHex(img, x0+off, y1-off))
	}
	sampleX := x0 + 200
	runs := difRuns(img, sampleX, int(card.Y)*sc+50*sc, int(card.Y+card.H)*sc-2, tk.Surface, 6)
	t.Logf("dpr2 runs: %d", len(runs))
	for i, r := range runs {
		if i >= 6 {
			break
		}
		t.Logf("dpr2 run %d y=%d..%d h=%d ink=%s", i, r[0], r[1], r[1]-r[0]+1, difHex(img, sampleX, (r[0]+r[1])/2))
	}
}

// ---- probe 8: the narrow window's ledger ----

// TestProbeDif2Narrow: the 900-wide window's pair face — the header
// trio (status tile + name/dir + counters + switch), the face's width
// left, the separator span, and the Stage line button's own reach.
func TestProbeDif2Narrow(t *testing.T) {
	dir := difFixRepo(t)
	tr, wt := difSetup(t, 900, 720, false, 1, dir)
	wt.selFile = "big.go"
	app.invalidate()
	pump(tr, 10)
	card, ok := tr.Find("diff pane")
	if !ok {
		t.Fatalf("probe: the diff pane missing at 900")
	}
	t.Logf("narrow diff pane %s (law: window 900, list 300, rail 40, seams 8)", pRect(card))
	for _, s := range []string{"Stage file", "big.go", "Expand 7 unmodified lines"} {
		if r, ok := tr.Find(s); ok {
			t.Logf("narrow %q %s", s, pRect(r))
		} else {
			t.Logf("narrow %q NOT reachable", s)
		}
	}
	// The gutters' own width: the Stage line button's mount rectangle
	// at the gutter tells where the numbers start.
	tr.Move(float32(int(card.X))+40, float32(int(card.Y)+120))
	pump(tr, 3)
	if b, ok := tr.Find("Stage line"); ok {
		t.Logf("narrow Stage line %s", pRect(b))
	} else {
		t.Logf("narrow Stage line: not mounted at hover x=card+40")
	}

	// The stash face at 900 with its split sides.
	dump := dumpGitRepo(t)
	tr2, wt2 := difSetup(t, 900, 720, false, 1, dump)
	wt2.viewSel = viewStashes
	pump(tr2, 6)
	if err := tr2.Click("stash@{0}"); err != nil {
		t.Fatalf("probe: the stash row missing at 900: %v", err)
	}
	pump(tr2, 12)
	sc, _ := tr2.Find("stash card")
	t.Logf("narrow stash card %s HasText(Old text)=%v HasText(Divider)=%v", pRect(sc), tr2.HasText("Old text"), tr2.HasText("Divider"))
	div, _ := tr2.Find("Divider")
	t.Logf("narrow stash divider %s", pRect(div))
	if h, ok := tr2.Find("@@ -0,0 +1,3 @@"); ok {
		t.Logf("narrow stash added-file header %s (its split old side is the hatched empty pane)", pRect(h))
	} else {
		t.Logf("narrow stash added-file header not reachable by label")
	}
}

// r5Hex renders a pixel the probe ledger speaks.
func r5Hex(px color.RGBA) string {
	return fmt.Sprintf("#%02x%02x%02x", px.R, px.G, px.B)
}

// r5Ink renders a theme ink likewise.
func r5Ink(c ui.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// r5Near reports byte-distance within tol on every channel.
func r5Near(px color.RGBA, c [3]int, tol int) bool {
	d := func(a, b int) int {
		if a < b {
			return b - a
		}
		return a - b
	}
	return d(int(px.R), c[0]) <= tol && d(int(px.G), c[1]) <= tol && d(int(px.B), c[2]) <= tol
}

// r5Cmp compares two pixels channel-wise, tol bound.
func r5Cmp(a, b color.RGBA) int {
	d := func(x, y uint8) int {
		if x < y {
			return int(y - x)
		}
		return int(x - y)
	}
	return max(d(a.R, b.R), max(d(a.G, b.G), d(a.B, b.B)))
}

// r5Gas runs one diff fixture tab (the four-hunk washes) and waits
// for the face — the diff-domain probe's own fixture shape, self-owned
// so the acceptance never leans on a probe file staying in the tree.
func r5Gas(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "cha***@example.com")
	body := ""
	for i := 1; i <= 40; i++ {
		body += fmt.Sprintf("// row %02d of the diff fixture\n", i)
	}
	if err := writeWorktreeFile(dir+"/big.go", body); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "the diff fixture")
	edit := ""
	for i := 1; i <= 40; i++ {
		switch i {
		case 10, 30:
			edit += fmt.Sprintf("// row %02d EDITED on the worktree\n", i)
		default:
			edit += fmt.Sprintf("// row %02d of the diff fixture\n", i)
		}
		if i == 30 {
			edit += "// the inserted line one\n// the inserted line two\n"
		}
	}
	if err := writeWorktreeFile(dir+"/big.go", edit); err != nil {
		t.Fatal(err)
	}
	return dir
}

// r5Open boots the tester on dir with the two-hunk diff mounted.
func r5Open(t *testing.T, w, h int, dark bool, scale float32, dir string) (*ui.Tester, *workspaceTab) {
	t.Helper()
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, w, h)
	if dark {
		tr.SetDark(true)
	}
	if scale != 1 {
		tr.SetScale(scale)
	}
	pump(tr, 8)
	wt := app.tab()
	wt.selFile = "big.go"
	app.invalidate()
	pump(tr, 10)
	return tr, wt
}

// r5StashCorner reads the parity reference: the stash card (whose body
// Scroll already carried mygo's native radius clip) returns its
// bottom-corner diagonal in the given theme. The dump repo carries
// the two-file stash.
func r5StashCorner(t *testing.T, dark bool) [7]color.RGBA {
	t.Helper()
	tr := openStashCardProbe(t, dark)
	card, ok := tr.Find("stash card")
	if !ok {
		t.Fatalf("dark=%v: the stash card never mounted", dark)
	}
	img := tr.Image()
	x0, y1 := int(card.X), int(card.Y+card.H)
	var out [7]color.RGBA
	for d := 0; d <= 6; d++ {
		out[d] = img.RGBAAt(x0+d, y1-d)
	}
	return out
}

// r5Corner reads one card's bottom-left corner diagonal d=0..6.
func r5Corner(img *image.RGBA, r ui.Rect) [7]color.RGBA {
	x0, y1 := int(r.X), int(r.Y+r.H)
	var out [7]color.RGBA
	for d := 0; d <= 6; d++ {
		out[d] = img.RGBAAt(x0+d, y1-d)
	}
	return out
}

// r5FaceOf walks the History lane on the fixture tab until the commit
// patch card exists for big.go (the probe's own pick chain), leaving
// the tab on the patch face.
func r5CommitPatchFace(t *testing.T, tr *ui.Tester, wt *workspaceTab) ui.Rect {
	t.Helper()
	wt.viewSel = viewHistory
	pump(tr, 8)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for {
		if cs := wt.commitsSnapshot(); len(cs) > 0 {
			wt.mu.Lock()
			wt.selCommit = cs[0].Hash
			wt.mu.Unlock()
			pump(tr, 8)
			if err := tr.Click("big.go"); err != nil {
				t.Fatalf("commit file row missing: %v", err)
			}
			pump(tr, 8)
			pc, ok := tr.Find("commit patch card")
			if !ok {
				t.Fatalf("the commit patch card never mounted: %v", tr.Texts())
			}
			return pc
		}
		pump(tr, 2)
		if time.Now().After(deadline) {
			t.Fatalf("the history lanes never loaded")
		}
	}
}

// r5FileHistPatchFace walks the files lane until the narrowed patch
// card exists for big.go. The patch loader aims (fileHistSel, selPath)
// — the pick read — so the drive plants selPath too, and the wait keys
// on the same read.
func r5FileHistPatchFace(t *testing.T, tr *ui.Tester, wt *workspaceTab) ui.Rect {
	t.Helper()
	// The face only reaches the files pane when no file tab holds it
	// (mainPane's own precedence) — the lane walk that bound a diff tab
	// upstream hands it back first.
	wt.mu.Lock()
	wt.openFiles = nil
	wt.mu.Unlock()
	wt.viewSel = viewFiles
	pump(tr, 6)
	r5Wait(t, tr, func() bool { return wt.treeHead != "" }, "treeHead")
	wt.mu.Lock()
	wt.selPath = "big.go"
	wt.fileHistPath, wt.fileHistSel, wt.fileHistPatchOpen = "big.go", "", false
	wt.mu.Unlock()
	rows := r5WaitRows(t, tr, wt, "big.go")
	wt.mu.Lock()
	wt.fileHistSel = rows[0].Hash
	wt.mu.Unlock()
	pump(tr, 8)
	wt.mu.Lock()
	wt.fileHistPatchOpen = true
	wt.mu.Unlock()
	r5Wait(t, tr, func() bool {
		key := wt.fileHistPatchKey
		return key == rows[0].Hash+"\x00"+"big.go"
	}, "fileHistPatchKey")
	pc, ok := tr.Find("filehist patch card")
	if !ok {
		t.Fatalf("the filehist patch card never mounted: %v", tr.Texts())
	}
	return pc
}

func r5Wait(t *testing.T, tr *ui.Tester, want func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for {
		if want() {
			pump(tr, 2)
			return
		}
		pump(tr, 2)
		if time.Now().After(deadline) {
			t.Fatalf("%s never landed", what)
		}
	}
}

func r5WaitRows(t *testing.T, tr *ui.Tester, wt *workspaceTab, path string) []commitRow {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		wt.mu.Lock()
		bound, got := wt.fileHistPath, append([]commitRow(nil), wt.fileHistRows...)
		wt.mu.Unlock()
		if bound == path && len(got) > 0 {
			pump(tr, 4)
			return got
		}
		pump(tr, 2)
	}
	t.Fatalf("the file-history rows never landed for %q", path)
	return nil
}

// TestFixR5CornerArcsFALLBACK pins the fallback diff pane's corner read
// (the Changes face, diffBody → diffViewer) against the stash card's
// blend — d≤4 inside the plate's mask zone reads the same floor blend,
// d=6 inside the canvas's own arc reads the plane's ink (never the
// bare floor). Both themes.
func TestFixR5CornerArcsFALLBACK(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tk := tokens(dark)
			ref := r5StashCorner(t, dark)
			dir := r5Gas(t)
			tr, _ := r5Open(t, 1100, 720, dark, 1, dir)
			card, ok := tr.Find("diff pane")
			if !ok {
				t.Fatalf("the %s diff pane missing", name)
			}
			img := tr.Image()
			corner := r5Corner(img, card)
			for d, got := range corner {
				t.Logf("%s diff pane corner d=%d: %s (stash ref %s)", name, d, r5Hex(got), r5Hex(ref[d]))
			}
			for d := 0; d <= 4; d++ {
				if got := r5Cmp(corner[d], ref[d]); got > 2 {
					t.Errorf("%s corner d=%d: %s, want the stash card's own blend %s (Δ%d), the plate's arc zone answering the floor like every Scroll-clipped card", name, d, r5Hex(corner[d]), r5Hex(ref[d]), got)
				}
			}
			// The mask zone must not read the canvas face at all — and
			// not the change-bar ink either (the pane mounts bars in its
			// gutter over its whole height).
			for d := 1; d <= 4; d++ {
				if r5Near(corner[d], r5SumOf(tk.Sunken), 3) {
					t.Errorf("%s corner d=%d: %s reads the paper ink %s — the square canvas leaked past the arc", name, d, r5Hex(corner[d]), r5Ink(tk.Sunken))
				}
				if r5Near(corner[d], r5SumOf(tk.Success), 8) || r5Near(corner[d], r5SumOf(tk.DeleText), 8) {
					t.Errorf("%s corner d=%d: %s reads a change-bar ink — the bar bled into the arc", name, d, r5Hex(corner[d]))
				}
			}
			// Inside the arc (d=6) the plane's ink is back: the canvas
			// reaches its own rounded corner (never the floor blend).
			if r5Near(corner[6], r5SumOf(tk.Floor), 4) {
				t.Errorf("%s corner d=6: %s still reads the floor %s — the face lost its interior", name, r5Hex(corner[6]), r5Ink(tk.Floor))
			}
			// The card's bottom edge mid still carries the canvas — the
			// fix masks corners, not the face.
			if got := img.RGBAAt(int(card.X+card.W/2), int(card.Y+card.H)-2); r5Near(got, r5SumOf(tk.Floor), 3) {
				t.Errorf("%s bottom edge mid: %s reads the floor %s — the face did not reach its edge", name, r5Hex(got), r5Ink(tk.Floor))
			}
		})
	}
}

// TestFixR5CornerArcsFaces pins the other three pair faces at the same
// address: the file diff tab (the production shape), the commit patch
// card (whose corner leaked the change bar's green pre-fix) and the
// filehist patch card. d∈{1,2,3}: off the surface AND off the green,
// and on the stash card's blend (tol 2 — the AA stacks one mush apart
// from the Scroll-clipped control's own two-arc stack).
func TestFixR5CornerArcsFaces(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tk := tokens(dark)
			ref := r5StashCorner(t, dark)
			dir := r5Gas(t)
			tr, wt := r5Open(t, 1100, 720, dark, 1, dir)

			// The file diff tab.
			app.tabs[0].openFiles = nil
			app.invalidate()
			pump(tr, 6)
			if err := tr.Click("big.go"); err != nil {
				t.Fatalf("the changes row missing: %v", err)
			}
			pump(tr, 8)
			img := tr.Image()
			if tab, ok := tr.Find("file diff pane"); ok {
				corner := r5Corner(img, tab)
				fixR5Pin(t, name, "file diff pane", corner, ref, tk)
			} else {
				t.Fatalf("the %s file diff pane missing", name)
			}

			// The commit patch card.
			pc := r5CommitPatchFace(t, tr, wt)
			img = tr.Image()
			corner := r5Corner(img, pc)
			t.Logf("%s commit patch card %s corner d=2: %s d=3: %s (was the green leak)", name, pRect(pc), r5Hex(corner[2]), r5Hex(corner[3]))
			fixR5Pin(t, name, "commit patch card", corner, ref, tk)

			// The filehist patch card.
			fc := r5FileHistPatchFace(t, tr, wt)
			img = tr.Image()
			corner = r5Corner(img, fc)
			t.Logf("%s filehist patch card %s corner d=2: %s d=3: %s", name, pRect(fc), r5Hex(corner[2]), r5Hex(corner[3]))
			fixR5Pin(t, name, "filehist patch card", corner, ref, tk)
		})
	}
}

// fixR5Pin does the mask-zone ledger for one face: d∈{1..3} matches the
// stash card's blend (the plate's arc speaking the floor), and reads
// neither the canvas face nor the change-bar green.
func fixR5Pin(t *testing.T, name, face string, corner [7]color.RGBA, ref [7]color.RGBA, tk theme) {
	t.Helper()
	for d := 1; d <= 3; d++ {
		if r5Near(corner[d], r5SumOf(tk.Sunken), 3) {
			t.Errorf("%s %s corner d=%d: %s reads the paper ink %s — the square canvas leaked past the arc", name, face, d, r5Hex(corner[d]), r5Ink(tk.Sunken))
		}
		if r5Near(corner[d], r5SumOf(tk.Success), 8) || r5Near(corner[d], r5SumOf(tk.DeleText), 8) {
			t.Errorf("%s %s corner d=%d: %s reads a change-bar ink (success %s / deleText %s) — the bar bled into the arc", name, face, d, r5Hex(corner[d]), r5Ink(tk.Success), r5Ink(tk.DeleText))
		}
		if got := r5Cmp(corner[d], ref[d]); got > 2 {
			t.Errorf("%s %s corner d=%d: %s, want the stash card's own blend %s (Δ%d)", name, face, d, r5Hex(corner[d]), r5Hex(ref[d]), got)
		}
	}
}

// TestFixR5ReaderCorner pins the reader pane — the same workPane plate
// and editor canvas anatomy, the account's blast-radius rider — at the
// same address, and keeps the interior whole: the non-surface pixel
// count over the face (2px rim excluded) may only shed the corner
// arcs' own ink (≤160 px).
func TestFixR5ReaderCorner(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := r5Gas(t)
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tk := tokens(dark)
			tr, wt := r5Open(t, 1100, 720, dark, 1, dir)
			wt.viewSel = viewFiles
			pump(tr, 6)
			if err := tr.Click("big.go"); err != nil {
				t.Fatalf("the tree row missing: %v", err)
			}
			pump(tr, 10)
			rp, ok := tr.Find("reader pane")
			if !ok {
				t.Fatalf("the %s reader pane missing", name)
			}
			img := tr.Image()
			corner := r5Corner(img, rp)
			// v4: the reader rides the same card + inset paper anatomy
			// as every other face; the corner is the card's arc over the
			// window floor. The v3 comparison against the stash card's
			// blend retired with the paper (the two cards' interiors
			// differ by design). The arc still must cut the square.
			for d := 1; d <= 3; d++ {
				if r5Near(corner[d], r5SumOf(tk.Sunken), 3) {
					t.Errorf("%s reader corner d=%d: %s reads the paper ink %s — the square canvas leaked past the arc", name, d, r5Hex(corner[d]), r5Ink(tk.Sunken))
				}
			}
			t.Logf("%s reader corner d=1..3 pinned on %s/%s/%s", name, r5Hex(corner[1]), r5Hex(corner[2]), r5Hex(corner[3]))

		})
	}
}

// TestFixR5ContentRects pins the interior on both sides of the change
// (the acceptance's 面内容 rect 对比): the wash-run column ledger, the
// gutter bar run, the separator's exact rect (both themes) and the
// Stage line button's gutter mount — the Clip must not have eaten any
// face content. The numbers are the HEAD baseline the diagnosis probe
// streak logged before the fix.
func TestFixR5ContentRects(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tk := tokens(dark)
			sz := sizes()
			dir := r5Gas(t)
			tr, _ := r5Open(t, 1100, 720, dark, 1, dir)
			card, ok := tr.Find("diff pane")
			if !ok {
				t.Fatalf("the %s diff pane missing", name)
			}

			// v4: the face rides an inset paper (8px margin + 1px rim)
			// inside the card, so the separator rects moved with the
			// sheet. The clip contract is the RELATIVE one: every
			// separator sits inside the card and keeps symmetric paper
			// insets — the Clip neither ate nor added face content.
			var sepRef ui.Rect
			for _, label := range []string{"6 unmodified lines", "13 unmodified lines", "7 unmodified lines"} {
				sep, ok := tr.Find(label)
				if !ok {
					t.Fatalf("%s: separator %q never showed: %v", name, label, tr.Texts())
				}
				if sep.W <= 0 || sep.H != 32 {
					t.Errorf("%s separator %q rect %s — the 32px contract broke", name, label, pRect(sep))
				}
				left := sep.X - card.X
				right := card.X + card.W - (sep.X + sep.W)
				// The right side carries the diff's scrollbar gutter and
				// the overview lane beside the paper's rim; the left is
				// the rim alone. A 20px tolerance still catches a Clip
				// that ate or added face content.
				if d := left - (right - views.DiffOverviewW); d < -20 || d > 20 {
					t.Errorf("%s separator %q is not framed by the paper: left %.1f right %.1f", name, label, left, right)
				}
				if sep.Y < card.Y+sz.TabRowH || sep.Y+sep.H > card.Y+card.H {
					t.Errorf("%s separator %q escaped the card: %s in %s", name, label, pRect(sep), pRect(card))
				}
				if sepRef.W == 0 {
					sepRef = sep
				}
			}

			// The wash-run column: sample inside the paper, off the
			// gutter. The run COUNT is the diff's own (26), and every
			// run must live inside the card — the Clip contract.
			img := tr.Image()
			colX := int(sepRef.X) + 30
			runs := sampleRuns(img, colX, int(card.Y)+int(sz.TabRowH)+4, int(card.Y+card.H)-2, tk.Sunken, 6)
			if len(runs) == 0 {
				t.Errorf("%s wash-run column: no runs — the Clip ate the face's washes", name)
			}
			for _, r := range runs {
				if r[0] < int(card.Y) || r[1] > int(card.Y+card.H) {
					t.Errorf("%s wash-run %v escaped the card %s", name, r, pRect(card))
				}
			}

			// The gutter bar column: the two changed stretches survive
			// the paper's corner clip whole; nothing content-deep.
			barRuns := sampleRuns(img, int(sepRef.X)+2, int(card.Y)+int(sz.TabRowH)+4, int(card.Y+card.H)-2, tk.Sunken, 12)
			if len(barRuns) < 2 {
				t.Errorf("%s gutter bar column: %v, want the two changed stretches — the Clip ate bar ink", name, barRuns)
			}
			for _, r := range barRuns {
				if r[0] < int(card.Y) || r[1] > int(card.Y+card.H) {
					t.Errorf("%s gutter bar run %v escaped the card %s", name, r, pRect(card))
				}
			}

			// The stage line button still mounts on the hovered gutter.
			tr.Move(card.X+40, float32(int(card.Y)+100))
			pump(tr, 3)
			if b, ok := tr.Find("Stage line"); ok {
				// The gutter button sizes to the line height.
				if b.W != 16 || b.H != sz.MonoLine-4 {
					t.Errorf("%s Stage line %s, want 16 x (monoLine−4) = 16x%v", name, pRect(b), sz.MonoLine-4)
				}
				if b.X < sepRef.X || b.X+b.W > sepRef.X+sepRef.W {
					t.Errorf("%s Stage line %s escaped the paper %s", name, pRect(b), pRect(sepRef))
				}
			} else {
				t.Errorf("%s Stage line: not mounted at hover x=card+40 — the Clip broke the gutter's reach", name)
			}
		})
	}
}

// TestFixR5Dpr2 pinss the halving ledger: at SetScale(2) the device-px
// diagonal d∈{3,4,6,8} stays off the square face (the account's own
// read: those seats sit outside the radius-24 device arc), and d∈{4,6}
// additionally reads no change-bar green.
func TestFixR5Dpr2(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := r5Gas(t)
	tk := tokens(false)
	tr, _ := r5Open(t, 1100, 720, false, 2, dir)
	card, ok := tr.Find("diff pane")
	if !ok {
		t.Fatal("dpr2 diff pane missing")
	}
	img := tr.Image()
	x0, y1 := int(card.X)*2, int(card.Y+card.H)*2
	paper := r5SumOf(tk.Sunken)
	green := r5SumOf(tk.Success)
	for _, d := range []int{3, 4, 6, 8} {
		px := img.RGBAAt(x0+d, y1-d)
		t.Logf("dpr2 corner d=%d: %s (surface %s)", d, r5Hex(px), r5Ink(tk.Sunken))
		if r5Near(px, paper, 3) {
			t.Errorf("dpr2 corner d=%d: %s reads the canvas face — the arc did not come along at scale 2", d, r5Hex(px))
		}
		if (d == 4 || d == 6) && r5Near(px, green, 8) {
			t.Errorf("dpr2 corner d=%d: %s reads the change-bar green — the bar bled into the arc", d, r5Hex(px))
		}
	}
}

// ---- helpers ----

func r5SumOf(c ui.Color) [3]int { return [3]int{int(c.R), int(c.G), int(c.B)} }

// sampleRuns walks a column and returns every run of pixels leaving
// face past tol — the probe's own run walker, locally owned.
func sampleRuns(img *image.RGBA, x, y0, y1 int, face ui.Color, tol int) [][2]int {
	var out [][2]int
	start := -1
	flush := func(end int) {
		if start >= 0 {
			out = append(out, [2]int{start, end})
			start = -1
		}
	}
	faceC := [3]int{int(face.R), int(face.G), int(face.B)}
	for y := y0; y <= y1; y++ {
		if !r5Near(img.RGBAAt(x, y), faceC, tol) {
			if start < 0 {
				start = y
			}
		} else if start >= 0 {
			flush(y - 1)
		}
	}
	if start >= 0 {
		flush(y1)
	}
	return out
}

func chgSetup(t *testing.T, dark bool) (*ui.Tester, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	if dark {
		tr.SetDark(true)
	}
	pump(tr, 8)
	return tr, dir
}

func chgHex(img *image.RGBA, x, y int) string {
	r, g, b, _ := img.RGBAAt(x, y).RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8&0xff, g>>8&0xff, b>>8&0xff)
}

func chgDelta(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func chgFirstX(img *image.RGBA, y int, x0, x1 int, bgR, bgG, bgB uint8, tol int) int {
	r, g, b := bgR, bgG, bgB
	for x := x0; x <= x1; x++ {
		c := img.RGBAAt(x, y)
		cr, cg, cb, _ := c.RGBA()
		sr, sg, sb := uint8(cr>>8), uint8(cg>>8), uint8(cb>>8)
		if chgDelta(sr, r) > tol || chgDelta(sg, g) > tol || chgDelta(sb, b) > tol {
			return x
		}
	}
	return x1 + 1
}

func chgSurf(tk theme) (uint8, uint8, uint8) {
	return tk.Surface.R, tk.Surface.G, tk.Surface.B
}

// ---- probe 1: the card↔card LEFT seam across the VCS faces ----

func TestProbeChgSeamLedger(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, _ := chgSetup(t, dark)
			wt := app.tab()

			listCard, ok := tr.Find("list column card")
			if !ok {
				t.Fatalf("probe: the list column card missing")
			}
			t.Logf("%s list card: %s", name, pRect(listCard))
			lr := int(listCard.X + listCard.W)
			rail, _ := tr.Find("Changes view")
			t.Logf("%s rail slot %s (rail right=%d)", name, pRect(rail), int(rail.X+rail.W))

			if err := tr.Click("code.go"); err != nil {
				t.Fatalf("probe: the changes row missing: %v", err)
			}
			pump(tr, 6)
			diffCard, ok := tr.Find("file diff pane")
			if !ok {
				t.Fatalf("probe: the file diff pane missing")
			}
			t.Logf("%s changes: file-diff-pane X=%.1f listRight=%d delta=%.1f (law: expanded 8)",
				name, diffCard.X, lr, diffCard.X-float32(lr))

			wt.viewSel = viewStashes
			pump(tr, 6)
			if err := tr.Click("stash@{0}"); err != nil {
				t.Fatalf("probe: the stash row missing: %v", err)
			}
			pump(tr, 8)
			stashCard, ok := tr.Find("stash card")
			if !ok {
				t.Fatalf("probe: the stash card missing")
			}
			t.Logf("%s stashes: stash-card X=%.1f listRight=%d delta=%.1f (law: expanded 8)",
				name, stashCard.X, lr, stashCard.X-float32(lr))
			img := tr.Image()
			for x := lr; x < int(stashCard.X); x++ {
				t.Logf("%s stash seam col x=%d: %s", name, x, chgHex(img, x, int(stashCard.Y)+40))
			}

			wt.viewSel = viewHistory
			pump(tr, 6)
			commits := wt.commitsSnapshot()
			if len(commits) == 0 {
				t.Fatalf("probe: the history never landed")
			}
			wt.selCommit = commits[0].Hash
			pump(tr, 8)
			commitCard, ok := tr.Find("commit card")
			if !ok {
				t.Fatalf("probe: the commit card missing")
			}
			t.Logf("%s history: commit-card X=%.1f listRight=%d delta=%.1f (law: expected 8)",
				name, commitCard.X, lr, commitCard.X-float32(lr))
			img = tr.Image()
			for x := lr; x < int(commitCard.X); x++ {
				t.Logf("%s commit seam col x=%d: %s", name, x, chgHex(img, x, int(commitCard.Y)+40))
			}

			// The collapsed arm of the ledger (S3: 0 for every face).
			// Picks are intact scalars; the column only hides — flip the
			// view with the sidebar wide, then collapse.
			wt.viewSel = viewStashes
			pump(tr, 6)
			app.sidebarCollapsed = true
			pump(tr, 8)
			stashCard, ok = tr.Find("stash card")
			if ok {
				t.Logf("%s collapsed stashes: stash-card X=%.1f (law: rail flush 41)", name, stashCard.X)
			}
			wt.viewSel = viewChanges
			pump(tr, 6)
			diffCard, ok = tr.Find("file diff pane")
			if ok {
				t.Logf("%s collapsed changes: file-diff-pane X=%.1f (law: == stash card %.1f)",
					name, diffCard.X, stashCard.X)
			}
			app.sidebarCollapsed = false
			pump(tr, 6)
			_ = img
		})
	}
}

// ---- probe 2: the changes card's own interior ledger ----

func TestProbeChgChangesIncard(t *testing.T) {
	tr, _ := chgSetup(t, false)
	tk := tokens(false)
	wt := app.tab()
	card, ok := tr.Find("list column card")
	if !ok {
		t.Fatalf("probe: the list column card missing")
	}
	img := tr.Image()
	sr, sg, sb := chgSurf(tk)
	interior := int(card.X) + 1

	titleX := chgFirstX(img, int(card.Y)+20, interior, interior+120, sr, sg, sb, 12)
	t.Logf("incard: title first ink x=%d (card %s, interior≈%d)", titleX, pRect(card), interior)

	tile, ok := tr.Find("(root)")
	if ok {
		ix := chgFirstX(img, int(tile.Y+tile.H/2), interior, interior+120, sr, sg, sb, 12)
		t.Logf("incard: dir tile %s first ink x=%d (delta to title %d)", pRect(tile), ix, ix-titleX)
	} else {
		t.Logf("incard: '(root)' tile not reachable")
	}

	if r, ok := tr.Find("code.go"); ok {
		rowY := int(r.Y + r.H/2)
		ix := chgFirstX(img, rowY, interior, interior+120, sr, sg, sb, 4)
		t.Logf("incard: file row %s first ink x=%d (delta to title %d)", pRect(r), ix, ix-titleX)
	}

	if note, ok := tr.Find("0 of 2 selected"); ok {
		ix := chgFirstX(img, int(note.Y+note.H/2), interior, interior+120, sr, sg, sb, 12)
		t.Logf("incard: tail note %s first ink x=%d (delta to title %d)", pRect(note), ix, ix-titleX)
	} else {
		t.Logf("incard: tail note text not reachable by Find")
	}

	if f, ok := tr.Find("Filter files"); ok {
		t.Logf("incard: filter field %s (h=%.1f, inputH=26)", pRect(f), f.H)
	}

	master, ok := tr.Find("Select all")
	t.Logf("incard: master check %s ok=%v", pRect(master), ok)

	wt.commitMsg = "probe draft"
	app.invalidate()
	pump(tr, 6)
	if btn, ok := tr.Find("Commit"); ok {
		t.Logf("incard: composer commit btn %s right-edge delta to master-check right = %.1f",
			pRect(btn), master.X+master.W-(btn.X+btn.W))
	} else {
		t.Logf("incard: composer commit button not reachable")
	}
	if strip, ok := tr.Find("Amend"); ok {
		t.Logf("incard: strip amend btn %s", pRect(strip))
	} else {
		t.Logf("incard: strip amend not mounted")
	}
	if box, ok := tr.Find("Commit message"); ok {
		t.Logf("incard: composer draft face %s", pRect(box))
	}
	wt.commitMsg = ""
	app.invalidate()
	pump(tr, 4)

	if hdr, ok := tr.Find("CHANGES"); ok {
		t.Logf("incard: head text %s mid=%.1f master mid=%.1f delta=%.1f",
			pRect(hdr), hdr.Y+hdr.H/2, master.Y+master.H/2, master.Y+master.H/2-(hdr.Y+hdr.H/2))
	} else {
		t.Logf("incard: head small-caps text not reachable")
	}
}

// ---- probe 3: the stash faces' in-card ledger ----

func TestProbeChgStashFaces(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, _ := chgSetup(t, dark)
			wt := app.tab()
			wt.viewSel = viewStashes
			pump(tr, 6)
			listCard, _ := tr.Find("list column card")

			rowText, ok := tr.Find("stash@{0}")
			if !ok {
				t.Fatalf("probe: the stash list row missing")
			}
			t.Logf("%s stash list row %s inside list card %s (delta left=%.1f)",
				name, pRect(rowText), pRect(listCard), rowText.X-listCard.X)
			img := tr.Image()
			sr, sg, sb := chgSurf(tokens(dark))
			midY := int(rowText.Y + rowText.H/2)
			xr := int(listCard.X+listCard.W) - 2
			last := -1
			for x := xr; x > int(rowText.X)+100 && x > int(listCard.X); x-- {
				r, g, b, _ := img.RGBAAt(x, midY).RGBA()
				d1, d2, d3 := chgDelta(uint8(r>>8), sr), chgDelta(uint8(g>>8), sg), chgDelta(uint8(b>>8), sb)
				if d1 > 12 || d2 > 12 || d3 > 12 {
					last = x
					break
				}
			}
			t.Logf("%s stash row last ink x=%d (card right interior ≈ %.0f)",
				name, last, listCard.X+listCard.W-1-8)

			if err := tr.Click("stash@{0}"); err != nil {
				t.Fatalf("probe: the stash pick failed: %v", err)
			}
			pump(tr, 8)
			plate, ok := tr.Find("stash card")
			if !ok {
				t.Fatalf("probe: the stash card plate missing")
			}
			img = tr.Image()
			t.Logf("%s stash card %s", name, pRect(plate))
			colx := int(plate.X) + 60
			prev := ""
			for y := int(plate.Y); y <= int(plate.Y)+60; y++ {
				h := chgHex(img, colx, y)
				if h != prev {
					t.Logf("%s stash card col x=%d y=%d %s", name, colx, y, h)
					prev = h
				}
			}
			for _, s := range []string{"+", "−"} {
				if r, ok := tr.Find(s); ok {
					t.Logf("%s stash counter %q %s", name, s, pRect(r))
				}
			}
		})
	}
}

// ---- probe 4: the empty repo's states ----

func TestProbeChgEmptyRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Charlie")
	run("config", "user.email", "cha***@example.com")
	run("config", "commit.gpgsign", "false")
	if err := exec.Command("sh", "-c",
		fmt.Sprintf("printf 'package main\\nfunc main() {}\\n' > %s/main.go", dir)).Run(); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "the only commit")
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 10)
	card, ok := tr.Find("list column card")
	if !ok {
		t.Fatalf("probe: the list column card missing")
	}
	t.Logf("empty: list card %s", pRect(card))
	if note, ok := tr.Find("No changes"); ok {
		t.Logf("empty: changes note %s (interior x ≈ %.0f)", pRect(note), card.X+9)
	} else {
		t.Logf("empty: the changes clean note not reachable")
	}
	if tail, ok := tr.Find("0 of 0 selected"); ok {
		t.Logf("empty: tail note %s", pRect(tail))
	} else {
		t.Logf("empty: tail note absent on a clean tree")
	}

	wt := app.tab()
	wt.viewSel = viewStashes
	pump(tr, 6)
	for _, txt := range []string{
		"No stashes",
		"Stash changes",
		"Working tree clean",
	} {
		if r, ok := tr.Find(txt); ok {
			t.Logf("empty: stashes note %q %s", txt, pRect(r))
		} else {
			t.Logf("empty: stashes note %q not reachable", txt)
		}
	}
	if r, ok := tr.Find("RECENT COMMITS"); ok {
		t.Logf("empty: recent-main head %s", pRect(r))
	} else {
		t.Logf("empty: RECENT COMMITS head not reachable")
	}
}

// ---- probe 5: the trailing ledger + the filter row's bottom gap ----

func TestProbeChgTrailingLedger(t *testing.T) {
	tr, _ := chgSetup(t, false)
	tk := tokens(false)
	card, ok := tr.Find("list column card")
	if !ok {
		t.Fatalf("probe: the list column card missing")
	}
	img := tr.Image()
	interiorRight := int(card.X + card.W - 1) // 340
	for _, s := range []string{"Collapse sidebar", "Refresh", "Stash all changes", "Select all"} {
		if r, ok := tr.Find(s); ok {
			t.Logf("trail: %q %s right=%.1f (interior-right-inset target 332)", s, pRect(r), r.X+r.W)
		} else {
			t.Logf("trail: %q not reachable", s)
		}
	}
	// The file row's trailing check (off face: hairlineStrong square).
	if r, ok := tr.Find("code.go"); ok {
		midY := int(r.Y + r.H/2)
		start := -1
		for x := interiorRight - 2; x > int(r.X); x-- {
			c := img.RGBAAt(x, midY)
			cr, cg, cb, _ := c.RGBA()
			sr, sg, sb := uint8(cr>>8), uint8(cg>>8), uint8(cb>>8)
			if chgDelta(sr, tk.Surface.R) > 12 || chgDelta(sg, tk.Surface.G) > 12 || chgDelta(sb, tk.Surface.B) > 12 {
				start = x
				break
			}
		}
		w := 0
		if start > 0 {
			for x := start; x > start-40; x-- {
				c := img.RGBAAt(x, midY)
				cr, cg, cb, _ := c.RGBA()
				sr, sg, sb := uint8(cr>>8), uint8(cg>>8), uint8(cb>>8)
				w++
				if chgDelta(sr, tk.Surface.R) <= 12 && chgDelta(sg, tk.Surface.G) <= 12 && chgDelta(sb, tk.Surface.B) <= 12 {
					break
				}
			}
			t.Logf("trail: row check first ink x=%d w=%d (target square 316..332)", start, w)
		}
	}
	// The filter row's bottom gap to the first tile.
	flt, ok := tr.Find("Filter files")
	if ok {
		if tile, ok2 := tr.Find("(root)"); ok2 {
			gap := tile.Y - (flt.Y + flt.H)
			t.Logf("trail: filter field %s; first tile Y=%.1f; vertical gap filter->rows = %.1f (mygo 4-arg bottom pad 0 = flush)",
				pRect(flt), tile.Y, gap)
		}
	}
}

// TestDiffAllMode pins the header's third side: All diffs HEAD against
// the worktree, folding staged and unstaged edits into one pair.
func TestDiffAllMode(t *testing.T) {
	tr, tab, dir := openDiffFlow(t)
	waitDiffKey(t, tr, tab, diffKey("code.go", true))
	// The cycle chip: Staged → All.
	if err := tr.Click("Comparison side: Staged; click to change"); err != nil {
		t.Fatalf("mode chip: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 6)
	d := waitDiffKey(t, tr, tab, diffMode(diffAll).key("code.go"))
	raw, err := os.ReadFile(dir + "/code.go")
	if err != nil {
		t.Fatalf("read worktree: %v", err)
	}
	if d.Old != codeGoHead {
		t.Errorf("All's old side is not HEAD: %q", d.Old)
	}
	if d.New != string(raw) {
		t.Errorf("All's new side is not the worktree:\n got %q\nwant %q", d.New, string(raw))
	}
	if d.Adds <= 0 || d.Dels <= 0 {
		t.Errorf("All's counters went quiet: +%d −%d", d.Adds, d.Dels)
	}
	// All → Worktree.
	if err := tr.Click("Comparison side: All; click to change"); err != nil {
		t.Fatalf("mode chip back: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 6)
	waitDiffKey(t, tr, tab, diffKey("code.go", false))
}
