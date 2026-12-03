package crane

// files_alias.go keeps the names the views and tests already bind while
// the reader data model lives in internal/crane/files.

import (
	"context"

	"github.com/antgroup/hugescm/internal/crane/files"
)

// The doc shape and its surface classes.
type readerDoc = files.Doc

const (
	mediaHex   = files.MediaHex
	mediaImage = files.MediaImage
)

// The key and the doc builders.
func readerKey(head, path string) string { return files.Key(head, path) }
func readerKeyPath(key string) string    { return files.KeyPath(key) }

func newReaderDoc(path, head string, content []byte, binary, truncated bool, fullSize int64) *readerDoc {
	return files.NewDoc(path, head, content, binary, truncated, fullSize)
}

func attachMediaDoc(ctx context.Context, b repoBackend, doc *readerDoc, rev string) error {
	return files.AttachMediaDoc(ctx, b, doc, rev)
}

// The media face's small pure helpers.
func readerMarkdownQualifier(path string) bool { return files.MarkdownQualifier(path) }

// The Changes list's row folding (the implementation is pure data).
func mergeChanges(staged, unstaged []fileEntry) []fileEntry {
	return files.MergeChanges(staged, unstaged)
}

func rawMark(e fileEntry, i int) byte { return files.RawMark(e, i) }
