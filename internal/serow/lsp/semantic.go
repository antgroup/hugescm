package lsp

// semantic.go speaks textDocument/semanticTokens/full: the server's
// syntax information as byte ranges and standard token type names. The
// app maps those names onto its editor's token palette.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// ErrSemanticTokensUnsupported reports a server whose initialize answer
// did not advertise semantic tokens.
var ErrSemanticTokensUnsupported = errors.New("server has no semantic tokens")

// SemanticToken is one semantic token in byte offsets into the requested
// text, with the protocol's token type name (e.g. "function").
type SemanticToken struct {
	Start, End int
	Type       string
}

// SemanticTokens asks the shared manager for path's full semantic token
// set at text.
func SemanticTokens(ctx context.Context, root, path, text string) ([]SemanticToken, error) {
	return defaultManager.SemanticTokens(ctx, root, path, text)
}

// SemanticTokens asks for the full semantic token set of path at text.
func (m *Manager) SemanticTokens(ctx context.Context, root, path, text string) ([]SemanticToken, error) {
	var out []SemanticToken
	err := m.with(ctx, root, path, text, func(c *client, spec Spec) error {
		var err error
		out, err = c.semanticTokens(ctx, path, text, spec.LanguageID)
		return err
	})
	return out, err
}

func (c *client) semanticTokens(ctx context.Context, path, text, languageID string) ([]SemanticToken, error) {
	c.mu.Lock()
	legend := append([]string(nil), c.semTypes...)
	c.mu.Unlock()
	if len(legend) == 0 {
		return nil, ErrSemanticTokensUnsupported
	}
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	raw, err := c.withDocument(rctx, path, text, languageID, func(u string) (json.RawMessage, error) {
		return c.request(rctx, "textDocument/semanticTokens/full", map[string]any{
			"textDocument": map[string]any{"uri": u},
		})
	})
	if err != nil {
		return nil, err
	}
	return parseSemanticTokens(raw, text, legend), nil
}

// parseSemanticTokens decodes the relative five-integer stream into byte
// ranges, converting UTF-16 columns against the requested text.
func parseSemanticTokens(raw json.RawMessage, text string, legend []string) []SemanticToken {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var resp struct {
		Data []int `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil
	}
	data := resp.Data
	lines := strings.Split(text, "\n")
	starts := make([]int, len(lines))
	off := 0
	for i, line := range lines {
		starts[i] = off
		off += len(line) + 1
	}
	out := make([]SemanticToken, 0, len(data)/5)
	line, char := 0, 0
	for i := 0; i+4 < len(data); i += 5 {
		dl, dc, length, typ := data[i], data[i+1], data[i+2], data[i+3]
		if dl < 0 || dc < 0 {
			continue
		}
		if dl == 0 {
			char += dc
		} else {
			line += dl
			char = dc
		}
		if length <= 0 || line < 0 || line >= len(lines) || char < 0 || typ < 0 || typ >= len(legend) {
			continue
		}
		startCol := UTF16ColumnToByte(lines[line], char)
		endCol := UTF16ColumnToByte(lines[line], char+length)
		start, end := starts[line]+startCol, starts[line]+endCol
		if end <= start {
			continue
		}
		out = append(out, SemanticToken{Start: start, End: end, Type: legend[typ]})
	}
	return out
}
