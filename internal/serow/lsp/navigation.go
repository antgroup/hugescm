package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Location is a jump target: a file and a zero-based line with the
// protocol's UTF-16 column (the target's text is not read yet).
type Location struct {
	Path      string
	Line      int
	Character int
}

// WorkspaceSymbols asks the shared manager for repository-wide symbols.
func WorkspaceSymbols(ctx context.Context, root, query string) ([]Symbol, error) {
	return defaultManager.WorkspaceSymbols(ctx, root, query)
}

// Definition asks the shared manager where a symbol is defined.
func Definition(ctx context.Context, root, path, text string, line, byteCol int) ([]Location, error) {
	return defaultManager.Definition(ctx, root, path, text, line, byteCol)
}

// HoverResult is what a hover answers: text and whether it is Markdown.
type HoverResult struct {
	Text     string
	Markdown bool
}

// Hover asks the shared manager what a symbol is.
func Hover(ctx context.Context, root, path, text string, line, byteCol int) (HoverResult, error) {
	return defaultManager.Hover(ctx, root, path, text, line, byteCol)
}

// References asks the shared manager where a symbol is used.
func References(ctx context.Context, root, path, text string, line, byteCol int) ([]Location, error) {
	return defaultManager.References(ctx, root, path, text, line, byteCol)
}

// WorkspaceSymbols asks the server for repository-wide symbols matching
// query.
func (m *Manager) WorkspaceSymbols(ctx context.Context, root, query string) ([]Symbol, error) {
	var out []Symbol
	err := m.with(ctx, root, "workspace.go", "", func(c *client, spec Spec) error {
		var err error
		out, err = c.workspaceSymbols(ctx, query)
		return err
	})
	return out, err
}

// Definition asks where the symbol at line/byteCol is defined.
func (m *Manager) Definition(ctx context.Context, root, path, text string, line, byteCol int) ([]Location, error) {
	var out []Location
	err := m.with(ctx, root, path, text, func(c *client, spec Spec) error {
		var err error
		out, err = c.definition(ctx, path, text, spec.LanguageID, line, byteCol)
		return err
	})
	return out, err
}

// Hover asks what the server knows about the symbol at line/byteCol.
func (m *Manager) Hover(ctx context.Context, root, path, text string, line, byteCol int) (HoverResult, error) {
	var out HoverResult
	err := m.with(ctx, root, path, text, func(c *client, spec Spec) error {
		var err error
		out, err = c.hover(ctx, path, text, spec.LanguageID, line, byteCol)
		return err
	})
	return out, err
}

// References asks where the symbol at line/byteCol is used, this
// declaration included.
func (m *Manager) References(ctx context.Context, root, path, text string, line, byteCol int) ([]Location, error) {
	var out []Location
	err := m.with(ctx, root, path, text, func(c *client, spec Spec) error {
		var err error
		out, err = c.references(ctx, path, text, spec.LanguageID, line, byteCol)
		return err
	})
	return out, err
}

// with resolves the server, acquires it and releases it. Workspace
// requests pass a synthetic Go path and no text.
func (m *Manager) with(ctx context.Context, root, path, text string, fn func(*client, Spec) error) error {
	spec, ok := SpecFor(path)
	if !ok {
		return fmt.Errorf("no language server for %s", filepath.Ext(path))
	}
	if len(text) > MaxDocumentBytes {
		return errors.New("file is too large for language features")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	command, found := resolve(spec)
	if !found {
		return fmt.Errorf("%s is not installed", spec.Command)
	}
	c, err := m.acquire(ctx, root, spec, command)
	if err != nil {
		return err
	}
	defer m.release(c)
	if err := fn(c, spec); err != nil {
		if ctx.Err() == nil {
			m.drop(c)
		}
		return err
	}
	return nil
}

func (c *client) workspaceSymbols(ctx context.Context, query string) ([]Symbol, error) {
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	raw, err := c.request(rctx, "workspace/symbol", map[string]any{"query": query})
	if err != nil {
		return nil, err
	}
	return parseWorkspaceSymbols(raw), nil
}

func (c *client) definition(ctx context.Context, path, text, languageID string, line, byteCol int) ([]Location, error) {
	return c.navigation(ctx, "textDocument/definition", path, text, languageID, line, byteCol)
}

// navigation asks one position, then retries the nearest identifiers on
// the line when the caret sits on whitespace or punctuation. F12 with the
// caret just beside a token is a normal gesture; answering "no
// definition" there made the gesture look broken.
func (c *client) navigation(ctx context.Context, method, path, text, languageID string, line, byteCol int) ([]Location, error) {
	locs, err := c.locationsAt(ctx, method, path, text, languageID, line, byteCol)
	if err != nil || len(locs) > 0 {
		return locs, err
	}
	for _, alt := range nearestIdentifiers(text, line, byteCol, 2) {
		altLocs, altErr := c.locationsAt(ctx, method, path, text, languageID, line, alt)
		if altErr != nil {
			continue // a keyword's miss must not fail the gesture
		}
		if len(altLocs) > 0 {
			return altLocs, nil
		}
	}
	return locs, nil
}

// locationsAt runs one definition or references request at an exact
// position.
func (c *client) locationsAt(ctx context.Context, method, path, text, languageID string, line, byteCol int) ([]Location, error) {
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	mark := c.errorMark()
	params := map[string]any{
		"position": textPosition(text, line, byteCol),
	}
	if method == "textDocument/references" {
		params["context"] = map[string]any{"includeDeclaration": true}
	}
	raw, err := c.withDocument(rctx, path, text, languageID, func(u string) (json.RawMessage, error) {
		params["textDocument"] = map[string]any{"uri": u}
		return c.request(rctx, method, params)
	})
	if err != nil {
		return nil, err
	}
	locs := parseLocations(raw)
	if len(locs) == 0 {
		// An empty answer while the server complained means "could not
		// answer", not "there is no definition": surface the complaint.
		if msg := c.errorSince(mark); msg != "" {
			return nil, errors.New(msg)
		}
	}
	return locs, nil
}

func (c *client) hover(ctx context.Context, path, text, languageID string, line, byteCol int) (HoverResult, error) {
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	raw, err := c.withDocument(rctx, path, text, languageID, func(u string) (json.RawMessage, error) {
		return c.request(rctx, "textDocument/hover", map[string]any{
			"textDocument": map[string]any{"uri": u},
			"position":     textPosition(text, line, byteCol),
		})
	})
	if err != nil {
		return HoverResult{}, err
	}
	return parseHover(raw), nil
}

func (c *client) references(ctx context.Context, path, text, languageID string, line, byteCol int) ([]Location, error) {
	return c.navigation(ctx, "textDocument/references", path, text, languageID, line, byteCol)
}

// withDocument opens the in-memory document, runs fn and closes it. A
// document already open for diagnostics is reused (and synced to text)
// instead of opened twice or closed after the request.
func (c *client) withDocument(ctx context.Context, path, text, languageID string, fn func(uri string) (json.RawMessage, error)) (json.RawMessage, error) {
	c.docMu.Lock()
	defer c.docMu.Unlock()
	u := fileURI(path)
	if d, ok := c.docs[u]; ok {
		if d.text != text {
			if _, err := c.changeLocked(u, text); err != nil {
				return nil, err
			}
		}
		return fn(u)
	}
	if _, err := c.openLocked(u, text, languageID); err != nil {
		return nil, err
	}
	defer func() { _ = c.closeLocked(u) }()
	return fn(u)
}

func textPosition(text string, line, byteCol int) map[string]any {
	char := 0
	if line >= 0 {
		lines := strings.Split(text, "\n")
		if line < len(lines) {
			char = ByteColumnToUTF16(lines[line], byteCol)
		}
	}
	return map[string]any{"line": line, "character": char}
}

// parseWorkspaceSymbols accepts SymbolInformation[] and
// WorkspaceSymbol[] (both carry a location).
func parseWorkspaceSymbols(raw json.RawMessage) []Symbol {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	var infos []symbolInformation
	if err := json.Unmarshal(raw, &infos); err != nil {
		return nil
	}
	out := make([]Symbol, 0, min(len(infos), 1000))
	for _, s := range infos {
		path := pathFromURI(s.Location.URI)
		if path == "" {
			continue
		}
		start := s.Location.Range.Start
		out = append(out, Symbol{
			Name:   s.Name,
			Detail: s.ContainerName,
			Kind:   s.Kind,
			Line:   start.Line,
			Col:    start.Character,
			Path:   path,
			UTF16:  true,
		})
		if len(out) >= 1000 {
			break
		}
	}
	return out
}

func parseLocations(raw json.RawMessage) []Location {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	var items []json.RawMessage
	if len(raw) > 0 && raw[0] == '[' {
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil
		}
	} else {
		items = []json.RawMessage{raw}
	}
	type item struct {
		URI                  string `json:"uri"`
		Range                rng    `json:"range"`
		TargetURI            string `json:"targetUri"`
		TargetSelectionRange rng    `json:"targetSelectionRange"`
	}
	out := make([]Location, 0, min(len(items), 200))
	for _, raw := range items {
		var it item
		if err := json.Unmarshal(raw, &it); err != nil {
			continue
		}
		uri, at := it.URI, it.Range.Start
		if it.TargetURI != "" {
			uri, at = it.TargetURI, it.TargetSelectionRange.Start
		}
		path := pathFromURI(uri)
		if path == "" {
			continue
		}
		out = append(out, Location{Path: path, Line: at.Line, Character: at.Character})
		if len(out) >= 200 {
			break
		}
	}
	return out
}

// parseHover keeps the protocol's content shape: MarkupContent's markdown
// stays markdown, and a MarkedString with a language becomes a fenced code
// block, so the editor's hover can render it instead of showing raw marks.
func parseHover(raw json.RawMessage) HoverResult {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return HoverResult{}
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return HoverResult{}
	}
	text, md := hoverText(v)
	return HoverResult{Text: strings.TrimSpace(text), Markdown: md}
}

func hoverText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, false
	case map[string]any:
		if contents, ok := x["contents"]; ok {
			return hoverText(contents)
		}
		value, _ := x["value"].(string)
		if kind, _ := x["kind"].(string); kind == "markdown" {
			return value, true
		}
		if lang, _ := x["language"].(string); lang != "" && value != "" {
			return "```" + lang + "\n" + value + "\n```", true
		}
		return value, false
	case []any:
		var parts []string
		md := false
		for _, item := range x {
			s, partMD := hoverText(item)
			if s == "" {
				continue
			}
			parts = append(parts, s)
			md = md || partMD
		}
		return strings.Join(parts, "\n\n"), md
	}
	return "", false
}

func pathFromURI(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	p := u.Path
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.FromSlash(p)
}

// nearestIdentifiers lists up to max identifier start columns on line,
// nearest to byteCol first. Equal distances prefer the run after the
// caret: typing/clicking into a word targets that word.
func nearestIdentifiers(text string, line, byteCol int, limit int) []int {
	lines := strings.Split(text, "\n")
	if line < 0 || line >= len(lines) || limit <= 0 {
		return nil
	}
	l := lines[line]
	if byteCol < 0 {
		byteCol = 0
	}
	if byteCol > len(l) {
		byteCol = len(l)
	}
	type span struct{ start, end int }
	var spans []span
	for i := 0; i < len(l); {
		r, size := utf8.DecodeRuneInString(l[i:])
		if !isIdentRune(r) {
			i += size
			continue
		}
		start := i
		for i < len(l) {
			r, size = utf8.DecodeRuneInString(l[i:])
			if !isIdentRune(r) {
				break
			}
			i += size
		}
		spans = append(spans, span{start: start, end: i})
	}
	type candidate struct {
		start int
		dist  int
		right bool
	}
	var candidates []candidate
	for _, sp := range spans {
		if byteCol >= sp.start && byteCol <= sp.end {
			continue // already at this word; the exact request tried it
		}
		right := byteCol < sp.start
		dist := sp.start - byteCol
		if !right {
			dist = byteCol - sp.end
		}
		candidates = append(candidates, candidate{start: sp.start, dist: dist, right: right})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].dist != candidates[j].dist {
			return candidates[i].dist < candidates[j].dist
		}
		return candidates[i].right && !candidates[j].right
	})
	out := make([]int, 0, min(limit, len(candidates)))
	for _, c := range candidates {
		out = append(out, c.start)
		if len(out) == limit {
			break
		}
	}
	return out
}

// isIdentRune reports whether r can be part of a Go identifier.
func isIdentRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}
