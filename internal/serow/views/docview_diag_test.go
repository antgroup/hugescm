package views

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/editor"
)

// TestDiagnosticGutterMarks pins the gutter icons mirroring the editor's
// diagnostics: one mark per line, worst severity wins, colors come from
// the code theme and messages join the tooltip.
func TestDiagnosticGutterMarks(t *testing.T) {
	ct := &editor.Theme{
		Error:   s.RGB(200, 30, 30),
		Warning: s.RGB(200, 160, 20),
		Info:    s.RGB(30, 120, 200),
		Hint:    s.RGB(120, 120, 120),
	}
	st := &editor.State{Buffer: editor.NewBuffer("one\ntwo\nthree\nfour\n")}
	st.SetDiagnostics(st.Buffer.Version(), []editor.Diagnostic{
		{Start: 0, End: 3, Severity: editor.SeverityWarning, Message: "warn first"},
		{Start: 4, End: 7, Severity: editor.SeverityError, Message: "bad line"},
		{Start: 5, End: 6, Severity: editor.SeverityWarning, Message: "softer on same line"},
		{Start: 12, End: 14, Severity: editor.SeverityInfo, Message: "note"},
		{Start: 15, End: 17, Severity: editor.SeverityHint, Message: "hint"},
	})
	SyncDiagnosticGutter(st, ct)
	marks := st.GutterMarks
	if len(marks) != 4 {
		t.Fatalf("gutter marks = %+v, want 4", marks)
	}
	want := []struct {
		line int
		icon editor.GutterIcon
		col  s.Color
		tip  string
	}{
		{0, editor.GutterWarning, ct.Warning, "warn first"},
		{1, editor.GutterError, ct.Error, "bad line\nsofter on same line"},
		{2, editor.GutterInfo, ct.Info, "note"},
		{3, editor.GutterInfo, ct.Hint, "hint"},
	}
	for i, w := range want {
		m := marks[i]
		if m.Line != w.line || m.Icon != w.icon || m.Color != w.col || m.Tooltip != w.tip {
			t.Errorf("mark %d = %+v, want line %d icon %v color %v tip %q", i, m, w.line, w.icon, w.col, w.tip)
		}
	}
	// Clearing the diagnostics clears the gutter.
	st.SetDiagnostics(st.Buffer.Version(), nil)
	SyncDiagnosticGutter(st, ct)
	if len(st.GutterMarks) != 0 {
		t.Fatalf("cleared diagnostics left marks %+v", st.GutterMarks)
	}
}
