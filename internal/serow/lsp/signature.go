package lsp

// signature.go is the signature-help half of the language server client:
// the call at a position, its parameters, and which one the caret is
// writing. Serow draws the answer in its own anchored panel, since the
// editor has no popup for it.

import (
	"context"
	"encoding/json"
)

// SignatureHelp is what a server answers for the call at a position.
type SignatureHelp struct {
	Signatures []Signature
	// Active is the signature the caret is in, -1 when there is none.
	Active int
	// ActiveParameter is the parameter being written in the active
	// signature, -1 when the server names none.
	ActiveParameter int
}

// Signature is one overload: its label as the server formats it, the
// parameters inside that label, and its documentation.
type Signature struct {
	Label         string
	Documentation string
	Parameters    []SignatureParameter
}

// SignatureParameter is one parameter of a signature. Start and End
// delimit it in the signature's label; both are -1 when the server gave
// only the parameter's text.
type SignatureParameter struct {
	Label      string
	Start, End int
}

// SignatureHelpAt asks the shared manager about the call at line/byteCol.
func SignatureHelpAt(ctx context.Context, root, path, text string, line, byteCol int) (SignatureHelp, error) {
	return defaultManager.SignatureHelpAt(ctx, root, path, text, line, byteCol)
}

// SignatureHelpAt asks for the signature the call at line/byteCol takes.
func (m *Manager) SignatureHelpAt(ctx context.Context, root, path, text string, line, byteCol int) (SignatureHelp, error) {
	var out SignatureHelp
	err := m.with(ctx, root, path, text, func(c *client, spec Spec) error {
		var err error
		out, err = c.signatureHelpAt(ctx, path, text, spec.LanguageID, line, byteCol)
		return err
	})
	return out, err
}

func (c *client) signatureHelpAt(ctx context.Context, path, text, languageID string, line, byteCol int) (SignatureHelp, error) {
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	raw, err := c.withDocument(rctx, path, text, languageID, func(u string) (json.RawMessage, error) {
		return c.request(rctx, "textDocument/signatureHelp", map[string]any{
			"textDocument": map[string]any{"uri": u},
			"position":     textPosition(text, line, byteCol),
			// An invoked request: serow asks after a trigger character
			// and treats the answer the same either way.
			"context": map[string]any{"triggerKind": 1},
		})
	})
	if err != nil {
		return SignatureHelp{}, err
	}
	return parseSignatureHelp(raw), nil
}

// parseSignatureHelp reads the server's answer, resolving each parameter
// to offsets in its label and the active choices to list positions.
func parseSignatureHelp(raw json.RawMessage) SignatureHelp {
	var resp struct {
		Signatures []struct {
			Label           string            `json:"label"`
			Documentation   json.RawMessage   `json:"documentation"`
			Parameters      []json.RawMessage `json:"parameters"`
			ActiveParameter *int              `json:"activeParameter"`
		} `json:"signatures"`
		ActiveSignature int  `json:"activeSignature"`
		ActiveParameter *int `json:"activeParameter"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &resp) != nil {
		return SignatureHelp{Active: -1, ActiveParameter: -1}
	}
	out := SignatureHelp{
		Signatures:      make([]Signature, 0, len(resp.Signatures)),
		Active:          -1,
		ActiveParameter: -1,
	}
	for _, s := range resp.Signatures {
		sig := Signature{Label: s.Label, Documentation: completionDocumentation(s.Documentation)}
		for _, p := range s.Parameters {
			sig.Parameters = append(sig.Parameters, parseSignatureParameter(s.Label, p))
		}
		out.Signatures = append(out.Signatures, sig)
	}
	if len(out.Signatures) == 0 {
		return out
	}
	out.Active = resp.ActiveSignature
	if out.Active < 0 || out.Active >= len(out.Signatures) {
		out.Active = 0
	}
	active := resp.ActiveParameter
	if active == nil {
		active = resp.Signatures[out.Active].ActiveParameter
	}
	out.ActiveParameter = 0
	if active != nil && *active >= 0 {
		out.ActiveParameter = *active
	}
	return out
}

// parseSignatureParameter reads a parameter: the protocol's
// {"label": ...} object, whose label is the text alone or its
// [start, end) range inside the signature's label, in UTF-16 code units.
func parseSignatureParameter(label string, raw json.RawMessage) SignatureParameter {
	var param struct {
		Label json.RawMessage `json:"label"`
	}
	if json.Unmarshal(raw, &param) != nil || len(param.Label) == 0 {
		return SignatureParameter{Start: -1, End: -1}
	}
	var text string
	if json.Unmarshal(param.Label, &text) == nil {
		return SignatureParameter{Label: text, Start: -1, End: -1}
	}
	var bounds []int
	if json.Unmarshal(param.Label, &bounds) == nil && len(bounds) == 2 && bounds[0] >= 0 && bounds[1] >= bounds[0] {
		start := UTF16ColumnToByte(label, bounds[0])
		end := UTF16ColumnToByte(label, bounds[1])
		if end >= start && end <= len(label) {
			return SignatureParameter{Label: label[start:end], Start: start, End: end}
		}
	}
	return SignatureParameter{Start: -1, End: -1}
}
