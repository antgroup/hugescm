package crosswords

import "testing"

func TestStateBinaryPreservesStyledFillRows(t *testing.T) {
	cases := []struct {
		name string
		seq  string
	}{
		{"uniform fill after SGR", "\x1b[41m\x1b[2J"},
		{"reverse index bold fill", "\x1b[1m\x8d"},
		{"partial write over fill", "\x1b[10;20H000\x1b[1m000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := New(8, 24, 40, CursorShapeBlock)
			src.Advance([]byte(tc.seq))
			blob, ok := src.EncodeStateBinary()
			if !ok {
				t.Fatal("EncodeStateBinary refused")
			}
			dst := New(8, 24, 40, CursorShapeBlock)
			if err := dst.ApplyStateBinary(blob); err != nil {
				t.Fatalf("ApplyStateBinary: %v", err)
			}
			assertSameState(t, src, dst)
		})
	}
}
