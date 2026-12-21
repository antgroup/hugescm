package git

// stagelines.go stages selected lines by rewriting the index.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/modules/command"
	"github.com/antgroup/hugescm/modules/plumbing/filemode"
	idxpkg "github.com/antgroup/hugescm/modules/plumbing/format/index"
)

// StageLines stages the selected worktree lines through the ODB and index.
func (b *ZetaBackend) StageLines(ctx context.Context, path string, newSide bool, start, end int) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	idxBlob, err := b.ReadBlobAt(ctx, ":0:", path, diff.MaxStatBytes)
	if err != nil {
		return err
	}
	wtBlob, err := b.ReadBlobAt(ctx, "", path, diff.MaxStatBytes)
	if err != nil {
		return err
	}
	if idxBlob.Binary || wtBlob.Binary || idxBlob.Truncated || wtBlob.Truncated {
		return fmt.Errorf("%s: binary or over-cap content does not stage by lines", path)
	}
	if wtBlob.Missing {
		return fmt.Errorf("%s: the worktree copy is gone", path)
	}
	_ = idxBlob.Missing // a missing index side is the empty base — the splice handles it
	oldLines, _ := diff.SplitKeepNewline(string(idxBlob.Content))
	newLines, wtNL := diff.SplitKeepNewline(string(wtBlob.Content))
	out := diff.StageSplice(oldLines, newLines, newSide, start, end)
	content := diff.JoinLines(out, wtNL)

	hash, fragments, err := b.repo.HashTo(ctx, strings.NewReader(content), int64(len(content)))
	if err != nil {
		return err
	}
	if fragments {
		return fmt.Errorf("%s: fragment-stored content does not stage by lines", path)
	}
	idx, err := b.repo.ODB().Index()
	if err != nil {
		return err
	}
	e, err := idx.Entry(path)
	if err != nil {
		if !errors.Is(err, idxpkg.ErrEntryNotFound) {
			return err
		}
		e = idx.Add(path)
		e.Mode = filemode.Regular
		e.CreatedAt = time.Now()
	}
	e.Hash = hash
	e.ModifiedAt = time.Now()
	e.Size = uint64(len(content))
	return b.repo.ODB().SetIndex(idx)
}

// StageLines stages the selected worktree lines through git's own plumbing.
func (b *GitBackend) StageLines(ctx context.Context, path string, newSide bool, start, end int) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	idxBlob, err := b.ReadBlobAt(ctx, ":0:", path, diff.MaxStatBytes)
	if err != nil {
		return err
	}
	wtBlob, err := b.ReadBlobAt(ctx, "", path, diff.MaxStatBytes)
	if err != nil {
		return err
	}
	if idxBlob.Binary || wtBlob.Binary || idxBlob.Truncated || wtBlob.Truncated {
		return fmt.Errorf("%s: binary or over-cap content does not stage by lines", path)
	}
	if wtBlob.Missing {
		return fmt.Errorf("%s: the worktree copy is gone", path)
	}
	_ = idxBlob.Missing
	oldLines, _ := diff.SplitKeepNewline(string(idxBlob.Content))
	newLines, wtNL := diff.SplitKeepNewline(string(wtBlob.Content))
	out := diff.StageSplice(oldLines, newLines, newSide, start, end)
	content := diff.JoinLines(out, wtNL)

	mode := "100644"
	if modeOut, merr := b.gitOut(ctx, "ls-files", "-s", path); merr == nil {
		if fields := strings.Fields(modeOut); len(fields) > 0 {
			mode = fields[0]
		}
	}
	cmd := command.NewFromOptions(ctx, &command.RunOpts{
		RepoPath: b.root,
		Stdin:    bytes.NewReader([]byte(content)),
	}, b.gitBin, "hash-object", "-w", "--stdin")
	blobOut, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("git hash-object: %v", command.FromError(err))
	}
	hash := strings.TrimSpace(string(blobOut))
	if _, err := b.gitOut(ctx, "update-index", "--add", "--cacheinfo", mode+","+hash+","+path); err != nil {
		return err
	}
	return nil
}
