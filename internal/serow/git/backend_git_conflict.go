package git

// backend_git_conflict.go is the git CLI's merge-state half: what
// operation is in progress, which paths are unmerged, whole-file
// resolution, and the continue/abort verbs. The editor's inline
// resolver reads the worktree markers itself; this file owns the index
// side, where git keeps the three stages.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// gitPathExists reports a file or directory under the git dir, resolved
// the way worktrees and submodules expect (--git-path).
func (b *GitBackend) gitPathExists(ctx context.Context, name string) bool {
	out, err := b.gitOut(ctx, "rev-parse", "--git-path", name)
	if err != nil || out == "" {
		return false
	}
	if !filepath.IsAbs(out) {
		out = filepath.Join(b.root, out)
	}
	if _, err = os.Stat(out); err == nil {
		return true
	}
	// Reftable stores pseudo-refs such as CHERRY_PICK_HEAD in its ref
	// database instead of writing a loose file under the git dir.
	return b.revExists(ctx, name)
}

// MergeState reads the in-progress operation and the unmerged paths.
func (b *GitBackend) MergeState(ctx context.Context) (MergeState, error) {
	kind, theirs := "", ""
	switch {
	case b.gitPathExists(ctx, "rebase-merge"), b.gitPathExists(ctx, "rebase-apply"):
		kind, theirs = "rebase", "REBASE_HEAD"
	case b.gitPathExists(ctx, "MERGE_HEAD"):
		kind, theirs = "merge", "MERGE_HEAD"
	case b.gitPathExists(ctx, "CHERRY_PICK_HEAD"):
		kind, theirs = "cherry-pick", "CHERRY_PICK_HEAD"
	case b.gitPathExists(ctx, "REVERT_HEAD"):
		kind, theirs = "revert", "REVERT_HEAD"
	}
	if kind == "" {
		return MergeState{}, nil
	}
	st := MergeState{Kind: kind, Ours: "HEAD"}
	if b.revExists(ctx, theirs) {
		st.Theirs = theirs
		if out, err := b.gitOut(ctx, "merge-base", "HEAD", theirs); err == nil && out != "" {
			st.Base = out
		}
	}
	staged, unstaged, err := b.Status(ctx)
	if err != nil {
		return st, err
	}
	st.Files = unmergedEntries(staged, unstaged)
	return st, nil
}

// unmergedEntries folds the status halves into one row per unmerged
// path. A conflict row can land in either half; the first real code
// wins and the path appears once.
func unmergedEntries(halves ...[]FileEntry) []ConflictFile {
	seen := map[string]string{}
	for _, rows := range halves {
		for _, row := range rows {
			code, ok := conflictCode(row.Marks)
			if !ok {
				continue
			}
			if _, dup := seen[row.Path]; !dup {
				seen[row.Path] = code
			}
		}
	}
	files := make([]ConflictFile, 0, len(seen))
	for path, code := range seen {
		files = append(files, ConflictFile{Path: path, Code: code})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files
}

// conflictCode reports the two-character porcelain pair of an unmerged
// entry: either side U, or both-added / both-deleted.
func conflictCode(marks string) (string, bool) {
	if len(marks) < 2 {
		return "", false
	}
	code := marks[:2]
	if code[0] == 'U' || code[1] == 'U' || code == "AA" || code == "DD" {
		return code, true
	}
	return "", false
}

// conflictSideMaxBytes caps one side's text the merge editor reads.
const conflictSideMaxBytes = 10 << 20

// ConflictSides reads the conflict's three index stages: ours, theirs
// and the base. A stage that does not hold the path answers Missing
// (a modify/delete side, or a rename's new path).
func (b *GitBackend) ConflictSides(ctx context.Context, path string) (Blob, Blob, Blob, error) {
	if RepoPathEscapes(path) {
		return Blob{}, Blob{}, Blob{}, fmt.Errorf("%s: outside the repository", path)
	}
	read := func(stage string) (Blob, error) {
		return b.ReadBlobAt(ctx, stage, path, conflictSideMaxBytes)
	}
	ours, err := read(":2:")
	if err != nil {
		return Blob{}, Blob{}, Blob{}, err
	}
	theirs, err := read(":3:")
	if err != nil {
		return Blob{}, Blob{}, Blob{}, err
	}
	base, err := read(":1:")
	if err != nil {
		return Blob{}, Blob{}, Blob{}, err
	}
	return ours, theirs, base, nil
}

// ResolveConflict keeps one side of a path and stages the result. The
// side's stage decide existence: a side that deleted the path stages a
// removal. ConflictWorktree stages the file as the user left it.
func (b *GitBackend) ResolveConflict(ctx context.Context, path string, choice ConflictChoice) error {
	if RepoPathEscapes(path) {
		return fmt.Errorf("%s: outside the repository", path)
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	full := filepath.Join(b.root, filepath.FromSlash(path))
	if choice == ConflictOurs || choice == ConflictTheirs {
		stage, side := ":2:", "--ours"
		if choice == ConflictTheirs {
			stage, side = ":3:", "--theirs"
		}
		if b.revExists(ctx, stage+path) {
			if _, err := b.gitOut(ctx, "checkout", side, "--", path); err != nil {
				return err
			}
		} else {
			// The chosen side deleted the path; rm stages the removal.
			_, err := b.gitOut(ctx, "rm", "-f", "--ignore-unmatch", "--", path)
			return err
		}
	}
	// A path the resolution leaves on disk stages as it stands; a
	// deletion (the worktree side gone) stages as a removal.
	if _, err := os.Stat(full); err == nil {
		_, err = b.gitOut(ctx, "add", "--", path)
		return err
	}
	_, err := b.gitOut(ctx, "rm", "-f", "--ignore-unmatch", "--", path)
	return err
}

// ContinueOperation finishes the operation in progress. git owns the
// commit message (MERGE_MSG) and refuses unmerged paths itself; the
// explicit check keeps the banner's sentence.
func (b *GitBackend) ContinueOperation(ctx context.Context) error {
	st, err := b.MergeState(ctx)
	if err != nil {
		return err
	}
	if !st.Active() {
		return ErrNoOperation
	}
	if st.Unresolved() > 0 {
		return ErrConflictsUnresolved
	}
	verb := operationVerb(st.Kind)
	if verb == "" {
		return fmt.Errorf("continue: unsupported operation %q", st.Kind)
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err = b.gitNet(ctx, verb, "--continue")
	return err
}

// AbortOperation rolls the operation back.
func (b *GitBackend) AbortOperation(ctx context.Context) error {
	st, err := b.MergeState(ctx)
	if err != nil {
		return err
	}
	if !st.Active() {
		return ErrNoOperation
	}
	verb := operationVerb(st.Kind)
	if verb == "" {
		return fmt.Errorf("abort: unsupported operation %q", st.Kind)
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err = b.gitNet(ctx, verb, "--abort")
	return err
}

// operationVerb maps a state kind onto git's command.
func operationVerb(kind string) string {
	switch kind {
	case "merge", "rebase", "cherry-pick", "revert":
		return kind
	}
	return ""
}
