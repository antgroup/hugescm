package lsp

// codeaction.go speaks textDocument/codeAction: the quick fixes and
// refactors a server offers at a position. Serow applies the ones that
// edit this file alone in one editor edit; actions that need a command,
// a resource operation or another file are left out rather than half
// applied.

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
)

// CodeAction is one offered action whose edit touches the requested file
// only.
type CodeAction struct {
	Title string
	Kind  string
	Edits []TextEdit
}

// CodeActionsAt asks the shared manager for the actions at line/byteCol.
func CodeActionsAt(ctx context.Context, root, path, text string, line, byteCol int) ([]CodeAction, error) {
	return defaultManager.CodeActionsAt(ctx, root, path, text, line, byteCol)
}

// CodeActionsAt asks for the actions at line/byteCol.
func (m *Manager) CodeActionsAt(ctx context.Context, root, path, text string, line, byteCol int) ([]CodeAction, error) {
	var out []CodeAction
	err := m.with(ctx, root, path, text, func(c *client, spec Spec) error {
		var err error
		out, err = c.codeActionsAt(ctx, path, text, spec.LanguageID, line, byteCol)
		return err
	})
	return out, err
}

func (c *client) codeActionsAt(ctx context.Context, path, text, languageID string, line, byteCol int) ([]CodeAction, error) {
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	raw, err := c.withDocument(rctx, path, text, languageID, func(u string) (json.RawMessage, error) {
		pos := textPosition(text, line, byteCol)
		return c.request(rctx, "textDocument/codeAction", map[string]any{
			"textDocument": map[string]any{"uri": u},
			"range":        map[string]any{"start": pos, "end": pos},
			// An invoked request: no diagnostics ride along, so a server
			// answers with the context-free actions (refactors, source
			// actions) it can offer at the position.
			"context": map[string]any{"diagnostics": []any{}, "triggerKind": 1},
		})
	})
	if err != nil {
		return nil, err
	}
	return parseCodeActions(raw, path), nil
}

// parseCodeActions keeps the actions serow can apply: an edit exists, the
// action is not disabled, and every edit targets path itself.
func parseCodeActions(raw json.RawMessage, path string) []CodeAction {
	var items []struct {
		Title    string          `json:"title"`
		Kind     string          `json:"kind"`
		Edit     json.RawMessage `json:"edit"`
		Disabled json.RawMessage `json:"disabled"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &items) != nil {
		return nil
	}
	out := make([]CodeAction, 0, len(items))
	for _, it := range items {
		if len(it.Edit) == 0 || len(it.Disabled) != 0 {
			continue
		}
		edits, ok := editsForFile(it.Edit, path)
		if !ok || len(edits) == 0 {
			continue
		}
		out = append(out, CodeAction{Title: it.Title, Kind: it.Kind, Edits: edits})
	}
	return out
}

// editsForFile returns a WorkspaceEdit's edits when they all touch path
// itself. Commands, resource operations and other files make the action
// unappliable here.
func editsForFile(raw json.RawMessage, path string) ([]TextEdit, bool) {
	edits, ok := workspaceEdits(raw)
	if !ok {
		return nil, false
	}
	var out []TextEdit
	for p, es := range edits {
		if !samePath(p, path) {
			return nil, false
		}
		out = es
	}
	return out, true
}

// samePath compares two file paths, case-insensitively on the platforms
// whose filesystems are.
func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if filepath.Separator == '\\' {
		return strings.EqualFold(filepath.ToSlash(a), filepath.ToSlash(b))
	}
	return a == b
}
