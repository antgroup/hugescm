package lsp

// completion.go speaks textDocument/completion: the items the server
// offers at a caret, with their plain or snippet insertion text. The
// editor owns the menu; this layer only translates the protocol.

import (
	"context"
	"encoding/json"
	"strings"
)

// CompletionItem is one completion in editor coordinates. StartOffset is
// the byte offset the insertion replaces from, or -1 when the server's
// edit does not end at the requested caret (the caller then falls back to
// the typed word's start).
type CompletionItem struct {
	Label            string
	Detail           string
	Documentation    string
	Kind             int
	InsertText       string
	InsertTextFormat int // 1 plain text, 2 snippet
	FilterText       string
	StartOffset      int
}

// Completion asks the shared manager for completions at line/byteCol.
func Completion(ctx context.Context, root, path, text string, line, byteCol int) ([]CompletionItem, error) {
	return defaultManager.Completion(ctx, root, path, text, line, byteCol)
}

// Completion asks for the items the server offers at line/byteCol.
func (m *Manager) Completion(ctx context.Context, root, path, text string, line, byteCol int) ([]CompletionItem, error) {
	var out []CompletionItem
	err := m.with(ctx, root, path, text, func(c *client, spec Spec) error {
		var err error
		out, err = c.completion(ctx, path, text, spec.LanguageID, line, byteCol)
		return err
	})
	return out, err
}

func (c *client) completion(ctx context.Context, path, text, languageID string, line, byteCol int) ([]CompletionItem, error) {
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	raw, err := c.withDocument(rctx, path, text, languageID, func(u string) (json.RawMessage, error) {
		return c.request(rctx, "textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": u},
			"position":     textPosition(text, line, byteCol),
			// An invoked request: the editor also asks after a trigger
			// character, and the server answers the same list either way.
			"context": map[string]any{"triggerKind": 1},
		})
	})
	if err != nil {
		return nil, err
	}
	return parseCompletions(raw, text, line, byteCol), nil
}

// completionResponse covers both shapes a server may answer with: a bare
// array of items or a CompletionList with itemDefaults.
type completionResponse struct {
	Items        []completionItem    `json:"items"`
	ItemDefaults *completionDefaults `json:"itemDefaults"`
}

type completionDefaults struct {
	EditRange        json.RawMessage `json:"editRange"`
	InsertTextFormat *int            `json:"insertTextFormat"`
}

type completionItem struct {
	Label            string            `json:"label"`
	Kind             int               `json:"kind"`
	Detail           string            `json:"detail"`
	LabelDetails     *labelDetails     `json:"labelDetails"`
	Documentation    json.RawMessage   `json:"documentation"`
	InsertText       string            `json:"insertText"`
	InsertTextFormat int               `json:"insertTextFormat"`
	FilterText       string            `json:"filterText"`
	SortText         string            `json:"sortText"`
	TextEdit         *textEdit         `json:"textEdit"`
	TextEditText     string            `json:"textEditText"`
	AdditionalEdits  []json.RawMessage `json:"additionalTextEdits"`
}

type labelDetails struct {
	Detail      string `json:"detail"`
	Description string `json:"description"`
}

type textEdit struct {
	NewText string   `json:"newText"`
	Range   lspRange `json:"range"`
}

type lspRange struct {
	Start lspPosition `json:"start"`
	End   lspPosition `json:"end"`
}

type lspPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// parseCompletions turns the answer into items. It applies itemDefaults
// and resolves each edit's byte offset against the requested caret.
func parseCompletions(raw json.RawMessage, text string, line, byteCol int) []CompletionItem {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var items []completionItem
	var defaults *completionDefaults
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil
		}
	} else {
		var list completionResponse
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil
		}
		items, defaults = list.Items, list.ItemDefaults
	}
	lines := strings.Split(text, "\n")
	ctx := completionCtx{
		lines:     lines,
		line:      line,
		caretChar: ByteColumnToUTF16(lineText(lines, line), byteCol),
		lineStart: lineOffset(lines, line),
	}
	out := make([]CompletionItem, 0, len(items))
	for _, it := range items {
		if item, ok := completionItemFrom(it, defaults, ctx); ok {
			out = append(out, item)
		}
	}
	return out
}

// completionCtx is the caret a completion's edit offsets resolve against.
type completionCtx struct {
	lines     []string
	line      int
	caretChar int
	lineStart int
}

// completionItemFrom turns one answer item into a pickable row. ok false
// drops an item whose companion edits the editor cannot apply yet.
func completionItemFrom(it completionItem, defaults *completionDefaults, ctx completionCtx) (CompletionItem, bool) {
	if len(it.AdditionalEdits) > 0 {
		// The editor cannot apply the companion edits (an import, a
		// qualifier) yet; offering a half edit would write broken code.
		return CompletionItem{}, false
	}
	format := it.InsertTextFormat
	if format == 0 && defaults != nil && defaults.InsertTextFormat != nil {
		format = *defaults.InsertTextFormat
	}
	insert := it.InsertText
	if insert == "" {
		insert = it.TextEditText
	}
	if insert == "" {
		insert = it.Label
	}
	start := -1
	if rng := completionEditRange(it, defaults); len(rng) > 0 {
		var r lspRange
		if err := json.Unmarshal(rng, &r); err == nil {
			switch {
			case it.TextEdit != nil:
				insert = it.TextEdit.NewText
			case it.TextEditText != "":
				insert = it.TextEditText
			}
			// The insertion must replace up to exactly the caret and
			// stay on its line for the editor's single-anchor API.
			if r.Start.Line == ctx.line && r.End.Line == ctx.line && r.End.Character == ctx.caretChar {
				start = ctx.lineStart + UTF16ColumnToByte(lineText(ctx.lines, ctx.line), r.Start.Character)
			}
		}
	}
	doc := completionDocumentation(it.Documentation)
	detail := it.Detail
	if detail == "" && it.LabelDetails != nil {
		detail = it.LabelDetails.Detail
		if detail == "" {
			detail = it.LabelDetails.Description
		}
	}
	return CompletionItem{
		Label: it.Label, Detail: detail, Documentation: doc, Kind: it.Kind,
		InsertText: insert, InsertTextFormat: format, FilterText: it.FilterText,
		StartOffset: start,
	}, true
}

// completionEditRange returns the item's edit range, falling back to the
// list's defaults.
func completionEditRange(it completionItem, defaults *completionDefaults) json.RawMessage {
	if it.TextEdit != nil {
		raw, err := json.Marshal(it.TextEdit.Range)
		if err == nil {
			return raw
		}
	}
	if defaults == nil || len(defaults.EditRange) == 0 {
		return nil
	}
	// itemDefaults.editRange may be a range or {insert, replace}; the
	// replacement range is the one an accepting edit uses.
	var insertReplace struct {
		Replace json.RawMessage `json:"replace"`
		Insert  json.RawMessage `json:"insert"`
	}
	if err := json.Unmarshal(defaults.EditRange, &insertReplace); err == nil && len(insertReplace.Replace) > 0 {
		return insertReplace.Replace
	}
	return defaults.EditRange
}

func completionDocumentation(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var markup struct {
		Kind  string `json:"kind"`
		Value string `json:"value"`
	}
	if err := json.Unmarshal(raw, &markup); err == nil {
		return markup.Value
	}
	return ""
}

func lineText(lines []string, line int) string {
	if line < 0 || line >= len(lines) {
		return ""
	}
	return lines[line]
}

// lineOffset returns the byte offset where a line starts.
func lineOffset(lines []string, line int) int {
	if line <= 0 {
		return 0
	}
	if line > len(lines) {
		line = len(lines)
	}
	off := 0
	for i := 0; i < line; i++ {
		off += len(lines[i]) + 1 // the newline between lines
	}
	return off
}
