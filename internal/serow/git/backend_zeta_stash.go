package git

// backend_zeta_stash.go is the zeta backend's commit-files, numstat and
// stash half.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/modules/zeta/reflog"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// CommitFiles lists a commit's changeset, first-parent relative, with
// zeta's numstat counts and name-status letters.
func (b *ZetaBackend) CommitFiles(ctx context.Context, hash, firstParent string) ([]CommitFile, error) {
	if hash == "" {
		return nil, nil
	}
	from := firstParent
	if from == "" {
		from = plumbing.EmptyTree.String()
	}
	// Two text passes, matching the git side's pairing: numstat for
	// the counts (`adds dels name`, space-padded columns), name-status
	// for the letters (`L    name`; zeta scores a rename's row under
	// the OLD name there, so the join keys off numstat's new name).
	tally, err := b.zetaNumstat(ctx, from, hash)
	if err != nil {
		return nil, err
	}
	letters, err := b.zetaNameStatus(ctx, from, hash)
	if err != nil {
		return nil, err
	}
	files := make([]CommitFile, 0, len(tally))
	for _, n := range tally {
		f := CommitFile{Path: n.name, Adds: n.adds, Dels: n.dels}
		if m, ok := letters[n.name]; ok {
			f.Mark = m
		}
		files = append(files, f)
	}
	return files, nil
}

// numLine is one numstat row's tally.
type numLine struct {
	name       string
	adds, dels int
}

func (b *ZetaBackend) zetaNumstat(ctx context.Context, from, to string) ([]numLine, error) {
	var buf bytes.Buffer
	opts := &zeta.DiffOptions{
		From:    from,
		To:      to,
		Numstat: true,
		// NewLine: the option's zero value prints a NUL, gluing every
		// row into one line — set it for the text passes.
		NewLine: '\n',
		NewOutput: func(ctx context.Context) (zeta.Printer, error) {
			return zeta.WrapPrinter{WriteCloser: nopCloser{w: &buf}}, nil
		},
	}
	if err := b.wt.DiffContext(ctx, opts); err != nil {
		return nil, err
	}
	var rows []numLine
	for line := range strings.SplitSeq(strings.TrimSuffix(buf.String(), "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// zeta's numstat is three text columns (`adds dels name`) with
		// the number columns SPACE-padded wide; Fields shrugs the
		// padding, and the name re-glues single-spaced (a space in a
		// filename survives as N single parts).
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		rows = append(rows, numLine{name: strings.Join(fields[2:], " "),
			adds: parseNumstatCount(fields[0]), dels: parseNumstatCount(fields[1])})
	}
	return rows, nil
}

func (b *ZetaBackend) zetaNameStatus(ctx context.Context, from, to string) (map[string]string, error) {
	var buf bytes.Buffer
	opts := &zeta.DiffOptions{
		From:       from,
		To:         to,
		NameStatus: true,
		NewLine:    '\n',
		NewOutput: func(ctx context.Context) (zeta.Printer, error) {
			return zeta.WrapPrinter{WriteCloser: nopCloser{w: &buf}}, nil
		},
	}
	if err := b.wt.DiffContext(ctx, opts); err != nil {
		return nil, err
	}
	letters := map[string]string{}
	for line := range strings.SplitSeq(strings.TrimSuffix(buf.String(), "\n"), "\n") {
		line = strings.TrimSpace(line)
		if len(line) < 2 {
			continue
		}
		mark, name := line[:1], strings.TrimSpace(line[1:])
		if name != "" && mark[0] >= 'A' && mark[0] <= 'Z' {
			letters[name] = mark
		}
	}
	return letters, nil
}

func (b *ZetaBackend) Stashes(ctx context.Context) ([]StashRow, error) {
	rl, err := reflog.NewDB(b.repo.ZetaDir()).Read(zeta.StashName)
	if err != nil {
		return nil, err
	}
	return stashRowsFromReflog(rl), nil
}

// stashHash resolves stash@{i} through the stash ref's reflog.
func (b *ZetaBackend) stashHash(i int) (plumbing.Hash, error) {
	rl, err := reflog.NewDB(b.repo.ZetaDir()).Read(zeta.StashName)
	if err != nil {
		return plumbing.Hash{}, err
	}
	if i < 0 || i >= len(rl.Entries) {
		return plumbing.Hash{}, fmt.Errorf("stash@{%d} does not exist", i)
	}
	return rl.Entries[i].N, nil
}

func (b *ZetaBackend) StashDiff(ctx context.Context, i int) (string, error) {
	hash, err := b.stashHash(i)
	if err != nil {
		return "", err
	}
	entry, err := b.repo.ODB().ParseRevExhaustive(ctx, hash)
	if err != nil {
		return "", fmt.Errorf("stash@{%d}: %w", i, err)
	}
	if len(entry.Parents) == 0 {
		return "", fmt.Errorf("stash@{%d} has no parent commit", i)
	}
	var buf bytes.Buffer
	opts := &zeta.DiffOptions{
		From:         entry.Parents[0].String(),
		To:           hash.String(),
		ContextLines: 3,
		NewOutput: func(ctx context.Context) (zeta.Printer, error) {
			return zeta.WrapPrinter{WriteCloser: nopCloser{w: &buf}}, nil
		},
	}
	err = b.wt.DiffContext(ctx, opts)
	return buf.String(), err
}

func (b *ZetaBackend) StashApply(ctx context.Context, i int, pop bool) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	rev := fmt.Sprintf("stash@{%d}", i)
	if pop {
		return b.wt.StashPop(ctx, rev)
	}
	return b.wt.StashApply(ctx, rev)
}

// StashCreate stashes the working set; a clean tree is refused.
func (b *ZetaBackend) StashCreate(ctx context.Context, msg string) error {
	return b.StashCreateWith(ctx, StashOptions{Message: msg})
}

// StashCreateWith stashes the working set, honoring the message and
// staged-only switches through zeta's StashPushOptions.
func (b *ZetaBackend) StashCreateWith(ctx context.Context, opts StashOptions) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	st, err := b.wt.Status(ctx, false)
	if err != nil {
		return err
	}
	if st.IsClean() {
		return errors.New("nothing to stash: the working tree is clean")
	}
	return b.wt.StashPush(ctx, &zeta.StashPushOptions{
		U: true, Message: opts.Message, StagedOnly: opts.StagedOnly,
	})
}

func (b *ZetaBackend) StashDrop(ctx context.Context, i int) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	return b.wt.StashDrop(ctx, fmt.Sprintf("stash@{%d}", i))
}

// StashDropAll drops entries newest-first until the list is empty.
func (b *ZetaBackend) StashDropAll(ctx context.Context) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	rows, err := b.Stashes(ctx)
	if err != nil {
		return err
	}
	for range len(rows) {
		if err := b.wt.StashDrop(ctx, "stash@{0}"); err != nil {
			return err
		}
	}
	return nil
}
