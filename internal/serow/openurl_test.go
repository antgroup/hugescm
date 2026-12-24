package serow

// openurl_test.go pins the external-link scheme policy.

import "testing"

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
