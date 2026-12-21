package git

// revertlines.go discards selected worktree lines by rewriting the file
// atomically against the bytes it read.

import (
	"context"
	"fmt"

	"github.com/antgroup/hugescm/internal/diff"
)

// revertBeforeWrite runs between the reads and the baseline write; tests
// use it to race a concurrent edit against the baseline check.
var revertBeforeWrite func()

// RevertLines discards the selected worktree lines on the zeta backend.
func (b *ZetaBackend) RevertLines(ctx context.Context, path string, newSide bool, start, end int) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return revertLines(ctx, b, b.root, path, newSide, start, end)
}

// RevertLines discards the selected worktree lines on the git backend.
func (b *GitBackend) RevertLines(ctx context.Context, path string, newSide bool, start, end int) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return revertLines(ctx, b, b.root, path, newSide, start, end)
}

// revertLines is the shared line-discard walk: read the index and
// worktree sides, splice the selected delta back to the index, and write
// the worktree atomically with the read bytes as the baseline. A moved
// file answers ErrFileChanged and is left untouched.
func revertLines(ctx context.Context, b RepoBackend, root, path string, newSide bool, start, end int) error {
	if path == "" || RepoPathEscapes(path) {
		return fmt.Errorf("%s: outside the repository", path)
	}
	idxBlob, err := b.ReadBlobAt(ctx, ":0:", path, diff.MaxStatBytes)
	if err != nil {
		return err
	}
	wtBlob, err := b.ReadBlobAt(ctx, "", path, diff.MaxStatBytes)
	if err != nil {
		return err
	}
	if wtBlob.Missing {
		return fmt.Errorf("%s: the worktree copy is gone", path)
	}
	if idxBlob.Binary || wtBlob.Binary || idxBlob.Truncated || wtBlob.Truncated {
		return fmt.Errorf("%s: binary or over-cap content does not discard by lines", path)
	}
	oldLines, _ := diff.SplitKeepNewline(string(idxBlob.Content))
	newLines, nl := diff.SplitKeepNewline(string(wtBlob.Content))
	if start > end {
		start, end = end, start
	}
	count := len(newLines)
	if !newSide {
		count = len(oldLines)
	}
	if start < 0 || end >= count {
		return fmt.Errorf("%s: line range %d–%d is outside the file", path, start+1, end+1)
	}
	out := diff.RevertSplice(oldLines, newLines, newSide, start, end)
	content := diff.JoinLines(out, nl)
	if string(content) == string(wtBlob.Content) {
		return nil
	}
	if revertBeforeWrite != nil {
		revertBeforeWrite()
	}
	return writeFileRootedChecked(root, path, []byte(content), Stamp(wtBlob.Content))
}
