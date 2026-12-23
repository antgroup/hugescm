package serow

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/session"
	"github.com/egoist/mygo/ui/editor"
)

// TestReaderEditorFace checks the editor holds the exact text and language.
func TestReaderEditorFace(t *testing.T) {
	tr, tab, _ := openReaderEditor(t)
	doc := readerPick(t, tr, tab, "hero.go")
	if len(doc.Lines) != 11 {
		t.Fatalf("hero.go landed %d lines, want 11", len(doc.Lines))
	}
	st := tab.readerEditor
	if st == nil {
		t.Fatalf("the landed doc built no editor state")
	}
	if want := doc.Text; st.Buffer.String() != want {
		t.Errorf("the editor's text drifted from the doc: %q vs %q", st.Buffer.String(), want)
	}
	if want := len(strings.Split(doc.Text, "\n")); st.Buffer.LineCount() != want {
		t.Errorf("the buffer counts %d lines, the raw text has %d", st.Buffer.LineCount(), want)
	}
	if st.Buffer.Language() == nil {
		t.Errorf("hero.go landed plain — the editor's language never attached")
	}
	// No lexer knows .log: the honest plain text is the truth, not a
	// guessed voice.
	readerPick(t, tr, tab, "long.log")
	if st := tab.readerEditor; st == nil || st.Buffer.Language() != nil {
		t.Errorf("long.log did not land plain: state %v, language %v", st != nil, st.Buffer.Language())
	}
}

// TestReaderEditorCopy checks editor select-all and copy.
func TestReaderEditorCopy(t *testing.T) {
	tr, tab, _ := openReaderEditor(t)
	doc := readerPick(t, tr, tab, "hero.go")
	pump(tr, 4)
	st := tab.readerEditor
	if st == nil || st.ReadOnly {
		t.Fatalf("the face never landed editable: %v", st != nil)
	}
	st.Run(editor.SelectAll)
	pump(tr, 2)
	st.Run(editor.Copy)
	pump(tr, 4)
	if got := tr.Clipboard(); got != doc.Text {
		t.Errorf("the copy wrote %d bytes, want the raw doc (%d): %q",
			len(got), len(doc.Text), got)
	}
}

// TestReaderBinaryOpensHex checks the read-only hex face.
func TestReaderBinaryOpensHex(t *testing.T) {
	tr, tab, _ := openReaderEditor(t)
	readerPick(t, tr, tab, "assets/logo.bin")
	if tr.HasText("Binary file") {
		t.Fatalf("the old binary banner survived: %v", tr.Texts())
	}
	tab.mu.Lock()
	st := tab.readerEditor
	tab.mu.Unlock()
	if st == nil {
		t.Fatalf("the binary built no hex editor")
	}
	if !st.ReadOnly {
		t.Errorf("the hex editor is writable — the guard must not lie")
	}
	if !strings.HasPrefix(st.Buffer.String(), "00000000") {
		t.Errorf("the hex buffer does not start with an offset: %q", st.Buffer.String())
	}
}

// TestReaderEditorResetsWithDoc pins the reset rule (the readerListKey
// rule, the List's old law): a moved pick rebuilds the editor — a new
// doc never inherits the old one's scroll, and the fresh state starts
// at its top.
func TestReaderEditorResetsWithDoc(t *testing.T) {
	tr, tab, _ := openReaderEditor(t)
	readerPick(t, tr, tab, "long.log")
	st := tab.readerEditor
	if st == nil {
		t.Fatalf("the tall doc built no editor state")
	}
	// Park the view at the doc's tail (GoTo scrolls the caret in
	// view); the tail, not a mid line, keeps the park honest against
	// the viewport's own growth — the metrics batches keep widening it.
	st.GoTo(editor.Pos{Line: 39})
	pump(tr, 2)
	if st.ScrollY() <= 0 {
		t.Fatalf("the parked editor never scrolled: %v", st.ScrollY())
	}
	// The moved pick rebuilds: a new state, the scroll back at the top.
	readerPick(t, tr, tab, "hero.go")
	st2 := tab.readerEditor
	if st2 == nil || st2 == st {
		t.Fatalf("the doc switch kept the editor state: %v", st2 != nil)
	}
	pump(tr, 2)
	if got := st2.ScrollY(); got != 0 {
		t.Errorf("the new doc's editor opened scrolled to %v", got)
	}
}

// TestReaderWorktreeFirst checks worktree-first text and DiffBase.
func TestReaderWorktreeFirst(t *testing.T) {
	tr, tab, dir := openReaderEditor(t)
	doc := readerPick(t, tr, tab, "hero.go")
	if !doc.FromWorktree {
		t.Fatalf("hero.go landed without the worktree flag")
	}
	if want := "package hero\n\nimport \"fmt\"\n\n// the hero's own comment\nfunc hero(name string) string {\n\tfor i := 0; i < 3; i++ {\n\t\tfmt.Println(\"ring\", i)\n\t}\n\treturn \"the \" + name\n}\n"; doc.DiffBase != want {
		t.Errorf("the DiffBase is not HEAD's raw blob: %q", doc.DiffBase)
	}
	if got := tab.readerEditor.Buffer.String(); got != doc.DiffBase {
		t.Errorf("an untouched file's text drifted from its DiffBase:\n got %q\nwant %q", got, doc.DiffBase)
	}

	// An external edit: the worktree file changes on disk, a status
	// landing re-aims the reader, and the doc carries the new text
	// over the OLD DiffBase — the change bar's own raw material.
	if err := os.WriteFile(dir+"/hero.go", []byte(doc.DiffBase+"\n// an external edit\n"), 0o644); err != nil {
		t.Fatalf("write hero.go: %v", err)
	}
	tab.loadStatus()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && tab.readerStaleNow() {
		pump(tr, 2)
	}
	doc = readerPick(t, tr, tab, "hero.go")
	if !doc.FromWorktree || !strings.Contains(doc.Lines[len(doc.Lines)-1], "an external edit") {
		t.Fatalf("the external edit never re-read: %+v", doc)
	}
	if doc.DiffBase == doc.Lines[len(doc.Lines)-1] || !strings.Contains(doc.DiffBase, "package hero") {
		t.Errorf("the DiffBase must stay HEAD's text: %q", doc.DiffBase[:32])
	}

	// The deleted-from-worktree pick falls back to the committed blob.
	if err := os.Remove(dir + "/hero.go"); err != nil {
		t.Fatalf("remove hero.go: %v", err)
	}
	tab.loadStatus()
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && tab.readerStaleNow() {
		pump(tr, 2)
	}
	doc = readerPick(t, tr, tab, "hero.go")
	if doc.FromWorktree {
		t.Errorf("a deleted worktree file still claims the worktree flag")
	}
	if !strings.Contains(strings.Join(doc.Lines, "\n"), "package hero") {
		t.Errorf("the committed fallback lost the blob's text")
	}
	if doc.DiffBase != "" {
		t.Errorf("the committed fallback carries no DiffBase: %d bytes", len(doc.DiffBase))
	}
}

// TestReaderEditorSessionCompat: the session.TabRecord the session persists
// knows none of the editor's runtime state (never persisted — the
// editor state dies with the tab), so an old session.json — by
// construction of that JSON shape — loads exactly as before.
func TestReaderEditorSessionCompat(t *testing.T) {
	var schema struct {
		Tabs []session.TabRecord `json:"tabs"`
	}
	blob := `{"tabs":[{"path":"/tmp/r","view":"files","filesSel":"hero.go"}]}`
	if err := json.Unmarshal([]byte(blob), &schema); err != nil {
		t.Fatalf("an old session never decodes: %v", err)
	}
	if len(schema.Tabs) != 1 || schema.Tabs[0].FilesSel != "hero.go" {
		t.Fatalf("the old session's tab did not round-trip: %+v", schema)
	}
	encoded, err := json.Marshal(schema.Tabs[0])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, leak := range []string{"editor", "reader", "goto"} {
		if strings.Contains(strings.ToLower(string(encoded)), leak) {
			t.Errorf("the tab record leaks %q state into the session: %s", leak, encoded)
		}
	}
}
