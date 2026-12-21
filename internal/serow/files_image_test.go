package serow

import (
	"path/filepath"
	"testing"
)

// TestImageURLWithin pins the reader's image confinement: relative images
// under the file's directory load, absolute paths and escapes do not, and
// remote/data URLs never load.
func TestImageURLWithin(t *testing.T) {
	base := filepath.FromSlash("/repo/docs")
	tests := []struct {
		url  string
		want bool
	}{
		{"img/logo.png", true},
		{"logo.svg", true},
		{"sub/../logo.png", true},
		{"../secret.png", false},
		{"/etc/passwd", false},
		{"file:/etc/passwd", false},
		{"https://example.com/a.png", false},
		{"http://example.com/a.png", false},
		{"data:image/png;base64,AAAA", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := imageURLWithin(base, tt.url); got != tt.want {
			t.Errorf("imageURLWithin(%q) = %v, want %v", tt.url, got, tt.want)
		}
	}
}

// TestRepoImageLoaderLoadsConfinedImage pins that an in-tree image decodes
// and an escaping one never reaches the disk.
func TestRepoImageLoaderLoadsConfinedImage(t *testing.T) {
	dir := t.TempDir()
	data := testPNG(t, 4, 4)
	if err := writeWorktreeFile(filepath.Join(dir, "logo.png"), string(data)); err != nil {
		t.Fatal(err)
	}
	if src, err := repoImageLoader(dir)("logo.png"); err != nil || src == nil {
		t.Fatalf("loading logo.png: src=%v err=%v", src, err)
	}
	if _, err := repoImageLoader(dir)("../logo.png"); err == nil {
		t.Fatal("an escaping image path loaded")
	}
}
