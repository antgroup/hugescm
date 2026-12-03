package icons

// icons.go maps file extensions to icon slots.

import "strings"

// Extensions maps file extensions to icon slots.
var Extensions = map[string]string{
	"go": "file-code", "rs": "file-code", "zig": "file-code", "ts": "file-code",
	"tsx": "file-code", "js": "file-code", "py": "file-code", "c": "file-code",
	"h": "file-code", "cpp": "file-code", "java": "file-code", "rb": "file-code",
	"sh": "file-code", "lua": "file-code", "sql": "file-code",
	"html": "document-code", "css": "document-code", "xml": "document-code",
	"yaml": "document-code", "yml": "document-code",
	"md": "book-02", "txt": "book-02", "rst": "book-02", "adoc": "book-02",
	"png": "image-01", "jpg": "image-01", "gif": "image-01",
	"svg": "image-01", "webp": "image-01",
	"zip": "file-archive", "tar": "file-archive", "gz": "file-archive",
	"tgz": "file-archive",
}

// Slot returns the icon slot for a path.
func Slot(path string) string {
	name := path
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		if slot, ok := Extensions[strings.ToLower(name[i+1:])]; ok {
			return slot
		}
	}
	return "file-02"
}
