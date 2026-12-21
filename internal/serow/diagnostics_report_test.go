package serow

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// ---- parity ----

func TestDiagnosticReportParity(t *testing.T) {
	diagnosticsHasGit(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	zb, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer zb.Close()
	zrep, err := zb.Diagnostics(context.Background())
	if err != nil {
		t.Fatalf("zeta diagnostics: %v", err)
	}
	diagnosticsReportShape(t, zrep, "zeta")

	grep := diagnosticsRunGit(t, scratchGitRepo(t, diagnosticsSeed))
	diagnosticsReportShape(t, grep, "git")

	// zeta has no lfs row; git has it last.
	for _, c := range grep.Checks {
		if c.ID == git.DiagnosticLFS {
			return
		}
	}
	t.Fatal("git report lost the lfs check")
}

// TestDiagnosticIgnoreFindings pins the helper's threshold and folding.
func TestDiagnosticIgnoreFindings(t *testing.T) {
	entries := func(names ...string) []git.FileEntry {
		out := make([]git.FileEntry, 0, len(names))
		for _, n := range names {
			out = append(out, git.FileEntry{Path: n, Marks: "??"})
		}
		return out
	}
	if git.DiagnosticIgnoreFindings(entries("src/a.go", "src/b.go")) != nil {
		t.Fatal("a thin crowd must stay silent")
	}
	crowd := make([]string, 0, git.DiagnosticIgnoreMinFiles)
	for i := range git.DiagnosticIgnoreMinFiles {
		crowd = append(crowd, fmt.Sprintf("junk/f%d.txt", i))
	}
	f := git.DiagnosticIgnoreFindings(entries(crowd...))
	if f == nil {
		t.Fatal("a 20-file crowd must report")
	}
	if !strings.Contains(f[0].Title, fmt.Sprintf("%d untracked files", git.DiagnosticIgnoreMinFiles)) {
		t.Fatalf("title lost the population: %+v", f[0])
	}
	// Nineteen is the no-crowd boundary.
	if git.DiagnosticIgnoreFindings(entries(crowd[:git.DiagnosticIgnoreMinFiles-1]...)) != nil {
		t.Fatal("19 files must stay silent")
	}
	// Root files, whatever their number, have no directory to cluster.
	roots := make([]string, 0, 30)
	for i := range 30 {
		roots = append(roots, fmt.Sprintf("f%d.txt", i))
	}
	if git.DiagnosticIgnoreFindings(entries(roots...)) != nil {
		t.Fatal("root-level files must never report")
	}
	// Two crowds answer two findings, one target each.
	both := append([]string{}, crowd...)
	for i := range git.DiagnosticIgnoreMinFiles {
		both = append(both, fmt.Sprintf("other/f%d.txt", i))
	}
	f = git.DiagnosticIgnoreFindings(entries(both...))
	if len(f) != 2 {
		t.Fatalf("two crowds answer two findings (one affordance each), got %d", len(f))
	}
	targets := map[string]bool{}
	for _, d := range f {
		if d.Action == nil || d.Action.Kind != git.DiagnosticActionIgnore || d.Action.Target == "" {
			t.Fatalf("crowd finding lacks the ignore affordance: %+v", d)
		}
		targets[d.Action.Target] = true
	}
	if !targets["junk"] || !targets["other"] {
		t.Fatalf("affordance targets lost a crowd: %v", targets)
	}
	if git.DiagnosticIgnoreFindings([]git.FileEntry{{Path: "junk/f0.txt", Marks: "M "}}) != nil {
		t.Fatal("tracked rows must not count")
	}
}

// TestDiagnosticIdentFindings pins the folded voice on each half.
func TestDiagnosticIdentFindings(t *testing.T) {
	if git.DiagnosticIdentFindings("Tester", "tes***@example.com") != nil {
		t.Fatal("a full identity must stay silent")
	}
	f := git.DiagnosticIdentFindings("", "")
	if len(f) != 1 || f[0].Severity != git.DiagnosticWarn {
		t.Fatalf("findings = %+v", f)
	}
	if !strings.Contains(f[0].Title, "user.name") || !strings.Contains(f[0].Title, "user.email") {
		t.Fatalf("title lost the halves: %+v", f[0])
	}
	if f := git.DiagnosticIdentFindings("Tester", ""); len(f) != 1 ||
		!strings.Contains(f[0].Title, "user.email") || strings.Contains(f[0].Title, "user.name") {
		t.Fatalf("half-missing findings = %+v", f)
	}
}

// ---- squarify ----

// TestDiagnosticSquarifyRows pins the golden row-flush cases.
func TestDiagnosticSquarifyRows(t *testing.T) {
	if got := git.DiagnosticSquarifyRows(nil, 4); got != nil {
		t.Fatalf("nil input = %v, want nil", got)
	}
	if got := git.DiagnosticSquarifyRows([]float64{}, 4); got != nil {
		t.Fatalf("empty input = %v, want nil", got)
	}
	if got := git.DiagnosticSquarifyRows([]float64{0, 0, 0}, 4); got != nil {
		t.Fatalf("all-zero input = %v, want nil (nothing to size)", got)
	}
	if got := git.DiagnosticSquarifyRows([]float64{7}, 4); !reflect.DeepEqual(got, [][]int{{0}}) {
		t.Fatalf("one value = %v, want [[0]]", got)
	}

	// The strict flush test keeps the equal pair in one row.
	if got := git.DiagnosticSquarifyRows([]float64{1, 1}, 1); !reflect.DeepEqual(got, [][]int{{0, 1}}) {
		t.Fatalf("equal pair in a square = %v, want [[0 1]]", got)
	}

	// Two big values split into two rows.
	if got := git.DiagnosticSquarifyRows([]float64{100, 1}, 4); !reflect.DeepEqual(got, [][]int{{0}, {1}}) {
		t.Fatalf("dominant pair = %v, want [[0] [1]]", got)
	}

	// Eight equal tiles in 4:1 seat two per band.
	eight := git.DiagnosticSquarifyRows([]float64{1, 1, 1, 1, 1, 1, 1, 1}, 4)
	if !reflect.DeepEqual(eight, [][]int{{0, 1}, {2, 3}, {4, 5}, {6, 7}}) {
		t.Fatalf("eight equal in 4:1 = %v, want four ordered pairs", eight)
	}

	// Extreme width gives every tile its own band.
	skinny := git.DiagnosticSquarifyRows([]float64{1, 1, 1, 1}, 8)
	if !reflect.DeepEqual(skinny, [][]int{{0}, {1}, {2}, {3}}) {
		t.Fatalf("four equal in 8:1 = %v, want one tile per band", skinny)
	}

	// A zero-sized value flushes alone.
	if got := git.DiagnosticSquarifyRows([]float64{1, 0, 1}, 4); !reflect.DeepEqual(got, [][]int{{0}, {1}, {2}}) {
		t.Fatalf("zero among nonzeros = %v, want [[0] [1] [2]]", got)
	}

	// Determinism: identical inputs, identical groups, twice over.
	a := git.DiagnosticSquarifyRows([]float64{3, 7, 2, 9, 4}, 4)
	if b := git.DiagnosticSquarifyRows([]float64{3, 7, 2, 9, 4}, 4); !reflect.DeepEqual(a, b) {
		t.Fatalf("squarify is not deterministic: %v vs %v", a, b)
	}
	// Determinism survives the aspect fallback too.
	if b := git.DiagnosticSquarifyRows([]float64{3, 7, 2, 9, 4}, 0); !reflect.DeepEqual(a, b) {
		t.Fatalf("aspect fallback ≠ nominal 4:1: %v vs %v", a, b)
	}
}

// TestDiagnosticCanAbortParity pins the availability bit.
func TestDiagnosticCanAbortParity(t *testing.T) {
	diagnosticsHasGit(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	zb, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer zb.Close()
	if zb.CanDiagnosticAbort() {
		t.Fatal("zeta must answer CanDiagnosticAbort false")
	}
	if err := zb.DiagnosticAbort(context.Background()); err == nil {
		t.Fatal("zeta abort must error, not silently no-op")
	}
	gb := diagnosticsOpenGit(t, scratchGitRepo(t, diagnosticsSeed))
	if !gb.CanDiagnosticAbort() {
		t.Fatal("git must answer CanDiagnosticAbort true")
	}
}

// TestDiagnosticObjectTree pins sort order, byte sums and the empty nil
// contract.
func TestDiagnosticObjectTree(t *testing.T) {
	if got := git.DiagnosticObjectTree(nil); got != nil {
		t.Fatalf("nil rows = %+v, want nil map", got)
	}
	if got := git.DiagnosticObjectTree([]git.DiagnosticBlob{}); got != nil {
		t.Fatalf("empty rows = %+v, want nil map", got)
	}

	rows := []git.DiagnosticBlob{
		{Path: "assets/video.bin", Size: 200},
		{Path: "assets/img/tiny", Size: 10},
		{Path: "docs/readme.md", Size: 50},
		{Path: "docs/aaa.md", Size: 50}, // file tie with readme.md: name asc
		{Path: "scratch.tmp", Size: 20},
		{Path: "beta/leaf", Size: 15},
		{Path: "alpha/leaf", Size: 15}, // dir tie with beta/: name asc
	}
	root := git.DiagnosticObjectTree(rows)
	if root == nil {
		t.Fatal("rows aggregated as nil")
	}
	if root.Name != "" || root.Path != "" {
		t.Fatalf("root identity: name=%q path=%q, want the empty seat", root.Name, root.Path)
	}
	if root.Bytes != 360 {
		t.Fatalf("root Bytes = %d, want 360 (200+10+50+50+20+15+15)", root.Bytes)
	}
	diagnosticsMapAssertBytes(t, root)

	// Dir sort pin: size desc, equal weights in name order.
	if got := diagnosticsMapNames(root.Children, func(n *git.DiagnosticMapNode) string { return n.Name }); len(got) == 0 ||
		got[0] != "assets" || got[1] != "docs" || got[2] != "alpha" || got[3] != "beta" || len(got) != 4 {
		t.Fatalf("root children = %v, want [assets docs alpha beta] — dirs size desc, ties by name", got)
	}
	// File sort pin: one root file, no tie to sort.
	if got := diagnosticsMapNames(root.Files, func(f *git.DiagnosticMapFile) string { return f.Name }); len(got) != 1 || got[0] != "scratch.tmp" {
		t.Fatalf("root files = %v, want [scratch.tmp]", got)
	}

	// Nested dirs nest; the tie inside docs keeps aaa ahead of readme.
	docs := diagnosticsMapChildOf(t, root, "docs")
	if docs.Bytes != 100 {
		t.Fatalf("docs Bytes = %d, want 100", docs.Bytes)
	}
	if got := diagnosticsMapNames(docs.Files, func(f *git.DiagnosticMapFile) string { return f.Name }); len(got) != 2 ||
		got[0] != "aaa.md" || got[1] != "readme.md" {
		t.Fatalf("docs files = %v, want [aaa.md readme.md] — size tie, name asc", got)
	}
	if f := diagnosticsMapFileOf(t, docs, "readme.md"); f.Path != "docs/readme.md" {
		t.Fatalf("readme.md Path = %q, want the full object path", f.Path)
	}
	assets := diagnosticsMapChildOf(t, root, "assets")
	if got := diagnosticsMapNames(assets.Children, func(n *git.DiagnosticMapNode) string { return n.Name }); len(got) != 1 || got[0] != "img" {
		t.Fatalf("assets children = %v, want [img]", got)
	}
	if img := diagnosticsMapChildOf(t, assets, "img"); img.Bytes != 10 {
		t.Fatalf("img Bytes = %d, want 10 (its own tiny row)", img.Bytes)
	}
	if f := diagnosticsMapFileOf(t, assets, "video.bin"); f.Size != 200 || f.Path != "assets/video.bin" {
		t.Fatalf("video.bin = %+v", f)
	}
}

// TestDiagnosticObjectTreeDedupe pins one row per path and directory wins.
func TestDiagnosticObjectTreeDedupe(t *testing.T) {
	root := git.DiagnosticObjectTree([]git.DiagnosticBlob{
		{Path: "dup/one", Size: 100},
		{Path: "dup/one", Size: 40},
		{Path: "dup/one", Size: 70},
	})
	if root.Bytes != 100 {
		t.Fatalf("deduped root Bytes = %d, want 100 (the largest row wins)", root.Bytes)
	}
	if root.Files != nil {
		t.Fatalf("dup/one sits in a folder that holds a subtree: %d files at root", len(root.Files))
	}
	dup := diagnosticsMapChildOf(t, root, "dup")
	if got := diagnosticsMapNames(dup.Files, func(f *git.DiagnosticMapFile) string { return f.Name }); len(got) != 1 || got[0] != "one" {
		t.Fatalf("dup files = %v, want exactly [one]", got)
	}
	if f := diagnosticsMapFileOf(t, dup, "one"); f.Size != 100 {
		t.Fatalf("one Size = %d, want 100", f.Size)
	}

	// A blob and tree at one path: the directory wins.
	root = git.DiagnosticObjectTree([]git.DiagnosticBlob{
		{Path: "a/b", Size: 100},
		{Path: "a/b/c", Size: 5},
	})
	if root.Bytes != 5 {
		t.Fatalf("anomaly root Bytes = %d, want 5 (the blob row dropped under the tree)", root.Bytes)
	}
	ab := diagnosticsMapChildOf(t, root, "a")
	if ab.Files != nil || len(ab.Children) != 1 || ab.Children[0].Name != "b" {
		t.Fatalf("anomaly shape wrong: %+v", ab)
	}
	diagnosticsMapAssertBytes(t, root)
}

// TestDiagnosticObjectTreeCapFold pins the budget fold.
func TestDiagnosticObjectTreeCapFold(t *testing.T) {
	rows := []git.DiagnosticBlob{}
	for _, d := range []string{"d0", "d1", "d2"} {
		for i := range 3 {
			rows = append(rows, git.DiagnosticBlob{Path: fmt.Sprintf("%s/f%d", d, i), Size: 10})
		}
	}
	rows = append(rows,
		git.DiagnosticBlob{Path: "m0", Size: 1},
		git.DiagnosticBlob{Path: "m1", Size: 1},
		git.DiagnosticBlob{Path: "m2", Size: 1},
	)

	t.Run("folder fold", func(t *testing.T) {
		diagnosticsMapLowerCap(t, 5)
		root := git.DiagnosticObjectTree(rows)
		if root == nil {
			t.Fatal("nil map under budget")
		}
		diagnosticsMapAssertBytes(t, root)
		if root.Bytes != 93 {
			t.Fatalf("root Bytes = %d, want 93 — the fold hides bytes, it must not lose them", root.Bytes)
		}
		// The budget prices in display order; a subtree folds whole.
		got := diagnosticsMapNames(root.Children, func(n *git.DiagnosticMapNode) string { return n.Name })
		if len(got) != 2 || got[0] != "d0" || got[1] != git.DiagnosticMapFoldName {
			t.Fatalf("children = %v, want [d0 …] with the fold appended last", got)
		}
		if fold := root.Children[len(root.Children)-1]; fold.Bytes != 60 {
			t.Fatalf("dir fold = %d bytes, want d1+d2's 60", fold.Bytes)
		}
		d0 := diagnosticsMapChildOf(t, root, "d0")
		if got := diagnosticsMapNames(d0.Files, func(f *git.DiagnosticMapFile) string { return f.Name }); len(got) != 3 ||
			got[0] != "f0" || got[1] != "f1" || got[2] != "f2" {
			t.Fatalf("d0 files = %v, want the fully priced prefix [f0 f1 f2]", got)
		}
		// Everything past the root's budget rides one file fold.
		if got := diagnosticsMapNames(root.Files, func(f *git.DiagnosticMapFile) string { return f.Name }); len(got) != 1 || got[0] != git.DiagnosticMapFoldName {
			t.Fatalf("root files = %v, want a single …", got)
		}
	})

	t.Run("file fold at the exact boundary", func(t *testing.T) {
		diagnosticsMapLowerCap(t, 13)
		root := git.DiagnosticObjectTree(rows)
		if root == nil {
			t.Fatal("nil map under budget")
		}
		diagnosticsMapAssertBytes(t, root)
		// The partial fold at the root is the visible outcome.
		if got := diagnosticsMapNames(root.Children, func(n *git.DiagnosticMapNode) string { return n.Name }); got != nil &&
			(len(got) != 3 || got[0] != "d0" || got[1] != "d1" || got[2] != "d2") {
			t.Fatalf("children = %v, want all three dirs intact", got)
		}
		rootFiles := diagnosticsMapNames(root.Files, func(f *git.DiagnosticMapFile) string { return f.Name })
		if len(rootFiles) != 2 || rootFiles[0] != "m0" || rootFiles[1] != git.DiagnosticMapFoldName {
			t.Fatalf("root files = %v, want [m0 …]", rootFiles)
		}
		if root.Files[1].Size != 2 {
			t.Fatalf("file fold = %d bytes, want m1+m2's 2", root.Files[1].Size)
		}
		if root.Bytes != 93 {
			t.Fatalf("root Bytes = %d, want 93", root.Bytes)
		}
	})
}

// TestDiagnosticMapObjectUnborn keeps Map nil on both backends.
func TestDiagnosticMapObjectUnborn(t *testing.T) {
	diagnosticsHasGit(t)
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tes***@example.com")
	grep := diagnosticsRunGit(t, dir)
	if grep.Map != nil {
		t.Fatalf("unborn git Map = %+v, want nil", grep.Map)
	}
	// Git's du always answers while Blobs and Map stay nil.
	if grep.Summary == nil || grep.Summary.Blobs != nil {
		t.Fatalf("unborn git summary = %+v, want du-filled with Blobs nil", grep.Summary)
	}

	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	zb, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer zb.Close()
	rep, err := zb.Diagnostics(context.Background())
	if err != nil {
		t.Fatalf("zeta diagnostics: %v", err)
	}
	if rep.Map != nil {
		t.Fatalf("unborn zeta Map = %+v, want nil", rep.Map)
	}
	if rep.Summary != nil {
		t.Fatalf("unborn zeta summary = %+v, want nil", rep.Summary)
	}
}
