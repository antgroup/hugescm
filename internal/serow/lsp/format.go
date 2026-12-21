package lsp

// format.go speaks textDocument/formatting: the server's edits for a
// whole document. The app applies them to its buffer; this layer only
// carries them in protocol coordinates.

import (
	"context"
	"encoding/json"
)

// TextEdit replaces one range, in the protocol's UTF-16 coordinates.
type TextEdit struct {
	StartLine int
	StartChar int
	EndLine   int
	EndChar   int
	NewText   string
}

// Format asks the shared manager for path's formatting edits.
func Format(ctx context.Context, root, path, text string) ([]TextEdit, error) {
	return defaultManager.Format(ctx, root, path, text)
}

// Format asks the server to format the whole document.
func (m *Manager) Format(ctx context.Context, root, path, text string) ([]TextEdit, error) {
	var out []TextEdit
	err := m.with(ctx, root, path, text, func(c *client, spec Spec) error {
		var err error
		out, err = c.formatting(ctx, path, text, spec.LanguageID)
		return err
	})
	return out, err
}

func (c *client) formatting(ctx context.Context, path, text, languageID string) ([]TextEdit, error) {
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	raw, err := c.withDocument(rctx, path, text, languageID, func(u string) (json.RawMessage, error) {
		return c.request(rctx, "textDocument/formatting", map[string]any{
			"textDocument": map[string]any{"uri": u},
			// Go's formatter owns indentation: tabs, eight-column stops.
			"options": map[string]any{"tabSize": 8, "insertSpaces": false},
		})
	})
	if err != nil {
		return nil, err
	}
	return parseFormatting(raw), nil
}

// parseFormatting turns the server's edit array into protocol edits.
func parseFormatting(raw json.RawMessage) []TextEdit {
	var wire []struct {
		Range   lspRange `json:"range"`
		NewText string   `json:"newText"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil
	}
	out := make([]TextEdit, 0, len(wire))
	for _, e := range wire {
		out = append(out, TextEdit{
			StartLine: e.Range.Start.Line, StartChar: e.Range.Start.Character,
			EndLine: e.Range.End.Line, EndChar: e.Range.End.Character,
			NewText: e.NewText,
		})
	}
	return out
}
