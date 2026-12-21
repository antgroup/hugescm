package lsp

import (
	"encoding/json"
	"testing"
)

func TestWorkspaceEditsChanges(t *testing.T) {
	raw := json.RawMessage(`{"changes":{
		"file:///repo/a.go":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":3}},"newText":"New"}],
		"file:///repo/b.go":[{"range":{"start":{"line":2,"character":1},"end":{"line":2,"character":4}},"newText":"New"}]}}`)
	got, ok := workspaceEdits(raw)
	if !ok {
		t.Fatalf("workspaceEdits refused a plain edit")
	}
	if len(got) != 2 || len(got["/repo/a.go"]) != 1 || got["/repo/a.go"][0].NewText != "New" {
		t.Fatalf("edits = %+v", got)
	}
	if e := got["/repo/b.go"][0]; e.StartLine != 2 || e.StartChar != 1 || e.EndChar != 4 {
		t.Fatalf("second file edit = %+v", e)
	}
}

func TestWorkspaceEditsDocumentChanges(t *testing.T) {
	raw := json.RawMessage(`{"documentChanges":[{"textDocument":{"uri":"file:///repo/a.go","version":1},
		"edits":[{"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":0}},"newText":"x"}]}]}`)
	got, ok := workspaceEdits(raw)
	if !ok || len(got) != 1 || got["/repo/a.go"][0].NewText != "x" {
		t.Fatalf("edits = %+v ok=%v", got, ok)
	}
}

func TestWorkspaceEditsRefusesResourceOperations(t *testing.T) {
	raw := json.RawMessage(`{"documentChanges":[{"kind":"rename","oldUri":"file:///repo/a.go","newUri":"file:///repo/b.go"}]}`)
	if _, ok := workspaceEdits(raw); ok {
		t.Fatalf("a resource operation was accepted")
	}
	if _, ok := workspaceEdits(json.RawMessage(`not json`)); ok {
		t.Fatalf("malformed JSON was accepted")
	}
}
