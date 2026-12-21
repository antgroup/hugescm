// Package syntax provides shared helpers for mapping filenames and content to
// limn grammar names, and exposes the process-wide grammar registry.
package syntax

import (
	"path/filepath"
	"strings"

	"ekesti.dev/limn"
	"ekesti.dev/limn/lang"
)

// Registry returns the shared registry of all built-in limn grammars. limn
// builds it once behind a sync.Once, so this is cheap to call repeatedly.
func Registry() *limn.Registry { return lang.All() }

// specialFiles maps well-known extension-less (or compound) filenames to limn
// language names or aliases. Keys are lowercase.
var specialFiles = map[string]string{
	"makefile":       "make",
	"gnumakefile":    "make",
	"dockerfile":     "docker",
	"containerfile":  "docker",
	"cmakelists.txt": "cmake",
	"meson.build":    "meson",
	"jenkinsfile":    "groovy",
	"rakefile":       "rb",
	"gemfile":        "rb",
	"vagrantfile":    "rb",
	"brewfile":       "rb",
	"justfile":       "just",
	"caddyfile":      "caddy",
	"codeowners":     "codeowners",
}

// compoundPrefixes maps filename prefixes (matched as "<prefix>.<suffix>") to
// grammar names. Kept separate from specialFiles so e.g. Gemfile.lock is not
// mistaken for Ruby.
var compoundPrefixes = map[string]string{
	"dockerfile": "docker",
	"makefile":   "make",
	"cmakelists": "cmake",
}

// ByFilename resolves a limn grammar alias from the file's base name or
// extension. It returns "" when no grammar matches.
//
// limn itself has no filename matcher (only aliases plus content detection), so
// this bridges the extension and special-name cases that a filename-aware
// lexer would otherwise cover.
func ByFilename(filename string) string {
	if filename == "" {
		return ""
	}
	base := strings.ToLower(filepath.Base(filename))

	if g, ok := specialFiles[base]; ok {
		return g
	}
	// Compound names such as Dockerfile.dev or Makefile.am.
	for prefix, g := range compoundPrefixes {
		if strings.HasPrefix(base, prefix+".") {
			return g
		}
	}

	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(base), "."))
	if ext == "" {
		return ""
	}
	if Registry().Lookup(ext) != nil {
		return ext
	}
	return ""
}

// Resolve returns the grammar alias for filename, falling back to limn's
// content detection when the filename is not recognized. It returns "plain"
// when neither matches.
func Resolve(filename, source string) string {
	if l := ByFilename(filename); l != "" {
		return l
	}
	return limn.Detect(source)
}
