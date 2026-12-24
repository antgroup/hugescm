package serow

// filesafety_test.go pins path and shell-safety checks around file actions.

import (
	"path/filepath"
	"testing"
)

func TestImageURLWithin(t *testing.T) {
	base := string(filepath.Separator) + filepath.Join("repo")
	cases := []struct {
		url  string
		want bool
	}{
		{"img/a.png", true},
		{"file:img/a.png", true},
		{"img/../a.png", true},
		{"../secret.png", false},
		{"a/../../outside.png", false},
		{"/etc/passwd", false},
		{"file:/etc/passwd", false},
		{"http://example.com/a.png", false},
		{"https://example.com/a.png", false},
		{"data:image/png;base64,AAAA", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := imageURLWithin(base, tc.url); got != tc.want {
			t.Errorf("imageURLWithin(%q) = %v, want %v", tc.url, got, tc.want)
		}
	}
}

func TestRenameRel(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	inside := filepath.Join(root, "pkg", "a.go")
	got, ok := renameRel(root, inside)
	if !ok || got != "pkg/a.go" {
		t.Errorf("renameRel inside = %q/%v, want pkg/a.go", got, ok)
	}
	if _, ok := renameRel(root, root); ok {
		t.Error("renameRel accepted the root itself")
	}
	if _, ok := renameRel(root, filepath.Join(t.TempDir(), "other.go")); ok {
		t.Error("renameRel accepted a path outside the root")
	}
	sibling := root + "2" + string(filepath.Separator) + "a.go"
	if _, ok := renameRel(root, sibling); ok {
		t.Error("renameRel accepted a sibling path sharing the prefix")
	}
}

func TestValidSymbolName(t *testing.T) {
	cases := map[string]bool{
		"":        false,
		"_a1":     true,
		"Name":    true,
		"1Name":   false,
		"a-b":     false,
		"a b":     false,
		"a.b":     false,
		"你好":      true,
		"_":       true,
		"$global": false,
	}
	for name, want := range cases {
		if got := validSymbolName(name); got != want {
			t.Errorf("validSymbolName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"":            `''`,
		"/tmp/work":   `'/tmp/work'`,
		"a b":         `'a b'`,
		"it's":        `'it'\''s'`,
		"a'b'c":       `'a'\''b'\''c'`,
		"line\nbreak": "'line\nbreak'",
	}
	for in, want := range cases {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDiscardConflictMarks(t *testing.T) {
	cases := map[string]bool{
		"UU": true,
		"AA": true,
		"DD": true,
		"AU": true,
		"UD": true,
		"R ": false,
		" M": false,
		"":   false,
	}
	for marks, want := range cases {
		if got := discardConflictMarks(marks); got != want {
			t.Errorf("discardConflictMarks(%q) = %v, want %v", marks, got, want)
		}
	}
}
