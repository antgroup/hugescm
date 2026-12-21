package serow

// graph_test.go covers commit graph routing and rows.

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// alternatingMergeRepo builds root, then N cycles of (branch off the
// mainline tip, one branch commit, --no-ff merge back). The timestamps
// ascend, so --date-order alternates merge, branch, merge, branch — the
// two-lane diamond chain of the report.
func alternatingMergeRepo(t *testing.T, n int) string {
	t.Helper()
	dir := t.TempDir()
	stamp := int64(1600000000)
	run := func(ts int64, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			fmt.Sprintf("GIT_COMMITTER_DATE=%d +0000", ts),
			fmt.Sprintf("GIT_AUTHOR_DATE=%d +0000", ts))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(dir+"/"+name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run(stamp, "init", "-q", "--initial-branch=main")
	run(stamp, "config", "user.name", "Charlie")
	run(stamp, "config", "user.email", "charlie@example.com")
	run(stamp, "config", "commit.gpgsign", "false")
	write("root.txt", "root\n")
	run(stamp, "add", ".")
	run(stamp, "commit", "-q", "-m", "root")
	for i := 1; i <= n; i++ {
		stamp += 100
		run(stamp, "checkout", "-qb", fmt.Sprintf("pr/%d", i))
		write(fmt.Sprintf("pr%d.txt", i), fmt.Sprintf("pr %d\n", i))
		run(stamp, "add", ".")
		run(stamp, "commit", "-q", "-m", fmt.Sprintf("PullRequest: %d the branch tip", 1400+i))
		stamp += 100
		run(stamp, "checkout", "-q", "main")
		write(fmt.Sprintf("main%d.txt", i), fmt.Sprintf("main %d\n", i))
		run(stamp, "add", ".")
		run(stamp, "commit", "-q", "-m", fmt.Sprintf("mainline %d", i))
		run(stamp, "merge", "-q", "--no-ff", "-m", fmt.Sprintf("Merge PR %d", 1400+i), fmt.Sprintf("pr/%d", i))
	}
	return dir
}

// TestGraphClaimedLaneHasNoFloatingStub checks a claimed lane starts low.
func TestGraphClaimedLaneHasNoFloatingStub(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{true, false} {
		name := map[bool]string{true: "dark", false: "light"}[dark]
		t.Run(name, func(t *testing.T) {
			resetAppState()
			dir := alternatingMergeRepo(t, 4)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tr := ui.NewTester(app.view, float32(900), float32(640))
			tr.SetDark(dark)
			wt := app.tab()
			deadline := time.Now().Add(slowWait(8 * time.Second))
			for len(wt.commitsSnapshot()) == 0 && time.Now().Before(deadline) {
				pump(tr, 3)
			}
			wt.viewSel = viewGraph
			app.invalidate()
			pump(tr, 8)
			g := wt.graphData.g
			rows := wt.commitsSnapshot()
			// Find a row that claims a new lane for a parent: the merge
			// rows (a hash below it, none above it).
			row, kk := -1, -1
			for i, gr := range g {
				for _, k := range gr.links {
					if k == gr.lane || k < 0 || k >= len(gr.afterHashes) || k >= len(gr.topHashes) {
						continue
					}
					if gr.topHashes[k] == "" && gr.afterHashes[k] != "" {
						row, kk = i, k
					}
				}
				if row >= 0 {
					break
				}
			}
			if row < 0 {
				t.Fatalf("%s: the fixture walk never claimed a parent lane: %+v", name, g)
			}
			if err := tr.Click(rows[row].Message); err != nil {
				t.Fatalf("%s: the merge row %q never showed: %v", name, rows[row].Message, tr.Texts())
			}
			pump(tr, 4)
			card, ok := tr.Find("list column card")
			if !ok {
				t.Fatalf("%s: the list card never showed", name)
			}
			rr, ok := selectedRowBand(tr.Image(), card, 1, tokens(dark))
			if !ok {
				t.Fatalf("%s: no selected band for %q", name, rows[row].Message)
			}
			img := tr.Image()
			tk := tokens(dark)
			laneColors := graphLaneColors(tk)
			want := laneColors[kk%len(laneColors)]
			near := func(c interface{ RGBA() (r, g, b, a uint32) }) bool {
				r, g2, b, _ := c.RGBA()
				return abs64(int(r>>8), int(want.R)) <= 48 &&
					abs64(int(g2>>8), int(want.G)) <= 48 &&
					abs64(int(b>>8), int(want.B)) <= 48
			}
			// laneXDip mirrors graphBody: row padding sz.gap (8) + 3 +
			// lane*stride (9). The selected band is inset by its radius,
			// so the row's true bottom comes from dotY + rowH/2.
			sz := sizes()
			dstX := rr.X + 8 + 3 + float32(kk)*9
			dotY := rr.Y + rr.H/2
			bottom := dotY + sz.RowH/2
			// No ink in the claimed lane's column between the dot and
			// four DIP above the row's bottom — the old stub filled it.
			// (bottom-6 clears the arc's own anti-aliased arrival tail.)
			stub := 0
			for y := int(dotY + 2); y <= int(bottom-6); y++ {
				for x := int(dstX - 0.6); x <= int(dstX+0.6); x++ {
					if near(img.RGBAAt(x, y)) {
						stub++
					}
				}
			}
			if stub > 0 {
				t.Errorf("%s: the claimed lane %d still floats %d ink pixels above its landing in row %q (dstX %.1f, dot %.1f, bottom %.1f)",
					name, kk, stub, rows[row].Message, dstX, dotY, bottom)
			}
			// The edge itself must land: ink in the lane's column at the
			// row's last DIP (the arc's vertical-tangent arrival).
			land := 0
			for y := int(bottom - 2); y <= int(bottom-1); y++ {
				for x := int(dstX - 0.6); x <= int(dstX+0.6); x++ {
					if near(img.RGBAAt(x, y)) {
						land++
					}
				}
			}
			if land == 0 {
				t.Errorf("%s: the parent edge never lands on lane %d at the row's bottom (dstX %.1f)", name, kk, dstX)
			}
		})
	}
}

// TestGraphLaneGolden pins the lane drawing as pixels: the alternating
// merge fixture in both appearances, its arcs and dots compared with the
// committed baseline (SEROW_GOLDEN=1; see golden_test.go).
func TestGraphLaneGolden(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	const wantCommits = 13 // root + four cycles of branch, mainline and merge
	dir := alternatingMergeRepo(t, 4)
	for _, dark := range []bool{true, false} {
		name := "graph-lanes-dark"
		if !dark {
			name = "graph-lanes-light"
		}
		t.Run(name, func(t *testing.T) {
			resetAppState()
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tr := ui.NewTester(app.view, float32(900), float32(640))
			tr.SetDark(dark)
			wt := app.tab()
			deadline := time.Now().Add(slowWait(8 * time.Second))
			for len(wt.commitsSnapshot()) < wantCommits && time.Now().Before(deadline) {
				pump(tr, 3)
			}
			if got := len(wt.commitsSnapshot()); got < wantCommits {
				t.Fatalf("the fixture walk has %d commits, want %d", got, wantCommits)
			}
			wt.viewSel = viewGraph
			app.invalidate()
			pump(tr, 8)
			matchGolden(t, name, tr)
		})
	}
}

// TestGraphLaneDumpPNG writes the two appearances of the alternating
// fixture to bin/serow: the lane joins' visual pass artifact.
func TestGraphLaneDumpPNG(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	out := "../../bin/serow"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := alternatingMergeRepo(t, 6)
	for _, dark := range []bool{true, false} {
		resetAppState()
		if err := app.openTab(dir); err != nil {
			t.Fatalf("open: %v", err)
		}
		tr := ui.NewTester(app.view, float32(900), float32(640))
		tr.SetDark(dark)
		wt := app.tab()
		deadline := time.Now().Add(slowWait(8 * time.Second))
		for len(wt.commitsSnapshot()) == 0 && time.Now().Before(deadline) {
			pump(tr, 3)
		}
		wt.viewSel = viewGraph
		app.invalidate()
		pump(tr, 8)
		name := "graph-lanes-dark.png"
		if !dark {
			name = "graph-lanes-light.png"
		}
		if shotsEnabled() {
			settleShot(tr)
			f, err := os.Create(out + "/" + name)
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, tr.Image()); err != nil {
				f.Close()
				t.Fatal(err)
			}
			f.Close()
		}
	}
}

// datedGraphRepo builds four commits with distinct years (the date cell
// labels stay unique and deterministic) and one long branch ref on the
// third row — the shape that overflowed.
func datedGraphRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(stamp string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+stamp, "GIT_AUTHOR_DATE="+stamp)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(dir+"/"+name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("", "init", "-q", "--initial-branch=main")
	run("", "config", "user.name", "Charlie")
	run("", "config", "user.email", "charlie@example.com")
	run("", "config", "commit.gpgsign", "false")
	write("code.go", "package zeta\n\nfunc one() {}\n")
	run("1546300800 +0000", "add", "code.go")
	run("1546300800 +0000", "commit", "-q", "-m", "one")
	run("", "checkout", "-qb", "feature/lane")
	write("feature.go", "package zeta\n\nfunc feature() {}\n")
	run("1577836800 +0000", "add", "feature.go")
	run("1577836800 +0000", "commit", "-q", "-m", "feature: add the feature entry point")
	run("", "checkout", "-q", "main")
	write("main.go", "package main\n\nfunc main() {}\n")
	run("1609459200 +0000", "add", "main.go")
	run("1609459200 +0000", "commit", "-q", "-m", "main: program entry alongside the feature work")
	run("1640995200 +0000", "merge", "-q", "--no-ff", "-m", "merge feature/lane into main", "feature/lane")
	return dir
}

func TestGraphRowDateStaysInCard(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := datedGraphRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	wt := app.tab()
	wt.viewSel = viewGraph
	app.invalidate()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for len(wt.commitsSnapshot()) == 0 && time.Now().Before(deadline) {
		pump(tr, 3)
	}
	pump(tr, 6)
	if !tr.HasText("feature/lane") {
		t.Fatalf("the graph's branch chip never showed: %v", tr.Texts())
	}
	// The feature commit's date label is unique among the fixture's years.
	date, ok := tr.Find("'20")
	if !ok {
		t.Fatalf("the feature row's date cell never showed: %v", tr.Texts())
	}
	card, ok := tr.Find("list column card")
	if !ok {
		t.Fatalf("the list column card never showed")
	}
	sz := sizes()
	// The row pads its tail by sz.gap inside the card; one DIP of slack
	// for the border's own rounding.
	if date.X < card.X {
		t.Errorf("the date cell starts left of the card: %.1f < %.1f", date.X, card.X)
	}
	if right := card.X + card.W - sz.Gap; date.X+date.W > right+1 {
		t.Errorf("the date cell overflows the card: %.1f..%.1f past the row's right padding %.1f (card %.1f..%.1f)",
			date.X, date.X+date.W, right, card.X, card.X+card.W)
	}
}

// mergebackRepo builds the D2 fixture: a small history whose walk carries
// BOTH kinds of left-side joins plus the forward bows, so one repository
// answers the whole acceptance. Its merge-back needs the back-merge (a
// merge commit whose parent is already on a lane to ITS left when the
// walk reaches it) — dumpGitRepo's single merge never produces one.
func mergebackRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	// Every commit (merges included) stamps its own date, so the walk's
	// reverse-chronological order is topological and the lane walk is
	// deterministic whatever the machine clock does mid-test.
	step := 0
	nextStamp := func() string {
		step++
		return fmt.Sprintf("%d +0000", 1700000000+step*60)
	}
	datedRun := func(args ...string) {
		t.Helper()
		stamp := nextStamp()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+stamp, "GIT_AUTHOR_DATE="+stamp)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	commit := func(msg, file, body string) {
		t.Helper()
		if err := os.WriteFile(dir+"/"+file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRun("add", file)
		datedRun("commit", "-q", "-m", msg)
	}
	gitRun("init", "-q", "--initial-branch=main")
	gitRun("config", "user.name", "Charlie")
	gitRun("config", "user.email", "charlie@example.com")
	gitRun("config", "commit.gpgsign", "false")
	commit("base one", "code.go", "package zeta\n\nfunc one() {}\n")
	commit("base two", "code.go", "package zeta\n\nfunc two() {}\n")
	// The forward merge: the walk's tip carries it on lane 0 and the
	// feature lane opens to its right — the FORWARD bow's case.
	datedRun("checkout", "-qb", "feature/lane")
	commit("feature work", "feature.go", "package zeta\n\nfunc feature() {}\n")
	datedRun("checkout", "-q", "main")
	datedRun("merge", "--no-ff", "-m", "mainline: fold the feature lane", "feature/lane")
	commit("side work on main", "code.go", "package zeta\n\nfunc side() {}\n")
	// The back-merge: merging an ADVANCED main back into the feature lane
	// gives the walk's tip a second parent on main's lane. The walk then
	// hands main's line that lane-1 slot, so the mainline MERGE (row 2)
	// folds BACK DOWN to lane 0 (k=0 < lane=1) — the D2 bug's exact
	// shape — while the tip and the feature row still bow forward.
	// Walk as realized (checked against layoutGraph): back-merge
	// lane0 links[0 1], side-work lane1 vertical, fold lane1 links[1 0],
	// feature lane0 links[1], base two / base one vertically under lane 1.
	datedRun("checkout", "-q", "feature/lane")
	datedRun("merge", "--no-ff", "-m", "back-merge: main into feature", "main")
	return dir
}

// TestGraphMergebackEdgeInk pins D2: every parent edge with k < lane keeps
// its ink at or left of the source lane's x (tolerance 0.5 dip), and every
// k > lane edge still bows right around the two lanes' midpoint.
func TestGraphMergebackEdgeInk(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{false, true} {
		for _, sc := range []int{1, 2} {
			name := fmt.Sprintf("%s-dpr%d", map[bool]string{true: "dark", false: "light"}[dark], sc)
			t.Run(name, func(t *testing.T) {
				resetAppState()
				dir := mergebackRepo(t)
				if err := app.openTab(dir); err != nil {
					t.Fatalf("open: %v", err)
				}
				tr := ui.NewTester(app.view, float32(1100), float32(720))
				if dark {
					tr.SetDark(true)
				}
				tr.SetScale(float32(sc))
				pump(tr, 6)
				wt := app.tab()
				// The walk lands on a background loader.
				deadline := time.Now().Add(slowWait(8 * time.Second))
				for time.Now().Before(deadline) && len(wt.commitsSnapshot()) == 0 {
					tr.Frame()
					time.Sleep(25 * time.Millisecond)
				}
				if len(wt.commitsSnapshot()) == 0 {
					t.Fatalf("%s: the walk never landed: %v", name, tr.Texts())
				}
				wt.viewSel = viewGraph
				app.invalidate()
				pump(tr, 8)
				g := wt.graphData.g
				tk := tokens(dark)
				laneColors := graphLaneColors(tk)
				scale := float32(sc)
				listCard, ok := tr.Find("list column card")
				if !ok {
					t.Fatalf("%s: the list card never showed: %v", name, tr.Texts())
				}
				nearC := func(c interface{ RGBA() (r, g, b, a uint32) }, want s.Color) bool {
					r, g2, b, _ := c.RGBA()
					return abs64(int(r>>8), int(want.R)) <= 48 &&
						abs64(int(g2>>8), int(want.G)) <= 48 &&
						abs64(int(b>>8), int(want.B)) <= 48
				}

				// Gather the parent edges from the layout first — the
				// fixture sanity rides the same walk the painter uses.
				rows := wt.commitsSnapshot()
				if len(rows) != len(g) {
					t.Fatalf("%s: the layout and the rows disagree: %d vs %d", name, len(rows), len(g))
				}
				for i, gr := range g {
					msg := rows[i].Message
					if len(msg) > 24 {
						msg = msg[:24]
					}
					t.Logf("%s walk row%d %s %q parents=%v lane=%d links=%v lanes=%d", name, i,
						rows[i].Hash[:7], msg, rows[i].Parents, gr.lane, gr.links, gr.lanes)
				}
				type gedge struct {
					row  int
					lane int
					k    int
					left bool
				}
				var lefts, rights []gedge
				for i, gr := range g {
					for _, k := range gr.links {
						if k == gr.lane || k < 0 || k >= gr.lanes {
							continue
						}
						e := gedge{row: i, lane: gr.lane, k: k}
						if k < gr.lane {
							e.left = true
							lefts = append(lefts, e)
						} else {
							rights = append(rights, e)
						}
					}
				}
				if len(lefts) == 0 || len(rights) == 0 {
					t.Fatalf("%s: the fixture walk lost an edge kind (lefts %d rights %d): %+v", name, len(lefts), len(rights), g)
				}

				// rowRect: click the row by subject and read the pick's
				// sunken2 wash band off the list card (the Graph rows
				// carry no rect label; D3's idiom).
				rowRect := func(subject string) ui.Rect {
					if err := tr.Click(subject); err != nil {
						t.Fatalf("%s: the graph row %q never showed: %v", name, subject, tr.Texts())
					}
					pump(tr, 4)
					rr, ok := selectedRowBand(tr.Image(), listCard, int(scale), tk)
					if !ok {
						t.Fatalf("%s: no selected shelf band for %q", name, subject)
					}
					return rr
				}
				// laneXDip mirrors graphBody's own arithmetic: the row's
				// PaddingX(sz.gap 8) + the zone's 3 + lane*stride(9).
				laneXDip := func(rrX float32, l int) float32 {
					return rrX + float32(8) + 3 + float32(l)*float32(9)
				}

				// One click per row that owns edges: all its scans share
				// one image (the click's wash state does not matter to
				// the zone ink except the picked row's own punch).
				need := map[int]bool{}
				for _, e := range append(append([]gedge{}, lefts...), rights...) {
					need[e.row] = true
				}
				rects := map[int]ui.Rect{}
				imgs := map[int]*image.RGBA{}
				for i := range g {
					if !need[i] {
						continue
					}
					rects[i] = rowRect(rows[i].Message)
					imgs[i] = tr.Image()
				}

				for _, e := range lefts {
					rr := rects[e.row]
					srcX := laneXDip(rr.X, e.lane)
					dotY := rr.Y + rr.H/2
					// The merge-back edge runs from the src dot down to the
					// dst lane at the row's bottom; with the fix its ink is
					// monotonic leftward — nothing of the edge color may
					// ride right of the src line (tolerance 0.5 dip: the
					// stroke's half-width hides LEFT of src by then, since
					// the nearest center x at the scan's top is src−0.8).
					maxX := float32(srcX * scale)
					found := 0
					for y := int((dotY + 3) * scale); y <= int((rr.Y+rr.H-1)*scale); y++ {
						for x := int(srcX*scale) + 1; x <= int(srcX*scale)+int(9*scale); x++ {
							if nearC(imgs[e.row].RGBAAt(x, y), laneColors[e.k%len(laneColors)]) {
								found++
								if float32(x) > maxX {
									maxX = float32(x)
								}
							}
						}
					}
					t.Logf("%s row%d lane%d->lane%d left-join scan: find=%d maxX-src=%.1f dip",
						name, e.row, e.lane, e.k, found, (maxX-srcX*scale)/scale)
					if found > 0 {
						t.Errorf("%s row%d: the merge-back lane%d->lane%d still carries ink right of the source line (maxX−src=%.1f dip)",
							name, e.row, e.lane, e.k, (maxX-srcX*scale)/scale)
					}
				}
				for _, e := range rights {
					rr := rects[e.row]
					srcX := laneXDip(rr.X, e.lane)
					dstX := laneXDip(rr.X, e.k)
					dotY := rr.Y + rr.H/2
					// The forward bow's apex sits at the two lanes' mid,
					// y = dot + (rowH−dotY)/2 — inside the band the scan
					// covers (and clear of the HEAD ring's reach: its 4.8
					// radius ends x = lane±3.75 by dotY+4, the window
					// starts at mid−1 ≥ lane+3.5).
					midX := (srcX + dstX) / 2
					found := 0
					for y := int((dotY + 4) * scale); y <= int((dotY+6.5)*scale); y++ {
						for x := int((midX - 1) * scale); x <= int((midX+1)*scale); x++ {
							if nearC(imgs[e.row].RGBAAt(x, y), laneColors[e.k%len(laneColors)]) {
								found++
							}
						}
					}
					t.Logf("%s row%d lane%d->lane%d forward-bow scan: find=%d near mid %.1f",
						name, e.row, e.lane, e.k, found, midX)
					if found == 0 {
						t.Errorf("%s row%d: the forward lane%d->lane%d edge lost its rightward bow around mid %.1f",
							name, e.row, e.lane, e.k, midX)
					}
				}
				_ = dir
			})
		}
	}
}

func abs64(a, b int) int {
	if a < b {
		return b - a
	}
	return a - b
}

func TestAutoReposeFileClickOpensPatch(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 10)
	wt := app.tab()
	if wt == nil {
		t.Fatal("no tab")
	}
	wt.viewSel = viewGraph
	app.invalidate()
	pump(tr, 6)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && len(wt.commitsSnapshot()) == 0 {
		pump(tr, 3)
	}
	// The landing face: no explicit pick, the tip posed.
	wt.mu.Lock()
	pick := wt.selCommit
	wt.mu.Unlock()
	if pick != "" {
		t.Fatalf("the landing face already holds a pick: %q", pick)
	}
	for time.Now().Before(deadline) {
		wt.mu.Lock()
		loaded := wt.commitFilesLoadedFor != ""
		n := len(wt.commitFiles)
		wt.mu.Unlock()
		if loaded && n > 0 {
			break
		}
		pump(tr, 3)
	}
	pump(tr, 4)
	if err := tr.Click("feature.go"); err != nil {
		t.Fatalf("the landing card's file row is not clickable: %v", err)
	}
	pump(tr, 10)
	wt.mu.Lock()
	pinned := wt.selCommit
	opened := wt.selCommitFile
	wt.mu.Unlock()
	if pinned == "" || opened != "feature.go" {
		t.Fatalf("the click left pick=%q opened=%q", pinned, opened)
	}
	if !tr.HasText("Back to detail") {
		t.Fatalf("the patch face never opened from the landing card: %v", tr.Texts())
	}
}
