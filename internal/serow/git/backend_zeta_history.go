package git

// backend_zeta_history.go is the zeta backend's history, blame and ref
// decoration half.

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/modules/diferenco"
	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/modules/zeta/object"
	"github.com/antgroup/hugescm/pkg/zeta"
)

func (b *ZetaBackend) RefDecorations(ctx context.Context) (map[string][]Ref, error) {
	ex, err := b.repo.ReferencesEx(ctx)
	if err != nil {
		return nil, err
	}
	refs := map[string][]Ref{}
	for h, list := range ex.M {
		for _, r := range list {
			raw := string(r.Name)
			name := string(r.ShortName)
			kind := RefBranch
			// The DB's short form keeps the refs/heads|tags prefix on
			// some sources — the chip wants the bare word and its kind.
			for _, prefix := range []string{"refs/heads/", "refs/tags/"} {
				if rest, ok := strings.CutPrefix(name, prefix); ok {
					name = rest
					if prefix == "refs/tags/" {
						kind = RefTag
					}
				}
			}
			if strings.HasPrefix(raw, "refs/tags/") {
				kind = RefTag
			}
			if name == "" {
				// Some sources leave the short form empty; the raw ref
				// still names it, branch or tag alike.
				if rest, ok := strings.CutPrefix(raw, "refs/tags/"); ok {
					name = rest
				} else if rest, ok := strings.CutPrefix(raw, "refs/heads/"); ok {
					name = rest
				}
			}
			trimmed := strings.TrimPrefix(raw, "refs/")
			if trimmed == "HEAD" || name == "" || name == "HEAD" ||
				strings.HasPrefix(trimmed, "remote/") || trimmed == string(zeta.StashName) {
				continue
			}
			refs[h.String()] = append(refs[h.String()], Ref{Name: name, Kind: kind})
		}
	}
	return refs, nil
}

func (b *ZetaBackend) Commits(ctx context.Context, q CommitQuery) ([]CommitRow, error) {
	if q.Limit <= 0 {
		return nil, nil
	}
	hash, err := b.repo.Revision(ctx, "HEAD")
	if err != nil {
		// An unborn HEAD (freshly Init'd repo) has no history yet: the
		// branch reference does not resolve, so the graph is empty
		// rather than an error banner.
		if cur, cerr := b.repo.Current(); cerr != nil || cur == nil || cur.Hash().IsZero() {
			return nil, nil
		}
		return nil, err
	}
	head, err := b.repo.ODB().ParseRevExhaustive(ctx, hash)
	if err != nil {
		return nil, err
	}
	// Topological order, not raw ctime: a timestamp-skewed history must
	// still answer HEAD first (the LAST COMMIT strip and Amend's prefill
	// read c[0] as the tip).
	iter := object.NewCommitIterTopoOrder(head, nil, nil)
	defer iter.Close()
	needle := strings.ToLower(strings.TrimSpace(q.Text))
	skip := max(q.Skip, 0)
	rows := make([]CommitRow, 0, q.Limit)
	for {
		cm, err := iter.Next(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return rows, err
		}
		row := commitRowOf(cm)
		if !matchesCommit(row, needle) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		rows = append(rows, row)
		if len(rows) >= q.Limit {
			break
		}
	}
	return rows, nil
}

// FileCommits walks HEAD for commits touching path, following renames.
// The walk diffs each commit against its first parent with rename
// detection on: a rename appears as the commit-side name in From and the
// parent-side name in To, so following the parent moves the target back
// through the older name. A deletion or a rename away still counts as
// touching cur, and the older history stays under cur.
func (b *ZetaBackend) FileCommits(ctx context.Context, path string, limit int) ([]CommitRow, error) {
	if limit <= 0 || path == "" {
		return nil, nil
	}
	path = strings.TrimSuffix(path, "/") // fold a trailing slash
	entry, err := b.zetaHeadCommit(ctx)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, nil // unborn: the shape Commits holds
	}
	// File history is a file contract: a directory walk answers empty,
	// as the previous pathspec did. A path missing from HEAD still walks
	// (a deleted file's older commits are the question).
	if tree, terr := entry.Root(ctx); terr == nil {
		if e, ferr := tree.FindEntry(ctx, path); ferr == nil && !e.Mode.IsFile() {
			return nil, nil
		}
	}
	src := object.NewCommitIterCTime(entry, nil, nil)
	defer src.Close() //nolint:errcheck
	cur := path
	var rows []CommitRow
	for len(rows) < limit {
		cm, err := src.Next(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return rows, err
		}
		touched, next, err := commitTouchesPath(ctx, cm, cur)
		if err != nil {
			return rows, err
		}
		if touched {
			rows = append(rows, commitRowOf(cm))
		}
		cur = next
	}
	return rows, nil
}

// commitTouchesPath diffs one commit against its first parent and says
// whether cur changed there. The diff runs commit→parent, so a rename
// pairs the commit-side name (From) with the parent-side name (To); next
// is the parent-side path to follow. A deletion or a rename away keeps
// cur, because the older commits still name it.
func commitTouchesPath(ctx context.Context, cm *object.Commit, cur string) (touched bool, next string, err error) {
	root, err := cm.Root(ctx)
	if err != nil {
		return false, cur, err
	}
	var parentRoot *object.Tree
	parents := cm.MakeParents()
	if p, perr := parents.Next(ctx); perr == nil {
		parentRoot, err = p.Root(ctx)
		if err != nil {
			parents.Close()
			return false, cur, err
		}
	} else if !errors.Is(perr, io.EOF) {
		parents.Close()
		return false, cur, perr
	}
	parents.Close()
	changes, err := object.DiffTreeWithOptions(ctx, root, parentRoot, object.DefaultDiffTreeOptions, nil)
	if err != nil {
		return false, cur, err
	}
	next = cur
	for _, ch := range changes {
		from, to := ch.From.Name, ch.To.Name
		switch {
		case from == cur && to != "" && to != cur:
			// A rename in forward time: the parent keeps cur under to.
			touched, next = true, to
		case from == cur:
			// A modification or an insertion at cur.
			touched = true
		case to == cur:
			// A deletion in this commit, or a rename away from cur.
			touched = true
		}
	}
	return touched, next, nil
}

// BlameFile names the last commit touching every line. zeta's blame walks
// history for the whole file, so the walk is cached per (HEAD, path) and
// the face's unsaved buffer is mapped onto it: an unchanged line keeps
// its commit, an edited or added line answers Uncommitted.
func (b *ZetaBackend) BlameFile(ctx context.Context, path string, text []byte) ([]BlameLine, error) {
	if path == "" {
		return nil, nil
	}
	entry, err := b.zetaHeadCommit(ctx)
	if err != nil {
		return nil, err
	}
	newLines := b.blameNewLines(path, text)
	if entry == nil {
		return uncommittedBlameLines(len(newLines)), nil // unborn: every line is local
	}
	inHead, onDisk := b.blameLocation(ctx, entry, path)
	if !inHead {
		// The path is not in HEAD (a new or untracked file). A worktree
		// file still answers Uncommitted; a missing path has nothing.
		if onDisk {
			return uncommittedBlameLines(len(newLines)), nil
		}
		return nil, nil
	}
	res, err := b.blameHead(ctx, entry, path)
	if err != nil {
		return nil, err
	}
	oldLines := blameOldLines(res.Lines)
	if text == nil && newLines == nil {
		newLines = oldLines // unreadable disk file: blame HEAD as it stands
	}
	out := make([]BlameLine, len(newLines))
	if len(newLines) == 0 {
		return out, nil
	}
	align, err := blameAlign(ctx, oldLines, newLines)
	if err != nil {
		return nil, err
	}
	for i := range newLines {
		mapped := -1
		if i < len(align) {
			mapped = align[i]
		}
		if mapped < 0 || mapped >= len(res.Lines) || mapped >= len(oldLines) ||
			res.Lines[mapped] == nil || oldLines[mapped] != newLines[i] {
			// The aligner anchors a modified line on its old neighbour;
			// blame only follows a line whose text actually survived.
			out[i] = BlameLine{Uncommitted: true}
			continue
		}
		l := res.Lines[mapped]
		out[i] = BlameLine{
			Author:  l.AuthorName,
			Summary: b.blameSummary(ctx, l.Hash),
			Hash:    l.Hash.String(),
			When:    l.Date,
		}
	}
	return out, nil
}

// BlameLine names the last commit touching one line.
func (b *ZetaBackend) BlameLine(ctx context.Context, path string, line int, text []byte) (BlameLine, error) {
	if path == "" || line < 0 {
		return BlameLine{}, nil
	}
	lines, err := b.BlameFile(ctx, path, text)
	if err != nil || line >= len(lines) {
		return BlameLine{}, err
	}
	return lines[line], nil
}

// blameNewLines reads the face's text lines, falling back to the disk
// file when the face handed no buffer.
func (b *ZetaBackend) blameNewLines(path string, text []byte) []string {
	newLines := blameTextLines(text)
	if text == nil {
		// The disk file stands in for a face that handed no buffer.
		if content, rerr := os.ReadFile(filepath.Join(b.root, filepath.FromSlash(path))); rerr == nil {
			newLines = blameTextLines(content)
		}
	}
	return newLines
}

// blameLocation reports whether the path lives in HEAD or only on disk.
func (b *ZetaBackend) blameLocation(ctx context.Context, entry *object.Commit, path string) (inHead, onDisk bool) {
	if _, ferr := entry.File(ctx, path); ferr == nil {
		return true, false
	}
	_, statErr := os.Stat(filepath.Join(b.root, filepath.FromSlash(path)))
	return false, statErr == nil
}

// blameOldLines extracts the committed lines' text.
func blameOldLines(lines []*zeta.Line) []string {
	old := make([]string, len(lines))
	for i, l := range lines {
		if l != nil {
			old[i] = l.Text
		}
	}
	return old
}

// blameAlign maps each working-tree line onto its committed line, or -1
// for an added line.
func blameAlign(ctx context.Context, oldLines, newLines []string) ([]int, error) {
	if slices.Equal(oldLines, newLines) {
		align := make([]int, len(newLines))
		for i := range align {
			align[i] = i
		}
		return align, nil
	}
	changes, err := diferenco.DiffSlices(ctx, oldLines, newLines, diferenco.Histogram)
	if err != nil {
		return nil, err
	}
	return diff.AlignNewToOld(oldLines, newLines, changes), nil
}

// blameHead caches one file's full blame at one HEAD.
func (b *ZetaBackend) blameHead(ctx context.Context, entry *object.Commit, path string) (*zeta.BlameResult, error) {
	key := entry.Hash.String() + "\x00" + path
	b.blameMu.Lock()
	res, ok := b.blameCache[key]
	b.blameMu.Unlock()
	if ok {
		return res, nil
	}
	res, err := zeta.Blame(ctx, entry, path)
	if err != nil {
		return nil, err
	}
	b.blameMu.Lock()
	if b.blameCache == nil || len(b.blameCache) >= 8 {
		b.blameCache = map[string]*zeta.BlameResult{}
	}
	b.blameCache[key] = res
	b.blameMu.Unlock()
	return res, nil
}

// blameSummary names the blamed commit's subject, cached by hash: the
// annotation needs one line, not a second history walk.
func (b *ZetaBackend) blameSummary(ctx context.Context, hash plumbing.Hash) string {
	b.blameMu.Lock()
	subj, ok := b.blameSummaries[hash]
	b.blameMu.Unlock()
	if ok {
		return subj
	}
	cm, err := b.repo.ODB().ParseRevExhaustive(ctx, hash)
	if err != nil {
		return ""
	}
	subj, _ = splitSubject(cm.Message)
	b.blameMu.Lock()
	if b.blameSummaries == nil || len(b.blameSummaries) >= 512 {
		b.blameSummaries = map[plumbing.Hash]string{}
	}
	b.blameSummaries[hash] = subj
	b.blameMu.Unlock()
	return subj
}

// blameTextLines splits a buffer the way blame counts lines: a final
// newline ends the last line instead of opening an empty one.
func blameTextLines(text []byte) []string {
	s := strings.TrimSuffix(string(text), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}
