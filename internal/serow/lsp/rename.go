package lsp

// rename.go speaks textDocument/rename: the server's workspace edit for
// renaming the symbol at a position. The app applies the per-file edits;
// this layer only carries them in protocol coordinates.

import (
	"bytes"
	"context"
	"encoding/json"
)

// Rename asks the shared manager to rename the symbol at line/byteCol.
// A nil map means the server answered with no edit at all.
func Rename(ctx context.Context, root, path, text, newName string, line, byteCol int) (map[string][]TextEdit, error) {
	return defaultManager.Rename(ctx, root, path, text, newName, line, byteCol)
}

// Rename asks the server for the workspace edit renaming the symbol to
// newName.
func (m *Manager) Rename(ctx context.Context, root, path, text, newName string, line, byteCol int) (map[string][]TextEdit, error) {
	var out map[string][]TextEdit
	err := m.with(ctx, root, path, text, func(c *client, spec Spec) error {
		raw, err := c.rename(ctx, path, text, spec.LanguageID, newName, line, byteCol)
		if err != nil {
			return err
		}
		if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return nil
		}
		edits, ok := workspaceEdits(raw)
		if !ok {
			return ErrUnsupportedEdit
		}
		out = edits
		return nil
	})
	return out, err
}

func (c *client) rename(ctx context.Context, path, text, languageID, newName string, line, byteCol int) (json.RawMessage, error) {
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	return c.withDocument(rctx, path, text, languageID, func(u string) (json.RawMessage, error) {
		return c.request(rctx, "textDocument/rename", map[string]any{
			"textDocument": map[string]any{"uri": u},
			"position":     textPosition(text, line, byteCol),
			"newName":      newName,
		})
	})
}
