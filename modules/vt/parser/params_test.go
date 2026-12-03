package parser

import "testing"

// Certain behavior only: the push/extend arithmetic is locked here on hand-traceable semicolon cases; the colon-subparam exact group shape is left to terminal-level differential tests — committing a hand-guessed expectation now would risk encoding the wrong behavior.

func TestParamsBasicPush(t *testing.T) {
	var p Params
	p.push(1)
	p.push(2)
	p.push(3)
	if p.Len() != 3 {
		t.Fatalf("Len=%d want 3", p.Len())
	}
	if got := p.String(); got != "[1;2;3]" {
		t.Fatalf("String=%q want [1;2;3]", got)
	}
	groups := p.Groups()
	want := [][]uint16{{1}, {2}, {3}}
	if len(groups) != len(want) {
		t.Fatalf("Groups=%v want %v", groups, want)
	}
	for i := range want {
		if !eqU16(groups[i], want[i]) {
			t.Fatalf("group %d = %v want %v", i, groups[i], want[i])
		}
	}
}

func TestParamsDefaultZero(t *testing.T) {
	// An empty param slot (e.g. "1;;3") is stored as 0 — the consumer treats 0 as the VT default. Verify storage, not resolution.
	var p Params
	p.push(1)
	p.push(0)
	p.push(3)
	if got := p.String(); got != "[1;0;3]" {
		t.Fatalf("String=%q want [1;0;3]", got)
	}
}

func TestParamsFullGuard(t *testing.T) {
	var p Params
	for i := range MaxParams {
		p.push(uint16(i))
	}
	if !p.IsFull() {
		t.Fatal("expected IsFull")
	}
}

func TestParamsClear(t *testing.T) {
	var p Params
	p.push(1)
	p.push(2)
	p.Clear()
	if !p.IsEmpty() {
		t.Fatalf("not empty after Clear (Len=%d)", p.Len())
	}
	if got := p.String(); got != "[]" {
		t.Fatalf("String=%q want []", got)
	}
}

func eqU16(a, b []uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
