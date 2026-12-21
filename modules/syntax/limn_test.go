package syntax

import "testing"

func TestByFilename(t *testing.T) {
	tests := []struct {
		filename string
		want     string
	}{
		{"main.go", "go"},
		{"internal/foo/bar.go", "go"},
		{"main.tsx", "tsx"},
		{"app.js", "js"},
		{"style.css", "css"},
		{"data.json", "json"},
		{"config.yml", "yml"},
		{"README.md", "md"},
		{"script.sh", "sh"},
		{"query.sql", "sql"},
		{"Dockerfile", "docker"},
		{"Dockerfile.dev", "docker"},
		{"Makefile", "make"},
		{"makefile.am", "make"},
		{"CMakeLists.txt", "cmake"},
		{"Jenkinsfile", "groovy"},
		{".gitignore", "gitignore"},
		{"main.rs", "rs"},
		{"lib.cpp", "cpp"},
		{"header.hpp", "hpp"},
		{"noextension", ""},
		{"unknown.zzz", ""},
	}
	for _, tt := range tests {
		t.Run(tt.filename, func(t *testing.T) {
			if got := ByFilename(tt.filename); got != tt.want {
				t.Errorf("ByFilename(%q) = %q, want %q", tt.filename, got, tt.want)
			}
		})
	}
}

func TestResolveFallsBackToContent(t *testing.T) {
	src := "package main\n\nfunc main() {}\n"
	if got := Resolve("unknown.zzz", src); got == "" {
		t.Fatal("Resolve returned empty language")
	}
	// A filename hit must take precedence over content detection.
	if got := Resolve("main.go", "{\"json\": true}"); got != "go" {
		t.Errorf("Resolve(main.go) = %q, want go", got)
	}
}
