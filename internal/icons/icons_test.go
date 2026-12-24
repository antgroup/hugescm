package icons

import "testing"

func TestSlot(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"main.go", "file-code"},
		{"src/app/index.tsx", "file-code"},
		{"style.CSS", "document-code"},
		{"config.yaml", "document-code"},
		{"README.md", "book-02"},
		{"docs/notes.txt", "book-02"},
		{"logo.PNG", "image-01"},
		{"archive.tar.gz", "file-archive"},
		{".gitignore", "file-02"},
		{"dir.go/README", "file-02"},
		{"Makefile", "file-02"},
		{"file.", "file-02"},
		{"file.unknown", "file-02"},
		{"", "file-02"},
		{"folder/", "file-02"},
	}
	for _, tc := range cases {
		if got := Slot(tc.path); got != tc.want {
			t.Errorf("Slot(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}
