package lsp

import (
	"encoding/json"
	"testing"
)

func TestParseCodeActionsChanges(t *testing.T) {
	raw := json.RawMessage(`[
		{"title":"Add import","kind":"quickfix",
		 "edit":{"changes":{"file:///repo/main.go":[
			{"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":0}},"newText":"import \"fmt\"\n"}]}}},
		{"title":"Command only","command":{"title":"Run","command":"x"}},
		{"title":"Disabled","disabled":{"reason":"unavailable"},"edit":{"changes":{}}},
		{"title":"Touches another file",
		 "edit":{"changes":{"file:///repo/main.go":[],"file:///repo/other.go":[
			{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"newText":"x"}]}}}
	]`)
	got := parseCodeActions(raw, "/repo/main.go")
	if len(got) != 1 || got[0].Title != "Add import" {
		t.Fatalf("actions = %+v, want only Add import", got)
	}
	if len(got[0].Edits) != 1 || got[0].Edits[0].StartLine != 1 || got[0].Edits[0].NewText != "import \"fmt\"\n" {
		t.Fatalf("edits = %+v", got[0].Edits)
	}
}

func TestParseCodeActionsDocumentChanges(t *testing.T) {
	raw := json.RawMessage(`[
		{"title":"Organize imports","kind":"source.organizeImports",
		 "edit":{"documentChanges":[
			{"textDocument":{"uri":"file:///repo/main.go","version":3},
			 "edits":[{"range":{"start":{"line":2,"character":1},"end":{"line":2,"character":1}},"newText":"\t"}]}]}},
		{"title":"Creates a file",
		 "edit":{"documentChanges":[{"kind":"create","uri":"file:///repo/new.go"}]}}
	]`)
	got := parseCodeActions(raw, "/repo/main.go")
	if len(got) != 1 || got[0].Title != "Organize imports" {
		t.Fatalf("actions = %+v, want only Organize imports", got)
	}
	if e := got[0].Edits[0]; e.StartLine != 2 || e.StartChar != 1 || e.NewText != "\t" {
		t.Fatalf("edit = %+v", e)
	}
}

func TestParseCodeActionsEmpty(t *testing.T) {
	for _, raw := range []json.RawMessage{nil, json.RawMessage(`null`), json.RawMessage(`[]`), json.RawMessage(`{}`)} {
		if got := parseCodeActions(raw, "/repo/main.go"); len(got) != 0 {
			t.Errorf("parseCodeActions(%s) = %+v", raw, got)
		}
	}
}
