package crosswords

// osc66_test.go — kitty text sizing (OSC 66) parser tests: a port of ghostty's kitty_text_sizing.zig test set; placement is the crane arm (textblock.go).

import (
	"strings"
	"testing"
)

// TestOSC66ParserTable ports the ghostty parser cases byte-for-byte.
func TestOSC66ParserTable(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		want   osc66Frame
		parses bool
	}{
		{name: "digit separators rejected", body: "s=0_2;text", want: osc66Frame{Scale: 1, Text: "text"}, parses: true},
		{name: "empty params", body: ";bobr", want: osc66Frame{Scale: 1, Text: "bobr"}, parses: true},
		{name: "single param", body: "s=2;kurwa", want: osc66Frame{Scale: 2, Text: "kurwa"}, parses: true},
		{name: "all params", body: "s=2:w=7:n=13:d=15:v=1:h=2;long", want: osc66Frame{Scale: 2, Width: 7, Numerator: 13, Denominator: 15, VAlign: 1, HAlign: 2, Text: "long"}, parses: true},
		{name: "scale zero stays default", body: "s=0;nope", want: osc66Frame{Scale: 1, Text: "nope"}, parses: true},
		{name: "invalid params keep defaults", body: "w=8:v=3:n=16;", want: osc66Frame{Scale: 1}, parses: true},
		{name: "utf-8", body: ";👻魑魅魍魉ゴースッティ", want: osc66Frame{Scale: 1, Text: "👻魑魅魍魉ゴースッティ"}, parses: true},
		{name: "payload cap boundary", body: ";" + strings.Repeat("b", osc66MaxPayload), want: osc66Frame{Scale: 1, Text: strings.Repeat("b", osc66MaxPayload)}, parses: true},
		{name: "payload cap over", body: ";" + strings.Repeat("b", osc66MaxPayload+1), parses: false},
		{name: "escape unsafe", body: ";\n", parses: false},
		{name: "missing separator", body: "text", parses: false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := parseOSC66([]byte(c.body))
			if ok != c.parses {
				t.Fatalf("parse %q ok=%v, want %v", c.body, ok, c.parses)
			}
			if !ok {
				return
			}
			if got != c.want {
				t.Fatalf("parse %q = %+v, want %+v", c.body, got, c.want)
			}
		})
	}
}
