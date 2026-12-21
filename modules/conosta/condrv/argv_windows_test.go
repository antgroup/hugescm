//go:build windows

package condrv

import "testing"

func TestAppendEscapeArg(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", `""`},
		{"plain", `plain`},
		{"with space", `"with space"`},
		// Tab counts as a space separator (appendEscapeArg treats ' ' and '\t' alike), so the arg is quoted but the tab itself is not escaped.
		{"tab\there", "\"tab\there\""},
		// An embedded quote is backslash-escaped; n preceding backslashes become 2n plus one before the quote.
		{`a"b`, `a\"b`},
		{`a\"b`, `a\\\"b`},
		{`a\\"b`, `a\\\\\"b`},
		// Unquoted trailing backslashes pass through without doubling.
		{`a\`, `a\`},
		// Quoted trailing backslashes double before the closing quote.
		{`a b\`, `"a b\\"`},
		{`a "b`, `"a \"b"`},
	}
	for _, tt := range tests {
		if got := string(appendEscapeArg(nil, tt.in)); got != tt.want {
			t.Errorf("appendEscapeArg(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestMakeArgvP(t *testing.T) {
	tests := []struct {
		name string
		p    string
		args []string
		want string
	}{
		{"base only", `C:\Program Files\PowerShell\7\pwsh.exe`, nil, `pwsh.exe`},
		{
			"mixed quoting",
			`C:\Program Files\PowerShell\7\pwsh.exe`,
			[]string{"-NoLogin", "-I", "C  XXx", "", `C:\Program Files\PowerShell\7`},
			`pwsh.exe -NoLogin -I "C  XXx" "" "C:\Program Files\PowerShell\7"`,
		},
		{
			"quoted base keeps argv join",
			`C:\Program Files\pwsh.exe`,
			[]string{`a b\`},
			`pwsh.exe "a b\\"`,
		},
	}
	for _, tt := range tests {
		if got := makeArgvP(tt.p, tt.args); got != tt.want {
			t.Errorf("%s: makeArgvP(%q, %q) = %q, want %q", tt.name, tt.p, tt.args, got, tt.want)
		}
	}
}

func TestMakeArgv(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"empty argv", nil, ""},
		{"single empty arg", []string{""}, `""`},
		{"plain args", []string{"a", "b"}, "a b"},
		{"unquoted trailing backslash kept", []string{"a", `b\`}, `a b\`},
		{"quoted trailing backslash doubled", []string{`a b\`}, `"a b\\"`},
	}
	for _, tt := range tests {
		if got := makeArgv(tt.args); got != tt.want {
			t.Errorf("%s: makeArgv(%q) = %q, want %q", tt.name, tt.args, got, tt.want)
		}
	}
}
