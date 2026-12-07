package crane

// openurl_test.go pins the external-link scheme policy shared by the
// terminal's OSC 8 clicks and the markdown reader.

import (
	"strings"
	"testing"
)

// TestAllowExternalURL pins the allowlist: web and mail leave the
// process; local files, scripts and custom schemes stay inside.
func TestAllowExternalURL(t *testing.T) {
	allow := []string{
		"http://example.com",
		"https://example.com/a?b=1#c",
		"HTTP://EXAMPLE.COM",
		"mailto:dev@example.com",
		"  https://example.com  ",
	}
	deny := []string{
		"",
		"   ",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"vbscript:msgbox(1)",
		"ssh://host",
		`C:\Users\someone`,
		"example.com",
		"#heading",
		"http//example.com",
	}
	for _, raw := range allow {
		if !allowExternalURL(raw) {
			t.Errorf("allowExternalURL(%q) = false, want true", raw)
		}
	}
	for _, raw := range deny {
		if allowExternalURL(raw) {
			t.Errorf("allowExternalURL(%q) = true, want false", raw)
		}
	}
}

// TestOpenExternalURLFiltersLinks drives the shared seam: only allowed
// schemes reach the platform open, from both the reader and the
// terminal's host callback.
func TestOpenExternalURLFiltersLinks(t *testing.T) {
	resetAppState()
	var got []string
	app.svcMu.Lock()
	old := app.svc.openURL
	app.svc.openURL = func(u string) { got = append(got, u) }
	app.svcMu.Unlock()
	t.Cleanup(func() {
		app.svcMu.Lock()
		app.svc.openURL = old
		app.svcMu.Unlock()
	})

	for _, u := range []string{"https://example.com/a", "http://example.com/b", "mailto:dev@example.com"} {
		app.openExternalURL(u)
	}
	for _, u := range []string{"file:///etc/passwd", "javascript:alert(1)", "data:text/html,x", `C:\Users\someone`} {
		app.openExternalURL(u)
	}
	// The reader's link handler rides the same policy.
	app.mdLink("https://example.com/from-md")
	app.mdLink("file:///etc/passwd")

	want := []string{
		"https://example.com/a",
		"http://example.com/b",
		"mailto:dev@example.com",
		"https://example.com/from-md",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("opened URLs = %q, want %q", got, want)
	}
}
