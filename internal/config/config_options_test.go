package config

import (
	"reflect"
	"testing"
)

func TestParseCodepoint(t *testing.T) {
	cases := []struct {
		in   string
		want rune
		ok   bool
	}{
		{"U+E000", 0xE000, true},
		{"u+e0ff", 0xE0FF, true},
		{"  41 ", 0x41, true},
		{"10FFFF", 0x10FFFF, true},
		{"", 0, false},
		{"U+", 0, false},
		{"0x41", 0, false},
		{"1234567", 0, false},
		{"110000", 0, false},
		{"-1", 0, false},
		{"GG", 0, false},
	}
	for _, tc := range cases {
		got, ok := ParseCodepoint(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("ParseCodepoint(%q) = U+%X/%v, want U+%X/%v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestParseCodepointRange(t *testing.T) {
	cases := []struct {
		in     string
		lo, hi rune
		ok     bool
	}{
		{"U+E000", 0xE000, 0xE000, true},
		{"U+E000-U+E0FF", 0xE000, 0xE0FF, true},
		{" u+2500-u+257f ", 0x2500, 0x257F, true},
		{"", 0, 0, false},
		{"U+2500-", 0, 0, false},
		{"U+2500-U+24FF", 0, 0, false},
		{"nonsense", 0, 0, false},
	}
	for _, tc := range cases {
		lo, hi, ok := ParseCodepointRange(tc.in)
		if ok != tc.ok || (ok && (lo != tc.lo || hi != tc.hi)) {
			t.Errorf("ParseCodepointRange(%q) = %X-%X/%v, want %X-%X/%v", tc.in, lo, hi, ok, tc.lo, tc.hi, tc.ok)
		}
	}
}

func TestNormalizeCodepointMap(t *testing.T) {
	got := NormalizeCodepointMap([]CodepointMapEntry{
		{Range: " u+e000-e0ff ", Family: " Symbols "},
		{Range: "U+2500", Family: "Term"},
		{Range: "U+2500-U+24FF", Family: "reversed"},
		{Range: "U+2500", Family: ""},
		{Range: "U+110000", Family: "out-of-range"},
		{Range: "U+1234567", Family: "too-long"},
		{Range: "", Family: "empty"},
	})
	want := []CodepointMapEntry{
		{Range: "U+E000-U+E0FF", Family: "Symbols"},
		{Range: "U+2500", Family: "Term"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("NormalizeCodepointMap = %+v, want %+v", got, want)
	}
	if got := NormalizeCodepointMap(nil); got != nil {
		t.Errorf("empty map = %+v, want nil", got)
	}
	if got := NormalizeCodepointMap([]CodepointMapEntry{{Range: "zzzz", Family: "x"}}); got != nil {
		t.Errorf("all-invalid map = %+v, want nil", got)
	}
}

func TestOSC52Access(t *testing.T) {
	cases := []struct {
		word        string
		norm        string
		read, write bool
	}{
		{"", OSC52Write, false, true},
		{"write", OSC52Write, false, true},
		{" WRITE ", OSC52Write, false, true},
		{"read", OSC52Read, true, false},
		{"rw", OSC52RW, true, true},
		{"readwrite", OSC52RW, true, true},
		{"read-write", OSC52RW, true, true},
		{"read_write", OSC52RW, true, true},
		{"off", OSC52Off, false, false},
		{"unknown", OSC52Off, false, false},
	}
	for _, tc := range cases {
		if got := NormalizeClipboardOSC52(tc.word); got != tc.norm {
			t.Errorf("NormalizeClipboardOSC52(%q) = %q, want %q", tc.word, got, tc.norm)
		}
		read, write := OSC52AccessFor(tc.word)
		if read != tc.read || write != tc.write {
			t.Errorf("OSC52AccessFor(%q) = %v/%v, want %v/%v", tc.word, read, write, tc.read, tc.write)
		}
		c := &Config{Terminal: TerminalOptions{ClipboardOSC52: tc.word}}
		read, write = c.OSC52Access()
		if read != tc.read || write != tc.write {
			t.Errorf("Config.OSC52Access(%q) = %v/%v, want %v/%v", tc.word, read, write, tc.read, tc.write)
		}
	}
	var nilConfig *Config
	if read, write := nilConfig.OSC52Access(); read || !write {
		t.Errorf("nil Config OSC52Access = %v/%v, want false/true", read, write)
	}
}

func TestWindowGrid(t *testing.T) {
	if cols, rows := (*Config)(nil).WindowGrid(); cols != DefaultWindowCols || rows != DefaultWindowRows {
		t.Errorf("nil WindowGrid = %dx%d, want %dx%d", cols, rows, DefaultWindowCols, DefaultWindowRows)
	}
	cases := []struct {
		name               string
		cols, rows         int
		wantCols, wantRows int
	}{
		{"unset", 0, 0, DefaultWindowCols, DefaultWindowRows},
		{"configured", 80, 24, 80, 24},
		{"below minimum", 1, 1, MinWindowCols, MinWindowRows},
		{"above maximum", 999, 999, MaxWindowCols, MaxWindowRows},
		{"cols only", 90, 0, 90, DefaultWindowRows},
		{"rows only", 0, 40, DefaultWindowCols, 40},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := &Config{Window: WindowConfig{Cols: tc.cols, Rows: tc.rows}}
			cols, rows := c.WindowGrid()
			if cols != tc.wantCols || rows != tc.wantRows {
				t.Errorf("WindowGrid = %dx%d, want %dx%d", cols, rows, tc.wantCols, tc.wantRows)
			}
		})
	}
	for n, want := range map[int]int{-1: 0, 0: 0, 19: MinWindowCols, 20: 20, MaxWindowCols: MaxWindowCols, MaxWindowCols + 1: MaxWindowCols} {
		if got := ClampWindowCols(n); got != want {
			t.Errorf("ClampWindowCols(%d) = %d, want %d", n, got, want)
		}
	}
	for n, want := range map[int]int{-1: 0, 0: 0, 4: MinWindowRows, 5: 5, MaxWindowRows: MaxWindowRows, MaxWindowRows + 1: MaxWindowRows} {
		if got := ClampWindowRows(n); got != want {
			t.Errorf("ClampWindowRows(%d) = %d, want %d", n, got, want)
		}
	}
}

func TestNormalizeVocab(t *testing.T) {
	for in, want := range map[string]string{
		"":        "",
		" auto ":  "",
		"BRIGHT":  "bright",
		"#FC0":    "#fc0",
		"#AABBCC": "#aabbcc",
		"#GGG":    "",
		"red":     "",
		"#12":     "",
	} {
		if got := NormalizeBoldColor(in); got != want {
			t.Errorf("NormalizeBoldColor(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]bool{
		"#000": true, "#fff": true, "#A1B2C3": true,
		"#ff": false, "#fffff": false, "fff": false, "#ggg": false, "": false,
	} {
		if got := IsHexColor(in); got != want {
			t.Errorf("IsHexColor(%q) = %v, want %v", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"": "", "inherited": "", "start": "initial", "INITIAL": "initial",
		"root": "repo", "REPO": "repo", "workspace": "repo", "workspaceRoot": "repo",
		"other": "",
	} {
		if got := NormalizeSplitCWD(in); got != want {
			t.Errorf("NormalizeSplitCWD(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"": "", " repo ": "", "ROOT": "", "HOME": "home", " inherit ": "inherit",
		" /tmp/x ": "/tmp/x", "~/work": "~/work",
	} {
		if got := NormalizeCWDWord(in); got != want {
			t.Errorf("NormalizeCWDWord(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"#ABC": "#abc", " #A1B2C3 ": "#a1b2c3", "nope": "", "": "",
	} {
		if got := NormalizeProfileColor(in); got != want {
			t.Errorf("NormalizeProfileColor(%q) = %q, want %q", in, got, want)
		}
	}
	if got := DropEmpty(nil); got != nil {
		t.Errorf("DropEmpty(nil) = %v, want nil", got)
	}
	if got := DropEmpty([]string{"", ""}); got != nil {
		t.Errorf("DropEmpty(empty) = %v, want nil", got)
	}
	if got := DropEmpty([]string{"a", "", "b"}); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("DropEmpty = %v, want [a b]", got)
	}
}

func TestNormalizeProfiles(t *testing.T) {
	c := Default()
	c.Terminal.Profiles = []ProfileConfig{
		{
			Name: " work ", Shell: " /bin/zsh ", CWD: " home ",
			Args: []string{" -l ", "", "  "},
			Env:  []string{" A=1 ", "", " "},
			Icon: " terminal ", Color: "#FF0000",
		},
		{Name: "dev", Color: "nope"},
	}
	c.Terminal.DefaultProfile = " missing "
	c.Terminal.CodepointMap = []CodepointMapEntry{{Range: "u+e000", Family: " Symbols "}}
	c.Terminal.ClipboardOSC52 = "rw"
	c.Terminal.BoldColor = "BRIGHT"
	c.Terminal.SplitCWD = "initial"
	Normalize(&c)

	p := c.Terminal.Profiles[0]
	if p.Name != "work" || p.Shell != "/bin/zsh" || p.CWD != "home" || p.Icon != "terminal" || p.Color != "#ff0000" {
		t.Errorf("profile words = %+v", p)
	}
	if !reflect.DeepEqual(p.Args, []string{"-l"}) {
		t.Errorf("profile args = %v, want [-l]", p.Args)
	}
	if !reflect.DeepEqual(p.Env, []string{"A=1"}) {
		t.Errorf("profile env = %v, want [A=1]", p.Env)
	}
	if c.Terminal.Profiles[1].Color != "" {
		t.Errorf("invalid profile color kept: %q", c.Terminal.Profiles[1].Color)
	}
	if c.Terminal.DefaultProfile != "" {
		t.Errorf("missing default profile kept: %q", c.Terminal.DefaultProfile)
	}
	c.Terminal.DefaultProfile = "dev"
	Normalize(&c)
	if c.Terminal.DefaultProfile != "dev" {
		t.Errorf("existing default profile = %q, want dev", c.Terminal.DefaultProfile)
	}
	if got := c.Terminal.CodepointMap; !reflect.DeepEqual(got, []CodepointMapEntry{{Range: "U+E000", Family: "Symbols"}}) {
		t.Errorf("codepoint map = %+v", got)
	}
	if c.Terminal.ClipboardOSC52 != OSC52RW || c.Terminal.BoldColor != "bright" || c.Terminal.SplitCWD != "initial" {
		t.Errorf("normalized terminal fields = %q/%q/%q", c.Terminal.ClipboardOSC52, c.Terminal.BoldColor, c.Terminal.SplitCWD)
	}

	empty := Default()
	empty.Terminal.DefaultProfile = "work"
	Normalize(&empty)
	if empty.Terminal.DefaultProfile != "" {
		t.Errorf("default profile without profiles = %q, want empty", empty.Terminal.DefaultProfile)
	}
}
