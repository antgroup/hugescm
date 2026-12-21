package vtinput_test

import (
	"slices"
	"testing"

	"github.com/antgroup/hugescm/modules/conosta/vtinput"
)

// collect feeds data whole and then flushes, returning the key stream.
func collect(p *vtinput.Parser, data []byte) []vtinput.KeyEvent {
	out := append([]vtinput.KeyEvent(nil), p.Feed(data)...)
	return append(out, p.Flush()...)
}

// collectSplit feeds data in two parts around cut, then flushes.
func collectSplit(p *vtinput.Parser, data []byte, cut int) []vtinput.KeyEvent {
	out := append([]vtinput.KeyEvent(nil), p.Feed(data[:cut])...)
	out = append(out, p.Feed(data[cut:])...)
	return append(out, p.Flush()...)
}

// FuzzInputStreaming pins the streaming contract for arbitrary terminal input: splitting the same bytes at any boundary must yield the same key events as one Feed, in legacy and VT-input modes.
func FuzzInputStreaming(f *testing.F) {
	f.Add([]byte("hello\x1b[A"))
	f.Add([]byte("\x1b[1;5Cworld\x1b[Z"))
	f.Add([]byte("\x1b[65;50;97;1;0;1_"))
	f.Add([]byte("\x1b[<0;10;5M"))
	f.Add([]byte("\x1b]11;rgb:1111/2222/3333\x07"))
	f.Add([]byte("\xe4\xb8\x96\xe7\x95\x8c\x1bOQ"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 256 {
			data = data[:256]
		}
		for _, vtInput := range []bool{false, true} {
			p := vtinput.New()
			p.SetVTInput(vtInput)
			whole := collect(p, data)
			if len(data) <= 64 {
				for cut := 0; cut <= len(data); cut++ {
					q := vtinput.New()
					q.SetVTInput(vtInput)
					if got := collectSplit(q, data, cut); !slices.Equal(got, whole) {
						t.Fatalf("vtInput=%v cut=%d input=% x:\n whole=%+v\n split=%+v", vtInput, cut, data, whole, got)
					}
				}
				continue
			}
			for _, cut := range []int{0, 1, len(data) / 3, len(data) / 2, len(data) - 1, int(data[0]) % len(data)} {
				q := vtinput.New()
				q.SetVTInput(vtInput)
				if got := collectSplit(q, data, cut); !slices.Equal(got, whole) {
					t.Fatalf("vtInput=%v cut=%d input=% x:\n whole=%+v\n split=%+v", vtInput, cut, data, whole, got)
				}
			}
		}
	})
}

// TestUTF8CarryAcrossFeeds pins the partial-rune carry: a CJK rune split at every byte boundary must still produce one keypair.
func TestUTF8CarryAcrossFeeds(t *testing.T) {
	p := vtinput.New()
	var got []vtinput.KeyEvent
	for _, b := range [][]byte{{0xe4}, {0xb8}, {0x96}} {
		got = append(got, p.Feed(b)...)
	}
	got = append(got, p.Flush()...)
	if len(got) != 2 || got[0].Char != 0x4e16 || got[0].Down != true || got[1].Down != false {
		t.Fatalf("split CJK = %+v want one down/up pair for U+4E16", got)
	}
}

// TestTextOrderBeforeEscape pins stream order: buffered UTF-8 text must be flushed before a later key in the same Feed.
func TestTextOrderBeforeEscape(t *testing.T) {
	got := vtinput.New().Feed([]byte("中a\x1bOP"))
	var chars []uint16
	for _, ev := range got {
		if ev.Down {
			chars = append(chars, ev.Char)
		}
	}
	if len(chars) != 3 || chars[0] != 0x4e2d || chars[1] != 'a' || chars[2] != 0 {
		t.Fatalf("down chars = %v want [U+4E2D a 0(F1)]", chars)
	}
	if got[len(got)-2].VKey != vtinput.VKF1 {
		t.Fatalf("last key vkey = %#x want F1", got[len(got)-2].VKey)
	}
}
