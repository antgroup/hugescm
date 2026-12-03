package vt

import "testing"

// Locks the ValidateUTF8 contract byte-identical to the reference implementation (the differential harness and the parser's maximal-subpart U+FFFD replacement both depend on it).

func TestValidateValidUTF8(t *testing.T) {
	// b"Hello, \xE2\x9D\xA4\xEF\xB8\x8F UTF-8!" — ❤️ (U+2764) + Variation-16.
	b := []byte("Hello, \xE2\x9D\xA4\xEF\xB8\x8F UTF-8!")
	vu, el, ok := ValidateUTF8(b)
	if !ok || vu != len(b) || el != 0 {
		t.Fatalf("ok=%v validUpTo=%d errorLen=%d want ok=true validUpTo=%d errorLen=0",
			ok, vu, el, len(b))
	}
}

func TestValidateInvalidUTF8(t *testing.T) {
	if _, _, ok := ValidateUTF8([]byte("Hello, \xFF invalid UTF-8!")); ok {
		t.Fatal("expected not ok for \\xff")
	}
}

func TestValidateASCIIFastPath(t *testing.T) {
	b := []byte("Pure ASCII text")
	vu, _, ok := ValidateUTF8(b)
	if !ok || vu != len(b) {
		t.Fatalf("ok=%v validUpTo=%d want ok=true validUpTo=%d", ok, vu, len(b))
	}
}

func TestValidateCompatErrorInfo(t *testing.T) {
	// b"Valid\xFF\xFEInvalid"
	b := []byte("Valid\xFF\xFEInvalid")
	vu, el, ok := ValidateUTF8(b)
	if ok {
		t.Fatal("expected not ok")
	}
	if vu != 5 {
		t.Fatalf("validUpTo=%d want 5", vu)
	}
	if el != 1 {
		t.Fatalf("errorLen=%d want 1", el)
	}
}

func TestValidateTruncated_None(t *testing.T) {
	// 4-byte lead, only 2 bytes provided.
	b := []byte("\xF0\x9F")
	vu, el, ok := ValidateUTF8(b)
	if ok {
		t.Fatal("expected not ok")
	}
	if vu != 0 {
		t.Fatalf("validUpTo=%d want 0", vu)
	}
	if el != errorLenTruncated {
		t.Fatalf("errorLen=%d want %d (truncated)", el, errorLenTruncated)
	}
}

func TestValidateTruncatedBadContinuation_Some1(t *testing.T) {
	// 3-byte lead, second byte is not a continuation.
	b := []byte("\xE0\x20")
	vu, el, ok := ValidateUTF8(b)
	if ok {
		t.Fatal("expected not ok")
	}
	if vu != 0 {
		t.Fatalf("validUpTo=%d want 0", vu)
	}
	if el != 1 {
		t.Fatalf("errorLen=%d want 1", el)
	}
}

func TestValidateSurrogate_Some3(t *testing.T) {
	// U+D800 encoded in UTF-8: 3 valid-shaped continuation bytes around an invalid codepoint (surrogate).
	b := []byte("\xED\xA0\x80")
	vu, el, ok := ValidateUTF8(b)
	if ok {
		t.Fatal("expected not ok")
	}
	if vu != 0 {
		t.Fatalf("validUpTo=%d want 0", vu)
	}
	if el != 3 {
		t.Fatalf("errorLen=%d want 3", el)
	}
}

// Go-native extras: pin the two edges the reference tests didn't spell out — empty input, and a lone 2-byte lead at end-of-input.

func TestValidateEmptyIsOK(t *testing.T) {
	if vu, el, ok := ValidateUTF8(nil); !ok || vu != 0 || el != 0 {
		t.Fatalf("nil/empty: ok=%v validUpTo=%d errorLen=%d want ok=true/0/0", ok, vu, el)
	}
}

func TestValidateTruncated2ByteLead_None(t *testing.T) {
	// Lone 2-byte lead at end-of-input: structurally incomplete → truncated.
	b := []byte("\xC2")
	vu, el, ok := ValidateUTF8(b)
	if ok || vu != 0 || el != errorLenTruncated {
		t.Fatalf("ok=%v validUpTo=%d errorLen=%d want not-ok/0/errorLenTruncated", ok, vu, el)
	}
}
