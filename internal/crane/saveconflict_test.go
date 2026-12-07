package crane

// saveconflict_test.go covers the save baseline's conflict dialog.

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/egoist/mygo/ui"
)

// TestSaveConflictOverwrite pins the refusal and its first answer: the
// save stops, the dialog names the file, and Overwrite lands the buffer.
func TestSaveConflictOverwrite(t *testing.T) {
	tr, tab, dir := dirtyCodeTab(t)
	ft := tab.activeFileTab()
	if ft.base == "" {
		t.Fatal("the tab never seeded a disk baseline")
	}
	want := ft.ed.Buffer.String()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("external\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.saveFace()
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !app.saveConflictActive() {
		pump(tr, 2)
	}
	if !app.saveConflictActive() {
		t.Fatalf("the moved baseline never raised a conflict: %v", tr.Texts())
	}
	pump(tr, 2)
	if !tr.HasText("File changed on disk") {
		t.Fatalf("the conflict dialog never showed: %v", tr.Texts())
	}
	if body, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || string(body) != "external\n" {
		t.Fatalf("the refused save touched disk: %v %q", err, body)
	}
	if err := tr.Click("Overwrite"); err != nil {
		t.Fatalf("overwrite click: %v", err)
	}
	deadline = time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) {
		if body, err := os.ReadFile(filepath.Join(dir, "a.txt")); err == nil && string(body) == want {
			break
		}
		pump(tr, 2)
	}
	if body, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || string(body) != want {
		t.Fatalf("overwrite landed %q, want %q (%v)", body, want, err)
	}
	if ft.dirty() {
		t.Fatal("overwrite left the tab dirty")
	}
}

// TestSaveConflictReload pins the second answer: the buffer takes the
// disk copy and the external text stays on disk.
func TestSaveConflictReload(t *testing.T) {
	tr, tab, dir := dirtyCodeTab(t)
	ft := tab.activeFileTab()
	external := "external\n"
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(external), 0o644); err != nil {
		t.Fatal(err)
	}
	app.saveFace()
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !app.saveConflictActive() {
		pump(tr, 2)
	}
	if !app.saveConflictActive() {
		t.Fatalf("the moved baseline never raised a conflict: %v", tr.Texts())
	}
	pump(tr, 2)
	if err := tr.Click("Reload from disk"); err != nil {
		t.Fatalf("reload click: %v", err)
	}
	for time.Now().Before(deadline) {
		if ft.ed.Buffer.String() == external {
			break
		}
		pump(tr, 2)
	}
	if got := ft.ed.Buffer.String(); got != external {
		t.Fatalf("reload left the buffer %q, want %q", got, external)
	}
	if ft.dirty() {
		t.Fatal("reload left the tab dirty")
	}
	if body, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || string(body) != external {
		t.Fatalf("reload wrote the disk: %v %q", err, body)
	}
}

// TestSaveWithoutConflictKeepsBaseline pins the happy path: a clean
// baseline save succeeds and re-seeds the stamp for the next save.
func TestSaveWithoutConflictKeepsBaseline(t *testing.T) {
	tr, tab, dir := dirtyCodeTab(t)
	ft := tab.activeFileTab()
	app.saveFace()
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && ft.dirty() {
		pump(tr, 2)
	}
	if ft.dirty() {
		t.Fatal("the ordinary save never landed")
	}
	body, err := os.ReadFile(filepath.Join(dir, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if ft.base != git.Stamp(body) {
		t.Fatalf("save left base %q, want the written stamp", ft.base)
	}
	if app.saveConflictActive() {
		t.Fatal("an untouched baseline raised a conflict")
	}
}

// TestReaderBaseSeeded keeps the fallback reader's auto-flush on the
// same baseline as a code tab's save.
func TestReaderBaseSeeded(t *testing.T) {
	tr, tab, _ := openReaderEditor(t)
	readerPick(t, tr, tab, "hero.go")
	pump(tr, 4)
	tab.mu.Lock()
	base, key := tab.readerBase, tab.readerBaseKey
	tab.mu.Unlock()
	if base == "" || key == "" {
		t.Fatalf("the reader never seeded a baseline: base=%q key=%q", base, key)
	}
}

// TestFocusReloadsCleanFile pins the focus check's harmless half: a
// clean buffer takes the disk copy without asking.
func TestFocusReloadsCleanFile(t *testing.T) {
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{"a.txt": "one\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	tab := app.tab()
	app.openCodeTab(tab, "a.txt")
	pump(tr, 8)
	ft := tab.activeFileTab()
	if ft == nil || ft.ed == nil || ft.base == "" {
		t.Fatalf("the tab never seeded its editor baseline: %+v", ft)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("external\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.checkActiveDisk()
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && ft.ed.Buffer.String() != "external\n" {
		pump(tr, 2)
	}
	if got := ft.ed.Buffer.String(); got != "external\n" {
		t.Fatalf("focus reload left %q", got)
	}
	if ft.dirty() {
		t.Fatal("the reloaded buffer reads dirty")
	}
	if app.saveConflictActive() {
		t.Fatal("a clean buffer asked instead of reloading")
	}
}

// TestFocusAsksOnDirtyFile pins the focus check's careful half: a dirty
// buffer raises the same conflict dialog as a save.
func TestFocusAsksOnDirtyFile(t *testing.T) {
	tr, tab, dir := dirtyCodeTab(t)
	ft := tab.activeFileTab()
	if ft.base == "" {
		t.Fatal("the tab never seeded a disk baseline")
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("external\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.checkActiveDisk()
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !app.saveConflictActive() {
		pump(tr, 2)
	}
	if !app.saveConflictActive() {
		t.Fatalf("focus never asked about the dirty file: %v", tr.Texts())
	}
	pump(tr, 2)
	if !tr.HasText("File changed on disk") {
		t.Fatalf("the conflict dialog never showed: %v", tr.Texts())
	}
}

// TestDumpSaveConflict writes the refusal dialog for the eye.
func TestDumpSaveConflict(t *testing.T) {
	out := "../../bin/crane"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	tr, tab, dir := dirtyCodeTab(t)
	if ft := tab.activeFileTab(); ft.base == "" {
		t.Fatal("the tab never seeded a disk baseline")
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("external\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.saveFace()
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !app.saveConflictActive() {
		pump(tr, 2)
	}
	pump(tr, 4)
	writeShot(t, out+"/save-conflict-dark.png", tr)
}
