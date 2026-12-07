package lsp

import (
	"encoding/json"
	"testing"
)

func TestParseCompletionsTextEdit(t *testing.T) {
	text := "package main\n\nfoo.Pri\n"
	// The caret sits after "Pri" on line 2 (byte column 7).
	raw := json.RawMessage(`[
		{"label":"Println","kind":3,"detail":"func(a ...any) (n int, err error)",
		 "documentation":{"kind":"markdown","value":"Println formats..."},
		 "textEdit":{"range":{"start":{"line":2,"character":4},"end":{"line":2,"character":7}},
		             "newText":"Println"}},
		{"label":"Printf","kind":3,"insertText":"Printf","filterText":"printf"},
		{"label":"Bad","additionalTextEdits":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"newText":"import \"fmt\"\n"}]}
	]`)
	items := parseCompletions(raw, text, 2, 7)
	if len(items) != 2 {
		t.Fatalf("got %d items, want 2 (the auto-import one is dropped): %+v", len(items), items)
	}
	first := items[0]
	if first.Label != "Println" || first.Kind != 3 || first.InsertText != "Println" {
		t.Fatalf("first item: %+v", first)
	}
	if first.Documentation != "Println formats..." {
		t.Fatalf("markup documentation: %q", first.Documentation)
	}
	// "foo." starts at byte 4 of line 2; line 2 starts at byte 14.
	if first.StartOffset != 14+4 {
		t.Fatalf("text edit start = %d, want 18", first.StartOffset)
	}
	if items[1].StartOffset != -1 || items[1].FilterText != "printf" {
		t.Fatalf("plain item: %+v", items[1])
	}
}

func TestParseCompletionsListDefaults(t *testing.T) {
	text := "package main\n\nfunc main() { fmt.Pr }\n"
	// "Pr" sits at byte columns 18-19 on line 2; the caret is at 20.
	raw := json.RawMessage(`{
		"isIncomplete": false,
		"itemDefaults": {
			"editRange": {"start":{"line":2,"character":18},"end":{"line":2,"character":20}},
			"insertTextFormat": 2
		},
		"items": [
			{"label":"Println","kind":3,"textEditText":"Println(${1:a})$0","detail":"func"},
			{"label":"Printf","kind":3,"insertText":"Printf","insertTextFormat":1}
		]
	}`)
	items := parseCompletions(raw, text, 2, 20)
	if len(items) != 2 {
		t.Fatalf("got %d items: %+v", len(items), items)
	}
	if items[0].InsertText != "Println(${1:a})$0" || items[0].InsertTextFormat != 2 {
		t.Fatalf("defaults snippet: %+v", items[0])
	}
	if items[1].InsertTextFormat != 1 || items[1].InsertText != "Printf" {
		t.Fatalf("item format override: %+v", items[1])
	}
	wantStart := len("package main\n\n") + 18
	if items[0].StartOffset != wantStart {
		t.Fatalf("default edit start = %d, want %d", items[0].StartOffset, wantStart)
	}
	if items[1].StartOffset != wantStart {
		t.Fatalf("an item without its own edit inherits the default start: %+v", items[1])
	}
}

func TestParseCompletionsUTF16Columns(t *testing.T) {
	line := "var 你好 = 1"
	text := "package main\n\n" + line + "\n"
	// The caret is after the CJK identifier; UTF-16 columns count each
	// CJK rune as one unit.
	caretByte := len("var 你好")
	raw := json.RawMessage(`[
		{"label":"你好World","textEdit":{"range":{
			"start":{"line":2,"character":4},"end":{"line":2,"character":6}},"newText":"你好World"}}
	]`)
	items := parseCompletions(raw, text, 2, caretByte)
	if len(items) != 1 {
		t.Fatalf("got %d items", len(items))
	}
	want := len("package main\n\n") + len("var ") // where 你好 starts
	if items[0].StartOffset != want {
		t.Fatalf("start = %d, want %d", items[0].StartOffset, want)
	}
}

func TestParseCompletionsStringDocumentation(t *testing.T) {
	items := parseCompletions(json.RawMessage(
		`[{"label":"x","documentation":"plain docs"}]`), "x", 0, 1)
	if len(items) != 1 || items[0].Documentation != "plain docs" {
		t.Fatalf("string documentation: %+v", items)
	}
}

func TestParseCompletionsEmpty(t *testing.T) {
	for _, raw := range []string{"", "null", "[]", `{"items":[]}`} {
		if items := parseCompletions(json.RawMessage(raw), "x", 0, 0); len(items) != 0 {
			t.Fatalf("%q: got %+v", raw, items)
		}
	}
}
