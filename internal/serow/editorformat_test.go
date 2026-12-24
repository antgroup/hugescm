package serow

// editorformat_test.go pins LSP text-edit splicing and caret mapping.

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/internal/serow/lsp"
)

func TestApplyTextEdits(t *testing.T) {
	text := "package main\n\nvar 你好=1\n"
	// Line 2 is "var 你好=1"; 你好 occupies UTF-16 columns 4..6.
	edit := lsp.TextEdit{StartLine: 2, StartChar: 4, EndLine: 2, EndChar: 6, NewText: "世界"}
	out, mapped, offsetOK, ok := applyTextEdits(text, []lsp.TextEdit{edit}, len(text))
	if !ok || !offsetOK {
		t.Fatalf("apply ok=%v offsetOK=%v", ok, offsetOK)
	}
	if want := "package main\n\nvar 世界=1\n"; out != want {
		t.Fatalf("out = %q, want %q", out, want)
	}
	if mapped != len(out) {
		t.Errorf("caret after edit = %d, want end %d", mapped, len(out))
	}

	// A caret inside a replaced range maps to the replacement's end and
	// reports that its offset no longer points at the old text.
	start := strings.Index(text, "你好")
	if start < 0 {
		t.Fatal("fixture lost its CJK word")
	}
	_, mapped, offsetOK, ok = applyTextEdits(text, []lsp.TextEdit{edit}, start+2)
	if !ok || offsetOK {
		t.Fatalf("inside-caret ok=%v offsetOK=%v", ok, offsetOK)
	}
	if want := start + len("世界"); mapped != want {
		t.Errorf("inside caret mapped = %d, want %d", mapped, want)
	}

	// A shorter edit shifts a caret after it left.
	short := lsp.TextEdit{StartLine: 2, StartChar: 4, EndLine: 2, EndChar: 6, NewText: "x"}
	out, mapped, offsetOK, ok = applyTextEdits(text, []lsp.TextEdit{short}, len(text))
	if !ok || !offsetOK {
		t.Fatalf("short edit ok=%v offsetOK=%v", ok, offsetOK)
	}
	if want := "package main\n\nvar x=1\n"; out != want {
		t.Fatalf("short out = %q, want %q", out, want)
	}
	if mapped != len(out) {
		t.Errorf("shifted caret = %d, want %d", mapped, len(out))
	}

	// Overlapping edits and out-of-range positions are refused.
	over := []lsp.TextEdit{
		{StartLine: 2, StartChar: 0, EndLine: 2, EndChar: 5, NewText: "a"},
		{StartLine: 2, StartChar: 3, EndLine: 2, EndChar: 8, NewText: "b"},
	}
	if _, _, _, ok := applyTextEdits(text, over, 0); ok {
		t.Fatal("overlapping edits were accepted")
	}
	if _, _, _, ok := applyTextEdits(text, []lsp.TextEdit{{StartLine: 9, StartChar: 0, EndLine: 9, EndChar: 1, NewText: "x"}}, 0); ok {
		t.Fatal("out-of-range edit was accepted")
	}

	// No edits is a no-op.
	out, mapped, offsetOK, ok = applyTextEdits(text, nil, 7)
	if !ok || !offsetOK || out != text || mapped != 7 {
		t.Fatalf("empty edits = %q/%d/%v/%v", out, mapped, offsetOK, ok)
	}
}
