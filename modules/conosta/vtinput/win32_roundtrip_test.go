package vtinput

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt"
)

// win32_roundtrip_test.go pins the vt encoder's records against the console-side parser.

func TestWin32RecordRoundTrip(t *testing.T) {
	cases := []struct {
		name string
		ev   vt.KeyEvent
		want []KeyEvent
	}{
		{
			"letter",
			vt.KeyEvent{Key: vt.CharKey('a'), Text: "a"},
			[]KeyEvent{{Down: true, VKey: 65, Scan: 30, Char: 97}},
		},
		{
			"ctrl shift letter",
			vt.KeyEvent{Key: vt.CharKey('a'), Mods: vt.ModCtrl | vt.ModShift, Text: "A"},
			[]KeyEvent{{Down: true, VKey: 65, Scan: 30, Char: 1, Mods: 24}},
		},
		{
			"alt release",
			vt.KeyEvent{Action: vt.KeyRelease, Key: vt.CharKey('a'), Mods: vt.ModAlt},
			[]KeyEvent{{Down: false, VKey: 65, Scan: 30, Char: 0, Mods: 2}},
		},
		{
			"right ctrl enter",
			vt.KeyEvent{Key: vt.Enter, Mods: vt.ModCtrl, RightCtrl: true},
			[]KeyEvent{{Down: true, VKey: 13, Scan: 28, Char: 10, Mods: 4}},
		},
		{
			"surrogate",
			vt.KeyEvent{Key: vt.CharKey('a'), Text: "\U0001F600"},
			[]KeyEvent{
				{Down: true, VKey: 65, Scan: 30, Char: 0xD83D},
				{Down: true, VKey: 65, Scan: 30, Char: 0xDE00},
			},
		},
	}
	ctx := vt.EncodeContext{Win32Input: true}
	for _, c := range cases {
		got := New().Feed(vt.Encode(&c.ev, &ctx))
		if len(got) != len(c.want) {
			t.Fatalf("%s: got %d events %+v, want %d", c.name, len(got), got, len(c.want))
		}
		for i := range got {
			// Parser events carry the spec default repeat=1; the want table keeps the pre-patterned zero.
			want := c.want[i]
			want.Repeat = 1
			if got[i] != want {
				t.Fatalf("%s[%d]: got %+v want %+v", c.name, i, got[i], want)
			}
		}
	}
}
