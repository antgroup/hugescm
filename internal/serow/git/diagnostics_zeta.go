// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/modules/strengthen"
	"github.com/antgroup/hugescm/modules/zeta/object"
	"github.com/antgroup/hugescm/pkg/zeta"
	zodb "github.com/antgroup/hugescm/pkg/zeta/odb"
)

// ---- the zeta backend (in-process, no CLI) ----

// Diagnostic runs the report on a zeta repository in-process.
func (b *ZetaBackend) Diagnostics(ctx context.Context) (DiagnosticReport, error) {
	scan := b.DiagnosticZetaHeadScan(ctx)
	large := b.DiagnosticLargeBlobs(scan)
	bloat, storeBytes := b.DiagnosticBloat()
	rep := DiagnosticReport{Checks: []DiagnosticCheck{
		large,
		bloat,
		b.DiagnosticResidue(),
		b.DiagnosticIgnoredirs(ctx),
		b.DiagnosticIdent(),
		b.DiagnosticRemote(),
	}}
	// An unborn HEAD leaves Summary nil; a degraded walk keeps Blobs and Map
	// nil.
	if !scan.unborn {
		sum := &DiagnosticSummary{
			StoreBytes:    storeBytes,
			WorktreeBytes: DiagnosticDuExcluded(b.root, zeta.ZetaDirName),
		}
		if scan.err == nil {
			sum.Blobs = scan.rows
			rep.Map = DiagnosticObjectTree(scan.rows)
		}
		rep.Summary = sum
	}
	return rep, nil
}

// DiagnosticZetaScan carries one HEAD-snapshot walk's answers.
type DiagnosticZetaScan struct {
	rows   []DiagnosticBlob
	unborn bool
	title  string
	err    error
}

// DiagnosticZetaHeadScan walks the HEAD tree once, keeping paths.
func (b *ZetaBackend) DiagnosticZetaHeadScan(ctx context.Context) DiagnosticZetaScan {
	entry, err := b.zetaHeadCommit(ctx)
	if err != nil {
		return DiagnosticZetaScan{title: "HEAD could not be resolved; the large-file scan was skipped", err: err}
	}
	if entry == nil {
		return DiagnosticZetaScan{unborn: true}
	}
	o := b.repo.ODB()
	sizeByPath := map[string]int64{}
	seenBlob := map[plumbing.Hash]bool{}
	var walkErr error
	var walk func(treeOID plumbing.Hash, prefix string, depth int)
	walk = func(treeOID plumbing.Hash, prefix string, depth int) {
		if walkErr != nil || depth > DiagnosticZetaWalkDepthCap {
			return
		}
		tree, err := o.Tree(ctx, treeOID)
		if err != nil {
			walkErr = err
			return
		}
		for _, e := range tree.Entries {
			path := prefix + e.Name
			switch e.Type() {
			case object.TreeObject:
				walk(e.Hash, path+"/", depth+1)
			case object.FragmentsObject:
				if seenBlob[e.Hash] {
					continue
				}
				seenBlob[e.Hash] = true
				f, err := o.Fragments(ctx, e.Hash)
				if err != nil {
					walkErr = err
					return
				}
				total := int64(0)
				for _, frag := range f.Entries {
					total += int64(frag.Size)
				}
				sizeByPath[path] = total
			default:
				if len(e.Payload) != 0 || seenBlob[e.Hash] {
					continue
				}
				seenBlob[e.Hash] = true
				sizeByPath[path] = e.Size
			}
		}
	}
	walk(entry.Tree, "", 0)
	if walkErr != nil {
		return DiagnosticZetaScan{title: "HEAD tree walk failed; the large-file scan was skipped", err: walkErr}
	}
	// The full row set rides back; the largeblobs threshold applies
	// downstream.
	rows := make([]DiagnosticBlob, 0, len(sizeByPath))
	for path, size := range sizeByPath {
		rows = append(rows, DiagnosticBlob{Path: path, Size: size})
	}
	return DiagnosticZetaScan{rows: rows}
}

// DiagnosticLargeBlobs filters the shared scan's rows at the info threshold.
func (b *ZetaBackend) DiagnosticLargeBlobs(scan DiagnosticZetaScan) DiagnosticCheck {
	if scan.unborn {
		return DiagnosticCheckOK(DiagnosticLargeBlobs, nil)
	}
	if scan.err != nil {
		return DiagnosticSwallow(DiagnosticLargeBlobs, scan.title, scan.err)
	}
	large := make([]DiagnosticBlob, 0, len(scan.rows))
	for _, r := range scan.rows {
		if r.Size >= DiagnosticLargeInfoBytes {
			large = append(large, r)
		}
	}
	return DiagnosticCheckOK(DiagnosticLargeBlobs, DiagnosticLargeFindings(large, "（HEAD）", DiagnosticLargeAdvice("zeta")))
}

// DiagnosticBloat sizes the .zeta store; the du rides back for the ring.
func (b *ZetaBackend) DiagnosticBloat() (DiagnosticCheck, int64) {
	size, err := strengthen.Du(b.repo.ZetaDir())
	if err != nil {
		return DiagnosticSwallow(DiagnosticBloat, ".zeta size could not be measured", err), 0
	}
	switch {
	case size >= DiagnosticBloatWarnBytes:
		return DiagnosticCheckOK(DiagnosticBloat, []DiagnosticFinding{DiagnosticAffordSays(DiagnosticWarn,
			DiagnosticAction{Kind: DiagnosticActionGC},
			fmt.Sprintf(".zeta takes %s", strengthen.FormatSize(size)),
			fmt.Sprintf("%s\nover the %s warning line", b.repo.ZetaDir(), strengthen.FormatSize(DiagnosticBloatWarnBytes)),
			"Most of it is object data. Run the GC action below to pack loose objects; if it still hurts, confirm the remote snapshot is replayable and rebuild the repository locally")}), size
	case size >= DiagnosticBloatInfoBytes:
		return DiagnosticCheckOK(DiagnosticBloat, []DiagnosticFinding{DiagnosticSays(DiagnosticInfo,
			fmt.Sprintf(".zeta takes %s", strengthen.FormatSize(size)),
			fmt.Sprintf("over the %s info line", strengthen.FormatSize(DiagnosticBloatInfoBytes)),
			"No action needed yet")}), size
	}
	return DiagnosticCheckOK(DiagnosticBloat, nil), size
}

// DiagnosticResidue stats zeta's own in-progress markers.
func (b *ZetaBackend) DiagnosticResidue() DiagnosticCheck {
	root := b.repo.ODB().Root()
	var findings []DiagnosticFinding
	if _, err := os.Stat(filepath.Join(root, zeta.REBASE_MD)); err == nil {
		findings = append(findings, DiagnosticSays(DiagnosticWarn, "Leftover rebase",
			filepath.Join(root, zeta.REBASE_MD),
			"Run zeta rebase --continue or --abort in a terminal, then re-run the check"))
	}
	if _, err := b.repo.ODB().ResolveSpecReference(zodb.MERGE_HEAD); err == nil {
		findings = append(findings, DiagnosticSays(DiagnosticWarn, "Leftover merge",
			filepath.Join(root, string(zodb.MERGE_HEAD)),
			"Run zeta merge --continue or --abort in a terminal, then re-run the check"))
	}
	return DiagnosticCheckOK(DiagnosticResidue, findings)
}

// DiagnosticIgnoredirs runs the shared helper over the zeta status rows.
func (b *ZetaBackend) DiagnosticIgnoredirs(ctx context.Context) DiagnosticCheck {
	_, unstaged, err := b.Status(ctx)
	if err != nil {
		return DiagnosticSwallow(DiagnosticIgnoreDirs, "Worktree status could not be read", err)
	}
	return DiagnosticCheckOK(DiagnosticIgnoreDirs, DiagnosticIgnoreFindings(unstaged))
}

// DiagnosticIdent reads user.name and user.email the way commits do.
func (b *ZetaBackend) DiagnosticIdent() DiagnosticCheck {
	name := strings.TrimSpace(b.repo.User.Name)
	if name == "" {
		name = strings.TrimSpace(os.Getenv(zeta.ENV_ZETA_AUTHOR_NAME))
	}
	email := strings.TrimSpace(b.repo.User.Email)
	if email == "" {
		email = strings.TrimSpace(os.Getenv(zeta.ENV_ZETA_AUTHOR_EMAIL))
	}
	return DiagnosticCheckOK(DiagnosticIdent, DiagnosticIdentFindings(name, email))
}

// DiagnosticRemote reads remote presence only; pkg/zeta has no drift API.
func (b *ZetaBackend) DiagnosticRemote() DiagnosticCheck {
	if b.repo.Core.Remote == "" {
		return DiagnosticCheckOK(DiagnosticRemote, []DiagnosticFinding{DiagnosticSays(DiagnosticInfo,
			"No remote configured",
			"zeta keeps its remote in config's core.remote, which is empty",
			"No action if you work locally; set a remote before syncing")})
	}
	return DiagnosticCheckOK(DiagnosticRemote, nil)
}
