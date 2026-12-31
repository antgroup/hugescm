package console

import "testing"

// TestSGRCodes pins byte-level SGR emission; the round-trip tests below are the deeper correctness lever.
func TestSGRCodes(t *testing.T) {
	// defaultAttr is 0x07 unless a case names another; matching facets emit 39/49 and a full default emits a bare reset.
	d0 := Attr(0)    // defaultAttr 0 (the round-trip harness anchor)
	d7 := Attr(0x07) // the real console default (white on black)
	cases := []struct {
		name        string
		attr        Attr
		defaultAttr Attr
		want        string
	}{
		{"d0: default→reset", 0, d0, "\x1b[m"},
		{"d0: white fg, default bg", 0x07, d0, "\x1b[22;37;49;27m"},
		{"d0: black on black (default)", 0x00, d0, "\x1b[m"},
		{"d0: bright white on black", ForegroundRed | ForegroundGreen | ForegroundBlue | ForegroundIntensity, d0, "\x1b[97;49;27m"},
		{"d0: red on black", ForegroundRed, d0, "\x1b[22;31;49;27m"},
		{"d0: bright green fg", ForegroundGreen | ForegroundIntensity, d0, "\x1b[92;49;27m"},
		{"d0: black on blue bg", BackgroundBlue, d0, "\x1b[39;44;27m"},
		{"d0: bright yellow bg", BackgroundRed | BackgroundGreen | BackgroundIntensity, d0, "\x1b[39;103;27m"},
		{"d0: full bright red/blue (both deviate)", ForegroundRed | BackgroundBlue, d0, "\x1b[22;31;44;27m"},
		{"d0: reverse on default color", CommonLvbReverseVideo, d0, "\x1b[39;49;7m"},
		// The real console default 0x07: a default-attr pwsh prompt emits a bare reset → the terminal theme's bg shows through (NOT a forced \x1b[40m).
		{"d7: default prompt → bare reset", 0x07, d7, "\x1b[m"},
		{"d7: red fg, default bg (red-on-theme; 49 = theme bg shows through)", ForegroundRed, d7, "\x1b[22;31;49;27m"},
		{"d7: bg deviates → explicit bg + explicit fg (fg drops to 0≠default 7)", BackgroundBlue, d7, "\x1b[22;30;44;27m"},
		{"d7: reverse deviates only", 0x07 | CommonLvbReverseVideo, d7, "\x1b[39;49;7m"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := string(SGR(c.attr, c.defaultAttr)); got != c.want {
				t.Fatalf("SGR(%#04x, %#04x) = %q, want %q", c.attr, c.defaultAttr, got, c.want)
			}
		})
	}
}

// TestSGRRoundTrip checks that every attribute survived emission and re-parsing, proving the bridge inverts the renderer.
func TestCUPCodes(t *testing.T) {
	cases := []struct {
		col, row int
		want     string
	}{
		{0, 0, "\x1b[1;1H"},
		{5, 3, "\x1b[4;6H"},
		{9, 0, "\x1b[1;10H"},
		{0, 7, "\x1b[8;1H"},
	}
	for _, c := range cases {
		if got := string(CUP(c.col, c.row)); got != c.want {
			t.Errorf("CUP(%d,%d) = %q, want %q", c.col, c.row, got, c.want)
		}
	}
}

func TestCursorVisibility(t *testing.T) {
	if got := string(CursorVisibility(true)); got != "\x1b[?25h" {
		t.Fatalf("visible = %q, want \\x1b[?25h", got)
	}
	if got := string(CursorVisibility(false)); got != "\x1b[?25l" {
		t.Fatalf("hidden = %q, want \\x1b[?25l", got)
	}
}

func TestAltBuffer(t *testing.T) {
	if got := string(AltBuffer(true)); got != "\x1b[?1049h" {
		t.Fatalf("alternate = %q, want \\x1b[?1049h", got)
	}
	if got := string(AltBuffer(false)); got != "\x1b[?1049l" {
		t.Fatalf("main = %q, want \\x1b[?1049l", got)
	}
}

func TestScrollRegion(t *testing.T) {
	cases := []struct {
		top, bottom int
		want        string
	}{
		{0, 23, "\x1b[1;24r"},
		{2, 9, "\x1b[3;10r"},
		{-1, -1, "\x1b[r"}, // reset
	}
	for _, c := range cases {
		if got := string(ScrollRegion(c.top, c.bottom)); got != c.want {
			t.Errorf("ScrollRegion(%d,%d) = %q, want %q", c.top, c.bottom, got, c.want)
		}
	}
}

func TestWin32Input(t *testing.T) {
	if got := string(Win32Input(true)); got != "\x1b[?9001h" {
		t.Errorf("Win32Input(true) = %q", got)
	}
	if got := string(Win32Input(false)); got != "\x1b[?9001l" {
		t.Errorf("Win32Input(false) = %q", got)
	}
}

// Title emits OSC 0 and strips C0 controls so a title cannot break the framing.
func TestTitle(t *testing.T) {
	cases := []struct{ in, want string }{
		{"hello", "\x1b]0;hello\x07"},
		{"a\x1b]0;b\x07c", "\x1b]0;a]0;bc\x07"},
	}
	for _, tc := range cases {
		if got := string(Title(tc.in)); got != tc.want {
			t.Errorf("Title(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// Autowrap emits DECAWM for the console output-mode WRAP_AT_EOL toggle.
func TestMouseInputMode(t *testing.T) {
	if got := string(MouseInputMode(true)); got != "\x1b[?1003;1006h" {
		t.Errorf("MouseInputMode(true) = %q", got)
	}
	if got := string(MouseInputMode(false)); got != "\x1b[?1003;1006l" {
		t.Errorf("MouseInputMode(false) = %q", got)
	}
}

func TestAutowrap(t *testing.T) {
	if got := string(Autowrap(true)); got != "\x1b[?7h" {
		t.Errorf("Autowrap(true) = %q", got)
	}
	if got := string(Autowrap(false)); got != "\x1b[?7l" {
		t.Errorf("Autowrap(false) = %q", got)
	}
}
