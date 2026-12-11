// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package doctor

import (
	"path"
	"strings"
)

// File kind: what the file is, based on its name.
const (
	KindMedia   = "media"
	KindArchive = "archive"
	KindData    = "data"
	KindConfig  = "config"
	KindDocs    = "docs"
	KindCode    = "code"
	KindBinary  = "binary"
	KindModel   = "model"
	KindDisk    = "disk"
	KindLog     = "log"
	KindUnknown = "unknown"
)

// File origin: how the file relates to the repository's own source.
const (
	OriginVendored  = "vendored"
	OriginGenerated = "generated"
	OriginNormal    = "normal"
)

// kindByBase handles files whose name carries the meaning without an
// extension.
var kindByBase = map[string]string{
	"dockerfile":        KindConfig,
	"makefile":          KindCode,
	"jenkinsfile":       KindCode,
	"go.mod":            KindConfig,
	"go.sum":            KindData,
	"cargo.toml":        KindConfig,
	"cargo.lock":        KindData,
	"package.json":      KindConfig,
	"package-lock.json": KindData,
	"pnpm-lock.yaml":    KindData,
	"yarn.lock":         KindData,
	"gemfile":           KindConfig,
	"gemfile.lock":      KindData,
	"pipfile":           KindConfig,
	"pipfile.lock":      KindData,
	"poetry.lock":       KindData,
	"composer.json":     KindConfig,
	"composer.lock":     KindData,
}

var kindByExt = map[string]string{
	// media
	"jpg": KindMedia, "jpeg": KindMedia, "png": KindMedia, "gif": KindMedia,
	"webp": KindMedia, "bmp": KindMedia, "tif": KindMedia, "tiff": KindMedia,
	"ico": KindMedia, "svg": KindMedia, "heic": KindMedia, "avif": KindMedia,
	"mp4": KindMedia, "mov": KindMedia, "avi": KindMedia, "mkv": KindMedia,
	"webm": KindMedia, "flv": KindMedia, "wmv": KindMedia, "m4v": KindMedia,
	"mpg": KindMedia, "mpeg": KindMedia, "3gp": KindMedia,
	"mp3": KindMedia, "wav": KindMedia, "flac": KindMedia, "aac": KindMedia,
	"ogg": KindMedia, "m4a": KindMedia, "opus": KindMedia,
	"wma": KindMedia, "aiff": KindMedia, "alac": KindMedia,
	// archives
	"zip": KindArchive, "tar": KindArchive, "gz": KindArchive, "tgz": KindArchive,
	"bz2": KindArchive, "xz": KindArchive, "7z": KindArchive, "rar": KindArchive,
	"zst": KindArchive, "jar": KindArchive, "war": KindArchive, "whl": KindArchive,
	"deb": KindArchive, "rpm": KindArchive, "dmg": KindArchive, "iso": KindArchive,
	"lz": KindArchive, "lz4": KindArchive, "lzo": KindArchive, "cab": KindArchive,
	"apk": KindArchive, "ipa": KindArchive, "msi": KindArchive, "pkg": KindArchive,
	// structured / columnar data
	"json": KindData, "jsonl": KindData, "ndjson": KindData, "csv": KindData,
	"tsv": KindData, "parquet": KindData, "avro": KindData, "orc": KindData,
	"arrow": KindData, "feather": KindData, "sqlite": KindData, "sqlite3": KindData,
	"db": KindData, "db3": KindData,
	"npy": KindData, "npz": KindData, "mat": KindData, "hdf5": KindData,
	// configuration
	"yaml": KindConfig, "yml": KindConfig, "toml": KindConfig, "ini": KindConfig,
	"cfg": KindConfig, "conf": KindConfig, "env": KindConfig, "properties": KindConfig,
	"xml": KindConfig, "hcl": KindConfig, "nix": KindConfig, "edn": KindConfig,
	// documents
	"md": KindDocs, "markdown": KindDocs, "rst": KindDocs, "txt": KindDocs,
	"adoc": KindDocs, "asciidoc": KindDocs, "pdf": KindDocs, "doc": KindDocs,
	"docx": KindDocs, "ppt": KindDocs, "pptx": KindDocs, "xls": KindDocs,
	"xlsx": KindDocs, "epub": KindDocs, "mobi": KindDocs, "odt": KindDocs,
	"ods": KindDocs, "odp": KindDocs, "tex": KindDocs, "mdx": KindDocs,
	// source code
	"go": KindCode, "py": KindCode, "js": KindCode, "jsx": KindCode, "ts": KindCode,
	"tsx": KindCode, "java": KindCode, "kt": KindCode, "kts": KindCode,
	"c": KindCode, "cc": KindCode, "cpp": KindCode, "cxx": KindCode,
	"h": KindCode, "hpp": KindCode, "hh": KindCode, "rs": KindCode, "rb": KindCode,
	"php": KindCode, "swift": KindCode, "m": KindCode, "mm": KindCode,
	"sql": KindCode, "sh": KindCode, "bash": KindCode, "zsh": KindCode,
	"fish": KindCode, "ps1": KindCode, "bat": KindCode, "lua": KindCode,
	"scala": KindCode, "cs": KindCode, "vue": KindCode, "svelte": KindCode,
	"html": KindCode, "htm": KindCode, "css": KindCode, "scss": KindCode,
	"sass": KindCode, "less": KindCode, "proto": KindCode, "graphql": KindCode,
	"dart": KindCode, "ex": KindCode, "exs": KindCode, "erl": KindCode,
	"hrl": KindCode, "fs": KindCode, "fsx": KindCode, "pl": KindCode,
	"pm": KindCode, "r": KindCode, "jl": KindCode, "zig": KindCode, "nim": KindCode,
	"groovy": KindCode, "clj": KindCode, "cljs": KindCode, "elm": KindCode,
	"sol": KindCode, "asm": KindCode, "s": KindCode, "astro": KindCode,
	// build artefacts
	"so": KindBinary, "dll": KindBinary, "dylib": KindBinary, "exe": KindBinary,
	"bin": KindBinary, "o": KindBinary, "a": KindBinary, "lib": KindBinary,
	"class": KindBinary, "wasm": KindBinary, "pdb": KindBinary, "dsym": KindBinary,
	"elf": KindBinary, "ko": KindBinary, "obj": KindBinary, "pyc": KindBinary, "pyo": KindBinary,
	// model weights
	"onnx": KindModel, "pt": KindModel, "pth": KindModel, "ckpt": KindModel,
	"safetensors": KindModel, "tflite": KindModel, "gguf": KindModel,
	"mlmodel": KindModel, "h5": KindModel, "pb": KindModel,
	// disk images
	"qcow2": KindDisk, "vmdk": KindDisk, "vhd": KindDisk, "vhdx": KindDisk,
	"img": KindDisk, "raw": KindDisk,
	// logs
	"log": KindLog,
}

var vendoredSegments = map[string]bool{
	"vendor": true, "vendors": true, "third_party": true, "third-party": true,
	"thirdparty": true, "node_modules": true, "external": true, "extern": true,
	"deps": true, "bower_components": true, "pods": true, "carthage": true,
	".yarn": true, ".pnpm-store": true, ".venv": true, "venv": true,
	"virtualenv": true, "site-packages": true, "gems": true, ".bundle": true,
}

var generatedSegments = map[string]bool{
	"dist": true, "build": true, "out": true, "output": true, "target": true,
	"coverage": true, "__pycache__": true, ".next": true, ".nuxt": true,
	".svelte-kit": true, ".cache": true, ".gradle": true, ".terraform": true,
	"deriveddata": true, "obj": true, ".pytest_cache": true, ".mypy_cache": true,
	".ruff_cache": true, ".tox": true, "htmlcov": true, "cmakefiles": true,
}

var generatedSuffixes = []string{
	".min.js", ".min.css", ".map", ".generated.", ".g.dart", ".pb.go",
	".pb.cc", ".pb.h", "_generated.go", ".gen.go", ".pyc", ".pyo", ".o",
	".obj", ".class",
}

// ClassifyPath returns the file's kind (media/archive/...) and origin
// (vendored/generated/normal). It is intentionally name-based: no content
// sniffing, so classification stays cheap for large repositories.
func ClassifyPath(p string) (kind, origin string) {
	return classifyKind(p), classifyOrigin(p)
}

func classifyKind(p string) string {
	base := strings.ToLower(path.Base(p))
	if k, ok := kindByBase[base]; ok {
		return k
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(p)), ".")
	if ext == "" {
		return KindUnknown
	}
	if k, ok := kindByExt[ext]; ok {
		return k
	}
	return KindUnknown
}

func classifyOrigin(p string) string {
	lower := strings.ToLower(p)
	for seg := range strings.SplitSeq(lower, "/") {
		if vendoredSegments[seg] {
			return OriginVendored
		}
	}
	for seg := range strings.SplitSeq(lower, "/") {
		if generatedSegments[seg] || strings.HasPrefix(seg, "cmake-build-") || strings.HasPrefix(seg, "bazel-") {
			return OriginGenerated
		}
	}
	for _, suffix := range generatedSuffixes {
		if strings.HasSuffix(lower, suffix) {
			return OriginGenerated
		}
	}
	return OriginNormal
}
