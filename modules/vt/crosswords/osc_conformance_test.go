package crosswords

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

func TestOSC8VerbatimURISemicolonsAndBounds(t *testing.T) {
	term, _, _ := newSpyTerm(2, 40, 0)
	feed(term, "\x1b]8;id=1;https://x.dev/a;b\x07A")
	cell := term.grid.Cell(grid.NewPos(0, 0))
	ex := term.grid.ExtrasContent(cell.ExtrasID())
	if ex == nil || ex.Hyperlink == nil || !cell.HasHyperlink() {
		t.Fatalf("cell lost hyperlink: %+v", ex)
	}
	if got := ex.Hyperlink.URI(); got != "https://x.dev/a;b" {
		t.Fatalf("URI=%q want semicolons kept", got)
	}

	// Empty URI with an id is ignored, not a close.
	feed(term, "\x1b]8;id=1;\x07B")
	cellB := term.grid.Cell(grid.NewPos(0, 1))
	if exB := term.grid.ExtrasContent(cellB.ExtrasID()); exB == nil || exB.Hyperlink == nil {
		t.Fatal("id-bearing empty URI closed the active link")
	}
	// Empty URI without an id closes.
	feed(term, "\x1b]8;;\x07C")
	if exC := term.grid.ExtrasContent(term.grid.Cell(grid.NewPos(0, 2)).ExtrasID()); exC != nil && exC.Hyperlink != nil {
		t.Fatal("empty URI did not close the active link")
	}

	// Last non-empty id wins; empty values do not erase an earlier id.
	hl, ok := parseHyperlink([]byte("id=a:id=b"), []byte("https://x"))
	if !ok || hl == nil || hl.ID() != "b" {
		t.Fatalf("last id: hl=%+v ok=%v", hl, ok)
	}
	hl, ok = parseHyperlink([]byte("id=a:id="), []byte("https://x"))
	if !ok || hl == nil || hl.ID() != "a" {
		t.Fatalf("empty id overwrite: hl=%+v ok=%v", hl, ok)
	}

	// Invalid UTF-8 is replaced, never kept raw.
	hl, ok = parseHyperlink([]byte("id=a\xff"), []byte("https://x/\xff"))
	if !ok || hl == nil || !utf8.ValidString(hl.ID()) || !utf8.ValidString(hl.URI()) {
		t.Fatalf("lossy hyperlink: hl=%+v ok=%v", hl, ok)
	}

	// Cap: params + ';' + URI over 2047 bytes is ignored whole.
	params := []byte("id=1")
	uri := strings.Repeat("u", maxHyperlinkBytes-len(params)-1)
	if hl, ok := parseHyperlink(params, []byte(uri)); !ok || hl == nil {
		t.Fatalf("cap-length hyperlink rejected: ok=%v", ok)
	}
	if hl, ok := parseHyperlink(params, []byte(uri+"u")); ok || hl != nil {
		t.Fatalf("over-cap hyperlink accepted: hl=%+v ok=%v", hl, ok)
	}
}

func TestOSCTitleVerbatim(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 40, 0)
	feed(term, "\x1b]0;  padded  \x07")
	if term.title != "  padded  " || spy.title != "  padded  " {
		t.Fatalf("title=%q spy=%q; spaces must survive", term.title, spy.title)
	}
	feed(term, "\x1b]2;a;b;c\x07")
	if term.title != "a;b;c" {
		t.Fatalf("semicolon title=%q", term.title)
	}
}

func TestOSCCwdVerbatimAndQuotedWindows(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 40, 0)
	feed(term, "\x1b]7;/tmp/a;b\x07")
	if spy.cwd != "/tmp/a;b" {
		t.Fatalf("OSC 7 semicolon cwd=%q", spy.cwd)
	}
	feed(term, "\x1b]9;9;/tmp/c;d\x07")
	if spy.cwd != "/tmp/c;d" {
		t.Fatalf("OSC 9;9 semicolon cwd=%q", spy.cwd)
	}
	// Quoted Windows drive paths are recognized on every target (rio #1983).
	feed(term, "\x1b]9;9;\"C:\\Users\\x\"\x07")
	if spy.cwd != `C:\Users\x` {
		t.Fatalf("quoted Windows cwd=%q", spy.cwd)
	}
}

func TestOSC777BodySemicolons(t *testing.T) {
	term, spy, _ := newSpyTerm(1, 40, 0)
	feed(term, "\x1b]777;notify;Title;Body;More\x07")
	if spy.notifyT != "Title" || spy.notifyB != "Body;More" {
		t.Fatalf("notify=%q/%q", spy.notifyT, spy.notifyB)
	}
}

func TestOSC133RejectsTrailingCommandBytes(t *testing.T) {
	term, _, _ := newSpyTerm(3, 20, 0)
	feed(term, "X")
	feed(term, "\x1b]133;Lx\x07")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 1 {
		t.Fatalf("133;Lx moved cursor to (%d,%d)", pos.Row, pos.Col)
	}
	feed(term, "\x1b]133;Afoo\x07")
	if mark := term.grid.Row(0).SemanticPrompt(); mark != grid.SemanticPromptNone {
		t.Fatalf("133;Afoo marked row: %v", mark)
	}
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 1 {
		t.Fatalf("133;Afoo fresh-lined: (%d,%d)", pos.Row, pos.Col)
	}
	feed(term, "\x1b]133;A\x07")
	if pos := term.grid.CursorPos(); pos.Row != 1 || pos.Col != 0 {
		t.Fatalf("valid 133;A did not fresh-line: (%d,%d)", pos.Row, pos.Col)
	}
}

func TestOSCResetRejectsTrailingBody(t *testing.T) {
	term, _, _ := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]10;rgb:01/02/03\x07")
	feed(term, "\x1b]110;extra\x07")
	if c := term.ReadPaletteColor(int(grid.NamedForeground)); c == nil || *c != (ColorRGB{1, 2, 3}) {
		t.Fatalf("OSC 110 with trailing body reset fg: %v", c)
	}
	feed(term, "\x1b]110\x07")
	if term.ReadPaletteColor(int(grid.NamedForeground)) != nil {
		t.Fatal("OSC 110 did not reset fg")
	}
}
