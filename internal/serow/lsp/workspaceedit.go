package lsp

// workspaceedit.go reads the protocol's WorkspaceEdit, in either of its
// two shapes, into per-file text edits. Resource operations (create,
// rename, delete files) are not text edits; an edit that carries one is
// refused whole rather than half applied.

import (
	"encoding/json"
	"errors"
)

// ErrUnsupportedEdit marks a WorkspaceEdit serow cannot apply: a
// resource operation, or a shape the protocol does not define.
var ErrUnsupportedEdit = errors.New("unsupported workspace edit")

// wireEdit is one edit in a WorkspaceEdit.
type wireEdit struct {
	Range   lspRange `json:"range"`
	NewText string   `json:"newText"`
}

// workspaceEdits returns each file's edits by absolute path, and false
// when the edit carries a resource operation or cannot be read.
func workspaceEdits(raw json.RawMessage) (map[string][]TextEdit, bool) {
	var ws struct {
		Changes         map[string][]wireEdit `json:"changes"`
		DocumentChanges []struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
			Edits []wireEdit `json:"edits"`
			Kind  string     `json:"kind"`
		} `json:"documentChanges"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &ws) != nil {
		return nil, false
	}
	out := make(map[string][]TextEdit, len(ws.Changes)+len(ws.DocumentChanges))
	add := func(uri string, edits []wireEdit) bool {
		if len(edits) == 0 {
			return true
		}
		p := pathFromURI(uri)
		if p == "" {
			return false
		}
		for _, e := range edits {
			out[p] = append(out[p], TextEdit{
				StartLine: e.Range.Start.Line, StartChar: e.Range.Start.Character,
				EndLine: e.Range.End.Line, EndChar: e.Range.End.Character,
				NewText: e.NewText,
			})
		}
		return true
	}
	for uri, edits := range ws.Changes {
		if !add(uri, edits) {
			return nil, false
		}
	}
	for _, ch := range ws.DocumentChanges {
		if ch.Kind != "" {
			return nil, false
		}
		if !add(ch.TextDocument.URI, ch.Edits) {
			return nil, false
		}
	}
	return out, true
}
