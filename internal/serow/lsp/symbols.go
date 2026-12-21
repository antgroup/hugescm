package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
)

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type rng struct {
	Start position `json:"start"`
	End   position `json:"end"`
}

type documentSymbol struct {
	Name           string           `json:"name"`
	Detail         string           `json:"detail"`
	Kind           int              `json:"kind"`
	Range          rng              `json:"range"`
	SelectionRange rng              `json:"selectionRange"`
	Children       []documentSymbol `json:"children"`
}

type symbolInformation struct {
	Name          string `json:"name"`
	Kind          int    `json:"kind"`
	ContainerName string `json:"containerName"`
	Location      struct {
		URI   string `json:"uri"`
		Range rng    `json:"range"`
	} `json:"location"`
}

// documentSymbols asks for the document's symbols; the shared document
// helper opens it, or reuses the diagnostics document when one is open.
func (c *client) documentSymbols(ctx context.Context, path, text, languageID string) ([]Symbol, error) {
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	raw, err := c.withDocument(rctx, path, text, languageID, func(u string) (json.RawMessage, error) {
		return c.request(rctx, "textDocument/documentSymbol", map[string]any{
			"textDocument": map[string]any{"uri": u},
		})
	})
	if err != nil {
		return nil, err
	}
	syms, err := parseSymbols(raw, text)
	if err != nil {
		return nil, err
	}
	for i := range syms {
		syms[i].Path = path
	}
	return syms, nil
}

// parseSymbols accepts both LSP answers: hierarchical DocumentSymbol[]
// when the client advertised support, SymbolInformation[] otherwise.
func parseSymbols(raw json.RawMessage, text string) ([]Symbol, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(items[0], &probe); err != nil {
		return nil, err
	}
	lines := strings.Split(text, "\n")
	var out []Symbol
	if _, hierarchical := probe["selectionRange"]; hierarchical {
		var syms []documentSymbol
		if err := json.Unmarshal(raw, &syms); err != nil {
			return nil, err
		}
		flattenDocumentSymbols(syms, 0, lines, &out)
		return out, nil
	}
	if _, located := probe["location"]; located {
		var infos []symbolInformation
		if err := json.Unmarshal(raw, &infos); err != nil {
			return nil, err
		}
		for _, s := range infos {
			start := s.Location.Range.Start
			out = append(out, Symbol{
				Name:   s.Name,
				Detail: s.ContainerName,
				Kind:   s.Kind,
				Line:   start.Line,
				Col:    utf16ColumnToByte(lines, start.Line, start.Character),
			})
		}
		return out, nil
	}
	return nil, errors.New("unexpected documentSymbol result")
}

func flattenDocumentSymbols(syms []documentSymbol, depth int, lines []string, out *[]Symbol) {
	for _, s := range syms {
		start := s.SelectionRange.Start
		if s.SelectionRange == (rng{}) {
			start = s.Range.Start
		}
		*out = append(*out, Symbol{
			Name:   s.Name,
			Detail: s.Detail,
			Kind:   s.Kind,
			Line:   start.Line,
			Col:    utf16ColumnToByte(lines, start.Line, start.Character),
			Depth:  depth,
		})
		flattenDocumentSymbols(s.Children, depth+1, lines, out)
	}
}

// utf16ColumnToByte converts the protocol's UTF-16 code-unit column to
// the editor's byte column. A position inside a surrogate pair clamps
// after the rune; servers never send one.
func utf16ColumnToByte(lines []string, line, units int) int {
	if line < 0 || line >= len(lines) {
		return 0
	}
	return UTF16ColumnToByte(lines[line], units)
}

// UTF16ColumnToByte converts a protocol column to a byte column in one
// line. A position inside a surrogate pair clamps after the rune; servers
// never send one.
func UTF16ColumnToByte(line string, units int) int {
	if units <= 0 {
		return 0
	}
	u := 0
	for i, r := range line {
		if u >= units {
			return i
		}
		if r > 0xFFFF {
			u += 2
		} else {
			u++
		}
	}
	return len(line)
}

// ByteColumnToUTF16 is UTF16ColumnToByte's inverse for request positions.
func ByteColumnToUTF16(line string, byteCol int) int {
	if byteCol <= 0 {
		return 0
	}
	if byteCol > len(line) {
		byteCol = len(line)
	}
	u := 0
	for i, r := range line {
		if i >= byteCol {
			return u
		}
		if r > 0xFFFF {
			u += 2
		} else {
			u++
		}
	}
	return u
}
