//go:build windows

package condrv

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// TestBuildConhostCommandLine pins the conhost command line, including the --textMeasurement flag the sidecar enables.
func TestBuildConhostCommandLine(t *testing.T) {
	type tc struct {
		name   string
		flags  uint32
		cols   uint16
		rows   uint16
		sig    windows.Handle
		srv    windows.Handle
		want   []string // substrings that MUST appear
		banned []string // substrings that must NOT appear
		exact  string   // if set, the entire expected command line (asserted verbatim)
	}

	defaults := func(name string, flags uint32) tc {
		return tc{name: name, flags: flags, cols: 80, rows: 24, sig: windows.Handle(0x1a2b), srv: windows.Handle(0x3c4d)}
	}

	cases := []tc{
		func() tc {
			c := defaults("graphemes_default", pseudoconsoleGlyphWidthGraphemes)
			c.exact = `conhost.exe --headless --textMeasurement graphemes --width 80 --height 24 --signal 0x1a2b --server 0x3c4d`
			return c
		}(),
		func() tc {
			c := defaults("no_slots", 0)
			c.exact = `conhost.exe --headless --width 80 --height 24 --signal 0x1a2b --server 0x3c4d`
			c.banned = []string{"--textMeasurement", "--inheritcursor", "--ambiguousIsWide"}
			return c
		}(),
		func() tc {
			c := defaults("wcswidth", pseudoconsoleGlyphWidthWcswidth)
			c.want = []string{"--textMeasurement wcswidth "}
			c.banned = []string{"--textMeasurement graphemes", "--textMeasurement console"}
			return c
		}(),
		func() tc {
			c := defaults("console_mode", pseudoconsoleGlyphWidthConsole)
			c.want = []string{"--textMeasurement console "}
			c.banned = []string{"--textMeasurement graphemes", "--textMeasurement wcswidth"}
			return c
		}(),
		func() tc {
			c := defaults("inherit_cursor_only", pseudoconsoleInheritCursor)
			c.want = []string{"--inheritcursor "}
			c.banned = []string{"--ambiguousIsWide", "--textMeasurement"}
			return c
		}(),
		func() tc {
			c := defaults("ambiguous_wide_only", pseudoconsoleAmbiguousIsWide)
			c.want = []string{"--ambiguousIsWide "}
			c.banned = []string{"--inheritcursor", "--textMeasurement"}
			return c
		}(),
		func() tc {
			c := defaults("all_slots_graphemes",
				pseudoconsoleInheritCursor|pseudoconsoleAmbiguousIsWide|pseudoconsoleGlyphWidthGraphemes)
			c.want = []string{`--headless --inheritcursor --ambiguousIsWide --textMeasurement graphemes --width`}
			return c
		}(),
		func() tc {
			c := defaults("dimensions_and_handles_format", pseudoconsoleGlyphWidthGraphemes)
			c.cols, c.rows = 120, 30
			c.sig, c.srv = windows.Handle(0xdead), windows.Handle(0xbeef)
			c.want = []string{"--width 120", "--height 30", "--signal 0xdead", "--server 0xbeef"}
			return c
		}(),
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := makeConhostArgs(COORD{X: int16(c.cols), Y: int16(c.rows)}, c.sig, c.srv, c.flags)
			if c.exact != "" {
				if got != c.exact {
					t.Errorf("exact mismatch\n want: %s\n got:  %s", c.exact, got)
				}
				return
			}
			for _, s := range c.want {
				if !strings.Contains(got, s) {
					t.Errorf("missing substring %q\n got: %s", s, got)
				}
			}
			for _, s := range c.banned {
				if strings.Contains(got, s) {
					t.Errorf("banned substring %q present\n got: %s", s, got)
				}
			}
		})
	}
}
