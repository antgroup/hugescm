package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// state_binary_semantic_test.go — KSS1 v1 snapshot fields: OSC 133 flow/command metadata, row command-start, and cursor-template extras/protection marks survive restore.

func TestStateBinaryPreservesOsc133FlowAndCommandState(t *testing.T) {
	src := newTerm(4, 20, 20)
	feed(src, "\x1b]133;A\x07$ ")
	feed(src, "\x1b]133;B\x07cmd")
	feed(src, "\x1b]133;C;cmd\x07out\r\nmore\r\n")
	// Mark a row with the console metadata pair through the owned-row seam.
	rows := src.grid.Raw().TakeAll()
	rows[0].SetLineFlags(grid.LineMarked)
	rows[0].SetCommandExitCode(7)
	src.grid.Raw().ReplaceInner(rows)

	dst := binaryRoundTrip(t, src)
	if dst.osc133 != src.osc133 || dst.osc133Redraw != src.osc133Redraw ||
		dst.osc133InputSaved != src.osc133InputSaved || dst.osc133PasteEvents != src.osc133PasteEvents ||
		dst.osc133EndsReported != src.osc133EndsReported {
		t.Fatalf("osc133 state = %+v redraw=%d saved=%v/%v ends=%v, want %+v redraw=%d saved=%v/%v ends=%v",
			dst.osc133, dst.osc133Redraw, dst.osc133InputSaved, dst.osc133PasteEvents, dst.osc133EndsReported,
			src.osc133, src.osc133Redraw, src.osc133InputSaved, src.osc133PasteEvents, src.osc133EndsReported)
	}
	if dst.commandRunning != src.commandRunning || dst.commandLine != src.commandLine || dst.commandLineExpanded != src.commandLineExpanded {
		t.Fatalf("command state = running:%v line:%q expanded:%q, want running:%v line:%q expanded:%q",
			dst.commandRunning, dst.commandLine, dst.commandLineExpanded, src.commandRunning, src.commandLine, src.commandLineExpanded)
	}
	if dst.shellStatus != src.shellStatus {
		t.Fatalf("shell status = %+v, want %+v", dst.shellStatus, src.shellStatus)
	}
	foundPrompt := false
	for line := src.grid.TopmostLine(); line <= src.grid.BottommostLine(); line++ {
		wantFlags, wantExit := src.grid.RowLineMeta(line)
		gotFlags, gotExit := dst.grid.RowLineMeta(line)
		if wantFlags != gotFlags || wantExit != gotExit {
			t.Fatalf("line %d meta = %v/%d, want %v/%d", line, gotFlags, gotExit, wantFlags, wantExit)
		}
		if src.grid.RowCommandStart(line) != dst.grid.RowCommandStart(line) {
			t.Fatalf("line %d command-start = %v, want %v", line, dst.grid.RowCommandStart(line), src.grid.RowCommandStart(line))
		}
		if src.grid.RowCommandStart(line) {
			foundPrompt = true
		}
	}
	if !foundPrompt {
		t.Fatal("fixture did not set a command-start row")
	}

	// The restored output-flow must take the same ED 2 erase-vs-archive branch as the source.
	src.Advance([]byte("\x1b[2J"))
	dst.Advance([]byte("\x1b[2J"))
	if dst.grid.HistorySize() != src.grid.HistorySize() {
		t.Fatalf("post-ED2 history = %d, want %d", dst.grid.HistorySize(), src.grid.HistorySize())
	}
}

func TestStateBinaryPreservesOsc133ExitStatus(t *testing.T) {
	src := newTerm(4, 20, 0)
	feed(src, "\x1b]133;A\x07$ ")
	feed(src, "\x1b]133;B\x07cmd")
	feed(src, "\x1b]133;C;cmd\x07done\r\n")
	feed(src, "\x1b]133;D;7\x07")
	dst := binaryRoundTrip(t, src)
	if dst.osc133EndsReported != src.osc133EndsReported || dst.shellStatus != src.shellStatus || dst.commandRunning != src.commandRunning {
		t.Fatalf("exit status state = ends:%v status:%+v running:%v, want ends:%v status:%+v running:%v",
			dst.osc133EndsReported, dst.shellStatus, dst.commandRunning, src.osc133EndsReported, src.shellStatus, src.commandRunning)
	}
}

func TestStateBinaryPreservesCursorTemplateHyperlink(t *testing.T) {
	src := newTerm(3, 20, 0)
	feed(src, "\x1b]8;id=x;http://example.com\x07")
	dst := binaryRoundTrip(t, src)
	feed(src, "A")
	feed(dst, "B")
	srcCell := src.grid.Row(src.grid.CursorPos().Row).At(grid.Column(0))
	dstCell := dst.grid.Row(dst.grid.CursorPos().Row).At(grid.Column(0))
	srcEx := src.grid.ExtrasContent(srcCell.ExtrasID())
	dstEx := dst.grid.ExtrasContent(dstCell.ExtrasID())
	if srcEx == nil || srcEx.Hyperlink == nil || dstEx == nil || dstEx.Hyperlink == nil {
		t.Fatalf("hyperlink extras lost: src=%+v dst=%+v", srcEx, dstEx)
	}
	if srcEx.Hyperlink.ID() != dstEx.Hyperlink.ID() || srcEx.Hyperlink.URI() != dstEx.Hyperlink.URI() {
		t.Fatalf("hyperlink = %q/%q, want %q/%q", dstEx.Hyperlink.ID(), dstEx.Hyperlink.URI(), srcEx.Hyperlink.ID(), srcEx.Hyperlink.URI())
	}
	if !dst.grid.CursorTemplate().HasHyperlink() {
		t.Fatal("restored cursor template lost the hyperlink mark")
	}
}

func TestStateBinaryPreservesSavedCursorTemplateHyperlink(t *testing.T) {
	src := newTerm(3, 20, 0)
	feed(src, "\x1b]8;id=s;http://saved.example\x07")
	feed(src, "\x1b7") // DECSC saves the template with the link
	feed(src, "\x1b]8;;\x07")
	dst := binaryRoundTrip(t, src)
	feed(dst, "\x1b8") // DECRC restores it
	feed(dst, "X")
	cell := dst.grid.Row(dst.grid.CursorPos().Row).At(grid.Column(0))
	ex := dst.grid.ExtrasContent(cell.ExtrasID())
	if ex == nil || ex.Hyperlink == nil || ex.Hyperlink.URI() != "http://saved.example" {
		t.Fatalf("saved cursor template hyperlink lost: %+v", ex)
	}
}

func TestStateBinaryPreservesProtectionTemplateMark(t *testing.T) {
	src := newTerm(3, 20, 0)
	feed(src, "\x1b[1\"q")
	dst := binaryRoundTrip(t, src)
	if !dst.grid.CursorTemplate().HasProtected() {
		t.Fatal("restored cursor template lost the protection mark")
	}
	feed(src, "A")
	feed(dst, "A")
	srcCell := src.grid.Row(0).At(grid.Column(0))
	dstCell := dst.grid.Row(0).At(grid.Column(0))
	if !srcCell.HasProtected() || !dstCell.HasProtected() {
		t.Fatalf("protected cell marks: src=%v dst=%v, want both protected", srcCell.HasProtected(), dstCell.HasProtected())
	}
}

func TestStateBinaryPreservesRowMetaInHistory(t *testing.T) {
	src := newTerm(2, 12, 50)
	for i := 0; i < 12; i++ {
		feed(src, "line\r\n")
	}
	if src.grid.HistorySize() == 0 {
		t.Fatal("fixture produced no history")
	}
	rows := src.grid.Raw().TakeAll()
	for i := range rows {
		if i%3 == 0 {
			rows[i].SetLineFlags(grid.LineMarked)
		}
		if i%3 == 1 {
			rows[i].SetCommandExitCode(i)
		}
		if i%3 == 2 {
			rows[i].SetCommandStart(true)
		}
	}
	src.grid.Raw().ReplaceInner(rows)
	dst := binaryRoundTrip(t, src)
	for line := src.grid.TopmostLine(); line <= src.grid.BottommostLine(); line++ {
		wf, we := src.grid.RowLineMeta(line)
		gf, ge := dst.grid.RowLineMeta(line)
		if wf != gf || we != ge || src.grid.RowCommandStart(line) != dst.grid.RowCommandStart(line) {
			t.Fatalf("line %d meta = %v/%d/%v, want %v/%d/%v", line, gf, ge, dst.grid.RowCommandStart(line), wf, we, src.grid.RowCommandStart(line))
		}
	}
}
