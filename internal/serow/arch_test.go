package serow

// arch_test.go is the module-governance gate described in
// docs/desktop/modules.md. It keeps four promises executable:
//
//   1. the package dependency DAG stays one-way (tokens ← chrome ←
//      views ← serow, mechanism packages below the UI);
//   2. every production file in package serow belongs to exactly one
//      module, so a new file cannot land without a home;
//   3. oversized production and test files form a ratchet: allowlisted
//      files may shrink but not grow, and new files must stay under the
//      ceiling;
//   4. migration bridges (`*_alias.go`) and test-only helpers cannot
//      grow silently: they are named here, and a new one fails the gate.
//      (`*_wire.go` is the sanctioned Chrome/Host wiring seam of an
//      extracted view, governed by the module map instead.)
//
// The module map is the machine-readable half of docs/desktop/modules.md;
// change both in the same batch.

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const (
	repoPrefix   = "github.com/antgroup/hugescm/"
	serowPkgPath = "internal/serow"
)

// packageEdges registers every package under internal/serow and the
// sibling packages it may import. Anything not listed is a violation.
// Packages absent from the map must be added here with a review.
var packageEdges = map[string][]string{
	"internal/serow/bubble":         {"internal/serow/git"},
	"internal/serow/chrome":         {"internal/serow/fileicons", "internal/serow/i18n", "internal/serow/tokens"},
	"internal/serow/files":          {"internal/serow/git"},
	"internal/serow/fileicons":      nil,
	"internal/serow/fsutil":         nil,
	"internal/serow/git":            {"internal/serow/fsutil"},
	"internal/serow/i18n":           nil,
	"internal/serow/keymap":         nil,
	"internal/serow/lsp":            {"internal/serow/i18n"},
	"internal/serow/search":         nil,
	"internal/serow/sysmon":         nil,
	"internal/serow/tasks":          nil,
	"internal/serow/term":           {"internal/serow/i18n"},
	"internal/serow/tokens":         nil,
	"internal/serow/ui/diagnostics": {"internal/serow/bubble", "internal/serow/chrome", "internal/serow/git", "internal/serow/i18n", "internal/serow/tokens"},
	"internal/serow/ui/settings":    {"internal/serow/chrome", "internal/serow/i18n", "internal/serow/keymap", "internal/serow/tokens"},
	"internal/serow/ui/overlays":    {"internal/serow/chrome", "internal/serow/i18n", "internal/serow/tokens"},
	"internal/serow/ui/files":       {"internal/serow/chrome", "internal/serow/i18n", "internal/serow/tokens"},
	"internal/serow/ui/terminal":    {"internal/serow/chrome", "internal/serow/i18n", "internal/serow/tokens"},
	"internal/serow/ui/editor":      {"internal/serow/chrome", "internal/serow/i18n", "internal/serow/tokens"},
	"internal/serow/views":          {"internal/serow/chrome", "internal/serow/files", "internal/serow/git", "internal/serow/i18n", "internal/serow/tokens"},
	"internal/serow/watch":          nil,
	"internal/serow/worktree":       nil,
}

// appModules assigns every production file in package serow to one
// module. A file lists here exactly once; the modules and their
// responsibilities are documented in docs/desktop/modules.md.
var appModules = map[string][]string{
	"shell": {
		"bindsignal.go", "boot.go", "cli.go", "debuglog.go",
		"doc.go", "host.go", "launch.go", "main.go", "openurl.go", "shell.go", "shellenv.go", "surface.go", "workbench.go",
	},
	"state": {
		"overlaystate.go", "session.go", "state.go", "unsavedstate.go",
	},
	"vcs": {
		"actions.go", "backend_ctx.go", "blame.go", "branch.go",
		"commitrefs.go", "compare.go", "comparestate.go",
		"loaders.go", "loaders_commit.go", "loaders_diff.go", "loaders_history.go",
		"loaders_stash.go", "loaders_status.go", "loaders_tree.go", "perf.go",
		"mergeconflict.go", "mergeops.go", "refs.go", "remote.go", "remotes.go", "repo.go", "repo_watch.go", "repolifecycle.go", "repostate.go", "stashactions.go",
	},
	"editor": {
		"buffertext.go", "conflictface.go", "diagnostics.go", "diagnostics_fact.go", "draft.go", "editor_faces.go",
		"editor_seat.go", "editor_wire.go", "editorformat.go", "editorlsp.go", "editorlsp_signature.go",
		"filetab.go", "mergeeditor.go", "navigation.go", "rename.go", "saveconflict.go", "semantic.go", "signature.go", "simple.go", "unsaved.go",
	},
	"files": {
		"external.go", "filehist.go", "filehistlane.go", "filehistorystate.go",
		"files_pane.go", "filesactions.go", "files_wire.go", "filesops.go",
		"filesops_ask.go", "filesops_submit.go", "filesops_names.go",
		"filesops_run.go", "filesstate.go", "filestree.go", "filestree_key.go",
		"filestree_marks.go", "filestree_select.go", "filestree_transfer.go",
		"hexview.go", "reader.go", "views_wire.go",
	},
	"changes": {
		"changes.go", "changesstate.go", "composerface.go", "composerstate.go", "diff_body.go", "diff_header.go",
		"diff_pane.go", "discardlines.go", "notes.go", "pairdiff.go", "pairdiff_stash.go",
		"recent_main.go",
	},
	"lanes": {
		"lanes.go",
	},
	"terminal": {
		"clipboardask.go", "persona.go", "persona_beat.go", "tasks.go", "taskplan.go", "terminalpanel.go", "termfloat.go", "termfloatgeom.go", "termformsession.go", "termhistory.go", "termmenu.go", "termprofiles.go",
		"termsession.go", "termsplit.go", "termtabs.go", "termview.go", "termzoom.go",
		"termresume.go", "termresume_probe_unix.go", "termresume_probe_windows.go",
		"term_wire.go",
	},
	"settings": {
		"appearance.go", "config.go", "keymap.go", "settings.go",
		"paths.go", "settings_apply.go", "settings_codemap.go", "settings_keyeditor.go", "settings_profiles.go",
		"settings_state.go",
		"settings_window.go", "settings_wire.go", "shortcuts.go", "token.go",
	},
	"diagnostics": {
		"diagnosticsactions.go", "diagnosticscli.go", "diagnosticsload.go", "diagnosticsstate.go",
		"diagnostics_wire.go",
	},
	"overlays": {
		"codeaction.go", "commandcenter.go", "commandpalette.go", "overlays_wire.go",
		"pickers.go", "search.go", "search_line.go", "search_replace.go",
		"search_run.go", "symbols.go",
	},
	"chrome": {
		"cardkit.go", "crumbs.go", "rail.go", "tabbar.go",
	},
}

// bridgeFiles names the alias files that are allowed to exist. The value
// is either the batch that retires it or "facade" for a stable type
// facade (only aliases and thin re-exports, no logic). A new *_alias.go
// file fails TestModuleBridgeAndHelperNames. `*_wire.go` is not a
// bridge: it is the sanctioned Chrome/Host wiring seam of an extracted
// view package, and is governed by the module map instead.
var bridgeFiles = map[string]string{}

// File budgets. Both ratchets are empty now: every production file is
// under 800 lines and every test file under 1500, so a new oversized
// file fails immediately.
const (
	prodFileCeiling = 800
	testFileCeiling = 1500
)

var prodFileBaseline = map[string]int{}

var testFileBaseline = map[string]int{}

// batchTestName matches test functions named by the batch that added
// them (`TestProbe*`, `TestFix*`, `TestP4*`, ...). A behavior name says
// what the test pins; a batch name only says when it was written.
var batchTestName = regexp.MustCompile(`^Test(Probe|Fix|P[0-9]|R[0-9]|ZZ)`)

// batchTestBaseline is the per-file ratchet for batch-named tests. It is
// empty now: the tree was cleaned to behavior names, so any new batch
// name fails. A future migration may list its files here, and then only
// shrink the entry.
var batchTestBaseline = map[string]int{}

// TestModuleDependencyGraph checks the registered package DAG: every
// package under internal/serow is registered, no subpackage imports the
// app root (or cmd), and every internal import is on the allowlist.
func TestModuleDependencyGraph(t *testing.T) {
	pkgs := packageDirs(t)
	registered := map[string]bool{}
	for pkg := range packageEdges {
		registered[pkg] = true
	}
	for pkg := range pkgs {
		if pkg == serowPkgPath {
			continue
		}
		if !registered[pkg] {
			t.Errorf("package %s is not registered: add it to packageEdges and modules.md", pkg)
		}
	}
	for pkg := range registered {
		if !pkgs[pkg] {
			t.Errorf("package %s is registered but gone: remove it from packageEdges", pkg)
		}
	}

	for pkg := range pkgs {
		allowed := map[string]bool{}
		for _, imp := range packageEdges[pkg] {
			allowed[imp] = true
		}
		dir := "."
		if pkg != serowPkgPath {
			dir = strings.TrimPrefix(pkg, serowPkgPath+"/")
		}
		for _, file := range goFiles(t, dir) {
			for _, imp := range importsOf(t, file) {
				rel := strings.TrimPrefix(imp, repoPrefix)
				if rel == "cmd/serow" {
					t.Errorf("%s imports the command package", file)
					continue
				}
				if rel != serowPkgPath && !strings.HasPrefix(rel, serowPkgPath+"/") {
					continue
				}
				if pkg == serowPkgPath {
					if _, ok := packageEdges[rel]; !ok {
						t.Errorf("%s imports unregistered package %s", file, rel)
					}
					continue
				}
				if rel == serowPkgPath {
					t.Errorf("%s imports the app root; lower packages never depend upward", file)
					continue
				}
				if !allowed[rel] {
					t.Errorf("%s imports %s; %s may only import %v", file, rel, pkg, packageEdges[pkg])
				}
			}
		}
	}

	// The command package is a two-line shim: it imports the app root
	// and nothing else from this module.
	for _, imp := range importsOf(t, "../../cmd/serow/main.go") {
		rel := strings.TrimPrefix(imp, repoPrefix)
		if strings.HasPrefix(imp, repoPrefix) && rel != serowPkgPath {
			t.Errorf("cmd/serow/main.go imports %s; it may only import %s", rel, serowPkgPath)
		}
	}
}

// TestModuleFileOwnership keeps the module map complete: every
// production file in package serow has exactly one home.
func TestModuleFileOwnership(t *testing.T) {
	owner := map[string]string{}
	for module, files := range appModules {
		for _, name := range files {
			if prev, ok := owner[name]; ok {
				t.Errorf("%s is listed by both %s and %s", name, prev, module)
			}
			owner[name] = module
			if _, err := os.Stat(name); err != nil {
				t.Errorf("module %s lists %s, which does not exist: %v", module, name, err)
			}
		}
	}
	for _, file := range goFiles(t, ".") {
		base := filepath.Base(file)
		if strings.HasSuffix(base, "_test.go") {
			continue
		}
		if _, ok := owner[base]; !ok {
			t.Errorf("%s has no module: add it to appModules and docs/desktop/modules.md", base)
		}
	}
}

// TestModuleSizeRatchet holds production files under 800 lines and test
// files under 1500, with the existing giants allowlisted at their
// current size. A listed file may shrink (retire the entry) but never
// grow.
func TestModuleSizeRatchet(t *testing.T) {
	prod := map[string]int{}
	test := map[string]int{}
	for _, file := range walkGoFiles(t, ".") {
		rel, err := filepath.Rel(".", file)
		if err != nil {
			t.Fatal(err)
		}
		rel = filepath.ToSlash(rel)
		if strings.HasSuffix(rel, "_test.go") {
			test[rel] = lineCount(t, file)
		} else {
			prod[rel] = lineCount(t, file)
		}
	}
	checkRatchet(t, "production", prod, prodFileCeiling, prodFileBaseline)
	checkRatchet(t, "test", test, testFileCeiling, testFileBaseline)
}

func checkRatchet(t *testing.T, kind string, sizes map[string]int, ceiling int, baseline map[string]int) {
	t.Helper()
	for name, loc := range sizes {
		limit, listed := baseline[name]
		switch {
		case loc > ceiling && !listed:
			t.Errorf("%s file %s is %d lines (ceiling %d): split it by module", kind, name, loc, ceiling)
		case loc > ceiling && listed && loc > limit:
			t.Errorf("%s file %s grew from %d to %d lines: split it instead of raising the ceiling", kind, name, limit, loc)
		case loc <= ceiling && listed:
			t.Errorf("%s file %s is down to %d lines: retire its baseline entry", kind, name, loc)
		}
	}
	for name := range baseline {
		if _, ok := sizes[name]; !ok {
			t.Errorf("%s baseline names missing file %s", kind, name)
		}
	}
}

// TestModuleBatchTestNames keeps batch-named tests from growing: the
// files already carrying them form a per-file ratchet, and a new file may
// not add one. Renaming a touched test to its behavior retires the debt.
func TestModuleBatchTestNames(t *testing.T) {
	counts := map[string]int{}
	for _, file := range goFiles(t, ".") {
		if !strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			if batchTestName.MatchString(fn.Name.Name) {
				counts[filepath.Base(file)]++
			}
		}
	}
	for name, n := range counts {
		limit, listed := batchTestBaseline[name]
		switch {
		case !listed:
			t.Errorf("%s has %d batch-named tests: name them for behavior", name, n)
		case n > limit:
			t.Errorf("%s grew batch-named tests from %d to %d: rename instead of adding", name, limit, n)
		case n < limit:
			t.Errorf("%s is down to %d batch-named tests: lower or retire its baseline entry", name, n)
		}
	}
	for name := range batchTestBaseline {
		if _, ok := counts[name]; !ok {
			t.Errorf("batch-test baseline names file %s with no batch-named tests: retire the entry", name)
		}
	}
}

// TestModuleBridgeAndHelperNames freezes the transitional layout: alias
// and wire bridges are named debts, production files may not import
// testing, and test helpers stay in _test.go files.
func TestModuleBridgeAndHelperNames(t *testing.T) {
	for _, file := range goFiles(t, ".") {
		base := filepath.Base(file)
		if strings.HasSuffix(base, "_test.go") {
			continue
		}
		if strings.HasSuffix(base, "_alias.go") {
			if _, ok := bridgeFiles[base]; !ok {
				t.Errorf("%s is a new alias file: retire it or register it as a facade", base)
			}
		}
		if strings.Contains(base, "test_helper") || strings.HasPrefix(base, "testutil") {
			t.Errorf("%s carries test helpers in production; move it to a _test.go file", base)
		}
		for _, imp := range importsOf(t, file) {
			if imp == "testing" {
				t.Errorf("%s imports testing in production code", base)
			}
		}
	}
	for base := range bridgeFiles {
		if _, err := os.Stat(base); err != nil {
			t.Errorf("bridge %s is retired; remove it from bridgeFiles and modules.md", base)
		}
	}
}

// packageDirs maps each package under internal/serow to true, including
// the app root and nested packages such as internal/serow/ui/diagnostics.
// testdata is fixtures, not a package.
func packageDirs(t *testing.T) map[string]bool {
	t.Helper()
	pkgs := map[string]bool{serowPkgPath: true}
	err := filepath.WalkDir(".", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if d.Name() == "testdata" {
			return filepath.SkipDir
		}
		files, err := filepath.Glob(filepath.Join(path, "*.go"))
		if err != nil {
			return err
		}
		if len(files) == 0 {
			return nil
		}
		rel := filepath.ToSlash(path)
		if rel == "." {
			return nil
		}
		pkgs[serowPkgPath+"/"+rel] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return pkgs
}

// goFiles lists the .go files directly inside dir.
func goFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		files = append(files, filepath.Join(dir, e.Name()))
	}
	sort.Strings(files)
	return files
}

// walkGoFiles lists every .go file under root, skipping testdata.
func walkGoFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	return files
}

func importsOf(t *testing.T, file string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse %s: %v", file, err)
	}
	var out []string
	for _, spec := range f.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			t.Fatalf("import in %s: %v", file, err)
		}
		out = append(out, path)
	}
	return out
}

func lineCount(t *testing.T, file string) int {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	n := bytes.Count(b, []byte("\n"))
	if len(b) > 0 && b[len(b)-1] != '\n' {
		n++
	}
	return n
}

// TestModuleNoPrimaryWindowRefs forbids production files outside main.go
// from reaching through the package-global primary app. A handler in a
// secondary in-process window must use its own receiver or tab; reading
// the primary window made its surface, toasts and footer follow the wrong
// window.
func TestModuleNoPrimaryWindowRefs(t *testing.T) {
	for _, file := range goFiles(t, ".") {
		if strings.HasSuffix(file, "_test.go") || filepath.Base(file) == "main.go" {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if ok && id.Name == "app" && id.Obj == nil {
				t.Errorf("%s: uses package-global app.%s; use this window's receiver or tab",
					fset.Position(sel.Pos()), sel.Sel.Name)
			}
			return true
		})
	}
}
