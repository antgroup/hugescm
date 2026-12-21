package lsp

import (
	"encoding/json"
	"testing"
)

func TestParseSignatureHelpBasics(t *testing.T) {
	raw := json.RawMessage(`{
		"signatures": [
			{"label":"foo(a int, b string)","documentation":{"kind":"markdown","value":"Does foo."},
			 "parameters":[{"label":"a int"},{"label":"b string"}]},
			{"label":"foo(a int)","parameters":[{"label":"a int"}]}
		],
		"activeSignature": 1,
		"activeParameter": 0
	}`)
	got := parseSignatureHelp(raw)
	if len(got.Signatures) != 2 || got.Active != 1 || got.ActiveParameter != 0 {
		t.Fatalf("help = %+v", got)
	}
	if got.Signatures[0].Documentation != "Does foo." {
		t.Fatalf("documentation = %q", got.Signatures[0].Documentation)
	}
	if p := got.Signatures[0].Parameters[1]; p.Label != "b string" || p.Start != -1 || p.End != -1 {
		t.Fatalf("text label parameter = %+v", p)
	}
}

func TestParseSignatureHelpOffsets(t *testing.T) {
	// "f(你好 int, x string)": UTF-16 offsets count 你好 as two units.
	raw := json.RawMessage(`{
		"signatures": [{
			"label":"f(你好 int, x string)",
			"parameters":[{"label":[2,8]},{"label":[10,18]}]
		}],
		"activeSignature": 0
	}`)
	got := parseSignatureHelp(raw)
	if got.Active != 0 || got.ActiveParameter != 0 {
		t.Fatalf("help = %+v", got)
	}
	params := got.Signatures[0].Parameters
	if len(params) != 2 {
		t.Fatalf("parameters = %+v", params)
	}
	if params[0].Label != "你好 int" || params[0].Start != 2 || params[0].End != len("f(你好 int") {
		t.Fatalf("first parameter = %+v", params[0])
	}
	if params[1].Label != "x string" {
		t.Fatalf("second parameter = %+v", params[1])
	}
	label := got.Signatures[0].Label
	if label[params[1].Start:params[1].End] != "x string" {
		t.Fatalf("second parameter range = %d..%d of %q", params[1].Start, params[1].End, label)
	}
}

func TestParseSignatureHelpDefaults(t *testing.T) {
	raw := json.RawMessage(`{"signatures":[{"label":"foo()","parameters":[]},{"label":"bar()"}]}`)
	got := parseSignatureHelp(raw)
	if got.Active != 0 || got.ActiveParameter != 0 {
		t.Fatalf("defaults: %+v", got)
	}

	// The signature's own activeParameter wins when the answer has none.
	raw = json.RawMessage(`{"signatures":[{"label":"foo(a, b)","activeParameter":1}]}`)
	if got := parseSignatureHelp(raw); got.ActiveParameter != 1 {
		t.Fatalf("signature activeParameter = %+v", got)
	}
}

func TestParseSignatureHelpEmpty(t *testing.T) {
	for _, raw := range []json.RawMessage{
		nil,
		json.RawMessage(`null`),
		json.RawMessage(`{"signatures":[]}`),
		json.RawMessage(`not json`),
	} {
		got := parseSignatureHelp(raw)
		if len(got.Signatures) != 0 || got.Active != -1 || got.ActiveParameter != -1 {
			t.Errorf("parseSignatureHelp(%s) = %+v", raw, got)
		}
	}
}
