package serow

// i18n_names_test.go — user data never goes through the catalog: a
// directory called "match" stays "match" in a Chinese UI (the catalog's
// "match" = "匹配" belongs to search counts, not to file names).

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/i18n"
)

func TestFileNamesAreNotTranslated(t *testing.T) {
	resetAppState()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "c@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := os.MkdirAll(filepath.Join(dir, "match"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "match", "notes.go"), []byte("package match\n\nvar X = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "match fixture")

	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	i18n.SetLanguage("zh-CN")
	defer i18n.SetLanguage("en")
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.invalidate()
	pump(tr, 8)
	app.openCodeTab(wt, "match/notes.go")
	pump(tr, 8)

	texts := tr.Texts()
	// The catalog is live: the tree's static header reads Chinese.
	if !tr.HasText("文件") {
		t.Fatalf("the Chinese catalog is not active: %v", texts)
	}
	sawName := false
	for _, text := range texts {
		if text == "匹配" {
			t.Fatalf("a user path was translated: %v", texts)
		}
		if text == "match" {
			sawName = true
		}
	}
	if !sawName {
		t.Fatalf("the match directory or its breadcrumb is missing: %v", texts)
	}
}
