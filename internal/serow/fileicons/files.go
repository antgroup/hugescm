// Package fileicons is the colored file-type icon set (Catppuccin Icons,
// Mocha and Latte flavors; MIT): a filename/extension resolver plus
// per-flavor asset access, kept separate from the mono hugeicons registry
// because these icons are polychrome and name-resolved.
package fileicons

import (
	"embed"
	"io/fs"
	"path"
	"strings"
)

//go:embed catppuccin/mocha/*.svg catppuccin/latte/*.svg
var tree embed.FS

// Flavor selects the Catppuccin palette variant.
type Flavor uint8

const (
	Mocha Flavor = iota
	Latte
)

func (f Flavor) dir() string {
	if f == Latte {
		return "latte"
	}
	return "mocha"
}

// extIcons maps a lowercased extension (no dot) to its icon key.
var extIcons = map[string]string{
	"go": "go",
	"py": "python", "pyw": "python", "pyi": "python",
	"js": "javascript", "mjs": "javascript", "cjs": "javascript",
	"ts": "typescript", "mts": "typescript", "cts": "typescript",
	"jsx": "javascript-react", "tsx": "typescript-react",
	"vue": "vue", "svelte": "svelte",
	"java": "java", "jar": "java",
	"kt": "kotlin", "kts": "kotlin",
	"swift": "swift",
	"c":     "c", "h": "c",
	"cpp": "cpp", "cc": "cpp", "cxx": "cpp", "hpp": "cpp", "hh": "cpp", "hxx": "cpp",
	"cs": "csharp", "csx": "csharp",
	"rs": "rust",
	"rb": "ruby", "erb": "ruby",
	"dart": "dart", "lua": "lua",
	"scala": "scala", "sc": "scala",
	"hs": "haskell",
	"ex": "elixir", "exs": "elixir",
	"erl": "erlang", "hrl": "erlang",
	"clj": "clojure", "cljs": "clojure", "cljc": "clojure",
	"sh": "bash", "bash": "bash", "zsh": "bash", "fish": "bash", "ksh": "bash",
	"ps1": "powershell", "psm1": "powershell", "psd1": "powershell",
	"html": "html", "htm": "html",
	"css": "css", "sass": "sass", "scss": "sass", "less": "less",
	"json": "json", "jsonc": "json", "json5": "json",
	"yaml": "yaml", "yml": "yaml",
	"toml": "toml",
	"xml":  "xml", "xsd": "xml", "xsl": "xml", "xslt": "xml",
	"md": "markdown", "mdx": "markdown", "markdown": "markdown",
	"sql":     "database",
	"graphql": "graphql", "gql": "graphql",
	"proto": "proto",
	"zig":   "zig",
	"wasm":  "binary", "wat": "binary",
	"tf": "terraform", "tfvars": "terraform", "hcl": "terraform",
	"r":  "r",
	"jl": "julia",
	"ml": "ocaml", "mli": "ocaml",
	"fs": "fsharp", "fsx": "fsharp", "fsi": "fsharp",
	"sol": "solidity",
	"nix": "nix",
	"asm": "assembly", "s": "assembly",
}

// nameIcons maps an exact lowercased file name to its icon key; checked
// before the extension so README.md and go.mod beat .md/.mod.
var nameIcons = map[string]string{
	"dockerfile":          "docker",
	"docker-compose.yml":  "docker-compose",
	"docker-compose.yaml": "docker-compose",
	"makefile":            "makefile",
	"gnumakefile":         "makefile",
	"cmakelists.txt":      "cmake",
	"go.mod":              "go",
	"go.sum":              "go",
	"cargo.toml":          "rust",
	"cargo.lock":          "rust",
	"pom.xml":             "java",
	"build.gradle":        "gradle",
	"build.gradle.kts":    "gradle",
	"settings.gradle":     "gradle",
	"settings.gradle.kts": "gradle",
	"requirements.txt":    "python",
	"pyproject.toml":      "python",
	"pipfile":             "python",
	"package.json":        "npm",
	"package-lock.json":   "npm-lock",
	"yarn.lock":           "npm-lock",
	"pnpm-lock.yaml":      "pnpm-lock",
	".gitignore":          "git",
	".gitattributes":      "git",
	".gitmodules":         "git",
	"license":             "license",
	"license.md":          "license",
	"license.txt":         "license",
	"copying":             "license",
	"readme":              "readme",
	"readme.md":           "readme",
	"readme.txt":          "readme",
}

// Fallback is the generic file icon used when no type matches.
const Fallback = "file"

// Icon resolves a file name to its icon key: exact file name first, then
// the lowercased extension. A miss answers false (the caller keeps its
// generic mono file glyph).
func Icon(name string) (string, bool) {
	base := strings.ToLower(path.Base(name))
	if key, ok := nameIcons[base]; ok {
		return key, true
	}
	if strings.HasPrefix(base, "dockerfile") {
		return "docker", true
	}
	key, ok := extIcons[strings.TrimPrefix(path.Ext(base), ".")]
	return key, ok
}

// Resolve is Icon with the generic Fallback (never misses).
func Resolve(name string) string {
	if key, ok := Icon(name); ok {
		return key
	}
	return Fallback
}

// Asset answers the raw colored SVG for a key and flavor.
func Asset(key string, flavor Flavor) ([]byte, bool) {
	data, err := tree.ReadFile("catppuccin/" + flavor.dir() + "/" + key + ".svg")
	return data, err == nil
}

// FS answers one flavor's raw colored SVG tree (paths are "<key>.svg").
func FS(flavor Flavor) fs.FS {
	sub, err := fs.Sub(tree, "catppuccin/"+flavor.dir())
	if err != nil {
		return errFS{err: err}
	}
	return sub
}

type errFS struct{ err error }

func (e errFS) Open(string) (fs.File, error) { return nil, e.err }
